package order

import (
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// Release lets the order go ahead without the deposit, on behalf of by: the
// release date becomes today and every date counts from it, as a paid
// deposit would. Only the owner may (order:override), which the app layer
// checks; the domain records who did it. It returns ErrOrderClosed after
// handover or cancel, ErrInvalidTransition past awaiting_deposit,
// ErrAlreadyReleased when the deposit is paid or the owner already released
// it or the system released it with no sinal due, and shared.ErrInvalid
// without a user or today. On an order awaiting its checkout payment it is
// "Liberar sem o pagamento" (ADR 0046): the term becomes released. A deposit that was
// voided can be replaced by a release: the release date becomes today. An
// order waiting for its deposit then moves on, as the system (see
// moveOnFromDeposit).
func (o *Order) Release(by shared.Principal, today shared.CivilDate, now time.Time) error {
	if by.UserID().IsZero() || today.IsZero() {
		return fmt.Errorf("order: release needs who and today: %w", shared.ErrInvalid)
	}
	if o.Closed() {
		return ErrOrderClosed
	}
	if o.Phase().Rank() > workflow.PhaseAwaitingDeposit.Rank() {
		return ErrInvalidTransition
	}
	if !o.releasedBy.IsZero() || o.hasDeposit() || o.ReleasedBySystem() {
		return refuse(ErrAlreadyReleased, "release", msgAlreadyReleased)
	}
	if o.HasPendingSourcing() {
		return ErrSourcingPending
	}
	// "Liberar sem o pagamento" (ADR 0046 choice J): the client pays later,
	// directly to the store.
	checkout := o.AwaitsCheckout()
	if checkout {
		o.checkout.State = CheckoutReleased
	}
	o.releasedBy = by.UserID()
	o.release(today)
	o.addHistory(HistoryEntry{Kind: HistoryReleased, By: by.UserID(), At: now, Checkout: checkout})
	o.moveOnFromDeposit(now)
	return nil
}

// moveOnFromDeposit moves an order whose status is in awaiting_deposit to
// the first status after that phase, once the deposit is paid or the owner
// released it. The move is the system's: its history entry has no user
// (product rule, ADR 0034: the sinal, or "Liberar sem sinal", moves the
// order to the next status of its own list). It branches on the phase only
// (rule 9). It does nothing when the order is in another phase, or when a
// guard of the move does not hold, such as a list that goes straight to
// ready with items still to arrive: the payment or the release stands, and
// staff move the order themselves.
func (o *Order) moveOnFromDeposit(now time.Time) {
	from := o.status
	if from.Phase != workflow.PhaseAwaitingDeposit {
		return
	}
	next, ok := o.workflow.FirstAfter(workflow.PhaseAwaitingDeposit)
	if !ok {
		return
	}
	if _, _, err := o.checkMove(next.Key, Move{}); err != nil {
		return
	}
	o.status = next
	o.addHistory(HistoryEntry{Kind: HistoryStatus, At: now, From: from, To: next})
}

// hasDeposit reports whether deposit payments reached the deposit due, and
// the deposit due is above zero (a 0% deposit releases nothing by itself).
// A refund leaves it true: the owner's release can't re-arm the dates
// either (depositReached; ADR 0039 section 7).
func (o *Order) hasDeposit() bool { return !o.DepositDue().IsZero() && o.depositReached() }

// Move is how a move is made, beyond where it goes (ADR 0041):
//   - Handover says how a move into handed_over hands the order over;
//   - Carrier is what the shipping context knows of the order's packages,
//     which the app reads (the order holds no shipment);
//   - ByHand says the caller may confirm a carrier order's delivery without
//     the tracking: order:manage, the owner and the admin (answers 2 and 4).
//
// The zero Move hands nothing over and knows no package: a carrier order
// then neither ships nor is handed over.
type Move struct {
	Handover *Handover
	Carrier  CarrierFacts
	ByHand   bool
}

// Advance moves the order to status to of its own workflow, on behalf of
// by, and reports what it did. The move must be one workflow.CanMove
// allows, and the guard of every phase it enters must hold
// (docs/architecture.md section 4.2):
//
//   - leaving awaiting_deposit: the deposit is paid or the owner released
//     the order, else GuardDepositUnpaid. An order whose deposit due is zero
//     is released by the system on the day it leaves, if it skips
//     awaiting_deposit, or on the day it enters it (ADR 0039 section 9:
//     nothing is awaited, so the system moves it on at once; before ADR
//     0039 it waited there for someone to move it);
//   - entering assembling, or ready in a workflow without assembling: every
//     item arrived and was checked, else GuardItemsNotReady;
//   - entering shipped, which only a carrier order does (ShipsByCarrier):
//     m.Carrier.HasCode, else GuardTrackingCodeMissing. Any other order
//     skips the phase, and a move to a status in it is
//     ErrShippedNotApplicable (ADR 0041);
//   - entering handed_over: m.Handover says how (ErrHandoverRequired); a
//     carrier order needs m.Carrier.Delivered or m.ByHand, else
//     GuardNotDelivered, on every workflow version (ADR 0041); and nothing
//     is left to pay, else GuardBalanceUnpaid.
//
// An order with nothing left to source passes sourcing at once, because its
// guards already hold. Cancelling goes through Cancel: moving to cancelled
// here is ErrInvalidTransition. Guards fail as a *GuardError.
//
// The result says what happened, so the app publishes the right events:
// the move asked for (From to Moved), whether the system released the order
// with no sinal due (ReleasedNoDeposit), and where the order ended (To),
// past awaiting_deposit when the system then moved it on.
func (o *Order) Advance(to workflow.StatusKey, m Move, by shared.Principal, today shared.CivilDate, now time.Time) (AdvanceResult, error) {
	return o.advance(to, m, moveBy{by: by, today: today, now: now}, carrierNote{})
}

// moveBy is who makes a move and when: the user (zero for the system), the
// store's day and the time.
type moveBy struct {
	by    shared.Principal
	today shared.CivilDate
	now   time.Time
}

// carrierNote is what a move the carrier's word made writes in its status
// entry: the carrier and code, and which word it was (ShipByCarrier,
// DeliverByCarrier). The zero value writes nothing.
type carrierNote struct {
	ref   shipping.TrackingRef
	event CarrierEvent
}

// advance is Advance; note is the carrier's, for a move by the carrier.
func (o *Order) advance(to workflow.StatusKey, m Move, w moveBy, note carrierNote) (AdvanceResult, error) {
	by, today, now := w.by, w.today, w.now
	if today.IsZero() {
		return AdvanceResult{}, errMissingToday
	}
	if to == workflow.Cancelled.Key {
		return AdvanceResult{}, ErrInvalidTransition
	}
	if o.AwaitsCheckout() {
		return AdvanceResult{}, ErrAwaitingCheckout
	}
	from := o.status
	target, entered, err := o.checkMove(to, m)
	if err != nil {
		return AdvanceResult{}, err
	}
	released := false
	if leavesAwaitingDeposit(from.Phase, entered) && o.releaseDate.IsZero() {
		released = o.releaseOnLeaving(today, now)
	}
	o.status = target
	ref := note.ref
	entry := HistoryEntry{
		Kind: HistoryStatus, By: by.UserID(), At: now, From: from, To: target, CarrierEvent: note.event,
		Carrier: ref.Carrier(), CarrierName: refName(ref), TrackingCode: ref.Code(),
	}
	if target.Phase == workflow.PhaseHandedOver {
		o.handedOverAs, o.handedOverAt = *m.Handover, now
		entry.Handover = o.handedOverAs
		entry.WithoutTracking = o.ShipsByCarrier() && !m.Carrier.Delivered
	}
	o.addHistory(entry)
	released = o.releaseIfNothingDue(today, now) || released
	return AdvanceResult{From: from, Moved: target, To: o.status, ReleasedBySystem: released}, nil
}

// checkMove checks a move from the current status to status to with m: the
// workflow allows it, a status of phase shipped is for a carrier order only,
// and every guard of the phases it enters holds. It returns the status and
// those phases.
func (o *Order) checkMove(to workflow.StatusKey, m Move) (workflow.Status, []workflow.Phase, error) {
	from := o.status
	if err := o.workflow.CanMove(from.Key, to); err != nil {
		return workflow.Status{}, nil, err
	}
	target, _ := o.workflow.Status(to)
	if target.Phase == workflow.PhaseShipped && !o.ShipsByCarrier() {
		return workflow.Status{}, nil, &ShippedNotApplicableError{Status: target}
	}
	entered := o.entered(from.Key, to)
	if err := o.checkGuards(from.Phase, entered, m); err != nil {
		return workflow.Status{}, nil, err
	}
	return target, entered, nil
}

// entered returns the phases a move from from to to enters, as the
// workflow walks them, less shipped for an order that does not ship by a
// carrier: it skips that phase, so its guard is never checked (ADR 0041).
func (o *Order) entered(from, to workflow.StatusKey) []workflow.Phase {
	phases := o.workflow.PhasesEntered(from, to)
	if o.ShipsByCarrier() {
		return phases
	}
	return slices.DeleteFunc(phases, func(p workflow.Phase) bool { return p == workflow.PhaseShipped })
}

// AdvanceResult is what Advance did.
type AdvanceResult struct {
	From  workflow.Status // where the order was
	Moved workflow.Status // the status asked for, which the caller moved it to
	// To is where the order ended: Moved, or the first status after
	// awaiting_deposit when the system released it there and moved it on.
	To workflow.Status
	// ReleasedBySystem says the move released an order with no sinal due
	// ("Pedido sem sinal: liberado pelo sistema"; ADR 0039 section 9), so
	// the app publishes ReleasedNoDeposit, and Advanced from Moved to To
	// when they differ.
	ReleasedBySystem bool
}

// releaseOnLeaving releases an order that leaves awaiting_deposit without
// a release date: the guard passed, so its deposit payments reach the
// deposit due. With no sinal due the system records the release (ADR 0039
// section 9); otherwise the deposit was paid before a change lowered it to
// what was paid, and the payments release it as RecordPayment would. It
// reports whether the system released it.
func (o *Order) releaseOnLeaving(today shared.CivilDate, now time.Time) bool {
	if o.NoDepositDue() {
		o.releaseNothingDue(today, now)
		return true
	}
	o.release(today)
	return false
}

func (o *Order) checkGuards(from workflow.Phase, entered []workflow.Phase, m Move) error {
	leaves := leavesAwaitingDeposit(from, entered)
	if leaves && !o.DepositPaid() && o.releasedBy.IsZero() {
		return &GuardError{Guard: GuardDepositUnpaid}
	}
	if leaves && o.AwaitsCheckout() {
		// The checkout amount, paid online, or the owner's release: a deposit
		// due of zero no longer passes alone (ADR 0046 section 3).
		return &GuardError{Guard: GuardDepositUnpaid}
	}
	if o.entersAssembly(entered) && !o.allArrived() {
		return &GuardError{Guard: GuardItemsNotReady}
	}
	// entered holds shipped only for a carrier order (entered).
	if contains(entered, workflow.PhaseShipped) && !m.Carrier.HasCode {
		return &GuardError{Guard: GuardTrackingCodeMissing}
	}
	if !contains(entered, workflow.PhaseHandedOver) {
		return nil
	}
	return o.checkHandover(m)
}

// checkHandover is the guard of handed_over: how it is handed over, the
// tracking of a carrier order or the caller's right to confirm it by hand
// (ADR 0041; on every workflow version, so an order made before the shipped
// phase follows the same rule), and the balance.
func (o *Order) checkHandover(m Move) error {
	if m.Handover == nil || !m.Handover.Valid() {
		return refuse(ErrHandoverRequired, "handover", msgHandedOverAs)
	}
	if o.ShipsByCarrier() && !m.Carrier.Delivered && !m.ByHand {
		return &GuardError{Guard: GuardNotDelivered}
	}
	if !o.BalanceDue().IsZero() {
		return &GuardError{Guard: GuardBalanceUnpaid}
	}
	return nil
}

// leavesAwaitingDeposit reports whether a move from phase from that enters
// entered goes past awaiting_deposit.
func leavesAwaitingDeposit(from workflow.Phase, entered []workflow.Phase) bool {
	if from.Rank() > workflow.PhaseAwaitingDeposit.Rank() {
		return false
	}
	for _, p := range entered {
		if p.Rank() > workflow.PhaseAwaitingDeposit.Rank() {
			return true
		}
	}
	return false
}

// entersAssembly reports whether entered includes the phase where every
// item must have arrived: assembling, or ready when the workflow has no
// assembling.
func (o *Order) entersAssembly(entered []workflow.Phase) bool {
	if contains(entered, workflow.PhaseAssembling) {
		return true
	}
	return !o.workflow.HasPhase(workflow.PhaseAssembling) && contains(entered, workflow.PhaseReady)
}

func (o *Order) allArrived() bool {
	for _, i := range o.Items() {
		if !i.Arrived() {
			return false
		}
	}
	return true
}

func contains(ps []workflow.Phase, p workflow.Phase) bool {
	for _, q := range ps {
		if q == p {
			return true
		}
	}
	return false
}

// MoveItem moves one item by hand, on behalf of by. In-house items follow
// their lifecycle; while the store has Produção on, the app layer refuses
// those moves first (Item.MovedByProduction, ADR 0032). A reserved stock
// item goes to installed. A bought item may
// only go from received to installed by hand: purchasing moves it the rest
// of the way (MovePurchased), so the order and its purchase lines never
// disagree (ADR 0031). It returns ErrOrderClosed, ErrItemNotFound,
// ErrItemMovedByPurchasing for any other move of a bought item, and
// ErrInvalidItemMove for a move the lifecycle lacks or a wrong check.
func (o *Order) MoveItem(id shared.OrderItemID, to ItemStatus, check *Check, today shared.CivilDate, now time.Time, by shared.Principal) error {
	it, err := o.movable(id, today)
	if err != nil {
		return err
	}
	if it.Bought() && to != ItemInstalled {
		return ErrItemMovedByPurchasing
	}
	if err := CanMoveItem(it.snapshot.SourcingMode, it.status, to, check); err != nil {
		return err
	}
	o.applyMove(it, to, check, today, HistoryEntry{By: by.UserID(), At: now})
	return nil
}

// movable returns the item id of an open order, for a move made today.
func (o *Order) movable(id shared.OrderItemID, today shared.CivilDate) (*Item, error) {
	if today.IsZero() {
		return nil, errMissingToday
	}
	if o.Closed() {
		return nil, ErrOrderClosed
	}
	if o.AwaitsCheckout() {
		return nil, ErrAwaitingCheckout
	}
	it := o.item(id)
	if it == nil {
		return nil, ErrItemNotFound
	}
	return it, nil
}

// applyMove moves it to to with check, already allowed, and records entry
// (who, when and any ref or note) as an item move. A defect lands the item
// back where it is bought or made again; landing on to_buy drops the
// supplier's promised date, since a new purchase gets a new one. An item
// that leaves its arrival, or lands somewhere other than asked, is
// expected again from today.
func (o *Order) applyMove(it *Item, to ItemStatus, check *Check, today shared.CivilDate, entry HistoryEntry) {
	mode := it.snapshot.SourcingMode
	from := it.status
	it.status = landing(mode, to, check)
	if check != nil {
		c := *check
		it.check = &c
	}
	if it.status == ItemToBuy {
		it.promised = shared.CivilDate{}
	}
	switch {
	case arrived(it.status) && it.arrivedOn.IsZero():
		it.arrivedOn = today
	case it.status != to || it.status == ItemToBuy:
		it.arrivedOn = shared.CivilDate{}
		it.expected = schedule.ExpectedDate(timing(*it), today)
	}
	entry.Kind, entry.Item, entry.ItemFrom, entry.ItemTo = HistoryItem, it.id, from, it.status
	if check != nil {
		entry.Check = *check
	}
	o.addHistory(entry)
}

// UseBackupSupplier switches a bought item still to be bought to the backup
// supplier in its snapshot ("Usar o fornecedor reserva"), on behalf of by:
// its supplier, lead days and cost become the backup's, and it is expected
// again from today. The promise does not move. It returns ErrOrderClosed,
// ErrItemNotFound, and ErrNoBackupSupplier for an in-house item, an item
// past to_buy or one with no backup.
func (o *Order) UseBackupSupplier(id shared.OrderItemID, today shared.CivilDate, now time.Time, by shared.Principal) error {
	if today.IsZero() {
		return errMissingToday
	}
	if o.Closed() {
		return ErrOrderClosed
	}
	if o.AwaitsCheckout() {
		return ErrAwaitingCheckout
	}
	it := o.item(id)
	if it == nil {
		return ErrItemNotFound
	}
	b := it.sourcing.Backup
	if it.snapshot.SourcingMode == catalog.ModeInHouse || it.status != ItemToBuy || b == nil {
		return ErrNoBackupSupplier
	}
	it.sourcing = Sourcing{Supplier: b.Supplier, SupplierName: b.Name, Cost: clonePtr(b.Cost)}
	it.snapshot.LeadDays = b.LeadDays
	it.expected = schedule.ExpectedDate(timing(*it), today)
	o.addHistory(HistoryEntry{Kind: HistoryBackupSupplier, By: by.UserID(), At: now, Item: id})
	return nil
}

// item returns a pointer to the item with id, or nil.
func (o *Order) item(id shared.OrderItemID) *Item {
	for li := range o.lines {
		for ii := range o.lines[li].items {
			if o.lines[li].items[ii].id == id {
				return &o.lines[li].items[ii]
			}
		}
	}
	return nil
}
