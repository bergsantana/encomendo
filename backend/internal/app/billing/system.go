package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// settleWindow is how long after it was made a pending payment keeps the
// worker coming back every settleAfter: the safety net for a lost webhook.
// An older one is still read back on every Advance the store's dates bring.
// A refund owed and a creating row have no such limit (owesSettling).
const settleWindow = 48 * time.Hour

// CreateSubscription gives the store its one subscription row, as
// billing.New makes it (trialing, the trial not started), for the
// worker's consumer of tenancy.tenant_created (C26). It runs whether or not
// billing is on: every store needs its row before billing is switched on.
// A store that already has its row is left as it is, with no error.
func (s *System) CreateSubscription(ctx context.Context, tenant shared.TenantID) error {
	if err := requireStore(ctx, tenant); err != nil {
		return err
	}
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if _, err := s.d.Repo.Subscription(ctx, tenant); !errors.Is(err, ErrSubscriptionNotFound) {
			return err
		}
		cat, err := s.d.Repo.Catalogue(ctx)
		if err != nil {
			return fmt.Errorf("read the plan catalogue: %w", err)
		}
		sub, err := billing.New(tenant, s.newID(), cat)
		if err != nil {
			return err
		}
		return s.d.Repo.CreateSubscription(ctx, sub, time.Time{})
	})
	if errors.Is(err, shared.ErrConflict) {
		return nil // another worker made it first
	}
	return err
}

// AdvanceRun is what one Advance did.
type AdvanceRun struct {
	// Steps are the dated steps taken, in order.
	Steps []billing.Step
	// Settled counts the payments read back from Asaas.
	Settled int
	// Errors are the payments that could not be settled; Advance tries
	// them again on its next run.
	Errors []error
}

// Advance runs the store's dated steps that are due (ADR 0049 section 11),
// for the worker every 15 minutes on the stores whose next action passed:
// it starts the trial once billing is live, then takes every step due, one
// at a time (the trial's end, a suspension, a cancel taking effect, past
// due, the renewal, the period's roll), in one transaction. Then it reads
// back from Asaas the payments still unsettled 15 minutes after they were
// made (a lost webhook), settles creating rows by their reference, refunds
// the ones due and cancels the pending ones of invoices no longer open.
// Last it writes the next action. A replay takes no step twice: each step
// is dated, and an issued invoice is unique per period.
func (s *System) Advance(ctx context.Context, tenant shared.TenantID) (AdvanceRun, error) {
	if err := requireStore(ctx, tenant); err != nil {
		return AdvanceRun{}, err
	}
	if !s.d.Enabled {
		return AdvanceRun{}, nil
	}
	var run AdvanceRun
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		var ch changes
		if err := s.startTrial(ctx, st, &ch, &run); err != nil {
			return err
		}
		now := s.d.Clock.Now()
		for range maxSteps {
			out, err := st.sub.Advance(st.cat, st.invoices, s.newID(), now)
			if err != nil {
				return err
			}
			if !out.Changed() {
				break
			}
			run.Steps = append(run.Steps, out.Step)
			ch.take(st, out)
		}
		return s.save(ctx, st, &ch)
	})
	if err != nil {
		return run, err
	}
	run.Settled, run.Errors = s.settleAll(ctx, tenant)
	return run, s.schedule(ctx, tenant)
}

// startTrial starts the store's one trial when billing is live and the
// trial has not started (Q4, C20).
func (s *System) startTrial(ctx context.Context, st *state, ch *changes, run *AdvanceRun) error {
	if st.sub.State() != billing.StateTrialing || !st.sub.TrialEndsOn().IsZero() || s.d.LiveSince.IsZero() {
		return nil
	}
	created, err := s.d.Repo.StoreCreatedAt(ctx, st.sub.TenantID())
	if err != nil {
		return fmt.Errorf("read when the store was made: %w", err)
	}
	out, err := st.sub.StartTrial(created, s.d.LiveSince, s.d.Clock.Now())
	if errors.Is(err, billing.ErrNotDue) {
		return nil
	}
	if err != nil {
		return err
	}
	run.Steps = append(run.Steps, out.Step)
	ch.take(st, out)
	return nil
}

// schedule writes the store's next action: the subscription's next dated
// step (a trial not started yet: its first day), or sooner, settleAfter
// from now, while a payment is unsettled: a refund owed or a creating row
// whatever its age, a pending payment for settleWindow after it was made.
func (c core) schedule(ctx context.Context, tenant shared.TenantID) error {
	return c.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := c.load(ctx, tenant)
		if err != nil {
			return err
		}
		now := c.d.Clock.Now()
		next, err := c.dated(ctx, st)
		if err != nil {
			return err
		}
		open, err := c.d.Repo.Unsettled(ctx, tenant, now.Add(time.Nanosecond), 0)
		if err != nil {
			return fmt.Errorf("read the unsettled payments: %w", err)
		}
		for _, p := range open {
			if !owesSettling(p, now) {
				continue
			}
			if soon := now.Add(settleAfter); next.IsZero() || soon.Before(next) {
				next = soon
			}
			break
		}
		return c.d.Repo.ScheduleNext(ctx, tenant, next)
	})
}

// dated is the subscription's next dated step. A trial not started has
// none in the domain; it is due on the day it starts, the later of the
// store's creation and billing's live date, so the worker's list leaves
// the store out until then instead of reading it every round.
func (c core) dated(ctx context.Context, st *state) (time.Time, error) {
	next := st.sub.NextActionAt(st.invoices)
	if st.sub.State() != billing.StateTrialing || !st.sub.TrialEndsOn().IsZero() || c.d.LiveSince.IsZero() {
		return next, nil
	}
	created, err := c.d.Repo.StoreCreatedAt(ctx, st.sub.TenantID())
	if err != nil {
		return time.Time{}, fmt.Errorf("read when the store was made: %w", err)
	}
	return billing.StartOf(shared.Latest(billing.Today(created), c.d.LiveSince)), nil
}

// owesSettling reports whether p keeps the worker coming every
// settleAfter: a refund owed (C23) and a creating row always, since only
// the worker finishes them; a pending payment while it is recent, since
// its webhook may be lost, and older ones on the store's dated steps.
func owesSettling(p *billing.Payment, now time.Time) bool {
	switch p.State() {
	case billing.PaymentRefundDue, billing.PaymentCreating:
		return true
	}
	return now.Sub(p.CreatedAt()) <= settleWindow
}

// EnsureWebhook registers the parent account's webhook, for the worker at
// start (ADR 0049 section 11). It reaches no store, so it takes no
// principal; only cmd/worker calls it. It does nothing while billing is
// off.
func (s *System) EnsureWebhook(ctx context.Context) error {
	if !s.d.Enabled {
		return nil
	}
	if s.d.Webhook.URL == "" {
		return errors.New("billing: the webhook URL is not configured")
	}
	if err := s.d.Provider.EnsureWebhook(ctx, s.d.Webhook); err != nil {
		return fmt.Errorf("register the billing webhook: %w", err)
	}
	return nil
}

// Remind records the dated e-mails due today for the store and publishes
// ReminderDue for each, for the worker daily at 09:00 (ADR 0049 section
// 2): three days and one day before the trial ends (not while a cancel is
// pending), past due, and two days before a suspension. Each is sent once
// per store, kind and day it is about (billing_notices), so a replay sends
// nothing twice. It returns how many it published.
func (s *System) Remind(ctx context.Context, tenant shared.TenantID) (int, error) {
	if err := requireStore(ctx, tenant); err != nil {
		return 0, err
	}
	if !s.d.Enabled {
		return 0, nil
	}
	sent := 0
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		st, err := s.load(ctx, tenant)
		if err != nil {
			return err
		}
		sent = 0
		for _, n := range dueNotices(st.sub, billing.Today(s.d.Clock.Now())) {
			fresh, err := s.d.Repo.RecordNotice(ctx, tenant, s.newID(), n.Kind, n.On)
			if err != nil {
				return fmt.Errorf("record the %s notice: %w", n.Kind, err)
			}
			if !fresh {
				continue
			}
			if err := s.d.Events.Publish(ctx, n); err != nil {
				return err
			}
			sent++
		}
		return nil
	})
	return sent, err
}

// dueNotices returns the e-mails due on today.
func dueNotices(sub *billing.Subscription, today shared.CivilDate) []ReminderDue {
	var out []ReminderDue
	base := ReminderDue{Plan: sub.Plan()}
	if p, ok := sub.PendingChange(); ok {
		base.Chosen = &p.Plan
	}
	switch sub.State() {
	case billing.StateTrialing:
		end := sub.TrialEndsOn()
		if end.IsZero() || sub.CancelPending() {
			return nil
		}
		switch today {
		case end.AddDays(-3):
			base.Kind, base.On = NoticeTrialEndsIn3Days, end
			out = append(out, base)
		case end.AddDays(-1):
			base.Kind, base.On = NoticeTrialEndsTomorrow, end
			out = append(out, base)
		}
	case billing.StatePastDue:
		grace := sub.GraceEndsOn()
		base.Kind, base.On = NoticePastDue, grace
		out = append(out, base)
		if !today.Before(grace.AddDays(-2)) {
			base.Kind = NoticeSuspensionWarning
			out = append(out, base)
		}
	}
	return out
}
