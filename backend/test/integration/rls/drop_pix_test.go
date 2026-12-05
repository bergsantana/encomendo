//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// 0044 (ADR 0048 choice L): the manual PIX key and "Pagar ao fazer o
// pedido" are gone from the schema, and client_orders, made again without
// the store's key, still lets a client read its own orders only.

// pixColumnsLeft counts, in db, the dropped columns and the client view's
// store_pix_* columns still there.
const pixColumnsLeft = `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
	AND ((table_name = 'storefronts' AND column_name IN ('pix_kind', 'pix_value', 'pix_receiver'))
		OR (table_name = 'tenant_settings' AND column_name = 'pays_at_checkout')
		OR (table_name = 'client_orders' AND column_name LIKE 'store_pix_%'))`

func TestDropPixKey_ColumnsAreGone(t *testing.T) {
	t.Parallel()
	var left int
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), pixColumnsLeft).Scan(&left); err != nil || left != 0 {
		t.Errorf("PIX key and pays_at_checkout columns left = %d (err %v), want 0", left, err)
	}
}

// TestClientOrders_After0044StillIsolatesClients: the view made again keeps
// its owner, its security barrier, its one grant and its row filter: a
// client reads its own orders from every store and none of another
// client's, a store page reads its own store's only, and a staff scope
// reads nothing.
func TestClientOrders_After0044StillIsolatesClients(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var owner, options string
	if err := db.QueryRowContext(t.Context(), `SELECT relowner::regrole::text, array_to_string(reloptions, ',')
		FROM pg_class WHERE relname = 'client_orders' AND relkind = 'v'`).Scan(&owner, &options); err != nil {
		t.Fatal(err)
	}
	if owner != "encomendo_store_fn" || options != "security_barrier=true" {
		t.Errorf("client_orders owned by %s with %q, want encomendo_store_fn with security_barrier=true", owner, options)
	}
	grants := tableNames(t, db, `SELECT grantee || ' ' || privilege_type FROM information_schema.role_table_grants
		WHERE table_name = 'client_orders' AND grantee <> 'encomendo_store_fn'`)
	if want := []string{"encomendo_app SELECT"}; !slices.Equal(grants, want) {
		t.Errorf("client_orders grants = %v, want %v", grants, want)
	}

	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, asClient(c.second), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT id::text FROM client_orders`)
		if err != nil {
			return err
		}
		if !slices.Equal(got, []string{c.secondOrder}) {
			t.Errorf("the second client reads %v, want its own order only (%s)", got, c.secondOrder)
		}
		n, err := count(ctx, tx, `SELECT count(*) FROM client_orders WHERE id = ANY($1::uuid[])`, "{"+c.firstOrders[0]+","+c.firstOrders[1]+"}")
		if err != nil || n != 0 {
			t.Errorf("the first client's orders as the second: %d rows (err %v), want 0", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inScope(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, `SELECT count(*) FROM client_orders`)
		if err != nil || n != 2 {
			t.Errorf("the first client: %d orders (err %v), want its 2, one per store", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inScope(t, app, storePage(c.w), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, `SELECT count(*) FROM client_orders WHERE tenant_id <> $1`, c.w.a.String())
		if err != nil || n != 0 {
			t.Errorf("store A's page reads %d orders of another store (err %v), want 0", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = inScope(t, app, storeA(c.w), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, `SELECT count(*) FROM client_orders`)
		if err != nil || n != 0 {
			t.Errorf("a staff scope reads %d rows of client_orders (err %v), want 0", n, err)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestMigration0044_UpDownUp: 0044 drops a stored PIX key and a stored
// "Pagar ao fazer o pedido"; going down adds the columns back empty, with
// their CHECKs and grants and the view as 0040 made it, so 0043's Down,
// which grants on pays_at_checkout, runs after it; then everything comes up
// again, as CI runs it.
func TestMigration0044_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 43); err != nil {
		t.Fatalf("up to 43: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	tenant := pgtest.NewID().String()
	if _, err := db.ExecContext(ctx, `WITH t AS (INSERT INTO tenants (id, slug, name) VALUES ($1, 'loja-pix', 'Loja') RETURNING id),
		f AS (INSERT INTO storefronts (tenant_id, pix_kind, pix_value, pix_receiver)
			SELECT id, 'email', 'loja@exemplo.com', 'Loja' FROM t)
		INSERT INTO tenant_settings (tenant_id, status_workflow_id, status_workflow_version, pays_at_checkout)
		SELECT t.id, w.id, w.version, true FROM t, status_workflows w WHERE w.is_default`, tenant); err != nil {
		t.Fatalf("write a PIX key and the option at 43: %v", err)
	}
	if _, err := provider.UpTo(ctx, 44); err != nil {
		t.Fatalf("up to 44: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, pixColumnsLeft).Scan(&left); err != nil || left != 0 {
		t.Errorf("after 0044: %d columns left (err %v), want 0", left, err)
	}
	if _, err := provider.DownTo(ctx, 43); err != nil {
		t.Fatalf("down to 43: %v", err)
	}
	var back string
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM information_schema.columns WHERE table_name = 'client_orders' AND column_name LIKE 'store_pix_%') || ' ' ||
		(SELECT count(*) FROM storefronts WHERE tenant_id = $1 AND pix_kind IS NULL AND pix_value IS NULL AND pix_receiver IS NULL) || ' ' ||
		(SELECT count(*) FROM tenant_settings WHERE tenant_id = $1 AND pays_at_checkout IS NULL) || ' ' ||
		(SELECT count(*) FROM pg_constraint WHERE conrelid = 'storefronts'::regclass AND conname IN ('storefronts_pix_kind_check',
			'storefronts_pix_value_check', 'storefronts_pix_receiver_check', 'storefronts_check2', 'storefronts_check3')) || ' ' ||
		has_column_privilege('encomendo_app', 'storefronts', 'pix_kind', 'UPDATE') || ' ' ||
		has_column_privilege('encomendo_store_fn', 'storefronts', 'pix_value', 'SELECT') || ' ' ||
		has_column_privilege('encomendo_app', 'tenant_settings', 'pays_at_checkout', 'UPDATE') || ' ' ||
		has_column_privilege('encomendo_store_fn', 'tenant_settings', 'pays_at_checkout', 'SELECT') || ' ' ||
		(SELECT relowner::regrole::text FROM pg_class WHERE relname = 'client_orders') || ' ' ||
		has_table_privilege('encomendo_app', 'client_orders', 'SELECT')`, tenant).Scan(&back); err != nil {
		t.Fatal(err)
	}
	if want := "3 1 1 5 true true true false encomendo_store_fn true"; back != want {
		t.Errorf("after down to 43: %q, want %q (the columns back empty, their CHECKs and 0043's grants, the view as 0040's)", back, want)
	}
	if _, err := db.ExecContext(ctx, `UPDATE storefronts SET pix_receiver = 'Loja' WHERE tenant_id = $1`, tenant); sqlState(err) != "23514" {
		t.Errorf("a receiver without a key at 43: err = %v, want 23514", err)
	}
	if _, err := provider.DownTo(ctx, 42); err != nil {
		t.Fatalf("down to 42, through 0043's grant on pays_at_checkout: %v", err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	if err := db.QueryRowContext(ctx, pixColumnsLeft).Scan(&left); err != nil || left != 0 {
		t.Errorf("up again: %d columns left (err %v), want 0", left, err)
	}
}
