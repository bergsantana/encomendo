package inproc

import (
	"context"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PurchasingStock implements apppurchasing.Stock on top of app/inventory's
// ForPurchasing (ADR 0032). It only translates: every permission and every
// rule, Estoque off included, is the inventory context's, and the caller's
// context (its principal, scope and transaction) goes through unchanged, so a
// restock line and its receipt movement commit together.
type PurchasingStock struct{ stock appinventory.ForPurchasing }

var _ apppurchasing.Stock = (*PurchasingStock)(nil)

// NewPurchasingStock returns the adapter over stock.
func NewPurchasingStock(stock appinventory.ForPurchasing) *PurchasingStock {
	return &PurchasingStock{stock: stock}
}

// Item implements apppurchasing.Stock.
func (a *PurchasingStock) Item(ctx context.Context, id shared.StockItemID) (apppurchasing.StockItem, error) {
	v, err := a.stock.Item(ctx, id)
	if err != nil {
		return apppurchasing.StockItem{}, err
	}
	out := apppurchasing.StockItem{
		ID: v.ID, CatalogItem: v.CatalogItem, Name: v.Name, Supplier: v.Supplier, SupplierName: v.SupplierName,
		Choices: make([]purchasing.Choice, len(v.Choices)),
	}
	for i, c := range v.Choices {
		out.Choices[i] = purchasing.Choice{Option: c.Option, ChoiceID: c.Choice, Name: c.Name, Label: c.Label}
	}
	return out, nil
}

// Suggest implements apppurchasing.Stock.
func (a *PurchasingStock) Suggest(ctx context.Context, id shared.StockItemID) (int, error) {
	return a.stock.Suggest(ctx, id)
}

// Accepts implements apppurchasing.Stock.
func (a *PurchasingStock) Accepts(ctx context.Context, item shared.ItemID, choices []shared.ChoiceID) (bool, error) {
	return a.stock.Accepts(ctx, item, choices)
}

// Receive implements apppurchasing.Stock.
func (a *PurchasingStock) Receive(ctx context.Context, in apppurchasing.StockReceipt) (shared.StockItemID, error) {
	return a.stock.Receive(ctx, appinventory.ReceiveInput{
		CatalogItem: in.CatalogItem, Choices: in.Choices, Quantity: in.Quantity, Ref: in.Ref,
	})
}
