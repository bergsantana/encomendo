//go:build integration

package postgres_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestPriceOnRequest_Check: 0028_price_on_request keeps price_cents null
// exactly when the row is "Preço sob consulta" (ADR 0037), on items and on
// kits, whatever a writer sends. The round trip through the repositories is
// in the port contracts (catalog_contract_test.go).
func TestPriceOnRequest_Check(t *testing.T) {
	e := newCatalogEnv(t)
	db := e.seed.DB()
	ctx := t.Context()
	insertItem := func(price any, onRequest bool) error {
		_, err := db.ExecContext(ctx, `INSERT INTO items (tenant_id, id, name, sourcing_mode, production_days, price_cents, price_on_request, currency, ready_days)
			VALUES ($1, $2, 'Banco', 'in_house', 3, $3, $4, 'BRL', 3)`, e.tenant.String(), pgtest.NewID().String(), price, onRequest)
		return err
	}
	insertKit := func(price any, onRequest bool) error {
		_, err := db.ExecContext(ctx, `INSERT INTO kits (tenant_id, id, name, price_cents, price_on_request, currency)
			VALUES ($1, $2, 'Kit', $3, $4, 'BRL')`, e.tenant.String(), pgtest.NewID().String(), price, onRequest)
		return err
	}
	for _, c := range []struct {
		table      string
		insert     func(any, bool) error
		constraint string
	}{
		{"items", insertItem, "items_price_on_request"},
		{"kits", insertKit, "kits_price_on_request"},
	} {
		t.Run(c.table, func(t *testing.T) {
			if err := c.insert(nil, true); err != nil {
				t.Errorf("on request with no price: %v", err)
			}
			if err := c.insert(1000, false); err != nil {
				t.Errorf("a price and no flag: %v", err)
			}
			for name, bad := range map[string]struct {
				price     any
				onRequest bool
			}{
				"a price with the flag": {1000, true},
				"no price and no flag":  {nil, false},
			} {
				var pgErr *pgconn.PgError
				if err := c.insert(bad.price, bad.onRequest); !errors.As(err, &pgErr) || pgErr.ConstraintName != c.constraint {
					t.Errorf("%s: err = %v, want the %s check", name, err, c.constraint)
				}
			}
		})
	}
	// A row written before 0028 has a price and the default false.
	var onRequest bool
	if err := db.QueryRowContext(ctx, `SELECT column_default = 'false' AND is_nullable = 'NO' FROM information_schema.columns
		WHERE table_name = 'items' AND column_name = 'price_on_request'`).Scan(&onRequest); err != nil || !onRequest {
		t.Errorf("items.price_on_request is not NOT NULL DEFAULT false (%v)", err)
	}
}
