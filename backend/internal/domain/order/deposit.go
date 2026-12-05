package order

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// DepositPercentFor returns the deposit percent of a new order (ADR 0039
// section 9): 0 when the store's "Pedir sinal" is off or no line asks for a
// sinal, and the store's percent otherwise. It is all or nothing (the
// user's answer 9): one line that asks makes the whole order ask, over the
// whole deposit base. A kit line asks when any of its items does
// (catalog.Kit.AsksDeposit). Store page and staff orders take it from the
// same quote (choice C); Owner and Admin may still set one order's percent
// by hand (order:manage). An order keeps the percent it was made with when
// the switches change later (choice D): nothing recomputes it.
//
// "No sinal due" is the existing 0% term (ADR 0030 allows 0 to 100), so an
// order needs no column of its own for it.
func DepositPercentFor(storeAsks bool, storePercent int, linesAsk []bool) int {
	if !storeAsks {
		return 0
	}
	for _, asks := range linesAsk {
		if asks {
			return storePercent
		}
	}
	return 0
}

// NoDepositDue reports whether the order asks for no sinal: its deposit due
// is zero, from a 0% deposit or a total of zero. Such an order is released
// by the system as soon as it reaches awaiting_deposit (ADR 0039 section
// 9), and Hoje's "Aguardando o sinal" never lists it.
func (o *Order) NoDepositDue() bool { return o.DepositDue().IsZero() }

// ReleasedBySystem reports whether the order was released because it asked
// for no sinal ("Pedido sem sinal: liberado pelo sistema"): it has a release
// date, nobody released it by hand and no sinal is due.
func (o *Order) ReleasedBySystem() bool {
	return !o.releaseDate.IsZero() && o.releasedBy.IsZero() && o.NoDepositDue()
}

// AwaitsSystemRelease reports whether the order waits in awaiting_deposit
// with no sinal due and no release: a store page order placed with no sinal,
// until the worker releases it (ReleaseWithoutDeposit). Nothing is awaited
// from the client, so Hoje's "Aguardando o sinal" never lists it.
func (o *Order) AwaitsSystemRelease() bool {
	// An order paid at checkout waits for its payment instead (ADR 0046).
	return o.checkout == nil && !o.Closed() && o.Phase() == workflow.PhaseAwaitingDeposit && o.releaseDate.IsZero() && o.NoDepositDue()
}

// ReleaseWithoutDeposit releases, as the system, an order that waits in
// awaiting_deposit with no sinal due, and moves it on as a paid sinal
// would: "Pedido sem sinal: liberado pelo sistema" (ADR 0039 section 9).
// The worker calls it, in the store's system scope, for a store page order
// placed with no sinal (PlacedWithoutDeposit): the store page scope can't
// write what the release sets off. The release date is today.
//
// It returns, in this order: shared.ErrInvalid without today;
// ErrAlreadyReleased when the order was released already, checked first so
// that a redelivered PlacedWithoutDeposit, after the release moved the order
// on, says so (the worker treats it as done); ErrOrderClosed after handover
// or cancel and ErrDepositDue when a sinal is due (staff changed the percent
// meanwhile), which leave nothing for the worker to do either;
// ErrInvalidTransition when the order is not in awaiting_deposit; and
// ErrSourcingPending when the app did not fill the store page order's
// sourcing first.
func (o *Order) ReleaseWithoutDeposit(today shared.CivilDate, now time.Time) error {
	switch {
	case today.IsZero() || now.IsZero():
		return fmt.Errorf("order: a release needs today and now: %w", shared.ErrInvalid)
	case !o.releaseDate.IsZero():
		return refuse(ErrAlreadyReleased, "release", msgAlreadyReleased)
	case o.Closed():
		return ErrOrderClosed
	case o.AwaitsCheckout():
		return ErrAwaitingCheckout
	case o.Phase() != workflow.PhaseAwaitingDeposit:
		return ErrInvalidTransition
	case !o.NoDepositDue():
		return ErrDepositDue
	case o.HasPendingSourcing():
		return ErrSourcingPending
	}
	o.releaseNothingDue(today, now)
	o.moveOnFromDeposit(now)
	return nil
}

// releaseIfNothingDue releases, as the system, an order that waits in
// awaiting_deposit with no sinal due, and then moves it on as a paid sinal
// would (moveOnFromDeposit), within a staff write. Nothing is awaited, so
// nothing should hold the order there (ADR 0039 section 9): a staff order
// sent from its draft, and an order whose percent an owner or admin set to
// 0% while it waited. The staff scope writes what the release sets off; a
// store page order waits for the worker instead (ReleaseWithoutDeposit).
// The release date is today; the promise, purchases, stock reservation and
// production queue follow from it as after a sinal. The history entry has
// no user, and the staff write filled any pending sourcing first (ADR
// 0033). It reports whether it released the order.
func (o *Order) releaseIfNothingDue(today shared.CivilDate, now time.Time) bool {
	if o.Phase() != workflow.PhaseAwaitingDeposit || !o.releaseDate.IsZero() || !o.NoDepositDue() || o.AwaitsCheckout() {
		return false
	}
	o.releaseNothingDue(today, now)
	o.moveOnFromDeposit(now)
	return true
}

// releaseNothingDue sets the release date of an order with no sinal due and
// records that the system did it.
func (o *Order) releaseNothingDue(today shared.CivilDate, now time.Time) {
	o.release(today)
	o.addHistory(HistoryEntry{Kind: HistoryReleasedNoDeposit, At: now})
}
