package inventoryports

import (
	"context"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// holdMethods are what the hold path calls, which the store's own system
// scope may call too (0029, ADR 0039): the worker holds the stock of an
// order it releases.
var holdMethods = []string{
	"StockItemOf", "Levels", "LockLevels", "ActiveReservationsOfOrder", "ActiveReservationsOfItems",
	"InsertReservation", "UpdateReservation",
}

// systemScopeHolds: in the store's system scope the hold path reads the
// levels and makes and ends a reservation; every other method is refused
// there, and another store's system scope gets nothing at all.
func systemScopeHolds(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	h.entry(t, s, si.ID(), 3, epoch)
	system := appshared.Scope{TenantID: s.Tenant, System: true}
	if err := h.try(system, func(ctx context.Context) error { return h.holdAndRelease(ctx, t, s, si) }); err != nil {
		t.Fatalf("the hold path in the system scope: %v", err)
	}
	if l := h.level(t, s, si.ID()); l != (inventory.Level{OnHand: 3}) {
		t.Errorf("level = %+v, want 3 on hand and the reservation ended", l)
	}
	sample, mv, other := h.sample(t, s)
	for _, m := range h.methods(s.Tenant, sample, mv, other) {
		if !slices.Contains(holdMethods, m.name) && h.try(system, m.run) == nil {
			t.Errorf("%s: the system scope was answered outside the hold path", m.name)
		}
	}
	elsewhere := appshared.Scope{TenantID: h.NewStore(t).Tenant, System: true}
	for _, m := range h.methods(s.Tenant, sample, mv, other) {
		if h.try(elsewhere, m.run) == nil {
			t.Errorf("%s: another store's system scope was answered", m.name)
		}
	}
}

// holdAndRelease runs the hold path on si in ctx: it finds the stock item,
// locks its level, reserves 2 of its 3 units for a new order, reads the
// reservation back and ends it.
func (h RepositoryHarness) holdAndRelease(ctx context.Context, t *testing.T, s Store, si *inventory.StockItem) error {
	t.Helper()
	order := h.NewOrder(t, s.Tenant)
	rsv, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: si.ID(), Order: order,
		OrderItem: shared.OrderItemID(h.NewID()), Quantity: 2, Level: inventory.Level{OnHand: 3}, Now: epoch,
	})
	if err != nil {
		return err
	}
	if got, err := h.Repo.StockItemOf(ctx, s.Tenant, si.Item(), si.Key()); err != nil || got.ID() != si.ID() {
		t.Errorf("StockItemOf = %v, %v", got, err)
	}
	levels, err := h.Repo.LockLevels(ctx, s.Tenant, []shared.StockItemID{si.ID()})
	if err != nil || levels[si.ID()].OnHand != 3 {
		t.Errorf("LockLevels = %+v, %v; want 3 on hand", levels, err)
	}
	if err := h.Repo.InsertReservation(ctx, rsv); err != nil {
		return err
	}
	if held, err := h.Repo.ActiveReservationsOfOrder(ctx, s.Tenant, order); err != nil || len(held) != 1 {
		t.Errorf("ActiveReservationsOfOrder = %v, %v; want the one made", held, err)
	}
	if err := rsv.Release(epoch); err != nil {
		return err
	}
	return h.Repo.UpdateReservation(ctx, rsv)
}
