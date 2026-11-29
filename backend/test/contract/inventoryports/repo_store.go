package inventoryports

import (
	"context"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// storeCases check StoreAvailable, the store page's one stock read
// (store_stock_available; ADR 0033): a yes or no in the page's own store,
// never a count.
var storeCases = []repoCase{
	{"available is on hand less active reservations, all of the quantity", storeAvailableLevels},
	{"no stock item, an item off the page or another store: no", storeAvailableNo},
	{"a quantity out of 1 to 99, or a scope that is not a store page, fails", storeAvailableRefusals},
}

func (s Store) page() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, Store: true} }

func (h RepositoryHarness) available(s appshared.Scope, item shared.ItemID, key inventory.ChoiceKey, quantity int) (bool, error) {
	var ok bool
	err := h.try(s, func(ctx context.Context) error {
		var err error
		ok, err = h.Repo.StoreAvailable(ctx, item, key, quantity)
		return err
	})
	return ok, err
}

// stocked stores a stock item of a new catalog item on the store page,
// with 5 on hand and 2 reserved.
func (h RepositoryHarness) stocked(t *testing.T, s Store) *inventory.StockItem {
	t.Helper()
	item := h.NewCatalogItem(t, s.Tenant)
	h.OnStore(t, s.Tenant, item)
	si := h.stockItemOf(t, s, item)
	h.entry(t, s, si.ID(), 5, epoch)
	h.reserve(t, s, si.ID(), h.NewOrder(t, s.Tenant), shared.OrderItemID(h.NewID()), 2)
	return si
}

func storeAvailableLevels(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stocked(t, s)
	for qty, want := range map[int]bool{1: true, 3: true, 4: false, 99: false} {
		if got, err := h.available(s.page(), si.Item(), si.Key(), qty); err != nil || got != want {
			t.Errorf("%d units: %v (%v), want %v", qty, got, err, want)
		}
	}
}

func storeAvailableNo(t *testing.T, h RepositoryHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	si := h.stocked(t, s)
	if got, err := h.available(s.page(), si.Item(), "outra-escolha", 1); err != nil || got {
		t.Errorf("a choice key with no stock item: %v (%v), want no", got, err)
	}
	if got, err := h.available(other.page(), si.Item(), si.Key(), 1); err != nil || got {
		t.Errorf("another store's page: %v (%v), want no", got, err)
	}
	h.OffStore(t, s.Tenant, si.Item())
	if got, err := h.available(s.page(), si.Item(), si.Key(), 1); err != nil || got {
		t.Errorf("an item off the page: %v (%v), want no", got, err)
	}
}

func storeAvailableRefusals(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stocked(t, s)
	for _, qty := range []int{0, 100} {
		if _, err := h.available(s.page(), si.Item(), si.Key(), qty); err == nil {
			t.Errorf("%d units: no error", qty)
		}
	}
	if _, err := h.available(s.Scope(), si.Item(), si.Key(), 1); err == nil {
		t.Error("a staff scope: no error")
	}
}
