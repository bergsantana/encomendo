package inproc

import (
	"context"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StockReserver implements apporder.StockReserver on top of app/inventory's
// ForOrders (ADR 0032). It only translates: the caller's context, its
// principal and its transaction go through unchanged, so the order write
// that holds the stock commits or rolls back with it, and inventory
// authorizes order:write itself.
type StockReserver struct{ stock appinventory.ForOrders }

var _ apporder.StockReserver = (*StockReserver)(nil)

// NewStockReserver returns the adapter over stock.
func NewStockReserver(stock appinventory.ForOrders) *StockReserver {
	return &StockReserver{stock: stock}
}

// Available implements apporder.StockReserver.
func (a *StockReserver) Available(ctx context.Context, reqs []apporder.StockRequest) ([]bool, error) {
	return a.stock.Available(ctx, stockRequests(reqs))
}

// Hold implements apporder.StockReserver.
func (a *StockReserver) Hold(ctx context.Context, order shared.OrderID, holds []apporder.StockRequest) ([]bool, error) {
	return a.stock.Hold(ctx, order, stockRequests(holds))
}

// Consume implements apporder.StockReserver.
func (a *StockReserver) Consume(ctx context.Context, order shared.OrderID, items []shared.OrderItemID, ref string) error {
	return a.stock.Consume(ctx, order, items, ref)
}

// WriteOff implements apporder.StockReserver.
func (a *StockReserver) WriteOff(ctx context.Context, order shared.OrderID, item shared.OrderItemID, note, ref string) (bool, error) {
	return a.stock.WriteOff(ctx, order, item, note, ref)
}

// AvailableForStore implements apporder.StockReserver: the store page's yes
// or no, which app/inventory answers in a store page scope only.
func (a *StockReserver) AvailableForStore(ctx context.Context, reqs []apporder.StockRequest) ([]bool, error) {
	return a.stock.AvailableForStore(ctx, stockRequests(reqs))
}

func stockRequests(in []apporder.StockRequest) []appinventory.StockRequest {
	if in == nil {
		return nil
	}
	out := make([]appinventory.StockRequest, len(in))
	for i, r := range in {
		out[i] = appinventory.StockRequest{Item: r.Item, CatalogItem: r.CatalogItem, Choices: r.Choices, Quantity: r.Quantity}
	}
	return out
}
