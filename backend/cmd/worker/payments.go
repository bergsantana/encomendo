package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The Asaas jobs' timing and bounds (ADR 0039 sections 1, 5 and 13).
const (
	// ReadBackEvery is how often the read-back of lost webhooks and the
	// expiry of staff Cobranças run.
	ReadBackEvery = 15 * time.Minute
	// ReadBackAge is how long an attempt stays pending before the worker
	// reads it back from Asaas (ADR 0039 section 13, check 2).
	ReadBackAge = 15 * time.Minute
	// ReadBackBatch and ExpireBatch bound one store's run, so a busy store
	// never starves the others; the rest wait for the next run.
	ReadBackBatch = 50
	ExpireBatch   = 50
	// DailyEvery is how often each account is refreshed and the payments
	// that hold money are read back.
	DailyEvery = 24 * time.Hour
	// HoldingAge is how far back the daily read-back looks for payments a
	// refund or a chargeback may still change, and HoldingBatch how many
	// charges of one store it reads, newest first (security review of step
	// 10.6, M2: a lost webhook, or a queue Asaas paused, must not hide them).
	HoldingAge   = 60 * 24 * time.Hour
	HoldingBatch = 200
	// The rounds' deadlines: a round that Asaas slows down ends, and its
	// work waits for the next one.
	InboxRoundDeadline    = 5 * time.Minute
	ReadBackRoundDeadline = 10 * time.Minute
	DailyRoundDeadline    = time.Hour
)

// paymentStoreList is the platform role's lists of the stores with Asaas
// work (adapter/postgres.PlatformStores).
type paymentStoreList interface {
	WithDueChargeEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error)
	WithPaymentAccount(ctx context.Context) ([]postgres.PaymentStore, error)
}

// inboxProcessor processes one store's webhook inbox
// (appcharge.InboxProcessor).
type inboxProcessor interface {
	Process(ctx context.Context, tenant shared.TenantID) (appcharge.InboxRun, error)
}

// chargeJobs are the charge context's system use cases the periodic jobs
// run (appcharge.ForSystem).
type chargeJobs interface {
	ApplyPayment(ctx context.Context, tenant shared.TenantID, providerPaymentID string) (appcharge.ApplyResult, error)
	RefreshStore(ctx context.Context, tenant shared.TenantID) error
	Unsettled(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]string, error)
	ExpireCharges(ctx context.Context, tenant shared.TenantID, limit int) (int, error)
	Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]string, error)
	ExpireCheckouts(ctx context.Context, tenant shared.TenantID, limit int) (int, error)
}

// paymentJobs is the worker's Asaas side, built only when ASAAS_ENABLED is
// on (ADR 0039 section 12). It runs on its own loop, beside the daily check
// and the outbox relay, so an Asaas outage never holds up a release or a
// staff email. Its lists keep the unpaid stores (ADR 0049 C27): a client's
// payment confirmed after the store stopped paying Encomendo is the
// client's money, still credited to the order. Every job runs per store, as that store's system principal,
// and one store failing or panicking stops no other:
//   - inboxRound, every OUTBOX_INTERVAL: each store's webhook events;
//   - readBackRound, every ReadBackEvery: for each approved account, the
//     payments still pending after ReadBackAge are read back, in case a
//     webhook was lost or Asaas paused the queue, the staff Cobranças past
//     their 3 days are closed, and the unpaid orders of "Pagar ao fazer o
//     pedido" past their 24 hours are cancelled, their payments at Asaas
//     first (ADR 0046);
//   - dailyRound, every DailyEvery: each account's state is read with its
//     own key, which also keeps the key alive (Asaas disables a key unused
//     for 3 months; ADR 0039 section 1), and each approved store's
//     payments that hold money are read back for refunds and chargebacks.
//
// Each round has a deadline, and each is safe to repeat: the use cases it
// calls are idempotent. The logs name stores, event ids, provider payment
// ids, outcomes and the kind of a failure, never an error's text, a key, a
// token or a body.
type paymentJobs struct {
	stores  paymentStoreList
	inbox   inboxProcessor
	charges chargeJobs
	clock   interface{ Now() time.Time }
	log     *slog.Logger
}

// loop runs every round now, then each on its own ticker, until ctx ends.
// One goroutine: a slow round only delays the next of the Asaas jobs.
func (p *paymentJobs) loop(ctx context.Context, inboxEvery time.Duration) error {
	inboxTick, readBackTick, dailyTick := time.NewTicker(inboxEvery), time.NewTicker(ReadBackEvery), time.NewTicker(DailyEvery)
	defer inboxTick.Stop()
	defer readBackTick.Stop()
	defer dailyTick.Stop()
	p.inboxRound(ctx)
	p.readBackRound(ctx)
	p.dailyRound(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-inboxTick.C:
			p.inboxRound(ctx)
		case <-readBackTick.C:
			p.readBackRound(ctx)
		case <-dailyTick.C:
			p.dailyRound(ctx)
		}
	}
}

// guard runs fn for tenant in its system scope, logging a panic by its
// type only (its value could hold a payment's data) and an error by its
// kind (appcharge.FailureKind).
func (p *paymentJobs) guard(ctx context.Context, what string, tenant shared.TenantID, fn func(ctx context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			p.log.Error(what+" panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, p.log, tenant)
	if !ok {
		return
	}
	err := fn(sctx)
	switch {
	case err == nil, errors.Is(err, context.Canceled):
	default:
		p.log.Error(what, "tenant", tenant.String(), "failure", appcharge.FailureKind(err))
	}
}

// inboxRound processes the webhook inbox of every store with events due.
func (p *paymentJobs) inboxRound(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, InboxRoundDeadline)
	defer cancel()
	stores, err := p.stores.WithDueChargeEvents(ctx, p.clock.Now())
	if err != nil {
		p.log.Error("list the stores with webhook events due", "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		p.guard(ctx, "asaas inbox", tenant, func(ctx context.Context) error {
			run, err := p.inbox.Process(ctx, tenant)
			for _, e := range run.Errors {
				p.log.Error("asaas webhook event", "tenant", tenant.String(), "event", e.Event.String(), "type", e.Type,
					"failure", appcharge.FailureKind(e.Err))
			}
			if run.Processed+run.Ignored+run.Retried+run.GaveUp+run.Postponed > 0 {
				p.log.Info("asaas inbox", "tenant", tenant.String(), "processed", run.Processed, "ignored", run.Ignored,
					"retried", run.Retried, "gave_up", run.GaveUp, "postponed", run.Postponed)
			}
			return err
		})
	}
}

// accounts lists the stores with an account, or logs why it cannot.
func (p *paymentJobs) accounts(ctx context.Context) ([]postgres.PaymentStore, bool) {
	stores, err := p.stores.WithPaymentAccount(ctx)
	if err != nil {
		p.log.Error("list the stores with a payment account", "err", err)
		return nil, false
	}
	return stores, true
}

// readBackRound reads back each approved store's stale attempts and closes
// its expired Cobranças.
func (p *paymentJobs) readBackRound(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, ReadBackRoundDeadline)
	defer cancel()
	stores, ok := p.accounts(ctx)
	if !ok {
		return
	}
	for _, s := range stores {
		if ctx.Err() != nil {
			return
		}
		if !s.Approved {
			continue // no charge is made on an account Asaas has not approved
		}
		p.guard(ctx, "asaas read-back", s.Tenant, func(ctx context.Context) error {
			ids, err := p.charges.Unsettled(ctx, s.Tenant, p.clock.Now().Add(-ReadBackAge), ReadBackBatch)
			if err != nil {
				return err
			}
			return p.apply(ctx, "asaas read-back", s.Tenant, ids)
		})
		p.guard(ctx, "expire charges", s.Tenant, func(ctx context.Context) error {
			n, err := p.charges.ExpireCharges(ctx, s.Tenant, ExpireBatch)
			if n > 0 {
				p.log.Info("expire charges", "tenant", s.Tenant.String(), "expired", n)
			}
			return err
		})
		p.guard(ctx, "expire checkouts", s.Tenant, func(ctx context.Context) error {
			n, err := p.charges.ExpireCheckouts(ctx, s.Tenant, ExpireBatch)
			if n > 0 {
				p.log.Info("expire checkouts", "tenant", s.Tenant.String(), "expired", n)
			}
			return err
		})
	}
}

// dailyRound refreshes every account and reads back each approved store's
// payments that hold money.
func (p *paymentJobs) dailyRound(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, DailyRoundDeadline)
	defer cancel()
	stores, ok := p.accounts(ctx)
	if !ok {
		return
	}
	for _, s := range stores {
		if ctx.Err() != nil {
			return
		}
		p.guard(ctx, "asaas account refresh", s.Tenant, func(ctx context.Context) error {
			return p.charges.RefreshStore(ctx, s.Tenant)
		})
		if !s.Approved {
			continue
		}
		p.guard(ctx, "asaas holding read-back", s.Tenant, func(ctx context.Context) error {
			ids, err := p.charges.Holding(ctx, s.Tenant, p.clock.Now().Add(-HoldingAge), HoldingBatch)
			if err != nil {
				return err
			}
			return p.apply(ctx, "asaas holding read-back", s.Tenant, ids)
		})
	}
}

// apply applies each provider payment of ids. One payment failing is
// logged by its kind and the others still run; Asaas unavailable ends the
// store's run, since every read after it would meet the same outage.
func (p *paymentJobs) apply(ctx context.Context, what string, tenant shared.TenantID, ids []string) error {
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		res, err := p.charges.ApplyPayment(ctx, tenant, id)
		switch {
		case errors.Is(err, appcharge.ErrProviderUnavailable):
			return err
		case err != nil:
			p.log.Error(what, "tenant", tenant.String(), "payment", id, "failure", appcharge.FailureKind(err))
		case res.Outcome != appcharge.OutcomeUnchanged && res.Outcome != appcharge.OutcomeIgnored:
			p.log.Info(what, "tenant", tenant.String(), "payment", id, "outcome", string(res.Outcome))
		}
	}
	return nil
}
