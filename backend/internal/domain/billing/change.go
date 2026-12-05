package billing

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Effective says when a plan change applies. The values are part of the
// API contract (previewPlanChange).
type Effective string

// The moments a change applies (ADR 0049 section 4).
const (
	EffectiveNow       Effective = "now"
	EffectivePeriodEnd Effective = "period_end"
	EffectiveTrialEnd  Effective = "trial_end"
)

// ChangePreview is what a plan change would do, for the confirmation
// ("Mudar de plano"); ChangePlan does exactly this.
type ChangePreview struct {
	To          PlanPrice
	Effective   Effective
	EffectiveOn shared.CivilDate
	// Amount is what the Dono pays for the change: an upgrade's proration
	// (zero when Waived), the reactivation invoice's price, or, when
	// Reissues, the period invoice's new amount. Zero for a change at the
	// period's or the trial's end.
	Amount shared.Money
	Waived bool
	// Reissues reports a change at once on an unpaid period (its invoice
	// due today or overdue): no proration, and the worker issues the
	// period's invoice again at the new price, with the same due date and
	// grace (ADR 0049 section 3).
	Reissues bool
	// DaysLeft and Until are the days an upgrade's proration prices, from
	// today to the current period's end ("pelos {n} dias que faltam até
	// {data}"); unset for every other change.
	DaysLeft        int
	Until           shared.CivilDate
	RemovesFeatures []Feature
}

// ChangeInput is a plan change asked by the Dono: the catalogue row, the
// subscription's invoices, the id an invoice the change issues takes, who
// asked and when.
type ChangeInput struct {
	To        PlanRef
	Invoices  []*Invoice
	InvoiceID shared.ID
	By        shared.UserID
	Now       time.Time
}

// PreviewChange says what ChangePlan(to) would do now, changing nothing:
//
//   - trialing: the choice is pending until the trial's end, whatever its
//     direction; the trial stays Profissional;
//   - cancelled: the reactivation choice, priced whole, applies on payment;
//   - the current period paid: a higher rank in the same cycle applies at
//     once, prorated (Prorate); a lower rank or another cycle applies at
//     the end of the last paid period, as the pending change;
//   - the current period unpaid (due today, past due or suspended): no paid
//     period is left, so any change applies at once (Reissues).
//
// It returns ErrPlanNotFound unless to is the current version of a plan
// and cycle, ErrTrialNotStarted, ErrCancelPending while a cancel is
// pending, ErrProrationOpen while an upgrade's invoice is open, and
// ErrPlanUnchanged when to is the plan, or the change already marked, in
// any version, and ErrUpgradedToday for a second upgrade with a proration
// on the same day.
func (s *Subscription) PreviewChange(cat *Catalogue, to PlanRef, invoices []*Invoice, now time.Time) (ChangePreview, error) {
	price, err := cat.Current(to.Key, to.Cycle)
	if err != nil || price.Ref != to {
		return ChangePreview{}, ErrPlanNotFound
	}
	today := Today(now)
	l := s.ledger(invoices)
	switch s.state {
	case StateTrialing:
		return s.previewInTrial(cat, price)
	case StateCancelled:
		return s.previewReactivation(price, l, today)
	}
	switch {
	case s.CancelPending():
		return ChangePreview{}, ErrCancelPending
	case l.openProration():
		return ChangePreview{}, ErrProrationOpen
	case s.plan.sameOffer(to) || (s.pending != nil && s.pending.Plan.sameOffer(to)):
		return ChangePreview{}, ErrPlanUnchanged
	}
	out := ChangePreview{To: price, RemovesFeatures: cat.Removed(s.plan, to)}
	if !l.paid(s.periodStart) {
		out.Effective, out.EffectiveOn, out.Amount, out.Reissues = EffectiveNow, today, price.Price, true
		return out, nil
	}
	if to.Cycle != s.plan.Cycle || cat.Compare(to.Key, s.plan.Key) < 0 {
		out.Effective, out.EffectiveOn = EffectivePeriodEnd, s.paidThrough(l)
		return out, nil
	}
	return s.previewUpgrade(cat, out, l, today)
}

func (s *Subscription) previewInTrial(cat *Catalogue, price PlanPrice) (ChangePreview, error) {
	switch {
	case s.trialEndsOn.IsZero():
		return ChangePreview{}, ErrTrialNotStarted
	case s.cancel != nil:
		return ChangePreview{}, ErrCancelPending
	case s.pending != nil && s.pending.Plan.sameOffer(price.Ref):
		return ChangePreview{}, ErrPlanUnchanged
	}
	return ChangePreview{
		To: price, Effective: EffectiveTrialEnd, EffectiveOn: s.trialEndsOn, RemovesFeatures: cat.Removed(s.plan, price.Ref),
	}, nil
}

func (s *Subscription) previewReactivation(price PlanPrice, l ledger, today shared.CivilDate) (ChangePreview, error) {
	if inv := l.openReactivation(); inv != nil && inv.plan == price.Ref && s.pending != nil && s.pending.Plan == price.Ref {
		return ChangePreview{}, ErrPlanUnchanged
	}
	return ChangePreview{To: price, Effective: EffectiveNow, EffectiveOn: today, Amount: price.Price}, nil
}

func (s *Subscription) previewUpgrade(cat *Catalogue, out ChangePreview, l ledger, today shared.CivilDate) (ChangePreview, error) {
	if l.prorationOn(today) {
		return ChangePreview{}, ErrUpgradedToday
	}
	from, err := cat.Price(s.plan)
	if err != nil {
		return ChangePreview{}, err
	}
	out.DaysLeft, out.Until = today.DaysUntil(s.periodEnd), s.periodEnd
	p, err := Prorate(ProrationInput{
		From: from.Price, To: out.To.Price, DaysLeft: out.DaysLeft,
		DaysInPeriod: s.periodStart.DaysUntil(s.periodEnd), NextPeriodPaid: s.nextPaid(l),
	})
	if err != nil {
		return ChangePreview{}, err
	}
	out.Effective, out.EffectiveOn, out.Amount, out.Waived = EffectiveNow, today, p.Amount, p.Waived
	return out, nil
}

// nextPaid reports whether the next period's renewal is already paid.
func (s *Subscription) nextPaid(l ledger) bool { return l.paid(s.periodEnd) }

// paidThrough returns the end of the last paid period: the next period's
// end when its renewal is paid, else the current period's end.
func (s *Subscription) paidThrough(l ledger) shared.CivilDate {
	if s.nextPaid(l) {
		return l.period(s.periodEnd).periodEnd
	}
	return s.periodEnd
}

// ChangePlan changes the plan as PreviewChange says, after the same
// checks, and returns ErrDetailsRequired while the Dados de cobrança are
// missing. A change during the trial or at the period's end is written as
// the pending change, replacing any other. An upgrade applies the plan at
// once, drops a pending change, and issues the proration invoice, due
// today, unless waived. A change on an unpaid period applies the plan and
// its cycle to the period at once. A reactivation choice is pending until
// paid and issues the reactivation invoice, due today, unless one is open
// (the worker then issues it again). Each publishes SubscriptionChanged,
// so the worker voids and re-issues what no longer fits (C22).
func (s *Subscription) ChangePlan(cat *Catalogue, in ChangeInput) (Outcome, error) {
	pv, err := s.PreviewChange(cat, in.To, in.Invoices, in.Now)
	if err != nil {
		return Outcome{}, err
	}
	if !s.details.complete() {
		return Outcome{}, ErrDetailsRequired
	}
	out := Outcome{Step: StepChange}
	switch {
	case pv.Effective != EffectiveNow:
		s.pending = &PendingChange{Plan: in.To, EffectiveOn: pv.EffectiveOn}
	case s.state == StateCancelled:
		s.pending = &PendingChange{Plan: in.To}
		if s.ledger(in.Invoices).openReactivation() == nil {
			err = s.issueInto(&out, invoiceSpec{
				id: in.InvoiceID, kind: InvoiceReactivation, plan: in.To, start: pv.EffectiveOn,
				end: in.To.Cycle.End(pv.EffectiveOn), amount: pv.Amount, due: pv.EffectiveOn, now: in.Now,
			})
		}
	default:
		err = s.changeNow(cat, pv, in, &out)
	}
	if err != nil {
		return Outcome{}, err
	}
	out.add(SubscriptionChanged{})
	return out, nil
}

func (s *Subscription) changeNow(cat *Catalogue, pv ChangePreview, in ChangeInput, out *Outcome) error {
	if !pv.Reissues && !pv.Waived {
		err := s.issueInto(out, invoiceSpec{
			id: in.InvoiceID, kind: InvoiceProration, plan: in.To, start: pv.EffectiveOn,
			end: s.paidThrough(s.ledger(in.Invoices)), amount: pv.Amount, due: pv.EffectiveOn, now: in.Now,
		})
		if err != nil {
			return err
		}
	}
	out.planChanged(cat, s.plan, in.To, in.By)
	s.plan, s.pending = in.To, nil
	if pv.Reissues {
		s.periodEnd = in.To.Cycle.End(s.periodStart)
	}
	return nil
}

func (s *Subscription) issueInto(out *Outcome, sp invoiceSpec) error {
	inv, err := s.issue(sp)
	if err != nil {
		return err
	}
	out.issued(inv)
	return nil
}

// CancelChange withdraws the pending plan change ("Manter o plano atual"),
// or the plan chosen for after the trial. With none marked it changes
// nothing, with no error. It returns ErrInvalidMove once cancelled: the
// reactivation choice is replaced by choosing again.
func (s *Subscription) CancelChange() (Outcome, error) {
	if s.state == StateCancelled {
		return Outcome{}, ErrInvalidMove
	}
	if s.pending == nil {
		return Outcome{}, nil
	}
	s.pending = nil
	out := Outcome{Step: StepChange}
	out.add(SubscriptionChanged{})
	return out, nil
}
