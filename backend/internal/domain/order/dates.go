package order

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// assemblyForDeadline returns the assembly days the deadline counts: the
// order's own, or 0 when its workflow has no assembling phase
// (docs/architecture.md section 4.2).
func (o *Order) assemblyForDeadline() int {
	if !o.workflow.HasPhase(workflow.PhaseAssembling) {
		return 0
	}
	return o.terms.AssemblyDays
}

// AssemblyDaysCounted returns the assembly days the order's deadline
// counts: 0 when its workflow has no assembling phase.
func (o *Order) AssemblyDaysCounted() int { return o.assemblyForDeadline() }

// base returns the day dates count from: the release date, or today before
// the order is released (ADR 0030).
func (o *Order) base(today shared.CivilDate) shared.CivilDate {
	if !o.releaseDate.IsZero() {
		return o.releaseDate
	}
	return today
}

// timing returns what an item's readiness depends on: the supplier's
// promised date replaces the lead time once purchasing records one (ADR
// 0031), and an item reserved from stock has no lead time, since it is on
// the shelf (ADR 0032). A short stock item counts its supplier's lead time.
func timing(i Item) schedule.Timing {
	t := schedule.Timing{LeadDays: i.snapshot.LeadDays, ExtraDays: i.snapshot.extraDays(), Promised: i.promised}
	if i.stock == StockReserved || (i.stock == "" && i.onShelf) {
		t.LeadDays = 0
	}
	return t
}

// followForecast applies the promise rule to a read-time forecast: before
// the release, unless someone changed it by hand, the promise follows the
// forecast (ADR 0030). After the release a read-time input never moves it.
func (o *Order) followForecast(today shared.CivilDate) {
	if o.releaseDate.IsZero() && !o.promiseByHand {
		o.promise = o.forecast(today)
	}
}

// countFrom returns the day an item's forecast counts from, given the
// order's base day: the day production started for an in-house item that
// started; for a queued one with a planned start (the capacity plan, ADR
// 0032), that day when it is later than the base day; the base day
// otherwise.
func (i Item) countFrom(base shared.CivilDate) shared.CivilDate {
	switch {
	case !i.startedOn.IsZero():
		return i.startedOn
	case !i.plannedStart.IsZero() && i.plannedStart.After(base):
		return i.plannedStart
	default:
		return base
	}
}

// redate recomputes every item's expected date from the base day. Items
// that already arrived keep theirs, since their date is history.
func (o *Order) redate(today shared.CivilDate) {
	b := o.base(today)
	for li := range o.lines {
		for ii := range o.lines[li].items {
			it := &o.lines[li].items[ii]
			if it.Arrived() && !it.expected.IsZero() {
				continue
			}
			it.expected = schedule.ExpectedDate(timing(*it), it.countFrom(b))
		}
	}
}

// forecast returns the delivery date the items' expected dates give:
// the latest of them (never before the base day) + assembly + margin.
func (o *Order) forecast(today shared.CivilDate) shared.CivilDate {
	items := o.Items()
	expected := make([]shared.CivilDate, 0, len(items))
	for _, i := range items {
		expected = append(expected, i.expected)
	}
	return schedule.Delivery(expected, o.base(today), o.assemblyForDeadline(), o.terms.SafetyMarginDays)
}

// Forecast returns the delivery date the items' current expected dates
// give, for today. It differs from Promise when an item is late or the
// promise was changed by hand.
func (o *Order) Forecast(today shared.CivilDate) shared.CivilDate { return o.forecast(today) }

// release fixes the release date and counts every date from it. The
// promise follows unless someone changed it by hand (ADR 0030).
func (o *Order) release(today shared.CivilDate) {
	o.releaseDate = today
	o.redate(today)
	if !o.promiseByHand {
		o.promise = o.forecast(today)
	}
}

// ArrivalLimit returns "Precisa chegar até": the promise minus the assembly
// days the deadline counts.
func (o *Order) ArrivalLimit() shared.CivilDate {
	return schedule.ArrivalLimit(o.promise, o.assemblyForDeadline())
}

// Alerts returns each item's alerts for today: at_risk ("Pode atrasar")
// when it is expected after the arrival limit, late ("Atrasada") when its
// expected date passed and it has not arrived. Items with none are left
// out; an order not yet released, or closed, has none. Alerts are staff data: no client view
// carries them (docs/product/design-document.md, System rules).
func (o *Order) Alerts(today shared.CivilDate) map[shared.OrderItemID][]schedule.Alert {
	out := map[shared.OrderItemID][]schedule.Alert{}
	// Before the release nothing was bought, so nothing can be late; a
	// closed order has nothing left to arrive.
	if o.Closed() || o.releaseDate.IsZero() {
		return out
	}
	limit := o.ArrivalLimit()
	for _, i := range o.Items() {
		if a := schedule.Alerts(schedule.ItemState{Expected: i.expected, Arrived: i.Arrived()}, limit, today); len(a) > 0 {
			out[i.id] = a
		}
	}
	return out
}

// ChangeDeliveryDate moves the promise to date, on behalf of by, and
// returns the old promise. It records the change; the app layer returns a
// wa.me link to warn the client, and nothing is sent automatically
// (docs/architecture.md section 4.2). A deposit or release no longer resets
// the promise afterwards. It returns ErrOrderClosed after handover or
// cancel, ErrDateInPast for a date before today, and a ValidationError for
// a reason over 500 characters.
func (o *Order) ChangeDeliveryDate(date shared.CivilDate, reason string, by shared.Principal, today shared.CivilDate, now time.Time) (shared.CivilDate, error) {
	if today.IsZero() {
		return shared.CivilDate{}, errMissingToday
	}
	if o.Closed() {
		return shared.CivilDate{}, ErrOrderClosed
	}
	if o.AwaitsCheckout() {
		return shared.CivilDate{}, ErrAwaitingCheckout
	}
	if date.IsZero() || date.Before(today) {
		return shared.CivilDate{}, refuse(ErrDateInPast, "date", msgDateFromToday)
	}
	reason, err := optionalReason(reason)
	if err != nil {
		return shared.CivilDate{}, err
	}
	old := o.promise
	o.promise, o.promiseByHand = date, true
	o.addHistory(HistoryEntry{Kind: HistoryDate, By: by.UserID(), At: now, OldDate: old, NewDate: date, Reason: reason})
	return old, nil
}
