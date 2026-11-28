//go:build integration

package postgres_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/inventoryports"
)

// seedStockCatalogItem inserts, as the superuser, a catalog item of origin
// Estoque in the store, which a stock item points at.
func seedStockCatalogItem(t testing.TB, w *orderWorld, tenant shared.TenantID) shared.ItemID {
	t.Helper()
	id := orderedID()
	_, err := w.seed.DB().ExecContext(t.Context(),
		`INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days)
		 VALUES ($1, $2, $3, 'stock', 10000, 'BRL', 0)`, tenant.String(), id.String(), "Item "+id.String())
	if err != nil {
		t.Fatalf("seed catalog item: %v", err)
	}
	return shared.ItemID(id)
}

// The inventory port contract, the same suite the fake passes in
// test/contract. It runs as encomendo_app against real rows, real RLS and
// the real column grants.
func TestInventoryRepository_Contract(t *testing.T) {
	w := newOrderWorld(t)
	repo := postgres.NewInventory()
	inventoryports.RunRepositoryContract(t, func(*testing.T) inventoryports.RepositoryHarness {
		return inventoryports.RepositoryHarness{
			Repo: repo, Tx: w.tx, NewID: orderedID,
			NewStore: func(t *testing.T) inventoryports.Store {
				tenant, user := w.store(t)
				return inventoryports.Store{Tenant: tenant, User: user}
			},
			NewCatalogItem: func(t *testing.T, tenant shared.TenantID) shared.ItemID {
				return seedStockCatalogItem(t, w, tenant)
			},
			NewOrder: func(t *testing.T, tenant shared.TenantID) shared.OrderID {
				id, _ := w.order(t, tenant, catalog.ModeStock, 1)
				return id
			},
		}
	})
}
