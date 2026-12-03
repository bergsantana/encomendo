package catalog_test

import (
	"errors"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// "Pede sinal" (ADR 0039 section 9): a new item asks unless told not to; a
// replace that leaves the switch out keeps it; only catalog:write changes
// it.
func TestItem_AsksDeposit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if it := h.createItem(t, inHouseInput("Banco", 10_000, 3)); !it.AsksDeposit {
		t.Errorf("a new item left out = %+v, want it to ask", it)
	}
	in := inHouseInput("Capa", 5_000, 2)
	in.AsksDeposit = ptr(false)
	it := h.createItem(t, in)
	if it.AsksDeposit {
		t.Fatalf("an item made without a sinal = %+v", it)
	}
	in.AsksDeposit = nil
	if got := h.replaceItem(h.admin(t), t, it.ID, 1, in); got.AsksDeposit {
		t.Errorf("a replace that leaves it out turned it on: %+v", got)
	}
	in.AsksDeposit = ptr(true)
	if got := h.replaceItem(h.admin(t), t, it.ID, 2, in); !got.AsksDeposit {
		t.Errorf("a replace that turns it on: %+v", got)
	}
	in.AsksDeposit = ptr(false)
	_, err := h.svc.ReplaceItem(h.staff(t), appcatalog.ReplaceItemInput{ID: it.ID, Item: in, Version: 3})
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Funcionário turning it off: %v, want ErrForbidden", err)
	}
}

// depositFixture is a published item that asks for no sinal, a published
// one that asks, and a published kit of the first whose item may be
// swapped for the second.
func (h *harness) depositFixture(t *testing.T) (noSinal, sinal appcatalog.ItemView, kit appcatalog.KitView) {
	t.Helper()
	in := inHouseInput("Banco", 10_000, 3)
	in.AsksDeposit, in.Published = ptr(false), true
	noSinal = h.createItem(t, in)
	in = inHouseInput("Banco alto", 15_000, 5)
	in.Published = true
	sinal = h.createItem(t, in)
	k := kitOf("Kit Banco", 9_000, catalog.KitItem{Item: noSinal.ID, Quantity: 1, Swappable: true, Alternatives: []shared.ItemID{sinal.ID}})
	k.Published = true
	return noSinal, sinal, h.createKit(t, k)
}

// A line asks for a sinal by its item's "Pede sinal", a kit line when any
// item it holds after the swaps asks (ADR 0039, choice B), for staff and on
// the store page alike.
func TestOrderLines_AsksDeposit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	noSinal, sinal, kit := h.depositFixture(t)
	reqs := []appcatalog.OrderLineRequest{
		{Item: noSinal.ID, Quantity: 1},
		{Item: sinal.ID, Quantity: 1},
		{Kit: kit.ID},
		{Kit: kit.ID, Swaps: []catalog.Swap{{Item: noSinal.ID, With: sinal.ID}}},
	}
	want := []bool{false, true, false, true}
	staff, err := h.svc.OrderLines(h.staff(t), reqs)
	if err != nil {
		t.Fatal(err)
	}
	store, err := h.svc.StoreLines(h.storeScope(h.store1), reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, w := range want {
		if staff[i].AsksDeposit != w || store[i].AsksDeposit != w {
			t.Errorf("line %d asks: staff %v, store page %v; want %v", i, staff[i].AsksDeposit, store[i].AsksDeposit, w)
		}
	}
}

// A kit's view says whether it asks for a sinal: it does when any item it
// holds does, and has no switch of its own (ADR 0039, choice B).
func TestKitView_AsksDepositIsDerivedFromItsItems(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	noSinal, sinal, kit := h.depositFixture(t)
	if kit.AsksDeposit {
		t.Error("a kit of one item that asks for no sinal asks for one")
	}
	both := kitOf("Kit dois bancos", 20_000,
		catalog.KitItem{Item: noSinal.ID, Quantity: 1}, catalog.KitItem{Item: sinal.ID, Quantity: 1})
	created := h.createKit(t, both)
	if !created.AsksDeposit {
		t.Error("a kit with one item that asks does not ask")
	}
	got, err := h.svc.GetKit(h.viewer(t), created.ID)
	if err != nil || !got.AsksDeposit {
		t.Errorf("GetKit = %+v, %v; want a kit that asks", got.AsksDeposit, err)
	}
}
