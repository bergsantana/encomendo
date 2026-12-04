//go:build integration

package postgres_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// shippedRows writes, as the superuser, a store on the default preset and
// one delivery order of it at status_key, made on the default's current
// version: what a store had before 0033 when run at 32, or after it at 33.
const shippedRows = `
	WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), $1, 'Loja') RETURNING id),
	ts AS (INSERT INTO tenant_settings (tenant_id, status_workflow_id, status_workflow_version)
		SELECT t.id, w.id, w.version FROM t, status_workflows w WHERE w.is_default RETURNING tenant_id),
	c AS (INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		SELECT tenant_id, gen_random_uuid(), 'Ana', '5592991234567' FROM ts RETURNING tenant_id, id),
	o AS (INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version, status_key,
		delivery_date, assembly_days, safety_margin_days, deposit_percent, currency, subtotal_cents, freight_cents,
		handover, delivery_address_id, delivery_address, tracking_token_hash)
	SELECT c.tenant_id, gen_random_uuid(), 1, c.id, w.id, w.version, $2, current_date + 20, 3, 2, 50, 'BRL', 100000, 0,
		'delivery', gen_random_uuid(), '{"cep": "69057000"}', gen_random_bytes(32)
	FROM c, status_workflows w WHERE w.is_default RETURNING tenant_id, id)
	INSERT INTO order_status_history (tenant_id, id, order_id, kind, at, detail)
	SELECT tenant_id, gen_random_uuid(), id, $3, now(), '{}' FROM o`

// TestMigration0033_UpDownUp: 0033 publishes version 2 of each preset with
// "Enviado", moves the stores to it and leaves their orders on version 1;
// it goes down with a shipped order and a carrier_delivered entry written,
// putting both back where version 1 holds them, and comes up again, as CI
// runs it.
func TestMigration0033_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 32); err != nil {
		t.Fatalf("up to 32: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, shippedRows, "loja-antes", "ready", "created"); err != nil {
		t.Fatalf("write a store and an order at 32: %v", err)
	}
	if _, err := provider.UpTo(ctx, 33); err != nil {
		t.Fatalf("up to 33: %v", err)
	}
	var settings, orderVersion, defaultVersion, shippedStatuses int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT s.status_workflow_version FROM tenant_settings s JOIN tenants t ON t.id = s.tenant_id WHERE t.slug = 'loja-antes'),
		(SELECT o.workflow_version FROM orders o JOIN tenants t ON t.id = o.tenant_id WHERE t.slug = 'loja-antes'),
		(SELECT version FROM status_workflows WHERE is_default),
		(SELECT count(*) FROM workflow_statuses WHERE phase = 'shipped' AND key = 'shipped' AND label = 'Enviado'
			AND client_label = 'Enviado' AND workflow_version = 2)`).Scan(&settings, &orderVersion, &defaultVersion, &shippedStatuses); err != nil {
		t.Fatal(err)
	}
	if settings != 2 || orderVersion != 1 || defaultVersion != 2 || shippedStatuses != 4 {
		t.Errorf("after 0033: store on v%d, its order on v%d, default v%d, %d Enviado statuses; want 2, 1, 2 and 4",
			settings, orderVersion, defaultVersion, shippedStatuses)
	}
	// The move to version 2 switched RLS and the audit off for one statement
	// only: both are back on.
	var forced bool
	var trigger string
	if err := db.QueryRowContext(ctx, `SELECT c.relforcerowsecurity, t.tgenabled FROM pg_class c
		JOIN pg_trigger t ON t.tgrelid = c.oid AND t.tgname = 'tenant_settings_audit'
		WHERE c.relname = 'tenant_settings'`).Scan(&forced, &trigger); err != nil || !forced || trigger != "O" {
		t.Errorf("tenant_settings after 0033: FORCE %v, audit trigger %q (%v); want FORCE and enabled", forced, trigger, err)
	}
	var storeReads bool
	if err := db.QueryRowContext(ctx, `SELECT has_column_privilege('encomendo_store_fn', 'orders', 'shipping_source', 'SELECT')
		AND NOT has_column_privilege('encomendo_store_fn', 'orders', 'shipping_price_cents', 'SELECT')
		AND NOT has_column_privilege('encomendo_store_fn', 'orders', 'carrier_delivered_at', 'SELECT')`).Scan(&storeReads); err != nil || !storeReads {
		t.Errorf("encomendo_store_fn reads shipping_source and nothing more of the frete: %v (%v)", storeReads, err)
	}
	var audited int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE table_name = 'tenant_settings' AND action = 'update'`).Scan(&audited); err != nil || audited != 0 {
		t.Errorf("the move to version 2 left %d audit entries (%v), want none", audited, err)
	}

	// A store made after 0033 ships an order and notes a delivery.
	if _, err := db.ExecContext(ctx, shippedRows, "loja-depois", "shipped", "carrier_delivered"); err != nil {
		t.Fatalf("write a shipped order at 33: %v", err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE orders SET carrier_delivered_at = now()
		WHERE tenant_id = (SELECT id FROM tenants WHERE slug = 'loja-depois')`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 32); err != nil {
		t.Fatalf("down to 32 with a shipped order written: %v", err)
	}
	var left int
	var status string
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM status_workflows WHERE version = 2)
		+ (SELECT count(*) FROM tenant_settings WHERE status_workflow_version = 2)
		+ (SELECT count(*) FROM orders WHERE workflow_version = 2)
		+ (SELECT count(*) FROM order_status_history WHERE kind = 'carrier_delivered')
		+ (SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
			AND column_name IN ('carrier_delivered_at', 'ships_by_carrier'))
		+ (SELECT count(*) FROM status_workflows WHERE is_default AND version <> 1),
		(SELECT o.status_key FROM orders o JOIN tenants t ON t.id = o.tenant_id WHERE t.slug = 'loja-depois')`).Scan(&left, &status); err != nil {
		t.Fatal(err)
	}
	if left != 0 || status != "ready" {
		t.Errorf("after down: %d rows or columns of 0033 left, the shipped order in %q; want none and ready", left, status)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
	var disabled int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pg_trigger t JOIN pg_class c ON c.oid = t.tgrelid
		WHERE c.relname IN ('orders', 'tenant_settings') AND NOT t.tgisinternal AND t.tgenabled <> 'O'`).Scan(&disabled); err != nil || disabled != 0 {
		t.Errorf("%d triggers of orders or tenant_settings left disabled after down and up (%v)", disabled, err)
	}
}
