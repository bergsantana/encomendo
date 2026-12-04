//go:build integration

package postgres_test

import (
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// feeRows writes, as the superuser, a store with a posting fee and a delivery
// order whose Melhor Envio frete carries one: a row in every column 0031 adds.
const feeRows = `
	WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-taxa', 'Loja') RETURNING id),
	ts AS (INSERT INTO tenant_settings (tenant_id, status_workflow_id, status_workflow_version)
		SELECT t.id, w.id, w.version FROM t, status_workflows w WHERE w.is_default RETURNING tenant_id),
	ss AS (INSERT INTO shipping_settings (tenant_id, posting_fee_basis_points, posting_fee_fixed_cents)
		SELECT tenant_id, 1000, 200 FROM ts),
	c AS (INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		SELECT tenant_id, gen_random_uuid(), 'Ana', '5592991234567' FROM ts RETURNING tenant_id, id)
	INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version, status_key,
		delivery_date, assembly_days, safety_margin_days, deposit_percent, currency, subtotal_cents, freight_cents,
		handover, delivery_address_id, delivery_address, tracking_token_hash, shipping_source, shipping_service,
		shipping_carrier, shipping_carrier_name, shipping_service_name, shipping_price_cents, shipping_days,
		shipping_postal_code, shipping_quoted_at, shipping_lines_key, shipping_fee_cents)
	SELECT c.tenant_id, gen_random_uuid(), 1, c.id, w.id, w.version,
		(SELECT key FROM workflow_statuses s WHERE s.workflow_id = w.id AND s.workflow_version = w.version
			AND s.position = 1), current_date + 20, 3, 2, 50, 'BRL', 100000, 2939, 'delivery', gen_random_uuid(),
		'{"cep": "69057000"}', gen_random_bytes(32), 'melhor_envio', '2', 'correios', 'Correios', 'SEDEX', 2939, 3,
		'69057000', now(), repeat('a', 64), 449
	FROM c, status_workflows w WHERE w.is_default`

// TestMigration0031_UpDownUp: 0031 goes down with a fee written in both
// tables, leaves none of its columns behind and puts store_shipping_source
// back as 0030 made it, and comes up again, as CI runs it.
func TestMigration0031_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 31); err != nil {
		t.Fatalf("up to 31: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, feeRows); err != nil {
		t.Fatalf("write the fee rows: %v", err)
	}
	result := func() string {
		t.Helper()
		var r string
		if err := db.QueryRowContext(ctx, `SELECT pg_get_function_result('store_shipping_source'::regproc)`).Scan(&r); err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := result(); !strings.Contains(r, "posting_fee_basis_points") || !strings.Contains(r, "posting_fee_fixed_cents") {
		t.Errorf("store_shipping_source after 0031 returns %s", r)
	}
	if _, err := provider.DownTo(ctx, 30); err != nil {
		t.Fatalf("down to 30 with a fee written: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
		AND column_name IN ('posting_fee_basis_points', 'posting_fee_fixed_cents', 'shipping_fee_cents')`).Scan(&left); err != nil || left != 0 {
		t.Errorf("columns of 0031 left after down = %d (err %v), want 0", left, err)
	}
	if r := result(); strings.Contains(r, "posting_fee") {
		t.Errorf("store_shipping_source after down returns %s, want 0030's columns", r)
	}
	var owner string
	var definer bool
	if err := db.QueryRowContext(ctx, `SELECT pg_get_userbyid(proowner), prosecdef FROM pg_proc
		WHERE proname = 'store_shipping_source'`).Scan(&owner, &definer); err != nil || owner != "encomendo_store_fn" || !definer {
		t.Errorf("store_shipping_source after down: owner %s, definer %v (err %v)", owner, definer, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// TestMigration0031_StoreShippingSourceKeepsItsGuards: the function made
// again by 0031 is still encomendo_store_fn's, a security definer with a
// fixed search_path, and runs only for encomendo_app, never for PUBLIC.
func TestMigration0031_StoreShippingSourceKeepsItsGuards(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var owner, config string
	var definer, public, app bool
	if err := db.QueryRowContext(t.Context(), `SELECT pg_get_userbyid(p.proowner), p.prosecdef, array_to_string(p.proconfig, ','),
			has_function_privilege('public', p.oid, 'EXECUTE'), has_function_privilege('encomendo_app', p.oid, 'EXECUTE')
		FROM pg_proc p WHERE p.proname = 'store_shipping_source'`).Scan(&owner, &definer, &config, &public, &app); err != nil {
		t.Fatal(err)
	}
	if owner != "encomendo_store_fn" || !definer || config != "search_path=pg_catalog, public, pg_temp" || public || !app {
		t.Errorf("store_shipping_source: owner %s, definer %v, config %q, PUBLIC may run %v, app may run %v", owner, definer, config, public, app)
	}
}
