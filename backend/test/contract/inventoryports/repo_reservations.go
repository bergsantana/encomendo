package inventoryports

import (
	"context"
	"errors"
	"testing"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var reservationCases = []repoCase{
	{"a reservation round-trips by order and by order item", reservationRoundTrip},
	{"one active reservation per order item", oneActivePerOrderItem},
	{"the reads return active reservations only, in the order made", activeReadsInOrder},
	{"UpdateReservation closes a reservation once", closesOnce},
	{"a reservation of an unknown stock item is refused", reservationOfUnknownStockItem},
	{"a rolled back reservation is not kept", reservationRollback},
}

func reservationRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	order := h.NewOrder(t, s.Tenant)
	item := shared.OrderItemID(h.NewID())
	r := h.reserve(t, s, si.ID(), order, item, 3)
	h.in(t, s, func(ctx context.Context) error {
		byOrder, err := h.Repo.ActiveReservationsOfOrder(ctx, s.Tenant, order)
		if err != nil || len(byOrder) != 1 {
			t.Fatalf("ActiveReservationsOfOrder = %d, %v, want 1", len(byOrder), err)
		}
		sameRecord(t, "the reservation by order", byOrder[0].Record(), r.Record())
		byItem, err := h.Repo.ActiveReservationsOfItems(ctx, s.Tenant, []shared.OrderItemID{item, shared.OrderItemID(h.NewID())})
		if err != nil || len(byItem) != 1 {
			t.Fatalf("ActiveReservationsOfItems = %d, %v, want 1", len(byItem), err)
		}
		sameRecord(t, "the reservation by item", byItem[0].Record(), r.Record())
		if rec := byItem[0].Record(); rec.Quantity != 3 || rec.State != inventory.ReservationActive || rec.StockItem != si.ID() {
			t.Errorf("reservation = %+v", rec)
		}
		return nil
	})
}

func oneActivePerOrderItem(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	order := h.NewOrder(t, s.Tenant)
	item := shared.OrderItemID(h.NewID())
	first := h.reserve(t, s, si.ID(), order, item, 1)
	second, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: si.ID(), Order: order, OrderItem: item,
		Quantity: 1, Level: inventory.Level{OnHand: 9}, Now: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertReservation(ctx, second) })
	if !errors.Is(err, appinventory.ErrReservationTaken) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("a second active reservation of one order item = %v, want ErrReservationTaken (a conflict)", err)
	}
	// Once the first is closed, the item may hold again.
	if err := first.Release(epoch.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, first) })
	h.in(t, s, func(ctx context.Context) error { return h.Repo.InsertReservation(ctx, second) })
	// A taken reservation id is a conflict too.
	dup, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: second.ID(), StockItem: si.ID(), Order: order, OrderItem: shared.OrderItemID(h.NewID()),
		Quantity: 1, Level: inventory.Level{OnHand: 9}, Now: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertReservation(ctx, dup) }); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a taken reservation id = %v, want a conflict", err)
	}
}

func activeReadsInOrder(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	order, elsewhere := h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)
	items := []shared.OrderItemID{shared.OrderItemID(h.NewID()), shared.OrderItemID(h.NewID()), shared.OrderItemID(h.NewID())}
	a := h.reserve(t, s, si.ID(), order, items[0], 1)
	closed := h.reserve(t, s, si.ID(), order, items[1], 1)
	c := h.reserve(t, s, si.ID(), order, items[2], 1)
	h.reserve(t, s, si.ID(), elsewhere, shared.OrderItemID(h.NewID()), 1)
	if err := closed.Release(epoch.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, closed) })
	h.in(t, s, func(ctx context.Context) error {
		got, err := h.Repo.ActiveReservationsOfOrder(ctx, s.Tenant, order)
		if err != nil || len(got) != 2 || got[0].ID() != a.ID() || got[1].ID() != c.ID() {
			t.Errorf("ActiveReservationsOfOrder = %v, %v, want the two still active, in the order made", got, err)
		}
		byItem, err := h.Repo.ActiveReservationsOfItems(ctx, s.Tenant, items)
		if err != nil || len(byItem) != 2 {
			t.Errorf("ActiveReservationsOfItems = %v, %v, want the two still active", byItem, err)
		}
		if none, err := h.Repo.ActiveReservationsOfItems(ctx, s.Tenant, nil); err != nil || len(none) != 0 {
			t.Errorf("ActiveReservationsOfItems of none = %v, %v", none, err)
		}
		return nil
	})
}

func closesOnce(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	r := h.reserve(t, s, si.ID(), h.NewOrder(t, s.Tenant), shared.OrderItemID(h.NewID()), 2)
	closing := epoch.Add(time.Hour)
	if err := r.Release(closing); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, r) })
	h.in(t, s, func(ctx context.Context) error {
		if got, err := h.Repo.ActiveReservationsOfOrder(ctx, s.Tenant, r.Record().Order); err != nil || len(got) != 0 {
			t.Errorf("a released reservation is still active: %v, %v", got, err)
		}
		return nil
	})
	// Closing the stored one again, however it was loaded, is refused.
	err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, r) })
	if !errors.Is(err, inventory.ErrReservationClosed) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("closing a closed reservation = %v, want ErrReservationClosed (a conflict)", err)
	}
	ghost, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: si.ID(), Order: h.NewOrder(t, s.Tenant),
		OrderItem: shared.OrderItemID(h.NewID()), Quantity: 1, Level: inventory.Level{OnHand: 9}, Now: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, ghost) }); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("updating an unknown reservation = %v, want a not found", err)
	}
}

func reservationOfUnknownStockItem(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	r, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: shared.StockItemID(h.NewID()), Order: h.NewOrder(t, s.Tenant),
		OrderItem: shared.OrderItemID(h.NewID()), Quantity: 1, Level: inventory.Level{OnHand: 9}, Now: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertReservation(ctx, r) }); err == nil {
		t.Error("a reservation of an unknown stock item was stored")
	}
}

func reservationRollback(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	order := h.NewOrder(t, s.Tenant)
	item := shared.OrderItemID(h.NewID())
	r, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: si.ID(), Order: order, OrderItem: item,
		Quantity: 1, Level: inventory.Level{OnHand: 9}, Now: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err = h.try(s.Scope(), func(ctx context.Context) error {
		if err := h.Repo.InsertReservation(ctx, r); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the transaction answered %v, want the rollback's error", err)
	}
	if l := h.level(t, s, si.ID()); l.Reserved != 0 {
		t.Errorf("level = %+v: a rolled back reservation was kept", l)
	}
	// The order item may still hold: nothing of the rolled back one remains.
	h.reserve(t, s, si.ID(), order, item, 1)
}
