package inventory_test

import (
	"context"
	"errors"
	"testing"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func receive(w *world, who shared.Principal, in appinventory.ReceiveInput) (shared.StockItemID, error) {
	return within(w, who, func(ctx context.Context) (shared.StockItemID, error) { return w.svc.Receive(ctx, in) })
}

func TestReceive_CreatesTheStockItem(t *testing.T) {
	w := newWorld(t)
	// A line of Capacete M with its engraving, received at the counter by a Funcionário.
	id, err := receive(w, w.staff, appinventory.ReceiveInput{CatalogItem: w.capacete.ID, Choices: []shared.ChoiceID{w.sim, w.m}, Quantity: 4, Ref: "C-0012"})
	if err != nil {
		t.Fatal(err)
	}
	s := w.view(id)
	if s.Name != "Capacete" || s.OnHand != 4 || len(s.Choices) != 1 || s.Choices[0].Label != "M" {
		t.Errorf("stock item = %+v, want 4 Capacete M: the engraving does not split the stock", s)
	}
	again, err := receive(w, w.admin, appinventory.ReceiveInput{CatalogItem: w.capacete.ID, Choices: []shared.ChoiceID{w.m}, Quantity: 2, Ref: "C-0013"})
	if err != nil || again != id {
		t.Fatalf("a second receipt = %v, %v, want the same stock item", again, err)
	}
	moves := w.movements(id)
	if m := moves[1]; m.Kind != inventory.MoveReceipt || m.Quantity != 4 || m.Ref != "C-0012" || m.By != w.staff.UserID() {
		t.Errorf("movement = %+v, want a receipt of 4 for C-0012 by the staff member", m)
	}
	if got := w.view(id); got.OnHand != 6 {
		t.Errorf("on hand = %d, want 6", got.OnHand)
	}
}

func TestReceive_Refusals(t *testing.T) {
	w := newWorld(t)
	archived := w.luva
	archived.ID, archived.Archived = shared.ItemID(w.id()), true
	w.catalog.Put(archived)
	tests := []struct {
		name  string
		in    appinventory.ReceiveInput
		check func(error) bool
	}{
		{"archived", appinventory.ReceiveInput{CatalogItem: archived.ID, Quantity: 1}, func(e error) bool { return errors.Is(e, inventory.ErrNotStockItem) }},
		{"choices do not fit", appinventory.ReceiveInput{CatalogItem: w.capacete.ID, Quantity: 1}, func(e error) bool { return errors.Is(e, inventory.ErrChoicesMismatch) }},
		{"unknown item", appinventory.ReceiveInput{CatalogItem: shared.ItemID(w.id()), Quantity: 1}, func(e error) bool { return errors.Is(e, shared.ErrNotFound) }},
		{"no units", appinventory.ReceiveInput{CatalogItem: w.luva.ID}, func(e error) bool { return isValidation(e, "quantity") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := receive(w, w.owner, tt.in); err == nil || !tt.check(err) {
				t.Errorf("Receive = %v", err)
			}
		})
	}
	if v, err := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{}); err != nil || len(v.Items)+len(v.Revise) != 0 {
		t.Errorf("stock after refused receipts = %+v, %v, want nothing", v, err)
	}
}

func TestAccepts(t *testing.T) {
	w := newWorld(t)
	archived, notStock := w.luva, w.luva
	archived.ID, archived.Archived = shared.ItemID(w.id()), true
	notStock.ID, notStock.Mode = shared.ItemID(w.id()), "in_house"
	w.catalog.Put(archived)
	w.catalog.Put(notStock)
	tests := []struct {
		name    string
		item    shared.ItemID
		choices []shared.ChoiceID
		want    bool
	}{
		{"an item of Estoque", w.luva.ID, nil, true},
		{"choices that split, and one that does not", w.capacete.ID, []shared.ChoiceID{w.g, w.sim}, true},
		{"a splitting choice missing", w.capacete.ID, []shared.ChoiceID{w.sim}, false},
		{"a choice of another item", w.capacete.ID, []shared.ChoiceID{w.m, w.azul}, false},
		{"archived", archived.ID, nil, false},
		{"no longer of origin Estoque", notStock.ID, nil, false},
		{"unknown item", shared.ItemID(w.id()), nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := within(w, w.owner, func(ctx context.Context) (bool, error) { return w.svc.Accepts(ctx, tt.item, tt.choices) })
			if err != nil || got != tt.want {
				t.Errorf("Accepts = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestItem_GivesTheFactsPurchasingSends(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.camiseta, 1, w.g, w.verde)
	got, err := within(w, w.admin, func(ctx context.Context) (appinventory.PurchasingItem, error) { return w.svc.Item(ctx, s.ID) })
	if err != nil {
		t.Fatal(err)
	}
	want := []appinventory.ChoiceView{{Name: "Tamanho", Label: "G"}, {Name: "Cor", Label: "Verde"}}
	if got.ID != s.ID || got.CatalogItem != w.camiseta.ID || got.Name != "Camiseta" || len(got.Choices) != 2 || got.Choices[0] != want[0] || got.Choices[1] != want[1] {
		t.Errorf("Item = %+v", got)
	}
	if got.Supplier != (shared.SupplierID{}) {
		t.Errorf("a camiseta with no main supplier answered %v", got.Supplier)
	}
	cap := w.entry(w.capacete, 1, w.p)
	got, err = within(w, w.admin, func(ctx context.Context) (appinventory.PurchasingItem, error) { return w.svc.Item(ctx, cap.ID) })
	if err != nil || got.Supplier != w.supplier || got.SupplierName != "Capacetes Sul" {
		t.Errorf("Item = %+v, %v, want the catalog's main supplier", got, err)
	}
	if _, err := within(w, w.admin, func(ctx context.Context) (appinventory.PurchasingItem, error) {
		return w.svc.Item(ctx, shared.StockItemID(w.id()))
	}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("Item of an unknown stock item = %v", err)
	}
}

func TestSuggest(t *testing.T) {
	w := newWorld(t)
	s := w.entry(w.luva, 2)
	suggest := func() int {
		t.Helper()
		n, err := within(w, w.admin, func(ctx context.Context) (int, error) { return w.svc.Suggest(ctx, s.ID) })
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := suggest(); got != 1 {
		t.Errorf("with no minimum Suggest = %d, want 1", got)
	}
	ten := 10
	v, err := w.svc.SetMinimum(w.ctx(w.owner), appinventory.MinimumInput{ID: s.ID, Minimum: &ten, Version: s.Version})
	if err != nil {
		t.Fatal(err)
	}
	if got := suggest(); got != 8 {
		t.Errorf("minimum 10, 2 on hand: Suggest = %d, want 8", got)
	}
	order, items := w.orderItems(1)
	w.hold(order, req(items[0], w.luva, 1))
	if got := suggest(); got != 9 {
		t.Errorf("minimum 10, 2 on hand, 1 reserved: Suggest = %d, want 9: the minimum less what is available", got)
	}
	two := 1
	if _, err := w.svc.SetMinimum(w.ctx(w.owner), appinventory.MinimumInput{ID: s.ID, Minimum: &two, Version: v.Version}); err != nil {
		t.Fatal(err)
	}
	if got := suggest(); got != 1 {
		t.Errorf("a minimum already met: Suggest = %d, want at least 1", got)
	}
	if _, err := within(w, w.admin, func(ctx context.Context) (int, error) {
		return w.svc.Suggest(ctx, shared.StockItemID(w.id()))
	}); !errors.Is(err, inventory.ErrStockItemNotFound) {
		t.Errorf("Suggest of an unknown stock item = %v", err)
	}
}
