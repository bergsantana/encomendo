// Package inventoryports holds the contract suite of app/inventory's
// Repository port (docs/plans/m6-code-design.md section 3.2): the fake in
// app/inventory/fake runs it in make test, and the Postgres adapter runs
// it in make test-integration (step 6.10). A fake that fails it is a bug.
package inventoryports

import (
	"context"
	"reflect"
	"testing"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite with a staff user, a member of it, whom
// StaffNames knows as "Ana Souza".
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

// Scope returns the staff scope of the store.
func (s Store) Scope() appshared.Scope {
	return appshared.Scope{TenantID: s.Tenant, UserID: s.User}
}

// RepositoryHarness is the inventory repository with what the suite needs
// to use it. Catalog items and orders are seeded by the harness, because
// Postgres has foreign keys from a stock item to its catalog item and from
// a movement or a reservation to its order.
type RepositoryHarness struct {
	Repo appinventory.Repository
	Tx   appshared.TxManager
	// NewID returns a fresh id, later ones sorting after earlier ones (a
	// UUIDv7 generator), which the paging cases rely on for ties.
	NewID func() shared.ID
	// NewStore returns a new store with a staff member named "Ana Souza".
	NewStore func(t *testing.T) Store
	// NewCatalogItem returns a catalog item of origin Estoque in the store.
	NewCatalogItem func(t *testing.T, tenant shared.TenantID) shared.ItemID
	// NewOrder returns an order of the store.
	NewOrder func(t *testing.T, tenant shared.TenantID) shared.OrderID
	// OnStore puts item on the store page with Estoque on: Postgres
	// publishes it and turns stock_enabled on; the fake, which leaves
	// Estoque to the service, needs nothing.
	OnStore func(t *testing.T, tenant shared.TenantID, item shared.ItemID)
	// OffStore takes item off the store page (unpublished).
	OffStore func(t *testing.T, tenant shared.TenantID, item shared.ItemID)
}

type repoCase struct {
	name string
	run  func(*testing.T, RepositoryHarness)
}

// RunRepositoryContract checks appinventory.Repository: stock items and
// their versions, levels as the sum of movements and active reservations,
// movements and their paging, reservations and their one-active rule, and
// isolation between stores. Every case runs on a harness of its own.
func RunRepositoryContract(t *testing.T, newHarness func(t *testing.T) RepositoryHarness) {
	t.Helper()
	groups := []struct {
		name  string
		cases []repoCase
	}{
		{"stock items", itemCases},
		{"movements and levels", movementCases},
		{"reservations", reservationCases},
		{"isolation", isolationCases},
		{"store page", storeCases},
	}
	for _, g := range groups {
		t.Run(g.name, func(t *testing.T) {
			for _, c := range g.cases {
				t.Run(c.name, func(t *testing.T) { c.run(t, newHarness(t)) })
			}
		})
	}
}

// epoch is the suite's "now": whole microseconds in UTC, as Postgres keeps
// them, so a stored time reads back equal.
var epoch = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

func (h RepositoryHarness) try(s appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), s), fn)
}

func (h RepositoryHarness) in(t *testing.T, s Store, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.try(s.Scope(), fn); err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }

func sameRecord(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s differs\n got: %+v\nwant: %+v", what, got, want)
	}
}

// newStockItem builds a stock item of the store's catalog item with choices.
func (h RepositoryHarness) newStockItem(t *testing.T, s Store, item shared.ItemID, choices ...shared.ChoiceID) *inventory.StockItem {
	t.Helper()
	si, err := inventory.NewStockItem(inventory.StockItemSpec{
		Tenant: s.Tenant, ID: shared.StockItemID(h.NewID()), Item: item, Choices: choices,
	})
	if err != nil {
		t.Fatalf("build stock item: %v", err)
	}
	return si
}

// stockItem stores a stock item with no choices of a new catalog item.
func (h RepositoryHarness) stockItem(t *testing.T, s Store) *inventory.StockItem {
	t.Helper()
	return h.stockItemOf(t, s, h.NewCatalogItem(t, s.Tenant))
}

// stockItemOf stores a stock item of item with choices.
func (h RepositoryHarness) stockItemOf(t *testing.T, s Store, item shared.ItemID, choices ...shared.ChoiceID) *inventory.StockItem {
	t.Helper()
	si := h.newStockItem(t, s, item, choices...)
	h.in(t, s, func(ctx context.Context) error { return h.Repo.InsertStockItem(ctx, si) })
	return si
}

// spec is what every movement of the suite carries.
func (h RepositoryHarness) spec(s Store, item shared.StockItemID, at time.Time) inventory.MovementSpec {
	return inventory.MovementSpec{
		Tenant: s.Tenant, ID: shared.MovementID(h.NewID()), StockItem: item, By: s.User, At: at,
	}
}

// entry stores an Entrada of quantity units at the given time.
func (h RepositoryHarness) entry(t *testing.T, s Store, item shared.StockItemID, quantity int, at time.Time) inventory.Movement {
	t.Helper()
	m, err := inventory.NewEntry(h.spec(s, item, at), quantity)
	if err != nil {
		t.Fatalf("build entry: %v", err)
	}
	h.in(t, s, func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, s.Tenant, []inventory.Movement{m})
	})
	return m
}

// level reads the level of one stock item, without a lock.
func (h RepositoryHarness) level(t *testing.T, s Store, id shared.StockItemID) inventory.Level {
	t.Helper()
	var l inventory.Level
	h.in(t, s, func(ctx context.Context) error {
		levels, err := h.Repo.Levels(ctx, s.Tenant, []shared.StockItemID{id})
		l = levels[id]
		return err
	})
	return l
}

// stored reads a stock item back.
func (h RepositoryHarness) stored(t *testing.T, s Store, id shared.StockItemID) *inventory.StockItem {
	t.Helper()
	var si *inventory.StockItem
	h.in(t, s, func(ctx context.Context) error {
		var err error
		si, err = h.Repo.StockItem(ctx, s.Tenant, id)
		return err
	})
	return si
}

// reserve stores an active reservation of quantity units for a new order
// item of order, with enough on hand assumed by the caller.
func (h RepositoryHarness) reserve(t *testing.T, s Store, item shared.StockItemID, order shared.OrderID, orderItem shared.OrderItemID, quantity int) *inventory.Reservation {
	t.Helper()
	r, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: item, Order: order, OrderItem: orderItem,
		Quantity: quantity, Level: inventory.Level{OnHand: 99}, Now: epoch,
	})
	if err != nil {
		t.Fatalf("build reservation: %v", err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.InsertReservation(ctx, r) })
	return r
}
