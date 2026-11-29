package clientarea

import (
	"context"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// UseCases is the driving port of Minhas encomendas. The HTTP layer calls it
// with a client account's scope (no tenant).
type UseCases interface {
	// Orders returns one page of the account's orders, from every store,
	// newest first.
	Orders(ctx context.Context, page shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error)
	// Order returns one of the account's orders. Any other, or one that
	// does not exist, is shared.ErrNotFound.
	Order(ctx context.Context, id shared.OrderID) (apporder.ClientOrderView, error)
}

// Orders is what Minhas encomendas asks of orders (apporder.ForClients).
type Orders interface {
	MyOrders(ctx context.Context, page shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error)
	MyOrder(ctx context.Context, id shared.OrderID) (apporder.ClientOrderView, error)
}
