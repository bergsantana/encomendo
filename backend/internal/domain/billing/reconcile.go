package billing

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Reconcile makes the open invoices match the subscription, as the worker
// does on SubscriptionChanged (C22): it voids every open invoice that no
// longer fits, then issues, with invoiceID, the first invoice that is
// missing. The worker calls it again, with a new id, until it answers
// StepNone; a replay changes nothing.
//
// What fits:
//
//   - trialing: nothing;
//   - cancelled: only the reactivation invoice of the plan chosen, which is
//     issued when missing;
//   - a cancel pending: nothing open (voided as cancelled);
//   - otherwise: the invoice of the current period at the plan and period
//     the subscription has; an upgrade's proration; and, unless suspended,
//     the next period's renewal at nextPlan. A missing current-period
//     invoice is issued again (first after the trial, else renewal), due on
//     the period's start, which keeps its due date and grace; a missing
//     renewal is issued when due.
func (s *Subscription) Reconcile(cat *Catalogue, invoices []*Invoice, invoiceID shared.ID, now time.Time) (Outcome, error) {
	l := s.ledger(invoices)
	var out Outcome
	for _, inv := range l.open() {
		if reason, stale := s.staleReason(cat, inv, l); stale {
			inv.void(reason)
			out.Voided = append(out.Voided, inv)
		}
	}
	spec, missing, err := s.missing(cat, l, Today(now))
	if err != nil {
		return Outcome{}, err
	}
	if missing {
		spec.id, spec.now = invoiceID, now
		if err := s.issueInto(&out, spec); err != nil {
			return Outcome{}, err
		}
	}
	if out.Issued != nil || len(out.Voided) > 0 {
		out.Step = StepReconcile
	}
	return out, nil
}

func (s *Subscription) staleReason(cat *Catalogue, inv *Invoice, l ledger) (VoidReason, bool) {
	switch {
	case s.state == StateTrialing:
		return VoidSuperseded, true
	case s.state == StateCancelled && inv.kind != InvoiceReactivation:
		return VoidCancelled, true
	case s.state == StateCancelled:
		return VoidReissued, s.pending == nil || inv.plan != s.pending.Plan
	case s.CancelPending():
		return VoidCancelled, true
	case inv.kind == InvoiceProration:
		return "", false
	case inv.periodStart == s.periodStart:
		return VoidReissued, !s.fitsCurrent(cat, inv, l)
	case inv.periodStart == s.periodEnd && inv.kind == InvoiceRenewal && s.state != StateSuspended:
		next, err := s.nextPlan(cat)
		return VoidReissued, err != nil || inv.plan != next.Ref
	}
	return VoidSuperseded, true
}

// fitsCurrent reports whether inv prices the current period as the
// subscription now has it: at its plan and price, or at the plan it was
// upgraded from during the period, when a proration to the plan it has now
// (open or paid) prices the rest. The second is a period's invoice opened
// again by a lost chargeback after an upgrade (Invoice.Reopen): issuing
// the period again at the new plan's whole price would charge the upgrade
// twice, since its proration stays (ADR 0049, amendment of PR 4).
func (s *Subscription) fitsCurrent(cat *Catalogue, inv *Invoice, l ledger) bool {
	p, err := cat.Price(inv.plan)
	if err != nil || inv.periodEnd != s.periodEnd || inv.amount != p.Price {
		return false
	}
	return inv.plan == s.plan ||
		(inv.plan.Cycle == s.plan.Cycle && cat.Compare(inv.plan.Key, s.plan.Key) < 0 && l.upgradedTo(s.plan, s.periodStart, s.periodEnd))
}

// missing returns the first invoice the subscription should have and does
// not, without its id and time.
func (s *Subscription) missing(cat *Catalogue, l ledger, today shared.CivilDate) (invoiceSpec, bool, error) {
	switch {
	case s.state == StateTrialing || s.CancelPending():
		return invoiceSpec{}, false, nil
	case s.state == StateCancelled:
		if s.pending == nil || l.openReactivation() != nil {
			return invoiceSpec{}, false, nil
		}
		p, err := cat.Price(s.pending.Plan)
		return invoiceSpec{
			kind: InvoiceReactivation, plan: p.Ref, start: today, end: p.Ref.Cycle.End(today), amount: p.Price, due: today,
		}, err == nil, err
	case l.period(s.periodStart) == nil:
		p, err := cat.Price(s.plan)
		kind := InvoiceRenewal
		if s.periodStart == s.trialEndsOn {
			kind = InvoiceFirst
		}
		return invoiceSpec{
			kind: kind, plan: s.plan, start: s.periodStart, end: s.periodEnd, amount: p.Price, due: s.periodStart,
		}, err == nil, err
	case s.renewalDue(l, today):
		next, err := s.nextPlan(cat)
		return invoiceSpec{
			kind: InvoiceRenewal, plan: next.Ref, start: s.periodEnd, end: next.Ref.Cycle.End(s.periodEnd),
			amount: next.Price, due: s.periodEnd,
		}, err == nil, err
	}
	return invoiceSpec{}, false, nil
}
