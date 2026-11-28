//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/purchasingports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// seedStockItem inserts, past RLS, a stock item of tenant: a catalog item
// bought from supplier as its main supplier at cost cents (BRL) when cost is
// not nil, and the stock item itself, which has no choice split.
func seedRestockItem(t testing.TB, s *pgtest.Seeder, tenant shared.TenantID, supplier shared.SupplierID, cost *int64) purchasingports.StockSeed {
	t.Helper()
	catalog, stock := pgtest.NewID(), pgtest.NewID()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := s.DB().ExecContext(t.Context(), query, args...); err != nil {
			t.Fatalf("seed stock item: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days)
		VALUES ($1, $2, 'Dobradiça', 'stock', 5000, 'BRL', 3)`, tenant.String(), catalog.String())
	exec(`INSERT INTO supplier_items (tenant_id, item_id, supplier_id, role, lead_days, cost_cents, currency)
		VALUES ($1, $2, $3, 'main', 3, $4, 'BRL')`, tenant.String(), catalog.String(), supplier.String(), cost)
	exec(`INSERT INTO stock_items (tenant_id, id, catalog_item_id, choice_key) VALUES ($1, $2, $3, '')`,
		tenant.String(), stock.String(), catalog.String())
	return purchasingports.StockSeed{Item: shared.StockItemID(stock), Catalog: shared.ItemID(catalog)}
}

// TestPurchaseLines_SentRestockQuantityIsFrozen: once a restock line is on a
// pedido de compra, what the supplier was asked for never changes. The
// repository refuses to write it, and the trigger of 0017 refuses even a
// statement that skips the repository (here as the superuser, which triggers
// bind too).
func TestPurchaseLines_SentRestockQuantityIsFrozen(t *testing.T) {
	tx := postgres.NewTxManager(openApp(t))
	s := env.Seeder(t)
	repo := postgres.NewPurchasing()
	user := seedNamedUser(t, s, "Ana Souza")
	tenant := s.Tenant(user)
	supplier := s.Supplier(tenant)
	stock := seedRestockItem(t, s, tenant, supplier, nil)
	ctx := appshared.WithScope(t.Context(), appshared.Scope{TenantID: tenant, UserID: user})
	by, err := shared.NewBackofficePrincipal(user, tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	line, err := purchasing.NewRestockLine(purchasing.RestockSpec{
		ID: shared.PurchaseLineID(pgtest.NewID()), Supplier: supplier,
		Item: purchasing.Item{StockItem: stock.Item, CatalogItem: stock.Catalog, Name: "Dobradiça", Quantity: 5},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := repo.InsertRestockLine(ctx, tenant, line); err != nil {
			return err
		}
		n, err := repo.NextNumber(ctx, tenant)
		if err != nil {
			return err
		}
		so, err := purchasing.Send(purchasing.SendSpec{
			Tenant: tenant, ID: shared.SupplierOrderID(pgtest.NewID()), Number: n, Supplier: supplier,
			SupplierName: "Fornecedor", SupplierPhone: "5511987654321", By: by,
			Now:   time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC),
			Lines: []purchasing.LineSpec{{ID: line.ID(), Item: line.Item(), Pending: true}},
		})
		if err != nil {
			return err
		}
		return repo.InsertSupplierOrder(ctx, so, "texto", "https://wa.me/5511987654321")
	})
	if err != nil {
		t.Fatalf("send the restock line: %v", err)
	}

	more, err := purchasing.AddToPending(line, 1) // the line as a stale caller still holds it, pending
	if err != nil {
		t.Fatal(err)
	}
	err = tx.WithinTx(ctx, func(ctx context.Context) error { return repo.UpdateRestockLine(ctx, tenant, more) })
	if !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("the repository's update of a sent line: err = %v, want ErrLineClosed", err)
	}

	_, err = s.DB().ExecContext(t.Context(), `UPDATE purchase_lines SET quantity = 6 WHERE tenant_id = $1 AND id = $2`,
		tenant.String(), line.ID().String())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("a direct update of a sent line's quantity: err = %v, want check_violation 23514 from the trigger", err)
	}
}
