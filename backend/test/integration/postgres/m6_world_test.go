//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"sync"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

var (
	lastIDMu sync.Mutex
	lastID   shared.ID
)

// orderedID returns a fresh id that sorts after every id this process made
// before it. The paging and listing cases of the stock and production
// contracts rely on ids sorting in the order they were made, which
// pgtest.NewID does not promise within one millisecond.
func orderedID() shared.ID {
	lastIDMu.Lock()
	defer lastIDMu.Unlock()
	id := pgtest.NewID()
	if bytes.Compare(id[:], lastID[:]) <= 0 {
		id = lastID
		// Count up in the random tail; it never reaches the variant bits in
		// a test run.
		for i := len(id) - 1; i >= 9; i-- {
			if id[i]++; id[i] != 0 {
				break
			}
		}
	}
	lastID = id
	return id
}

// orderWorld seeds what stock and production rows point at: stores with a
// staff member and orders written through the order repository.
type orderWorld struct {
	seed      *pgtest.Seeder
	tx        appshared.TxManager
	orders    *postgres.Orders
	wf        workflow.Workflow
	mu        sync.Mutex
	staff     map[shared.TenantID]shared.UserID
	customers map[shared.TenantID]shared.CustomerID
}

func newOrderWorld(t *testing.T) *orderWorld {
	t.Helper()
	tx := postgres.NewTxManager(openApp(t))
	return &orderWorld{
		seed: env.Seeder(t), tx: tx, orders: postgres.NewOrders(system.NewIDs(), pgtest.DocumentBox(t)), wf: defaultWorkflow(t, tx),
		staff: map[shared.TenantID]shared.UserID{}, customers: map[shared.TenantID]shared.CustomerID{},
	}
}

// store seeds a store with a staff member named "Ana Souza" and a customer.
func (w *orderWorld) store(t *testing.T) (shared.TenantID, shared.UserID) {
	t.Helper()
	user := seedNamedUser(t, w.seed, "Ana Souza")
	tenant := w.seed.Tenant(user)
	customer := seedCustomer(t, w.seed, tenant, "Cliente de teste")
	w.mu.Lock()
	defer w.mu.Unlock()
	w.staff[tenant], w.customers[tenant] = user, customer
	return tenant, user
}

// order stores an order of the store with n items of mode, and returns it
// with its items' ids.
func (w *orderWorld) order(t *testing.T, tenant shared.TenantID, mode catalog.SourcingMode, n int) (shared.OrderID, []shared.OrderItemID) {
	t.Helper()
	w.mu.Lock()
	user, customer := w.staff[tenant], w.customers[tenant]
	w.mu.Unlock()
	by, err := shared.NewBackofficePrincipal(user, tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	var o *order.Order
	scope := appshared.Scope{TenantID: tenant, UserID: user}
	err = w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
		number, err := w.orders.NextNumber(ctx, tenant)
		if err != nil {
			return err
		}
		b := testkit.NewOrder()
		for range n {
			b = b.WithItem(testkit.ItemOpts{Mode: mode, LeadDays: 5})
		}
		spec := b.Spec(t)
		spec.Tenant, spec.Customer, spec.Workflow, spec.Number = tenant, customer, w.wf, number
		spec.Tracking = shared.SecretHash(pgtest.RandomHash())
		spec.By = by
		if o, err = order.New(spec); err != nil {
			return err
		}
		return w.orders.Insert(ctx, o)
	})
	if err != nil {
		t.Fatalf("seed order: %v", err)
	}
	items := make([]shared.OrderItemID, 0, n)
	for _, it := range o.Items() {
		items = append(items, it.ID())
	}
	return o.ID(), items
}
