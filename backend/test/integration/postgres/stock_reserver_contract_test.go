//go:build integration

package postgres_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	inventoryfake "github.com/bergsantana/encomendo/backend/internal/app/inventory/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/stockports"
)

// stockCatalog is the catalog app/inventory reads in this test: the items
// the harness seeded in Postgres, with the options that split their stock.
// The catalog is not what the suite tests, so it is a map: Stock gives an
// item the splitting option its choices belong to when it first stocks
// them.
type stockCatalog struct {
	mu    sync.Mutex
	items map[shared.ItemID]appinventory.CatalogItem
}

var _ appinventory.Catalog = (*stockCatalog)(nil)

func (c *stockCatalog) Items(_ context.Context, ids []shared.ItemID) (map[shared.ItemID]appinventory.CatalogItem, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[shared.ItemID]appinventory.CatalogItem{}
	for _, id := range ids {
		if it, ok := c.items[id]; ok {
			out[id] = it
		}
	}
	return out, nil
}

// splitBy makes the item split its stock by one option with these choices.
func (c *stockCatalog) splitBy(item shared.ItemID, choices []shared.ChoiceID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.items[item]
	opt := appinventory.CatalogOption{ID: shared.OptionID(orderedID()), Name: "Tamanho", SplitsStock: true}
	for i, ch := range choices {
		opt.Choices = append(opt.Choices, appinventory.CatalogChoice{ID: ch, Label: string(rune('M' + i))})
	}
	it.Options = []appinventory.CatalogOption{opt}
	c.items[item] = it
}

// The StockReserver contract, the same suite the fake passes in
// test/contract, over the real chain: the inproc adapter, app/inventory and
// the Postgres repository, as encomendo_app under RLS.
func TestStockReserver_Contract(t *testing.T) {
	w := newOrderWorld(t)
	cat := &stockCatalog{items: map[shared.ItemID]appinventory.CatalogItem{}}
	clock, ids := system.NewClock(), system.NewIDs()
	svc, err := appinventory.NewService(appinventory.Deps{
		Repo: postgres.NewInventory(), Catalog: cat, Store: inventoryfake.NewStore(time.UTC, clock),
		Idempotency: postgres.NewIdempotency(), Tx: w.tx, Clock: clock, IDs: ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	reserver := inproc.NewStockReserver(svc)
	stockports.Run(t, func(*testing.T) stockports.Harness {
		return stockports.Harness{
			Reserver: reserver, Tx: w.tx,
			Context: func(t *testing.T) context.Context {
				tenant, user := w.store(t)
				by, err := shared.NewBackofficePrincipal(user, tenant, shared.RoleOwner)
				if err != nil {
					t.Fatal(err)
				}
				return authz.WithPrincipal(context.Background(), by)
			},
			NewItem: func(t *testing.T, ctx context.Context) shared.ItemID {
				tenant := appshared.ScopeFrom(ctx).TenantID
				id := seedStockCatalogItem(t, w, tenant)
				cat.mu.Lock()
				cat.items[id] = appinventory.CatalogItem{ID: id, Name: "Item " + id.String(), Mode: catalog.ModeStock}
				cat.mu.Unlock()
				return id
			},
			Stock: func(t *testing.T, ctx context.Context, item shared.ItemID, choices []shared.ChoiceID, units int) {
				if len(choices) > 0 {
					cat.splitBy(item, choices)
				}
				key := appshared.IdempotencyKey{Key: "stock-" + orderedID().String()}
				if _, err := svc.Entry(ctx, appinventory.EntryInput{Item: item, Choices: choices, Quantity: units, Idempotency: key}); err != nil {
					t.Fatalf("stock %d units: %v", units, err)
				}
			},
			NewOrderItem: func(t *testing.T, ctx context.Context, n int) (shared.OrderID, []shared.OrderItemID) {
				return w.order(t, appshared.ScopeFrom(ctx).TenantID, catalog.ModeStock, n)
			},
			NewChoice: func() shared.ChoiceID { return shared.ChoiceID(orderedID()) },
		}
	})
}
