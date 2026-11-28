package inventory_test

import (
	"testing"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestStock_ListsWithQuantitiesAndFilters(t *testing.T) {
	w := newWorld(t)
	capM := w.entry(w.capacete, 5, w.m)
	capG := w.entry(w.capacete, 1, w.g)
	luva := w.entry(w.luva, 2)
	three := 3
	if _, err := w.svc.SetMinimum(w.ctx(w.owner), appinventory.MinimumInput{ID: capG.ID, Minimum: &three, Version: capG.Version}); err != nil {
		t.Fatal(err)
	}
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.capacete, 2, w.m))

	got, err := w.svc.Stock(w.ctx(w.viewer), appinventory.StockFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 3 || len(got.Revise) != 0 {
		t.Fatalf("stock = %+v, want three items and none to revise", got)
	}
	if got.Items[0].ID != capG.ID || got.Items[1].ID != capM.ID || got.Items[2].ID != luva.ID {
		t.Errorf("order = %s, %s, %s; want Capacete G, Capacete M, Luva (by name, then choices)", got.Items[0].Choices, got.Items[1].Choices, got.Items[2].Name)
	}
	m := got.Items[1]
	if m.OnHand != 5 || m.Reserved != 2 || m.Available != 3 || m.Low {
		t.Errorf("Capacete M = %+v, want 5 on hand, 2 reserved, 3 available", m)
	}
	if g := got.Items[0]; !g.Low || g.Minimum == nil || *g.Minimum != 3 {
		t.Errorf("Capacete G = %+v, want low against a minimum of 3", g)
	}
	low, _ := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{LowOnly: true})
	if len(low.Items) != 1 || low.Items[0].ID != capG.ID {
		t.Errorf("LowOnly = %+v, want Capacete G", low.Items)
	}
	named, _ := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{Query: "  LUV "})
	if len(named.Items) != 1 || named.Items[0].ID != luva.ID {
		t.Errorf("Query = %+v, want the luva", named.Items)
	}
}

func TestStock_ReviseWhenFlagsChanged(t *testing.T) {
	w := newWorld(t)
	capM := w.entry(w.capacete, 5, w.m)
	luva := w.entry(w.luva, 2)
	cam := w.entry(w.camiseta, 1, w.m, w.azul)
	fine := w.entry(w.camiseta, 1, w.g, w.verde)

	reasons := func() map[shared.StockItemID]appinventory.ReviseReason {
		t.Helper()
		v, err := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[shared.StockItemID]appinventory.ReviseReason{}
		for _, r := range v.Revise {
			out[r.ID] = r.Reason
		}
		return out
	}
	if got := reasons(); len(got) != 0 {
		t.Fatalf("before any change: %v", got)
	}

	// Catálogo: Capacete's Tamanho stops splitting the stock, its engraving starts.
	changed := w.capacete
	changed.Options = []appinventory.CatalogOption{
		{ID: w.tamanho, Name: "Tamanho", Choices: w.capacete.Options[0].Choices},
		{ID: w.capacete.Options[1].ID, Name: "Gravação", SplitsStock: true, Choices: w.capacete.Options[1].Choices},
	}
	w.catalog.Put(changed)
	// The Luva is archived; the Camiseta's Cor option is dropped.
	archived := w.luva
	archived.Archived = true
	w.catalog.Put(archived)
	camiseta := w.camiseta
	camiseta.Options = camiseta.Options[:1]
	w.catalog.Put(camiseta)

	want := map[shared.StockItemID]appinventory.ReviseReason{
		capM.ID: appinventory.ReviseOptionsChanged, luva.ID: appinventory.ReviseArchived, cam.ID: appinventory.ReviseOptionsChanged,
		fine.ID: appinventory.ReviseOptionsChanged,
	}
	got := reasons()
	for id, reason := range want {
		if got[id] != reason {
			t.Errorf("stock item %s: reason = %q, want %q", id, got[id], reason)
		}
	}
	v, _ := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{})
	if len(v.Items) != 0 || len(v.Revise) != 4 {
		t.Errorf("stock = %d fine, %d to revise, want 0 and 4", len(v.Items), len(v.Revise))
	}

	// Archived and no longer of origin Estoque: the origin wins.
	archived.Mode = catalog.ModeToOrder
	w.catalog.Put(archived)
	if got := reasons()[luva.ID]; got != appinventory.ReviseNotStockItem {
		t.Errorf("an archived item that left Estoque = %q, want not_stock_item", got)
	}
	// Put back as it was, Capacete fits again.
	w.catalog.Put(w.capacete)
	if got := reasons(); got[capM.ID] != "" {
		t.Errorf("Capacete is back as it was, but shows %q", got[capM.ID])
	}
	// A catalog item the store no longer has is not of origin Estoque either.
	w.catalog.Remove(w.capacete.ID)
	if got := reasons(); got[capM.ID] != appinventory.ReviseNotStockItem {
		t.Errorf("a catalog item that is gone = %q, want not_stock_item", got[capM.ID])
	}

	// Revise o estoque: an item to revise can still be adjusted, to zero.
	w.catalog.Put(archived)
	revised := w.view(luva.ID)
	zero, err := w.svc.Adjust(w.ctx(w.owner), appinventory.AdjustInput{ID: luva.ID, NewOnHand: 0, Reason: inventory.ReasonCorrection, Version: revised.Version})
	if err != nil || zero.OnHand != 0 {
		t.Errorf("Adjust of an item to revise = %+v, %v", zero, err)
	}
}

func TestToday_LowStock(t *testing.T) {
	w := newWorld(t)
	setMin := func(s appinventory.StockItemView, n int) appinventory.StockItemView {
		t.Helper()
		v, err := w.svc.SetMinimum(w.ctx(w.owner), appinventory.MinimumInput{ID: s.ID, Minimum: &n, Version: s.Version})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	atMin := setMin(w.entry(w.luva, 3), 3)             // at the minimum: not low
	below := setMin(w.entry(w.capacete, 4, w.m), 6)    // 4 < 6
	reserved := setMin(w.entry(w.capacete, 5, w.g), 4) // 5 on hand but 3 reserved: 2 < 4
	noMin := w.entry(w.capacete, 1, w.p)
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.capacete, 3, w.g))
	// An archived item with a low count cannot be restocked, so it is left out.
	gone := w.entry(w.camiseta, 1, w.g, w.verde)
	setMin(gone, 9)
	archived := w.camiseta
	archived.Archived = true
	w.catalog.Put(archived)

	got, err := w.svc.Today(w.ctx(w.admin))
	if err != nil {
		t.Fatal(err)
	}
	if got.Date.String() != "2026-12-01" {
		t.Errorf("date = %s, want the store's day", got.Date)
	}
	if len(got.LowStock) != 2 || got.LowStock[0].ID != reserved.ID || got.LowStock[1].ID != below.ID {
		t.Fatalf("low stock = %+v, want Capacete G (2 available) then Capacete M (4)", got.LowStock)
	}
	if got.LowStock[0].Suggested != 2 || got.LowStock[1].Suggested != 2 {
		t.Errorf("suggested = %d and %d, want the minimum less what is available", got.LowStock[0].Suggested, got.LowStock[1].Suggested)
	}
	for _, id := range []shared.StockItemID{atMin.ID, noMin.ID, gone.ID} {
		for _, l := range got.LowStock {
			if l.ID == id {
				t.Errorf("stock item %s shows as low", id)
			}
		}
	}
}

func TestToday_NothingLow(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.Today(w.ctx(w.owner))
	if err != nil || got.LowStock == nil || len(got.LowStock) != 0 {
		t.Errorf("Today = %+v, %v, want an empty list that encodes as []", got, err)
	}
}
