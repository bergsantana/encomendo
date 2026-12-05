package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The billing loop's timing and bounds (ADR 0049 section 11).
const (
	// AdvanceEvery is how often Advance runs for the stores whose next
	// action passed.
	AdvanceEvery = 15 * time.Minute
	// RemindHour is when, in Brazil's time (billing.Zone), the dated
	// e-mails go out each day.
	RemindHour = 9
	// The rounds' deadlines: a round Asaas slows down ends, and its stores
	// wait for the next one. EnsureWebhook has its own.
	BillingInboxDeadline   = 5 * time.Minute
	BillingAdvanceDeadline = 10 * time.Minute
	BillingRemindDeadline  = 30 * time.Minute
	WebhookDeadline        = time.Minute
)

// billingStoreList is the platform role's lists of the stores with billing
// work (adapter/postgres.PlatformStores). Each leaves out the stores the
// platform suspended (ADR 0022) and keeps the unpaid ones (C19).
type billingStoreList interface {
	WithDueBillingEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error)
	WithBillingDue(ctx context.Context, now time.Time) ([]shared.TenantID, error)
	WithBillingReminders(ctx context.Context) ([]shared.TenantID, error)
}

// billingSteps are the System's steps the loop runs (appbilling.System).
type billingSteps interface {
	ApplyEvents(ctx context.Context, tenant shared.TenantID) (appbilling.InboxRun, error)
	Advance(ctx context.Context, tenant shared.TenantID) (appbilling.AdvanceRun, error)
	Remind(ctx context.Context, tenant shared.TenantID) (int, error)
	EnsureWebhook(ctx context.Context) error
}

// billingJobs is the worker's billing loop, built only with BILLING_ENABLED
// on (ADR 0049 section 11, C16). It runs on its own goroutine, so an Asaas
// outage of the parent account holds up nothing else:
//   - at start, EnsureWebhook registers the parent's webhook, tried again
//     every AdvanceEvery until it succeeds;
//   - every OUTBOX_INTERVAL, ApplyEvents for the stores with webhook events
//     due;
//   - every AdvanceEvery, Advance for the stores whose next action passed,
//     which also starts the trials once BILLING_LIVE_SINCE came;
//   - daily at RemindHour in Brazil's time, Remind for the stores trialing
//     or past due; at start too when that hour has passed today, since
//     billing_notices keeps each e-mail once.
//
// Every store runs in its own system scope, and one failing or panicking
// stops no other. Each round has a deadline. The logs name stores, event
// ids, steps and the kind of a failure, never an error's text or a body.
type billingJobs struct {
	stores billingStoreList
	system billingSteps
	clock  interface{ Now() time.Time }
	log    *slog.Logger
	// webhook is true once EnsureWebhook succeeded; the loop's goroutine
	// alone reads and writes it.
	webhook bool
}

// loop runs every round now, then each on its own schedule, until ctx
// ends. One goroutine: a slow round only delays the next billing round.
func (b *billingJobs) loop(ctx context.Context, inboxEvery time.Duration) error {
	inboxTick, advanceTick := time.NewTicker(inboxEvery), time.NewTicker(AdvanceEvery)
	defer inboxTick.Stop()
	defer advanceTick.Stop()
	remind := time.NewTimer(untilRemind(b.clock.Now()))
	defer remind.Stop()
	b.ensureWebhook(ctx)
	b.inboxRound(ctx)
	b.advanceRound(ctx)
	if remindDue(b.clock.Now()) {
		b.remindRound(ctx)
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-inboxTick.C:
			b.inboxRound(ctx)
		case <-advanceTick.C:
			b.ensureWebhook(ctx)
			b.advanceRound(ctx)
		case <-remind.C:
			b.remindRound(ctx)
			remind.Reset(untilRemind(b.clock.Now()))
		}
	}
}

// nextRemind is the first RemindHour in Brazil's time after now.
func nextRemind(now time.Time) time.Time {
	local := now.In(billing.Zone())
	at := time.Date(local.Year(), local.Month(), local.Day(), RemindHour, 0, 0, 0, billing.Zone())
	if !at.After(now) {
		at = at.AddDate(0, 0, 1)
	}
	return at
}

// untilRemind is how long the loop waits for the next Remind.
func untilRemind(now time.Time) time.Duration { return nextRemind(now).Sub(now) }

// remindDue reports whether today's Remind hour has passed in Brazil's
// time.
func remindDue(now time.Time) bool { return now.In(billing.Zone()).Hour() >= RemindHour }

// ensureWebhook registers the parent's webhook until it succeeds once.
func (b *billingJobs) ensureWebhook(ctx context.Context) {
	if b.webhook {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, WebhookDeadline)
	defer cancel()
	err := b.system.EnsureWebhook(ctx)
	switch {
	case err == nil:
		b.webhook = true
		b.log.Info("billing webhook registered")
	case !errors.Is(err, context.Canceled):
		b.log.Error("register the billing webhook", "failure", appbilling.FailureKind(err))
	}
}

// guard runs fn for tenant in its system scope, logging a panic by its
// type only and an error by its kind.
func (b *billingJobs) guard(ctx context.Context, what string, tenant shared.TenantID, fn func(ctx context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			b.log.Error(what+" panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, b.log, tenant)
	if !ok {
		return
	}
	if err := fn(sctx); err != nil && !errors.Is(err, context.Canceled) {
		b.log.Error(what, "tenant", tenant.String(), "failure", appbilling.FailureKind(err))
	}
}

// each runs fn for every store list gives, within deadline.
func (b *billingJobs) each(ctx context.Context, what string, deadline time.Duration,
	list func(ctx context.Context) ([]shared.TenantID, error), fn func(ctx context.Context, tenant shared.TenantID) error) {
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	stores, err := list(ctx)
	if err != nil {
		b.log.Error("list the stores for "+what, "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		b.guard(ctx, what, tenant, func(ctx context.Context) error { return fn(ctx, tenant) })
	}
}

// inboxRound applies the parent webhook's events of every store with some
// due.
func (b *billingJobs) inboxRound(ctx context.Context) {
	list := func(ctx context.Context) ([]shared.TenantID, error) {
		return b.stores.WithDueBillingEvents(ctx, b.clock.Now())
	}
	b.each(ctx, "billing inbox", BillingInboxDeadline, list, func(ctx context.Context, tenant shared.TenantID) error {
		run, err := b.system.ApplyEvents(ctx, tenant)
		for _, e := range run.Errors {
			b.log.Error("billing webhook event", "tenant", tenant.String(), "event", e.Event.String(), "type", e.Type,
				"failure", appbilling.FailureKind(e.Err))
		}
		if run.Processed+run.Ignored+run.Retried+run.GaveUp+run.Postponed > 0 {
			b.log.Info("billing inbox", "tenant", tenant.String(), "processed", run.Processed, "ignored", run.Ignored,
				"retried", run.Retried, "gave_up", run.GaveUp, "postponed", run.Postponed)
		}
		return err
	})
}

// advanceRound takes the dated steps of every store whose next action
// passed.
func (b *billingJobs) advanceRound(ctx context.Context) {
	list := func(ctx context.Context) ([]shared.TenantID, error) {
		return b.stores.WithBillingDue(ctx, b.clock.Now())
	}
	b.each(ctx, "billing advance", BillingAdvanceDeadline, list, func(ctx context.Context, tenant shared.TenantID) error {
		run, err := b.system.Advance(ctx, tenant)
		for _, e := range run.Errors {
			b.log.Error("billing settle", "tenant", tenant.String(), "failure", appbilling.FailureKind(e))
		}
		if len(run.Steps) > 0 || run.Settled > 0 {
			b.log.Info("billing advance", "tenant", tenant.String(), "steps", fmt.Sprint(run.Steps), "settled", run.Settled)
		}
		return err
	})
}

// remindRound records and publishes the dated e-mails due today.
func (b *billingJobs) remindRound(ctx context.Context) {
	b.each(ctx, "billing remind", BillingRemindDeadline, b.stores.WithBillingReminders, func(ctx context.Context, tenant shared.TenantID) error {
		n, err := b.system.Remind(ctx, tenant)
		if n > 0 {
			b.log.Info("billing remind", "tenant", tenant.String(), "notices", n)
		}
		return err
	})
}
