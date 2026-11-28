package inventory_test

import (
	"context"
	"errors"
	"testing"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestHold_ExactKeyOnly(t *testing.T) {
	w := newWorld(t)
	w.entry(w.capacete, 2, w.m)
	w.entry(w.camiseta, 2, w.m, w.azul)
	order, items := w.orderItems(5)
	got := w.hold(order,
		req(items[0], w.capacete, 2, w.m), // the stocked choices
		req(items[1], w.capacete, 1, w.m), // the 2 are gone
		req(items[2], w.capacete, 1, w.g), // another choice: nothing stocked
		req(items[3], w.capacete, 1),      // no choices: the empty key
		req(items[4], w.camiseta, 1, w.m), // a subset of the choices that split it
	)
	if want := []bool{true, false, false, false, false}; !equalBools(got, want) {
		t.Errorf("Hold = %v, want %v", got, want)
	}
	other, more := w.orderItems(2)
	got = w.hold(other, req(more[0], w.camiseta, 1, w.azul, w.m), req(more[1], w.camiseta, 1, w.m, w.verde))
	if want := []bool{true, false}; !equalBools(got, want) {
		t.Errorf("Hold of both choices = %v, want %v (Azul + M is stocked, Verde + M is not)", got, want)
	}
}

func TestHold_KeepsSameReleasesGone(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	order, items := w.orderItems(2)
	a, b := req(items[0], w.luva, 2), req(items[1], w.luva, 1)
	if got := w.hold(order, a, b); !equalBools(got, []bool{true, true}) {
		t.Fatalf("Hold = %v", got)
	}
	held := func() []*inventory.Reservation {
		got, err := within(w, w.owner, func(ctx context.Context) ([]*inventory.Reservation, error) {
			return w.repo.ActiveReservationsOfOrder(ctx, w.tenant, order)
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := held()
	if len(first) != 2 {
		t.Fatalf("reservations = %d, want 2", len(first))
	}
	// Asking for a again keeps its reservation (same id) and releases b's.
	if got := w.hold(order, a); !equalBools(got, []bool{true}) {
		t.Fatalf("Hold of a = %v", got)
	}
	kept := held()
	if len(kept) != 1 || kept[0].ID() != first[0].ID() {
		t.Errorf("after asking again the reservations are %v, want a's, unchanged", kept)
	}
	if got := w.view(s.ID); got.Reserved != 2 || got.Available != 1 {
		t.Errorf("reserved = %d, available = %d, want 2 and 1: b's unit is free", got.Reserved, got.Available)
	}
	// A new quantity is released and made again; it may no longer fit.
	if got := w.hold(order, req(items[0], w.luva, 4)); !equalBools(got, []bool{false}) {
		t.Errorf("Hold of 4 of 3 = %v, want false", got)
	}
	if got := w.view(s.ID); got.Reserved != 0 {
		t.Errorf("reserved = %d, want 0: the hold that no longer fits was released, not kept", got.Reserved)
	}
	w.hold(order, req(items[0], w.luva, 3))
	if got := w.view(s.ID); got.Reserved != 3 {
		t.Errorf("reserved = %d, want the new hold of 3", got.Reserved)
	}
	w.hold(order)
	if got := w.view(s.ID); got.Reserved != 0 || got.Available != 3 {
		t.Errorf("Hold with nothing kept a reservation: %+v", got)
	}
}

func TestHold_ChoicesChangeMakesANewReservation(t *testing.T) {
	w := newWorld(t)
	m := w.entry(w.capacete, 2, w.m)
	g := w.entry(w.capacete, 2, w.g)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.capacete, 1, w.m))
	w.hold(order, req(items[0], w.capacete, 1, w.g))
	if got := w.view(m.ID); got.Reserved != 0 {
		t.Errorf("M still has %d reserved after the item moved to G", got.Reserved)
	}
	if got := w.view(g.ID); got.Reserved != 1 {
		t.Errorf("G has %d reserved, want 1", got.Reserved)
	}
}

func TestHold_TwoOrdersNeverShareAUnit(t *testing.T) {
	w := newWorld(t)
	w.entry(w.luva, 1)
	o1, i1 := w.orderItems(1)
	o2, i2 := w.orderItems(1)
	if got := w.hold(o1, req(i1[0], w.luva, 1)); !got[0] {
		t.Fatal("the first hold failed")
	}
	if got := w.hold(o2, req(i2[0], w.luva, 1)); got[0] {
		t.Error("the second order held the same unit")
	}
	// Holding o1 again, empty, frees it for o2.
	w.hold(o1)
	if got := w.hold(o2, req(i2[0], w.luva, 1)); !got[0] {
		t.Error("the released unit was not free")
	}
}

func TestHold_Refusals(t *testing.T) {
	w := newWorld(t)
	w.entry(w.luva, 200)
	order, items := w.orderItems(2)
	if _, err := within(w, w.owner, func(ctx context.Context) ([]bool, error) {
		return w.svc.Hold(ctx, order, []appinventory.StockRequest{req(items[0], w.luva, 1), req(items[0], w.luva, 1)})
	}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an order item asked twice = %v", err)
	}
	if got := w.hold(order, req(items[0], w.luva, 0), req(items[1], w.luva, 100)); !equalBools(got, []bool{false, false}) {
		t.Errorf("Hold of 0 and of 100 = %v, want neither (a reservation is 1 to 99)", got)
	}
}

func TestHold_RollbackKeepsNothing(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 1)
	order, items := w.orderItems(1)
	boom := errors.New("boom")
	err := w.tx.WithinTx(w.ctx(w.owner), func(ctx context.Context) error {
		if _, err := w.svc.Hold(ctx, order, []appinventory.StockRequest{req(items[0], w.luva, 1)}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if got := w.view(s.ID); got.Reserved != 0 {
		t.Errorf("a rolled back hold left %d reserved", got.Reserved)
	}
}

func TestAvailable_CountsTogetherAndHoldsNothing(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	_, items := w.orderItems(2)
	got := w.available(req(items[0], w.luva, 2), req(items[1], w.luva, 2))
	if !equalBools(got, []bool{true, false}) {
		t.Errorf("Available = %v, want [true false]: 2 + 2 is more than 3", got)
	}
	if again := w.available(req(items[1], w.luva, 3)); !again[0] {
		t.Error("Available held something: 3 are still free")
	}
	if v := w.view(s.ID); v.Reserved != 0 {
		t.Errorf("reserved = %d", v.Reserved)
	}
	if got := w.available(req(items[0], w.capacete, 1, w.m), req(items[0], w.luva, 0)); !equalBools(got, []bool{false, false}) {
		t.Errorf("Available of an unstocked choice and of 0 = %v, want false for both", got)
	}
}

func TestAvailable_OwnHoldIsFreeForIt(t *testing.T) {
	w := newWorld(t)
	w.entry(w.luva, 3)
	order, items := w.orderItems(2)
	w.hold(order, req(items[0], w.luva, 2), req(items[1], w.luva, 1))
	// Nothing is free, but each item's own hold counts for it, and both together fit.
	got := w.available(req(items[0], w.luva, 2), req(items[1], w.luva, 1))
	if !equalBools(got, []bool{true, true}) {
		t.Errorf("Available with own holds = %v, want both", got)
	}
	// A new order item cannot take what is held.
	_, other := w.orderItems(1)
	if got := w.available(req(other[0], w.luva, 1)); got[0] {
		t.Error("Available counted another order's hold as free")
	}
	// A hold of the item on other choices is not credited to these.
	w.entry(w.capacete, 1, w.m)
	o2, i2 := w.orderItems(1)
	w.hold(o2, req(i2[0], w.capacete, 1, w.m))
	if got := w.available(req(i2[0], w.luva, 1)); got[0] {
		t.Error("a hold on other choices was credited to the luva")
	}
}

func TestConsume_TakesHeldUnitsOffTheShelfOnce(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	order, items := w.orderItems(2)
	w.hold(order, req(items[0], w.luva, 2))
	consume := func(o shared.OrderID, ids ...shared.OrderItemID) {
		t.Helper()
		if _, err := within(w, w.staff, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, w.svc.Consume(ctx, o, ids, "P-0231")
		}); err != nil {
			t.Fatal(err)
		}
	}
	consume(shared.OrderID(w.id()), items...) // another order: nothing of its own
	if got := w.view(s.ID); got.OnHand != 3 || got.Reserved != 2 {
		t.Fatalf("another order's Consume changed the stock: %+v", got)
	}
	for range 2 { // the second is a no-op: nothing is held any more
		consume(order, items...)
	}
	got := w.view(s.ID)
	if got.OnHand != 1 || got.Reserved != 0 || got.Available != 1 {
		t.Errorf("after consuming 2 of 3: %+v", got)
	}
	m := w.movements(s.ID)[0]
	if m.Kind != inventory.MoveConsumption || m.Quantity != -2 || m.Ref != "P-0231" || m.By != w.staff.UserID() {
		t.Errorf("movement = %+v, want a consumption of -2 for P-0231 by the staff member", m)
	}
}

func TestConsume_TwoItemsOfOneStockItem(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	order, items := w.orderItems(2)
	w.hold(order, req(items[0], w.luva, 2), req(items[1], w.luva, 1))
	if _, err := within(w, w.owner, func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.svc.Consume(ctx, order, items, "P-0001")
	}); err != nil {
		t.Fatal(err)
	}
	if got := w.view(s.ID); got.OnHand != 0 || got.Reserved != 0 {
		t.Errorf("after consuming 3 of 3: %+v", got)
	}
}

func TestWriteOff_LastUnitReleases(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 2))
	writeOff := func(note string) bool {
		t.Helper()
		held, err := within(w, w.staff, func(ctx context.Context) (bool, error) {
			return w.svc.WriteOff(ctx, order, items[0], note, "P-0001")
		})
		if err != nil {
			t.Fatal(err)
		}
		return held
	}
	if !writeOff("Veio torta") {
		t.Fatal("3 on hand, 2 held, one written off: the hold should still be whole")
	}
	if got := w.view(s.ID); got.OnHand != 2 || got.Reserved != 2 || got.Available != 0 {
		t.Errorf("after the first write-off: %+v", got)
	}
	if writeOff("Também torta") {
		t.Error("1 on hand for 2 held: the hold should be released")
	}
	if got := w.view(s.ID); got.OnHand != 1 || got.Reserved != 0 || got.Available != 1 {
		t.Errorf("after the last unit: %+v, want the hold released and the one unit free", got)
	}
	moves := w.movements(s.ID)
	if m := moves[0]; m.Kind != inventory.MoveWriteOff || m.Quantity != -1 || m.Note != "Também torta" || m.Ref != "P-0001" {
		t.Errorf("movement = %+v, want a write-off of -1 with its note and ref", m)
	}
	// Nothing is held any more: another write-off changes nothing.
	if writeOff("de novo") {
		t.Error("a write-off of an item with no hold answered held")
	}
	if n := len(w.movements(s.ID)); n != len(moves) {
		t.Errorf("a write-off without a hold wrote a movement")
	}
}

// TestWriteOff_AConsumptionWhileTheLockWaits: a reservation consumed while
// the write-off waited for the lock is not written off as well.
func TestWriteOff_AConsumptionWhileTheLockWaits(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 2))
	w.repo.WhileLockWaits(func(ctx context.Context) {
		if err := w.svc.Consume(ctx, order, items, "P-0001"); err != nil {
			t.Error(err)
		}
	})
	held, err := within(w, w.staff, func(ctx context.Context) (bool, error) {
		return w.svc.WriteOff(ctx, order, items[0], "Veio torta", "P-0001")
	})
	if err != nil || held {
		t.Errorf("WriteOff = %v, %v; want false, nil, the reservation being gone", held, err)
	}
	for _, m := range w.movements(s.ID) {
		if m.Kind == inventory.MoveWriteOff {
			t.Errorf("a consumed reservation was written off too: %+v", m)
		}
	}
}

func TestWriteOff_OtherOrdersItemIsLeftAlone(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 3)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 1))
	held, err := within(w, w.owner, func(ctx context.Context) (bool, error) {
		return w.svc.WriteOff(ctx, shared.OrderID(w.id()), items[0], "", "P-0002")
	})
	if err != nil || held {
		t.Errorf("WriteOff for the wrong order = %v, %v, want false, nil", held, err)
	}
	if got := w.view(s.ID); got.OnHand != 3 || got.Reserved != 1 {
		t.Errorf("the wrong order's write-off changed the stock: %+v", got)
	}
}

// TestAvailable_EveryRoleReadsIt: an order, the list, Hoje and the board
// ask Available for each role that reads them, a Visualizador included, so
// it is order:read; holding stays an order write (review of milestone 6).
func TestAvailable_EveryRoleReadsIt(t *testing.T) {
	w := newWorld(t)
	w.entry(w.luva, 3)
	order, items := w.orderItems(1)
	got, err := within(w, w.viewer, func(ctx context.Context) ([]bool, error) {
		return w.svc.Available(ctx, []appinventory.StockRequest{req(items[0], w.luva, 2)})
	})
	if err != nil || !equalBools(got, []bool{true}) {
		t.Errorf("a Visualizador's Available = %v, %v; want [true]", got, err)
	}
	if _, err := within(w, w.viewer, func(ctx context.Context) ([]bool, error) {
		return w.svc.Hold(ctx, order, []appinventory.StockRequest{req(items[0], w.luva, 2)})
	}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a Visualizador's Hold: err = %v, want forbidden", err)
	}
}
