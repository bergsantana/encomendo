package inventoryports

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var isolationCases = []repoCase{
	{"another store reads none of a store's stock", otherStoreSeesNothing},
	{"another store writes none of a store's stock", otherStoreWritesNothing},
	{"a scope naming another store's tenant is refused on every method", otherTenantNamedRefused},
	{"a scope with no staff user is refused on every method", storePageScopeRefused},
	{"the store's system scope holds stock and does nothing else", systemScopeHolds},
	{"the store's system scope consumes a reservation and writes no other movement", systemScopeConsumes},
	{"every method needs a transaction", needsATransaction},
	{"StaffNames gives the names of the store's members only", staffNamesOfTheStore},
}

// method is one call of the repository, ready to run in a context.
type method struct {
	name string
	run  func(ctx context.Context) error
}

// methods returns every method of the repository as a call naming tenant and
// the given rows, which are not stored.
func (h RepositoryHarness) methods(tenant shared.TenantID, si *inventory.StockItem, mv inventory.Movement, rsv *inventory.Reservation) []method {
	ids := []shared.StockItemID{si.ID()}
	return []method{
		{"StockItem", func(ctx context.Context) error { _, err := h.Repo.StockItem(ctx, tenant, si.ID()); return err }},
		{"StockItemOf", func(ctx context.Context) error {
			_, err := h.Repo.StockItemOf(ctx, tenant, si.Item(), si.Key())
			return err
		}},
		{"StockItems", func(ctx context.Context) error { _, err := h.Repo.StockItems(ctx, tenant); return err }},
		{"StockItemsByID", func(ctx context.Context) error { _, err := h.Repo.StockItemsByID(ctx, tenant, ids); return err }},
		{"InsertStockItem", func(ctx context.Context) error { return h.Repo.InsertStockItem(ctx, si) }},
		{"UpdateStockItem", func(ctx context.Context) error { return h.Repo.UpdateStockItem(ctx, si) }},
		{"Levels", func(ctx context.Context) error { _, err := h.Repo.Levels(ctx, tenant, ids); return err }},
		{"LockLevels", func(ctx context.Context) error { _, err := h.Repo.LockLevels(ctx, tenant, ids); return err }},
		{"InsertMovements", func(ctx context.Context) error {
			return h.Repo.InsertMovements(ctx, tenant, []inventory.Movement{mv})
		}},
		{"Movements", func(ctx context.Context) error {
			_, err := h.Repo.Movements(ctx, tenant, si.ID(), shared.PageRequest{})
			return err
		}},
		{"MovementsOfCount", func(ctx context.Context) error {
			_, err := h.Repo.MovementsOfCount(ctx, tenant, h.NewID())
			return err
		}},
		{"ActiveReservationsOfOrder", func(ctx context.Context) error {
			_, err := h.Repo.ActiveReservationsOfOrder(ctx, tenant, rsv.Record().Order)
			return err
		}},
		{"ActiveReservationsOfItems", func(ctx context.Context) error {
			_, err := h.Repo.ActiveReservationsOfItems(ctx, tenant, []shared.OrderItemID{rsv.OrderItem()})
			return err
		}},
		{"InsertReservation", func(ctx context.Context) error { return h.Repo.InsertReservation(ctx, rsv) }},
		{"UpdateReservation", func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, rsv) }},
		{"StaffNames", func(ctx context.Context) error {
			_, err := h.Repo.StaffNames(ctx, tenant, []shared.UserID{{1}})
			return err
		}},
	}
}

// sample builds a stock item, an entry and a reservation of the store, none
// of them stored.
func (h RepositoryHarness) sample(t *testing.T, s Store) (*inventory.StockItem, inventory.Movement, *inventory.Reservation) {
	t.Helper()
	si := h.newStockItem(t, s, h.NewCatalogItem(t, s.Tenant))
	mv, err := inventory.NewEntry(h.spec(s, si.ID(), epoch), 1)
	if err != nil {
		t.Fatal(err)
	}
	rsv, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: s.Tenant, ID: shared.ReservationID(h.NewID()), StockItem: si.ID(), Order: h.NewOrder(t, s.Tenant),
		OrderItem: shared.OrderItemID(h.NewID()), Quantity: 1, Level: inventory.Level{OnHand: 9}, Now: epoch,
	})
	if err != nil {
		t.Fatal(err)
	}
	return si, mv, rsv
}

func otherStoreSeesNothing(t *testing.T, h RepositoryHarness) {
	mine, other := h.NewStore(t), h.NewStore(t)
	si := h.stockItem(t, mine)
	h.entry(t, mine, si.ID(), 5, epoch)
	order := h.NewOrder(t, mine.Tenant)
	item := shared.OrderItemID(h.NewID())
	h.reserve(t, mine, si.ID(), order, item, 2)
	for name, read := range h.readsAs(other, si, order, item) {
		h.in(t, other, func(ctx context.Context) error {
			if n, err := read(ctx); err != nil || n != 0 {
				t.Errorf("%s of another store = %d rows, %v, want none", name, n, err)
			}
			return nil
		})
	}
	if l := h.level(t, mine, si.ID()); l != (inventory.Level{OnHand: 5, Reserved: 2}) {
		t.Errorf("the store's level changed to %+v", l)
	}
}

// readsAs returns every read of the repository, as the store other makes it
// naming the stock item si, the order and the order item of another store. A
// read answers how many rows it found; a read of one row answers not found,
// which is zero rows too.
func (h RepositoryHarness) readsAs(other Store, si *inventory.StockItem, order shared.OrderID, item shared.OrderItemID) map[string]func(context.Context) (int, error) {
	ids := []shared.StockItemID{si.ID()}
	return map[string]func(ctx context.Context) (int, error){
		"StockItem": func(ctx context.Context) (int, error) {
			_, err := h.Repo.StockItem(ctx, other.Tenant, si.ID())
			if errors.Is(err, inventory.ErrStockItemNotFound) {
				return 0, nil
			}
			return 1, err
		},
		"StockItemOf": func(ctx context.Context) (int, error) {
			_, err := h.Repo.StockItemOf(ctx, other.Tenant, si.Item(), si.Key())
			if errors.Is(err, inventory.ErrStockItemNotFound) {
				return 0, nil
			}
			return 1, err
		},
		"StockItems": func(ctx context.Context) (int, error) {
			got, err := h.Repo.StockItems(ctx, other.Tenant)
			return len(got), err
		},
		"StockItemsByID": func(ctx context.Context) (int, error) {
			got, err := h.Repo.StockItemsByID(ctx, other.Tenant, ids)
			return len(got), err
		},
		"Levels": func(ctx context.Context) (int, error) {
			got, err := h.Repo.Levels(ctx, other.Tenant, ids)
			return len(got), err
		},
		"LockLevels": func(ctx context.Context) (int, error) {
			got, err := h.Repo.LockLevels(ctx, other.Tenant, ids)
			return len(got), err
		},
		"Movements": func(ctx context.Context) (int, error) {
			page, err := h.Repo.Movements(ctx, other.Tenant, si.ID(), shared.PageRequest{})
			return len(page.Items), err
		},
		"ActiveReservationsOfOrder": func(ctx context.Context) (int, error) {
			got, err := h.Repo.ActiveReservationsOfOrder(ctx, other.Tenant, order)
			return len(got), err
		},
		"ActiveReservationsOfItems": func(ctx context.Context) (int, error) {
			got, err := h.Repo.ActiveReservationsOfItems(ctx, other.Tenant, []shared.OrderItemID{item})
			return len(got), err
		},
	}
}

func otherStoreWritesNothing(t *testing.T, h RepositoryHarness) {
	mine, other := h.NewStore(t), h.NewStore(t)
	si := h.stockItem(t, mine)
	h.entry(t, mine, si.ID(), 5, epoch)
	r := h.reserve(t, mine, si.ID(), h.NewOrder(t, mine.Tenant), shared.OrderItemID(h.NewID()), 2)
	mv, err := inventory.NewEntry(h.spec(other, si.ID(), epoch), 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := h.try(other.Scope(), func(ctx context.Context) error {
		return h.Repo.InsertMovements(ctx, other.Tenant, []inventory.Movement{mv})
	}); err == nil {
		t.Error("another store wrote a movement to this store's stock item")
	}
	stale := h.stored(t, mine, si.ID())
	if err := h.try(other.Scope(), func(ctx context.Context) error { return h.Repo.UpdateStockItem(ctx, stale) }); err == nil {
		t.Error("another store updated this store's stock item")
	}
	if err := r.Release(epoch); err != nil {
		t.Fatal(err)
	}
	if err := h.try(other.Scope(), func(ctx context.Context) error { return h.Repo.UpdateReservation(ctx, r) }); err == nil {
		t.Error("another store closed this store's reservation")
	}
	if l := h.level(t, mine, si.ID()); l != (inventory.Level{OnHand: 5, Reserved: 2}) {
		t.Errorf("the store's level changed to %+v", l)
	}
}

func otherTenantNamedRefused(t *testing.T, h RepositoryHarness) {
	mine, other := h.NewStore(t), h.NewStore(t)
	si, mv, rsv := h.sample(t, mine)
	for _, m := range h.methods(mine.Tenant, si, mv, rsv) {
		if err := h.try(other.Scope(), m.run); err == nil {
			t.Errorf("%s: a scope of another store named this store's tenant and was answered", m.name)
		}
	}
}

func storePageScopeRefused(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItem(t, s)
	h.entry(t, s, si.ID(), 1, epoch)
	sample, mv, rsv := h.sample(t, s)
	// A store page scope: the tenant is set, no staff user (ADR 0024).
	page := appshared.Scope{TenantID: s.Tenant}
	for _, m := range h.methods(s.Tenant, sample, mv, rsv) {
		if err := h.try(page, m.run); err == nil {
			t.Errorf("%s: a scope with no staff user was answered", m.name)
		}
	}
	if l := h.level(t, s, si.ID()); l.OnHand != 1 {
		t.Errorf("level = %+v: a scope with no staff user wrote", l)
	}
}

func needsATransaction(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	sample, mv, rsv := h.sample(t, s)
	ctx := appshared.WithScope(context.Background(), s.Scope())
	for _, m := range h.methods(s.Tenant, sample, mv, rsv) {
		if err := m.run(ctx); !errors.Is(err, appshared.ErrNoTransaction) {
			t.Errorf("%s outside a transaction = %v, want ErrNoTransaction", m.name, err)
		}
	}
}

func staffNamesOfTheStore(t *testing.T, h RepositoryHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	stranger := shared.UserID(h.NewID())
	h.in(t, a, func(ctx context.Context) error {
		got, err := h.Repo.StaffNames(ctx, a.Tenant, []shared.UserID{a.User, b.User, stranger})
		if err != nil {
			return err
		}
		if len(got) != 1 || got[a.User] != "Ana Souza" {
			t.Errorf("StaffNames = %v, want only the store's own member, Ana Souza", got)
		}
		if none, err := h.Repo.StaffNames(ctx, a.Tenant, nil); err != nil || len(none) != 0 {
			t.Errorf("StaffNames of none = %v, %v", none, err)
		}
		return nil
	})
}
