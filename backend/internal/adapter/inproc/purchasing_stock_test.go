package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// forPurchasing is app/inventory's ForPurchasing with fixed answers.
type forPurchasing struct {
	item     appinventory.PurchasingItem
	received appinventory.ReceiveInput
	err      error
}

func (f *forPurchasing) Item(context.Context, shared.StockItemID) (appinventory.PurchasingItem, error) {
	return f.item, f.err
}

func (f *forPurchasing) Suggest(context.Context, shared.StockItemID) (int, error) { return 4, f.err }

func (f *forPurchasing) Accepts(context.Context, shared.ItemID, []shared.ChoiceID) (bool, error) {
	return true, f.err
}

func (f *forPurchasing) Receive(_ context.Context, in appinventory.ReceiveInput) (shared.StockItemID, error) {
	f.received = in
	return shared.StockItemID{7}, f.err
}

func TestPurchasingStock_TranslatesTheItemAndTheReceipt(t *testing.T) {
	t.Parallel()
	src := &forPurchasing{item: appinventory.PurchasingItem{
		ID: shared.StockItemID{1}, CatalogItem: shared.ItemID{2}, Name: "Capacete", Supplier: shared.SupplierID{3}, SupplierName: "Couros",
		Choices: []appinventory.ChoiceView{{Option: shared.OptionID{4}, Choice: shared.ChoiceID{5}, Name: "Tamanho", Label: "M"}},
	}}
	port := inproc.NewPurchasingStock(src)

	got, err := port.Item(t.Context(), shared.StockItemID{1})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != (shared.StockItemID{1}) || got.CatalogItem != (shared.ItemID{2}) || got.Name != "Capacete" || got.Supplier != (shared.SupplierID{3}) ||
		got.SupplierName != "Couros" || len(got.Choices) != 1 {
		t.Fatalf("item = %+v", got)
	}
	if c := got.Choices[0]; c.Option != (shared.OptionID{4}) || c.ChoiceID != (shared.ChoiceID{5}) || c.Name != "Tamanho" || c.Label != "M" {
		t.Errorf("choice = %+v, want the option and choice ids kept", c)
	}
	if n, err := port.Suggest(t.Context(), shared.StockItemID{1}); err != nil || n != 4 {
		t.Errorf("Suggest = %d, %v", n, err)
	}
	if ok, err := port.Accepts(t.Context(), shared.ItemID{2}, nil); err != nil || !ok {
		t.Errorf("Accepts = %v, %v", ok, err)
	}
	id, err := port.Receive(t.Context(), apppurchasing.StockReceipt{CatalogItem: shared.ItemID{2}, Choices: []shared.ChoiceID{{5}}, Quantity: 3, Ref: "C-0012"})
	if err != nil || id != (shared.StockItemID{7}) {
		t.Fatalf("Receive = %v, %v", id, err)
	}
	if r := src.received; r.CatalogItem != (shared.ItemID{2}) || r.Quantity != 3 || r.Ref != "C-0012" || len(r.Choices) != 1 {
		t.Errorf("receipt = %+v", r)
	}

	src.err = appinventory.ErrStockDisabled
	if _, err := port.Item(t.Context(), shared.StockItemID{1}); !errors.Is(err, appinventory.ErrStockDisabled) {
		t.Errorf("Item with Estoque off: err = %v", err)
	}
	if _, err := port.Suggest(t.Context(), shared.StockItemID{1}); !errors.Is(err, appinventory.ErrStockDisabled) {
		t.Errorf("Suggest: err = %v", err)
	}
	if _, err := port.Accepts(t.Context(), shared.ItemID{2}, nil); !errors.Is(err, appinventory.ErrStockDisabled) {
		t.Errorf("Accepts: err = %v", err)
	}
	if _, err := port.Receive(t.Context(), apppurchasing.StockReceipt{}); !errors.Is(err, appinventory.ErrStockDisabled) {
		t.Errorf("Receive: err = %v", err)
	}
}
