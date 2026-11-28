package inventoryports

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var itemCases = []repoCase{
	{"a stock item round-trips, by id and by item and key", itemRoundTrip},
	{"StockItemOf matches the exact key only", itemOfIsExact},
	{"one stock item per catalog item and key, and per id", oneStockItemPerKey},
	{"UpdateStockItem stores the minimum and checks the version", updateChecksVersion},
	{"StockItems lists the store's by item and key", stockItemsInOrder},
	{"StockItemsByID gives the ones that exist, in the order asked, once", stockItemsByIDOrder},
	{"an unknown stock item is not found", unknownItemNotFound},
}

func itemRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	item := h.NewCatalogItem(t, s.Tenant)
	a, b := shared.ChoiceID(h.NewID()), shared.ChoiceID(h.NewID())
	si := h.stockItemOf(t, s, item, b, a) // given out of order, stored sorted
	got := h.stored(t, s, si.ID())
	sameRecord(t, "the stored stock item", got.Record(), si.Record())
	if got.Version() != 1 {
		t.Errorf("a new stock item has version %d, want 1", got.Version())
	}
	h.in(t, s, func(ctx context.Context) error {
		byKey, err := h.Repo.StockItemOf(ctx, s.Tenant, item, inventory.KeyOf([]shared.ChoiceID{a, b}))
		if err != nil {
			return err
		}
		sameRecord(t, "the stock item by key", byKey.Record(), si.Record())
		return nil
	})
}

func itemOfIsExact(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	item := h.NewCatalogItem(t, s.Tenant)
	m, azul := shared.ChoiceID(h.NewID()), shared.ChoiceID(h.NewID())
	h.stockItemOf(t, s, item, m, azul)
	for name, key := range map[string]inventory.ChoiceKey{
		"no choices": inventory.KeyOf(nil), "a subset": inventory.KeyOf([]shared.ChoiceID{m}),
		"other choices": inventory.KeyOf([]shared.ChoiceID{shared.ChoiceID(h.NewID())}),
	} {
		h.in(t, s, func(ctx context.Context) error {
			if _, err := h.Repo.StockItemOf(ctx, s.Tenant, item, key); !errors.Is(err, inventory.ErrStockItemNotFound) {
				t.Errorf("StockItemOf with %s = %v, want ErrStockItemNotFound", name, err)
			}
			return nil
		})
	}
	h.in(t, s, func(ctx context.Context) error {
		other := h.NewCatalogItem(t, s.Tenant)
		if _, err := h.Repo.StockItemOf(ctx, s.Tenant, other, inventory.KeyOf([]shared.ChoiceID{m, azul})); !errors.Is(err, inventory.ErrStockItemNotFound) {
			t.Errorf("StockItemOf of another catalog item = %v, want ErrStockItemNotFound", err)
		}
		return nil
	})
}

func oneStockItemPerKey(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	item := h.NewCatalogItem(t, s.Tenant)
	choice := shared.ChoiceID(h.NewID())
	first := h.stockItemOf(t, s, item, choice)
	again := h.newStockItem(t, s, item, choice)
	err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertStockItem(ctx, again) })
	if !errors.Is(err, appinventory.ErrStockItemTaken) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a second stock item of one item and key = %v, want ErrStockItemTaken (a conflict)", err)
	}
	// The same key on another catalog item, and another key on this one, are fine.
	h.stockItemOf(t, s, h.NewCatalogItem(t, s.Tenant), choice)
	h.stockItemOf(t, s, item)
	// A taken id is a conflict too.
	other := h.NewCatalogItem(t, s.Tenant)
	clash, err := inventory.NewStockItem(inventory.StockItemSpec{Tenant: s.Tenant, ID: first.ID(), Item: other})
	if err != nil {
		t.Fatal(err)
	}
	if err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertStockItem(ctx, clash) }); !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a taken id = %v, want a conflict", err)
	}
	h.in(t, s, func(ctx context.Context) error {
		all, err := h.Repo.StockItems(ctx, s.Tenant)
		if len(all) != 3 {
			t.Errorf("StockItems = %d, %v, want 3: the refused inserts stored nothing", len(all), err)
		}
		return nil
	})
}

func updateChecksVersion(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	si := h.stockItemOf(t, s, h.NewCatalogItem(t, s.Tenant))
	read := h.stored(t, s, si.ID())
	if err := read.SetMinimum(ptr(4)); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateStockItem(ctx, read) })
	after := h.stored(t, s, si.ID())
	if after.Version() != 2 || after.Minimum() == nil || *after.Minimum() != 4 {
		t.Fatalf("after the update: version %d, minimum %v, want 2 and 4", after.Version(), after.Minimum())
	}
	// A copy read before the update is stale.
	err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateStockItem(ctx, read) })
	if !errors.Is(err, shared.ErrVersionConflict) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a stale update = %v, want a version conflict", err)
	}
	if err := after.SetMinimum(nil); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateStockItem(ctx, after) })
	if got := h.stored(t, s, si.ID()); got.Minimum() != nil || got.Version() != 3 {
		t.Errorf("after clearing: minimum %v, version %d, want none and 3", got.Minimum(), got.Version())
	}
	ghost := h.newStockItem(t, s, h.NewCatalogItem(t, s.Tenant))
	if err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateStockItem(ctx, ghost) }); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("updating an unknown stock item = %v, want ErrStockItemNotFound", err)
	}
}

func stockItemsInOrder(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a, b := h.NewCatalogItem(t, s.Tenant), h.NewCatalogItem(t, s.Tenant)
	c1, c2 := shared.ChoiceID(h.NewID()), shared.ChoiceID(h.NewID())
	var want []*inventory.StockItem
	for _, it := range []shared.ItemID{b, a} {
		for _, ch := range [][]shared.ChoiceID{{c2}, nil, {c1}} {
			want = append(want, h.stockItemOf(t, s, it, ch...))
		}
	}
	slices.SortFunc(want, func(x, y *inventory.StockItem) int {
		return cmp.Or(strings.Compare(x.Item().String(), y.Item().String()), strings.Compare(string(x.Key()), string(y.Key())))
	})
	h.in(t, s, func(ctx context.Context) error {
		got, err := h.Repo.StockItems(ctx, s.Tenant)
		if err != nil || len(got) != len(want) {
			t.Fatalf("StockItems = %d, %v, want %d", len(got), err, len(want))
		}
		for i := range want {
			if got[i].ID() != want[i].ID() {
				t.Errorf("StockItems[%d] = %s, want %s: ordered by item id, then key", i, got[i].ID(), want[i].ID())
			}
		}
		return nil
	})
}

func stockItemsByIDOrder(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	a, c := h.stockItem(t, s), h.stockItem(t, s)
	h.stockItem(t, s) // one the call does not ask for
	ghost := shared.StockItemID(h.NewID())
	h.in(t, s, func(ctx context.Context) error {
		got, err := h.Repo.StockItemsByID(ctx, s.Tenant, []shared.StockItemID{c.ID(), ghost, a.ID(), c.ID()})
		if err != nil || len(got) != 2 || got[0].ID() != c.ID() || got[1].ID() != a.ID() {
			t.Errorf("StockItemsByID = %v, %v, want c then a, each once, the unknown left out", got, err)
		}
		if none, err := h.Repo.StockItemsByID(ctx, s.Tenant, nil); err != nil || len(none) != 0 {
			t.Errorf("StockItemsByID of none = %v, %v", none, err)
		}
		return nil
	})
}

func unknownItemNotFound(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	h.in(t, s, func(ctx context.Context) error {
		if _, err := h.Repo.StockItem(ctx, s.Tenant, shared.StockItemID(h.NewID())); !errors.Is(err, inventory.ErrStockItemNotFound) || !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("StockItem of an unknown id = %v, want ErrStockItemNotFound (a not found)", err)
		}
		return nil
	})
}
