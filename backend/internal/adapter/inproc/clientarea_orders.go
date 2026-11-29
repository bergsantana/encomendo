package inproc

import (
	"context"

	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ClientAreaOrders implements clientarea.Orders over the order's ForClients,
// which authorizes a client account itself and reads the client read model
// only. Minhas encomendas takes each store's name, slug and logo from those
// views, so it needs no portal or tenancy port (ADR 0033).
type ClientAreaOrders struct{ orders apporder.ForClients }

var _ clientarea.Orders = (*ClientAreaOrders)(nil)

// NewClientAreaOrders returns the client area's order port; main passes the
// order service.
func NewClientAreaOrders(o apporder.ForClients) *ClientAreaOrders {
	return &ClientAreaOrders{orders: o}
}

// MyOrders returns one page of the account's orders, from every store.
func (c *ClientAreaOrders) MyOrders(ctx context.Context, page shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error) {
	return c.orders.MyOrders(ctx, page)
}

// MyOrder returns one of the account's orders.
func (c *ClientAreaOrders) MyOrder(ctx context.Context, id shared.OrderID) (apporder.ClientOrderView, error) {
	return c.orders.MyOrder(ctx, id)
}
