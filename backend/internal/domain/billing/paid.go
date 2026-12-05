package billing

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ApplyPaid records that inv was paid at paidAt and moves the subscription
// (ADR 0049 sections 3 and 6). invoices are the subscription's others, as
// for every transition.
//
//   - Active: nothing moves. A renewal paid while a cancel, or a change it
//     does not price, is pending moves it to that period's end (C10, C21).
//   - Past due: back to active once no other invoice is overdue; else the
//     grace runs from the next overdue one.
//   - Suspended, a first or renewal invoice: it and the period are re-dated
//     to start on the payment day, the store is active again
//     (StoreReactivated), and the worker voids what no longer fits.
//   - Suspended, a proration: active again, with no re-dating, when the
//     paid period still runs and nothing else is overdue. When the period
//     ended while suspended, a new one starts on the payment day, still
//     suspended, and Reconcile issues its invoice.
//   - Cancelled, the reactivation invoice: the plan it prices applies, the
//     invoice and a period are dated from the payment day, and the cancel
//     and any choice are cleared.
//
// It returns ErrInvoiceNotOpen, changing nothing, for an invoice that is
// not open, not this subscription's, or that no longer fits it: any
// invoice during the trial, anything but the reactivation invoice once
// cancelled, a reactivation invoice otherwise unless it pays the current
// period, and, while active or past due, an invoice of the current period
// that no longer prices it (fitsCurrent): the old invoice of a period
// whose plan changed while it was unpaid (Reissues), paid before
// Reconcile voided it. A payment for one is refunded (C23).
func (s *Subscription) ApplyPaid(cat *Catalogue, inv *Invoice, invoices []*Invoice, paidAt time.Time) (Outcome, error) {
	if inv == nil || inv.subscription != s.id || inv.state != InvoiceStateOpen || !s.accepts(cat, inv, s.ledger(invoices).with(inv)) {
		return Outcome{}, ErrInvoiceNotOpen
	}
	today := Today(paidAt)
	inv.markPaid(paidAt)
	out := Outcome{Step: StepPaid}
	out.add(InvoicePaid{InvoiceID: inv.id})
	l := s.ledger(invoices).with(inv)
	switch s.state {
	case StateCancelled:
		s.restart(cat, inv, today, &out)
	case StateSuspended:
		s.paidWhileSuspended(cat, inv, l, today, &out)
	case StatePastDue:
		s.settleOverdue(l, today)
	default:
		s.deferPending(inv)
	}
	out.add(SubscriptionChanged{})
	return out, nil
}

// deferPending moves a pending cancel, or a pending change the renewal did
// not price, to the end of the next period when its renewal is paid: both
// take effect at the end of the last paid period (C10, C21), and the
// renewal was paid before the worker voided it.
func (s *Subscription) deferPending(inv *Invoice) {
	if inv.kind != InvoiceRenewal || inv.periodStart != s.periodEnd {
		return
	}
	if s.CancelPending() {
		s.cancel.EffectiveOn = inv.periodEnd
	}
	if s.pending != nil && s.pending.EffectiveOn == s.periodEnd && !s.pending.Plan.sameOffer(inv.plan) {
		s.pending.EffectiveOn = inv.periodEnd
	}
}

func (s *Subscription) accepts(cat *Catalogue, inv *Invoice, l ledger) bool {
	switch {
	case s.state == StateTrialing:
		return false
	case s.state == StateCancelled:
		return inv.kind == InvoiceReactivation
	case (s.state == StateActive || s.state == StatePastDue) && inv.kind.paysPeriod() && inv.periodStart == s.periodStart &&
		!s.fitsCurrent(cat, inv, l):
		// Paying it would keep the changed plan for the old price, and
		// Reconcile would issue nothing for a period it finds paid.
		return false
	case inv.kind == InvoiceReactivation:
		return inv.periodStart == s.periodStart // reopened by a chargeback
	}
	return true
}

// restart starts a period on day on inv's plan: the re-dating of a paid
// suspended or cancelled subscription.
func (s *Subscription) restart(cat *Catalogue, inv *Invoice, on shared.CivilDate, out *Outcome) {
	_ = inv.Redate(on) // inv was open and pays a period: the callers check both
	out.planChanged(cat, s.plan, inv.plan, shared.UserID{})
	s.plan, s.periodStart, s.periodEnd = inv.plan, inv.periodStart, inv.periodEnd
	s.reactivate(out)
}

func (s *Subscription) reactivate(out *Outcome) {
	s.state, s.pending, s.cancel = StateActive, nil, nil
	s.graceEndsOn, s.suspendedAt = shared.CivilDate{}, time.Time{}
	out.add(StoreReactivated{Plan: s.plan})
}

func (s *Subscription) paidWhileSuspended(cat *Catalogue, inv *Invoice, l ledger, today shared.CivilDate, out *Outcome) {
	if inv.kind.paysPeriod() {
		s.restart(cat, inv, today, out)
		return
	}
	periodRuns := today.Before(s.periodEnd) && l.paid(s.periodStart)
	if periodRuns && l.earliestOverdue(today) == nil {
		s.reactivate(out)
		return
	}
	if !periodRuns && !today.Before(s.periodEnd) {
		s.periodStart, s.periodEnd = today, s.plan.Cycle.End(today)
	}
}

func (s *Subscription) settleOverdue(l ledger, today shared.CivilDate) {
	if inv := l.earliestOverdue(today); inv != nil {
		s.graceEndsOn = graceEnd(inv)
		return
	}
	s.state, s.graceEndsOn = StateActive, shared.CivilDate{}
}
