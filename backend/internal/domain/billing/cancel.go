package billing

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CancelOutcome is when a cancel asked now takes effect, for the
// confirmation that names the date ("Cancelar a assinatura?").
type CancelOutcome struct {
	EffectiveOn shared.CivilDate
	// AtOnce reports that no paid period is left, so the subscription is
	// cancelled and the store unpaid in the same transaction.
	AtOnce bool
}

// CancelOutcome says when a cancel asked now would take effect (ADR 0049
// section 5, C21), changing nothing:
//
//   - trialing: at the trial's end;
//   - active with the current period paid: at the end of the last paid
//     period, the next period's end when its renewal is paid; refused while
//     an upgrade's invoice is open, which would make the upgrade free;
//   - active with the current period unpaid (its invoice due today), or past
//     due: at once, today;
//   - with a cancel already pending: that cancel's day.
//
// It returns ErrNotCancellable when suspended or cancelled,
// ErrTrialNotStarted, and ErrProrationOpen.
func (s *Subscription) CancelOutcome(invoices []*Invoice, now time.Time) (CancelOutcome, error) {
	l := s.ledger(invoices)
	switch {
	case s.state == StateSuspended || s.state == StateCancelled:
		return CancelOutcome{}, ErrNotCancellable
	case s.CancelPending():
		return CancelOutcome{EffectiveOn: s.cancel.EffectiveOn}, nil
	case s.state == StateTrialing && s.trialEndsOn.IsZero():
		return CancelOutcome{}, ErrTrialNotStarted
	case s.state == StateTrialing:
		return CancelOutcome{EffectiveOn: s.trialEndsOn}, nil
	case s.state == StatePastDue || !l.paid(s.periodStart):
		return CancelOutcome{EffectiveOn: Today(now), AtOnce: true}, nil
	case l.openProration():
		return CancelOutcome{}, ErrProrationOpen
	}
	return CancelOutcome{EffectiveOn: s.paidThrough(l)}, nil
}

// RequestCancel cancels the subscription for by ("Cancelar assinatura") as
// CancelOutcome says, dropping a pending plan change or choice. A cancel at
// once makes the subscription cancelled now, with StoreSuspended; the
// worker voids the open invoices and deletes the Asaas subscription. A
// repeat while one is pending changes nothing, with no error. No paid
// period is refunded (C23). It returns CancelOutcome's errors.
func (s *Subscription) RequestCancel(invoices []*Invoice, by shared.UserID, now time.Time) (Outcome, error) {
	co, err := s.CancelOutcome(invoices, now)
	if err != nil {
		return Outcome{}, err
	}
	if s.CancelPending() {
		return Outcome{}, nil
	}
	s.cancel, s.pending = &CancelFact{EffectiveOn: co.EffectiveOn, By: by, At: now}, nil
	requested := CancelRequested{EffectiveOn: co.EffectiveOn, AtOnce: co.AtOnce, By: by}
	if !co.AtOnce {
		out := Outcome{Step: StepChange}
		out.add(requested, SubscriptionChanged{})
		return out, nil
	}
	out := s.cancelNow()
	out.Events = append([]Event{requested}, out.Events...)
	return out, nil
}

// WithdrawCancel withdraws a pending cancel for by ("Manter a assinatura")
// until the day it takes effect. The trial then ends as if nothing had been
// asked; in active, the worker creates the Asaas subscription again and
// issues the renewal if it is due. With no cancel pending it changes
// nothing, with no error. It returns ErrNotCancellable on or after the day
// the cancel takes effect.
func (s *Subscription) WithdrawCancel(by shared.UserID, now time.Time) (Outcome, error) {
	if !s.CancelPending() {
		return Outcome{}, nil
	}
	if onOrAfter(Today(now), s.cancel.EffectiveOn) {
		return Outcome{}, ErrNotCancellable
	}
	s.cancel = nil
	out := Outcome{Step: StepChange}
	out.add(CancelWithdrawn{By: by}, SubscriptionChanged{})
	return out, nil
}
