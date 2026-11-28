package order

import (
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Item is one item of an order: its snapshot, where it stands and when it
// is expected.
type Item struct {
	id        shared.OrderItemID
	line      shared.OrderLineID
	snapshot  ItemSnapshot
	sourcing  Sourcing
	status    ItemStatus
	check     *Check
	expected  shared.CivilDate
	arrivedOn shared.CivilDate
	promised  shared.CivilDate // the supplier's promised date; staff-only
	stock     StockState       // what the stock gave a stock item at release; staff-only
	startedOn shared.CivilDate // the day an in-house item's production started; staff-only
	// plannedStart is the capacity plan's start day for a queued in-house
	// item: read-time only, never stored (ADR 0032), set by
	// ApplyProductionStarts so a release dates the item with the wait.
	plannedStart shared.CivilDate
	// onShelf is read-time only too: an undecided stock item the stock
	// could hold now, so a quote, a creation and a release date it ready
	// with no lead time (ADR 0032). The reservation decides at release.
	onShelf bool
	// sourcingPending marks an item of a store page order that no one on
	// the team has saved yet: the store page reads no supplier or cost, so
	// its sourcing waits for the first staff save (ADR 0033).
	sourcingPending bool
}

// SourcingPending reports whether the item has no sourcing snapshot yet: a
// store page order's item before the team's first save (ADR 0033). Its
// Sourcing is empty then, and the order screen says "Fornecedor e custo são
// fixados no sinal.".
func (i Item) SourcingPending() bool { return i.sourcingPending }

// ID returns the item's id.
func (i Item) ID() shared.OrderItemID { return i.id }

// Line returns the id of the line the item belongs to.
func (i Item) Line() shared.OrderLineID { return i.line }

// Snapshot returns what the client may see of the item at order time.
func (i Item) Snapshot() ItemSnapshot { return cloneSnapshot(i.snapshot) }

// Sourcing returns the staff-only part of the snapshot: supplier and cost.
func (i Item) Sourcing() Sourcing { return cloneSourcing(i.sourcing) }

// Status returns where the item stands.
func (i Item) Status() ItemStatus { return i.status }

// Check returns the last check recorded on the item, and false before it
// was ever received or made.
func (i Item) Check() (Check, bool) {
	if i.check == nil {
		return "", false
	}
	return *i.check, true
}

// Expected returns the date the item should be ready (the forecast).
func (i Item) Expected() shared.CivilDate { return i.expected }

// ArrivedOn returns the day the item was received or made with a good
// check, and false while it has not arrived.
func (i Item) ArrivedOn() (shared.CivilDate, bool) {
	return i.arrivedOn, !i.arrivedOn.IsZero()
}

// Promised returns the date the supplier promised for a bought item, and
// false while none is recorded. It is staff data: it lives in the
// staff-only sourcing table and no client view carries it (ADR 0031).
func (i Item) Promised() (shared.CivilDate, bool) { return i.promised, !i.promised.IsZero() }

// Stock returns what the stock gave a stock item when its order was
// released, and "" before that or for any other mode (ADR 0032). Staff
// data: no client view carries it.
func (i Item) Stock() StockState { return i.stock }

// StartedOn returns the day an in-house item's production started, and
// false while it has not (or after it went back to Na fila). Staff data.
func (i Item) StartedOn() (shared.CivilDate, bool) { return i.startedOn, !i.startedOn.IsZero() }

// PlannedStart returns the capacity plan's start day of a queued in-house
// item, and false when no plan dated it (no capacity, or not queued). It
// is read-time only (ApplyProductionStarts).
func (i Item) PlannedStart() (shared.CivilDate, bool) {
	return i.plannedStart, !i.plannedStart.IsZero()
}

// Arrived reports whether the item is ready to be assembled: received or
// made and checked ok, reserved from stock, or installed.
func (i Item) Arrived() bool { return arrived(i.status) }

// NextMoves returns the statuses MoveItem accepts for the item now: for a
// bought item only installed, once received, since purchasing makes every
// other move (ADR 0031); for a reserved item, installed. While the
// production board drives in-house items, the app layer narrows them with
// MovedByProduction.
func (i Item) NextMoves() []ItemStatus {
	if i.Bought() {
		if i.status == ItemReceived {
			return []ItemStatus{ItemInstalled}
		}
		return nil
	}
	return NextItemMoves(i.snapshot.SourcingMode, i.status)
}

// keepState returns i with the status, check, arrival and expected date of
// prev when prev is the same item (same id and sourcing mode) before a
// change. The expected date is kept only while the item's timing (lead days
// and option days) is the same, so a redone item keeps its later date and
// its alert (review of PR B).
//
// A reserved item whose quantity or stock-splitting choices changed comes
// back undecided: what the stock held is no longer what the order asks, so
// it is reserved again, or bought whole, when its stock is decided next
// (ADR 0032: "a change reserves again"; review of PR B).
func (i Item) keepState(prev Item) Item {
	if prev.id != i.id || prev.snapshot.SourcingMode != i.snapshot.SourcingMode {
		return i
	}
	if prev.status == ItemReserved && reservationChanged(prev, i) {
		return i
	}
	i.status, i.check, i.arrivedOn, i.promised = prev.status, clonePtr(prev.check), prev.arrivedOn, prev.promised
	i.stock, i.startedOn = prev.stock, prev.startedOn
	if timing(prev) == timing(i) {
		i.expected = prev.expected
	}
	return i
}

// reservationChanged reports whether next asks the stock for something else
// than prev held: another quantity, or other choices of the options that
// split the stock.
func reservationChanged(prev, next Item) bool {
	return prev.snapshot.Quantity != next.snapshot.Quantity ||
		!slices.Equal(prev.snapshot.StockChoices(), next.snapshot.StockChoices())
}
