package catalog_test

import (
	"errors"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestStockFacts_ItemsOptionsAndMainSupplier(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	in := h.suppliedInput("Capacete")
	in.SourcingMode = catalog.ModeStock
	in.Options = []appcatalog.OptionInput{
		{Name: "Tamanho", Required: true, SplitsStock: true, Choices: []appcatalog.ChoiceInput{{Label: "P"}, {Label: "M"}}},
	}
	item := h.createItem(t, in)
	unknown := shared.ItemID(h.ids.NewID())

	// Every role reads the facts, the viewer too.
	facts, err := h.svc.StockFacts(h.viewer(t), []shared.ItemID{unknown, item.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 {
		t.Fatalf("%d facts, want 1: the unknown id is left out", len(facts))
	}
	f := facts[0]
	if f.ID != item.ID || f.Name != "Capacete" || f.SourcingMode != catalog.ModeStock || f.Archived {
		t.Errorf("fact = %+v", f)
	}
	if len(f.Options) != 1 || !f.Options[0].SplitsStock || len(f.Options[0].Choices) != 2 {
		t.Errorf("options = %+v, want Tamanho splitting the stock with two choices", f.Options)
	}
	if f.MainSupplier != h.couros || f.MainSupplierName != "Couros Paulista" {
		t.Errorf("main supplier = %v %q, want Couros Paulista", f.MainSupplier, f.MainSupplierName)
	}
}

func TestStockFacts_InHouseItemHasNoSupplier(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	item := h.createItem(t, inHouseInput("Assento", 20_000, 4))

	facts, err := h.svc.StockFacts(h.staff(t), []shared.ItemID{item.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 || !facts[0].MainSupplier.IsZero() || facts[0].MainSupplierName != "" {
		t.Errorf("facts = %+v, want no supplier", facts)
	}
}

func TestStockFacts_RefusesWithoutACaller(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	_, err := h.svc.StockFacts(h.storePage(h.store1), nil)
	if !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("err = %v, want unauthenticated", err)
	}
}
