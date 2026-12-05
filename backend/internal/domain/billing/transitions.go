package billing

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Step names what a transition did.
type Step string

// The steps. StepNone means nothing changed: the caller saves and publishes
// nothing.
const (
	StepNone       Step = ""
	StepStartTrial Step = "start_trial"
	StepEndTrial   Step = "end_trial"
	StepRenewal    Step = "renewal"
	StepRoll       Step = "roll"
	StepPastDue    Step = "past_due"
	StepSuspend    Step = "suspend"
	StepCancel     Step = "cancel" // a cancel took effect
	StepPaid       Step = "paid"
	StepChange     Step = "change"
	StepReconcile  Step = "reconcile"
)

// Outcome is what a transition asks its caller to save and publish besides
// the subscription: at most one new invoice, the invoices it voided, and
// its events in order.
type Outcome struct {
	Step   Step
	Issued *Invoice
	Voided []*Invoice
	Events []Event
}

// Changed reports whether the transition changed anything.
func (o Outcome) Changed() bool { return o.Step != StepNone }

func (o *Outcome) add(events ...Event) { o.Events = append(o.Events, events...) }

func (o *Outcome) issued(inv *Invoice) {
	o.Issued = inv
	o.add(InvoiceIssued{InvoiceID: inv.id, Kind: inv.kind, AmountCents: inv.amount.Cents(), Due: inv.due})
}

// planChanged reports a move from one row to another, with the features it
// turns off (C13). Nothing is reported when the row is the same.
func (o *Outcome) planChanged(cat *Catalogue, from, to PlanRef, by shared.UserID) {
	if from == to {
		return
	}
	o.add(PlanChanged{From: from, To: to, By: by})
	if removed := cat.Removed(from, to); len(removed) > 0 {
		o.add(FeaturesRemoved{Features: removed})
	}
}

// StartTrial starts the store's one trial (Q4, C20) on the later of the
// day the store was created and the day billing went live, and ends it
// TrialDays later. It returns ErrInvalidMove unless the subscription is
// trialing with no trial yet, shared.ErrInvalid for an unset liveSince, and
// ErrNotDue before the start.
func (s *Subscription) StartTrial(createdAt time.Time, liveSince shared.CivilDate, now time.Time) (Outcome, error) {
	if s.state != StateTrialing || !s.trialEndsOn.IsZero() {
		return Outcome{}, ErrInvalidMove
	}
	if liveSince.IsZero() {
		return Outcome{}, fmt.Errorf("billing: start a trial with no live date: %w", shared.ErrInvalid)
	}
	start := shared.Latest(Today(createdAt), liveSince)
	if Today(now).Before(start) {
		return Outcome{}, ErrNotDue
	}
	s.trialEndsOn = start.AddDays(TrialDays)
	out := Outcome{Step: StepStartTrial}
	out.add(TrialStarted{EndsOn: s.trialEndsOn})
	return out, nil
}

// EndTrial ends the trial on its day (ADR 0049 section 2). With a cancel
// pending the subscription is cancelled, with no invoice. Otherwise the
// store moves to the plan chosen, else to Básico mensal (Q1), its first
// period starts on the trial's end, and a first invoice is issued with
// invoiceID, due that day; the subscription is active. It returns
// ErrInvalidMove unless the trial started and still runs, and ErrNotDue
// before its end.
func (s *Subscription) EndTrial(cat *Catalogue, invoiceID shared.ID, now time.Time) (Outcome, error) {
	if s.state != StateTrialing || s.trialEndsOn.IsZero() {
		return Outcome{}, ErrInvalidMove
	}
	if !onOrAfter(Today(now), s.trialEndsOn) {
		return Outcome{}, ErrNotDue
	}
	if s.cancel != nil {
		return s.cancelNow(), nil
	}
	to := cat.FallbackPlan()
	if s.pending != nil {
		p, err := cat.Price(s.pending.Plan)
		if err != nil {
			return Outcome{}, err
		}
		to = p
	}
	end := to.Ref.Cycle.End(s.trialEndsOn)
	inv, err := s.issue(invoiceSpec{
		id: invoiceID, kind: InvoiceFirst, plan: to.Ref, start: s.trialEndsOn, end: end, amount: to.Price,
		due: s.trialEndsOn, now: now,
	})
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{Step: StepEndTrial}
	out.planChanged(cat, s.plan, to.Ref, shared.UserID{})
	s.plan, s.periodStart, s.periodEnd, s.pending, s.state = to.Ref, s.trialEndsOn, end, nil, StateActive
	out.issued(inv)
	return out, nil
}

// cancelNow makes the cancel take effect: the subscription is cancelled
// and the store unpaid (C4), with the effects of C13. A pending change is
// dropped and the grace ends.
func (s *Subscription) cancelNow() Outcome {
	s.state, s.pending, s.graceEndsOn = StateCancelled, nil, shared.CivilDate{}
	out := Outcome{Step: StepCancel}
	out.add(StoreSuspended{Reason: SuspendCancelled}, SubscriptionChanged{})
	return out
}

// nextPlan returns the price the next period takes: the pending change's
// plan, at the version the Dono confirmed, when it applies at the period's
// end; else the current plan at the latest version of its plan and cycle
// (a store keeps its old price only until its period ends, C2).
func (s *Subscription) nextPlan(cat *Catalogue) (PlanPrice, error) {
	if s.pending != nil && s.pending.EffectiveOn == s.periodEnd {
		return cat.Price(s.pending.Plan)
	}
	return cat.current(s.plan)
}

// renewalDue reports whether the next period's renewal should exist and
// does not: issued RenewalLeadDays before the period ends, never while a
// cancel is pending, and never for a suspended subscription, whose
// periods stop until it is paid.
func (s *Subscription) renewalDue(l ledger, today shared.CivilDate) bool {
	return (s.state == StateActive || s.state == StatePastDue) && !s.CancelPending() &&
		onOrAfter(today, s.periodEnd.AddDays(-RenewalLeadDays)) && l.period(s.periodEnd) == nil
}

// IssueRenewal issues the next period's renewal invoice with invoiceID,
// RenewalLeadDays before the period ends, at the pending change's price
// when one applies then, due on the period's end. It issues nothing, with
// no error, while a cancel is pending or once the renewal exists. It
// returns ErrInvalidMove unless active or past due, and ErrNotDue before
// its day.
func (s *Subscription) IssueRenewal(cat *Catalogue, invoices []*Invoice, invoiceID shared.ID, now time.Time) (Outcome, error) {
	if s.state != StateActive && s.state != StatePastDue {
		return Outcome{}, ErrInvalidMove
	}
	today := Today(now)
	if !onOrAfter(today, s.periodEnd.AddDays(-RenewalLeadDays)) {
		return Outcome{}, ErrNotDue
	}
	if !s.renewalDue(s.ledger(invoices), today) {
		return Outcome{}, nil
	}
	return s.issueRenewal(cat, invoiceID, now)
}

func (s *Subscription) issueRenewal(cat *Catalogue, invoiceID shared.ID, now time.Time) (Outcome, error) {
	next, err := s.nextPlan(cat)
	if err != nil {
		return Outcome{}, err
	}
	inv, err := s.issue(invoiceSpec{
		id: invoiceID, kind: InvoiceRenewal, plan: next.Ref, start: s.periodEnd, end: next.Ref.Cycle.End(s.periodEnd),
		amount: next.Price, due: s.periodEnd, now: now,
	})
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{Step: StepRenewal}
	out.issued(inv)
	return out, nil
}

// RollPeriod starts the next period on the current one's end, whether or
// not its invoice is paid. A pending change that applies then becomes the
// plan; a pending cancel that takes effect then cancels the subscription
// instead (ADR 0049 section 5). The new period takes nextPlan, or the
// version its renewal invoice priced when that is the same plan and cycle
// (an older price already paid). A renewal of another plan, issued or
// paid before an upgrade or a change, never decides the plan: the upgrade
// stays, and a pending change still applies. It returns
// ErrInvalidMove unless active or past due, and ErrNotDue before the
// period's end.
func (s *Subscription) RollPeriod(cat *Catalogue, invoices []*Invoice, now time.Time) (Outcome, error) {
	if s.state != StateActive && s.state != StatePastDue {
		return Outcome{}, ErrInvalidMove
	}
	if !onOrAfter(Today(now), s.periodEnd) {
		return Outcome{}, ErrNotDue
	}
	if s.CancelPending() && !s.cancel.EffectiveOn.After(s.periodEnd) {
		return s.cancelNow(), nil
	}
	next, err := s.nextPlan(cat)
	if err != nil {
		return Outcome{}, err
	}
	to := next.Ref
	if inv := s.ledger(invoices).period(s.periodEnd); inv != nil && inv.plan.sameOffer(to) {
		to = inv.plan
	}
	out := Outcome{Step: StepRoll}
	out.planChanged(cat, s.plan, to, shared.UserID{})
	if s.plan != to {
		out.add(SubscriptionChanged{})
	}
	if s.pending != nil && s.pending.EffectiveOn == s.periodEnd {
		s.pending = nil
	}
	s.plan, s.periodStart, s.periodEnd = to, s.periodEnd, to.Cycle.End(s.periodEnd)
	return out, nil
}

// MarkPastDue makes an active subscription past due, the day after an
// invoice's due date D, with the grace ending on D + 1 + GraceDays (ADR
// 0049 section 2). The invoice due first decides. It returns
// ErrInvalidMove unless active with no cancel pending (whose invoices are
// voided), and ErrNotDue while no invoice is overdue.
func (s *Subscription) MarkPastDue(invoices []*Invoice, now time.Time) (Outcome, error) {
	if s.state != StateActive || s.CancelPending() {
		return Outcome{}, ErrInvalidMove
	}
	inv := s.ledger(invoices).earliestOverdue(Today(now))
	if inv == nil {
		return Outcome{}, ErrNotDue
	}
	s.state, s.graceEndsOn = StatePastDue, graceEnd(inv)
	return Outcome{Step: StepPastDue}, nil
}

func graceEnd(inv *Invoice) shared.CivilDate { return inv.due.AddDays(pastDueAfterDays + GraceDays) }

// Suspend suspends a past due subscription when its grace ends: the store
// becomes unpaid (C4), the Asaas subscription is deleted (through
// SubscriptionChanged), and its periods stop until it is paid. It returns
// ErrInvalidMove unless past due, and ErrNotDue before the grace ends.
func (s *Subscription) Suspend(now time.Time) (Outcome, error) {
	if s.state != StatePastDue {
		return Outcome{}, ErrInvalidMove
	}
	if !onOrAfter(Today(now), s.graceEndsOn) {
		return Outcome{}, ErrNotDue
	}
	s.state, s.suspendedAt = StateSuspended, now
	out := Outcome{Step: StepSuspend}
	out.add(StoreSuspended{Reason: SuspendUnpaid}, SubscriptionChanged{})
	return out, nil
}

// Advance runs the one dated step that is due on now, in this order: the
// trial's end, a suspension, a cancel taking effect, past due, the
// renewal, the period's roll. It issues at most one invoice, with
// invoiceID. The worker calls it again, with a new id, until it answers
// StepNone, so a worker that was down catches up one step at a time. A
// trial not started, a suspended and a cancelled subscription have nothing
// due.
func (s *Subscription) Advance(cat *Catalogue, invoices []*Invoice, invoiceID shared.ID, now time.Time) (Outcome, error) {
	today := Today(now)
	l := s.ledger(invoices)
	switch {
	case s.state == StateTrialing:
		if !onOrAfter(today, s.trialEndsOn) {
			return Outcome{}, nil
		}
		return s.EndTrial(cat, invoiceID, now)
	case s.state != StateActive && s.state != StatePastDue:
		return Outcome{}, nil
	case s.state == StatePastDue && onOrAfter(today, s.graceEndsOn):
		return s.Suspend(now)
	case s.CancelPending() && onOrAfter(today, s.cancel.EffectiveOn):
		return s.cancelNow(), nil
	case s.state == StateActive && !s.CancelPending() && l.earliestOverdue(today) != nil:
		return s.MarkPastDue(invoices, now)
	case s.renewalDue(l, today):
		return s.issueRenewal(cat, invoiceID, now)
	case onOrAfter(today, s.periodEnd):
		return s.RollPeriod(cat, invoices, now)
	}
	return Outcome{}, nil
}

// NextActionAt returns when Advance next has something to do: the first
// instant, in Brazil's time, of the earliest of the trial's end, the
// period's end, the renewal's issue day while it is missing, the day after
// the first open invoice is due, the grace's end and a pending cancel's
// day. It returns the zero time when nothing is dated: a trial not
// started, a suspended or a cancelled subscription.
func (s *Subscription) NextActionAt(invoices []*Invoice) time.Time {
	return StartOf(s.nextActionOn(s.ledger(invoices)))
}

func (s *Subscription) nextActionOn(l ledger) shared.CivilDate {
	switch s.state {
	case StateTrialing:
		return s.trialEndsOn
	case StateActive, StatePastDue:
	default:
		return shared.CivilDate{}
	}
	d := s.periodEnd
	switch {
	case s.CancelPending():
		d = earliest(d, s.cancel.EffectiveOn)
	case l.period(s.periodEnd) == nil:
		d = earliest(d, s.periodEnd.AddDays(-RenewalLeadDays))
	}
	if inv := l.earliestOpen(); s.state == StateActive && !s.CancelPending() && inv != nil {
		d = earliest(d, inv.due.AddDays(pastDueAfterDays))
	}
	if s.state == StatePastDue {
		d = earliest(d, s.graceEndsOn)
	}
	return d
}
