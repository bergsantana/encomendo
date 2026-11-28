//go:build integration

package postgres_test

import (
	"sync"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/productionports"
)

// itemsPerOrder is how many in-house items each seeded order has: more than
// any case of the suite asks one order for.
const itemsPerOrder = 12

// freeItems hands out the items of the orders the harness seeded, each once:
// a job's order item must belong to its order (0018), and an order cannot
// take a new item after it is stored.
type freeItems struct {
	mu   sync.Mutex
	free map[shared.OrderID][]shared.OrderItemID
}

func (f *freeItems) add(order shared.OrderID, items []shared.OrderItemID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.free[order] = items
}

func (f *freeItems) take(t *testing.T, order shared.OrderID) shared.OrderItemID {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	items := f.free[order]
	if len(items) == 0 {
		t.Fatalf("order %s has no item left to give", order)
	}
	f.free[order] = items[1:]
	return items[0]
}

// The production port contract, the same suite the fake passes in
// test/contract, as encomendo_app.
func TestProductionRepository_Contract(t *testing.T) {
	w := newOrderWorld(t)
	items := &freeItems{free: map[shared.OrderID][]shared.OrderItemID{}}
	repo := postgres.NewProduction()
	productionports.RunRepositoryContract(t, func(*testing.T) productionports.RepositoryHarness {
		return productionports.RepositoryHarness{
			Repo: repo, Tx: w.tx, NewID: orderedID,
			NewStore: func(t *testing.T) productionports.Store {
				tenant, user := w.store(t)
				return productionports.Store{Tenant: tenant, User: user}
			},
			NewOrder: func(t *testing.T, tenant shared.TenantID) shared.OrderID {
				id, its := w.order(t, tenant, catalog.ModeInHouse, itemsPerOrder)
				items.add(id, its)
				return id
			},
			NewItem: func(t *testing.T, _ shared.TenantID, order shared.OrderID) shared.OrderItemID {
				return items.take(t, order)
			},
		}
	})
}
