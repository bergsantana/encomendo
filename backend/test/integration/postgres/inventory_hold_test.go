//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestHold_ConcurrentLastUnit: two orders ask for the last unit of one stock
// item in two transactions. The first one's LockLevels takes the row lock;
// the second waits on it, and when the first commits its reservation, reads
// a level with nothing available. A LockLevels that did not lock, or that
// summed with a snapshot taken before the wait, would let both hold the unit.
func TestHold_ConcurrentLastUnit(t *testing.T) {
	w := newOrderWorld(t)
	repo := postgres.NewInventory()
	tenant, user := w.store(t)
	scope := appshared.Scope{TenantID: tenant, UserID: user}
	ctx := appshared.WithScope(context.Background(), scope)

	stock := seedStockItem(t, w, repo, tenant, user, 1)
	orderA, _ := w.order(t, tenant, catalog.ModeStock, 1)
	orderB, _ := w.order(t, tenant, catalog.ModeStock, 1)

	// hold is one order's attempt: lock, read the level, reserve the unit
	// when it is there. It reports whether the unit was held.
	hold := func(ctx context.Context, order shared.OrderID, afterInsert func()) (bool, error) {
		levels, err := repo.LockLevels(ctx, tenant, []shared.StockItemID{stock})
		if err != nil {
			return false, err
		}
		r, err := inventory.NewReservation(inventory.ReservationSpec{
			Tenant: tenant, ID: shared.ReservationID(orderedID()), StockItem: stock, Order: order,
			OrderItem: shared.OrderItemID(orderedID()), Quantity: 1, Level: levels[stock], Now: time.Now().UTC(),
		})
		if errors.Is(err, inventory.ErrNotEnoughStock) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if err := repo.InsertReservation(ctx, r); err != nil {
			return false, err
		}
		afterInsert()
		return true, nil
	}

	inserted, release := make(chan struct{}), make(chan struct{})
	type result struct {
		held bool
		err  error
	}
	first := make(chan result, 1)
	go func() {
		var res result
		res.err = w.tx.WithinTx(ctx, func(ctx context.Context) error {
			var err error
			res.held, err = hold(ctx, orderA, func() { close(inserted) })
			if err != nil {
				return err
			}
			<-release
			return nil
		})
		first <- res
	}()
	select {
	case <-inserted:
	case res := <-first:
		t.Fatalf("the first transaction ended before it held the unit: %+v", res)
	case <-time.After(10 * time.Second):
		t.Fatal("the first transaction never held the unit")
	}

	var secondDone atomic.Bool
	second := make(chan result, 1)
	go func() {
		var res result
		res.err = w.tx.WithinTx(ctx, func(ctx context.Context) error {
			var err error
			res.held, err = hold(ctx, orderB, func() {})
			return err
		})
		secondDone.Store(true)
		second <- res
	}()
	waitForLockWaiter(t, w.seed, "stock_items")
	if secondDone.Load() {
		t.Fatal("the second transaction did not wait for the stock item's lock")
	}
	close(release)

	a, b := <-first, <-second
	if a.err != nil || b.err != nil {
		t.Fatalf("transactions failed: first %v, second %v", a.err, b.err)
	}
	if !a.held || b.held {
		t.Errorf("held = first %t, second %t, want the first to win the last unit and the second to see none", a.held, b.held)
	}
	err := w.tx.WithinTx(ctx, func(ctx context.Context) error {
		levels, err := repo.Levels(ctx, tenant, []shared.StockItemID{stock})
		if l := levels[stock]; l != (inventory.Level{OnHand: 1, Reserved: 1}) {
			t.Errorf("level = %+v, want 1 on hand and 1 reserved", l)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// seedStockItem stores a stock item of a new catalog item with quantity
// units on hand.
func seedStockItem(t *testing.T, w *orderWorld, repo *postgres.Inventory, tenant shared.TenantID, user shared.UserID, quantity int) shared.StockItemID {
	t.Helper()
	si, err := inventory.NewStockItem(inventory.StockItemSpec{
		Tenant: tenant, ID: shared.StockItemID(orderedID()), Item: seedStockCatalogItem(t, w, tenant),
	})
	if err != nil {
		t.Fatal(err)
	}
	entry, err := inventory.NewEntry(inventory.MovementSpec{
		Tenant: tenant, ID: shared.MovementID(orderedID()), StockItem: si.ID(), By: user, At: time.Now().UTC(),
	}, quantity)
	if err != nil {
		t.Fatal(err)
	}
	scope := appshared.Scope{TenantID: tenant, UserID: user}
	err = w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
		if err := repo.InsertStockItem(ctx, si); err != nil {
			return err
		}
		return repo.InsertMovements(ctx, tenant, []inventory.Movement{entry})
	})
	if err != nil {
		t.Fatalf("seed stock item: %v", err)
	}
	return si.ID()
}
