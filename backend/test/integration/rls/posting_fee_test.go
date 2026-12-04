//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// readFee reads the posting fee store_shipping_source gives tenant's store
// page: one row, or none.
func readFee(t *testing.T, app *sql.DB, tenant shared.TenantID) (fees [][2]int64) {
	t.Helper()
	err := inScope(t, app, storeOf(tenant), func(ctx context.Context, tx *sql.Tx) error {
		r, err := tx.QueryContext(ctx, `SELECT posting_fee_basis_points, posting_fee_fixed_cents FROM store_shipping_source()`)
		if err != nil {
			return err
		}
		defer func() { _ = r.Close() }()
		for r.Next() {
			var f [2]int64
			if err := r.Scan(&f[0], &f[1]); err != nil {
				return err
			}
			fees = append(fees, f)
		}
		return r.Err()
	})
	if err != nil {
		t.Fatalf("store_shipping_source as %s's page: %v", tenant, err)
	}
	return fees
}

// TestStoreShippingSource_PostingFee: the store page reads its own store's
// "Remuneração por postagem" (0031, ADR 0040) and never another's; a store
// that saved no settings but connected gets zero. The function still refuses
// every scope but a store page (TestShippingFunctions_OnlyInTheirScope).
func TestStoreShippingSource_PostingFee(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	if _, err := db.ExecContext(t.Context(), `UPDATE shipping_settings SET posting_fee_basis_points = 1250,
		posting_fee_fixed_cents = 200 WHERE tenant_id = $1`, w.a.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE shipping_settings SET posting_fee_basis_points = 500,
		posting_fee_fixed_cents = 0 WHERE tenant_id = $1`, w.b.String()); err != nil {
		t.Fatal(err)
	}
	if a := readFee(t, app, w.a); len(a) != 1 || a[0] != [2]int64{1250, 200} {
		t.Errorf("store A's fee = %v, want 12,5%% + R$ 2,00", a)
	}
	if b := readFee(t, app, w.b); len(b) != 1 || b[0] != [2]int64{500, 0} {
		t.Errorf("store B's fee = %v, want its own 5%%", b)
	}
	if _, err := db.ExecContext(t.Context(), `DELETE FROM shipping_settings WHERE tenant_id = $1`, w.c.String()); err != nil {
		t.Fatal(err)
	}
	setConnection(t, w.c, "connected", 10*24*time.Hour, pgtest.RandomHash(), "kC")
	if c := readFee(t, app, w.c); len(c) != 1 || c[0] != [2]int64{0, 0} {
		t.Errorf("store C (no settings, connected) fee = %v, want zero", c)
	}
}

// TestOrders_PostingFeeIsNotInAClientView: the fee inside an order's frete
// is internal (rule 7): neither client view has the column, and the store
// function role cannot read it.
func TestOrders_PostingFeeIsNotInAClientView(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var n int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name IN ('client_orders', 'client_order_shipments')
		AND column_name LIKE '%fee%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("client view columns with a fee = %d (err %v), want 0", n, err)
	}
	var can bool
	if err := db.QueryRowContext(t.Context(),
		`SELECT has_column_privilege('encomendo_store_fn', 'orders', 'shipping_fee_cents', 'SELECT')`).Scan(&can); err != nil || can {
		t.Errorf("encomendo_store_fn may read orders.shipping_fee_cents: %v (err %v)", can, err)
	}
}
