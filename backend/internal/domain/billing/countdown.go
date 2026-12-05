package billing

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The countdowns and the days Configurações › Plano and the banners name.
// They are worked out here, on the billing calendar (Today), so the web
// counts no days of its own (CLAUDE.md: dates are calculated by the
// backend only).

// TrialDaysLeft returns the days from now's day to the trial's end, never
// below zero (0 is "termina hoje"), and false unless the subscription is on
// a trial that has started.
func (s *Subscription) TrialDaysLeft(now time.Time) (int, bool) {
	if s.state != StateTrialing || s.trialEndsOn.IsZero() {
		return 0, false
	}
	return max(0, Today(now).DaysUntil(s.trialEndsOn)), true
}

// CancelDaysLeft returns the days from now's day to the day a pending
// cancel takes effect, never below zero, and false unless a cancel is
// pending.
func (s *Subscription) CancelDaysLeft(now time.Time) (int, bool) {
	if !s.CancelPending() {
		return 0, false
	}
	return max(0, Today(now).DaysUntil(s.cancel.EffectiveOn)), true
}

// SuspendedOn returns the day the grace ended unpaid and the subscription
// was suspended ("Suspensa desde {data}"); unset unless suspended.
func (s *Subscription) SuspendedOn() shared.CivilDate {
	if s.state != StateSuspended || s.suspendedAt.IsZero() {
		return shared.CivilDate{}
	}
	return Today(s.suspendedAt)
}

// OverdueOn returns the due date of the invoice that made the subscription
// past due, the open one due first among those overdue on now's day
// ("Fatura vencida em {data}"); unset unless past due or suspended with
// such an invoice.
func (s *Subscription) OverdueOn(invoices []*Invoice, now time.Time) shared.CivilDate {
	if s.state != StatePastDue && s.state != StateSuspended {
		return shared.CivilDate{}
	}
	if inv := s.ledger(invoices).earliestOverdue(Today(now)); inv != nil {
		return inv.due
	}
	return shared.CivilDate{}
}

// Overdue reports whether the invoice is open past the day after its due
// date on now's day: "Vencida" in Faturas, the same rule that makes a
// subscription past due.
func (i *Invoice) Overdue(now time.Time) bool { return i.overdue(Today(now)) }

// YearlySaving returns what a yearly row saves against twelve months of the
// same plan at its current monthly price ("Economize R$ 100,00"), never
// below zero; zero for a monthly row or a plan with no monthly row. It is
// shown on the plan cards and never charged.
func (c *Catalogue) YearlySaving(p PlanPrice) shared.Money {
	zero := brl(0, p.Price.Currency())
	if p.Ref.Cycle != CycleYearly {
		return zero
	}
	monthly, err := c.Current(p.Ref.Key, CycleMonthly)
	if err != nil || monthly.Price.Currency() != p.Price.Currency() {
		return zero
	}
	return brl(max(0, monthly.Price.Cents()*12-p.Price.Cents()), p.Price.Currency())
}
