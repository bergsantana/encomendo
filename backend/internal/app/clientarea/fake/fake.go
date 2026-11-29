// Package fake holds an in-memory fake of the port of internal/app/clientarea,
// for use case tests: Orders shows each client account only the orders
// linked to it, newest first, with the authorization of the real one.
package fake

import (
	"context"
	"fmt"
	"sync"

	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var _ clientarea.Orders = (*Orders)(nil)

// Orders is apporder.ForClients over orders linked to accounts.
type Orders struct {
	mu    sync.Mutex
	owner map[shared.OrderID]shared.ClientAccountID
	order []shared.OrderID // oldest first
	views map[shared.OrderID]apporder.ClientOrderView
	cards map[shared.OrderID]apporder.ClientOrderSummary
	// Reads counts the reads that got past the authorization.
	Reads int
}

// NewOrders returns a fake with no orders.
func NewOrders() *Orders {
	return &Orders{
		owner: map[shared.OrderID]shared.ClientAccountID{},
		views: map[shared.OrderID]apporder.ClientOrderView{},
		cards: map[shared.OrderID]apporder.ClientOrderSummary{},
	}
}

// Link adds an order to account's orders; later calls are newer.
func (o *Orders) Link(account shared.ClientAccountID, v apporder.ClientOrderView, card apporder.ClientOrderSummary) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.owner[v.ID] = account
	o.order = append(o.order, v.ID)
	o.views[v.ID] = v
	card.ID = v.ID
	o.cards[v.ID] = card
}

// MyOrders implements clientarea.Orders. The page request is ignored: a test
// that pages uses the real orders service.
func (o *Orders) MyOrders(ctx context.Context, _ shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error) {
	p, err := authz.RequireClient(ctx)
	if err != nil {
		return shared.Page[apporder.ClientOrderSummary]{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Reads++
	var out shared.Page[apporder.ClientOrderSummary]
	for i := len(o.order) - 1; i >= 0; i-- {
		if id := o.order[i]; o.owner[id] == p.ClientAccountID() {
			out.Items = append(out.Items, o.cards[id])
		}
	}
	return out, nil
}

// MyOrder implements clientarea.Orders.
func (o *Orders) MyOrder(ctx context.Context, id shared.OrderID) (apporder.ClientOrderView, error) {
	p, err := authz.RequireClient(ctx)
	if err != nil {
		return apporder.ClientOrderView{}, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.Reads++
	if owner, ok := o.owner[id]; !ok || owner != p.ClientAccountID() {
		return apporder.ClientOrderView{}, fmt.Errorf("fake: client order %s: %w", id, shared.ErrNotFound)
	}
	return o.views[id], nil
}
