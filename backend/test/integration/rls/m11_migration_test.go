//go:build integration

package rls_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// m11Rows writes, as the superuser, a row in every table and column 0030
// adds: a store with settings, a connection and a rule, an item and a kit
// with a package, a delivery order with a frete choice, a shipment and its
// event, and the new history and message kinds.
const m11Rows = `
	WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-frete', 'Loja') RETURNING id),
	ts AS (INSERT INTO tenant_settings (tenant_id, status_workflow_id, status_workflow_version)
		SELECT t.id, w.id, w.version FROM t, status_workflows w WHERE w.is_default RETURNING tenant_id),
	ss AS (INSERT INTO shipping_settings (tenant_id, declare_value) SELECT tenant_id, false FROM ts),
	sc AS (INSERT INTO shipping_connections (tenant_id, state, access_token_ciphertext, refresh_token_ciphertext,
			token_key_id, access_expires_at, refresh_expires_at, connected_by, connected_at)
		SELECT tenant_id, 'connected', gen_random_bytes(60), gen_random_bytes(60), 'k1', now(), now(), gen_random_uuid(), now()
		FROM ts),
	sr AS (INSERT INTO shipping_rules (tenant_id, id, position, label, region, price_cents, days)
		SELECT tenant_id, gen_random_uuid(), 0, 'Entrega local', 'all', 2500, 3 FROM ts),
	it AS (INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days, package_weight_g,
			package_height_cm, package_width_cm, package_length_cm)
		SELECT tenant_id, gen_random_uuid(), 'Banco', 'to_order', 100000, 'BRL', 15, 3000, 20, 30, 40 FROM ts),
	c AS (INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		SELECT tenant_id, gen_random_uuid(), 'Ana', '5592991234567' FROM ts RETURNING tenant_id, id),
	o AS (INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version, status_key,
			delivery_date, assembly_days, safety_margin_days, deposit_percent, currency, subtotal_cents, freight_cents,
			handover, delivery_address_id, delivery_address, tracking_token_hash, shipping_source, shipping_service,
			shipping_service_name, shipping_price_cents, shipping_days, shipping_postal_code, shipping_quoted_at,
			shipping_lines_key, carrier_posted_at)
		SELECT c.tenant_id, gen_random_uuid(), 1, c.id, w.id, w.version,
			(SELECT key FROM workflow_statuses s WHERE s.workflow_id = w.id AND s.workflow_version = w.version
				AND s.position = 1), current_date + 20, 3, 2, 50, 'BRL', 100000, 2500, 'delivery', gen_random_uuid(),
			'{"cep": "69057000"}', gen_random_bytes(32), 'table', gen_random_uuid()::text, 'Entrega local', 2500, 3,
			'69057000', now(), repeat('a', 64), now()
		FROM c, status_workflows w WHERE w.is_default RETURNING tenant_id, id),
	sh AS (INSERT INTO shipments (tenant_id, id, order_id, kind, state, carrier, tracking_code, created_by)
		SELECT tenant_id, gen_random_uuid(), id, 'typed', 'posted', 'correios', 'AA123456789BR', gen_random_uuid()
		FROM o RETURNING tenant_id, id),
	se AS (INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source)
		SELECT tenant_id, gen_random_uuid(), id, 'posted', now(), 'poll' FROM sh),
	h AS (INSERT INTO order_status_history (tenant_id, id, order_id, kind, at, detail)
		SELECT tenant_id, gen_random_uuid(), id, 'carrier_posted', now(), '{}' FROM o),
	m AS (INSERT INTO order_messages (tenant_id, id, order_id, kind, to_phone, text, url, at)
		SELECT tenant_id, gen_random_uuid(), id, 'shipped', '5592991234567', 'Seu pedido foi enviado',
			'https://wa.me/5592991234567', now() FROM o)
	SELECT 1`

// TestMigration0030_UpDownUp: 0030 goes down with a row in every table and
// column it adds (and the new history and message kinds), leaves nothing of
// itself behind, and comes up again, as CI runs it.
func TestMigration0030_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 30); err != nil {
		t.Fatalf("up to 30: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, m11Rows); err != nil {
		t.Fatalf("write the shipping rows: %v", err)
	}
	if _, err := provider.DownTo(ctx, 29); err != nil {
		t.Fatalf("down to 29 with shipping rows written: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
			AND (column_name LIKE 'package\_%' OR column_name LIKE 'shipping\_%' OR column_name = 'carrier_posted_at'
				OR (table_name = 'supplier_orders' AND column_name IN ('carrier', 'carrier_name', 'tracking_code'))))
		+ (SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name IN
			('shipping_settings', 'shipping_connections', 'shipping_rules', 'shipments', 'shipment_events',
			 'client_order_shipments'))
		+ (SELECT count(*) FROM pg_proc WHERE proname IN ('cep_uf', 'store_shipping_source', 'store_shipping_choice_ok',
			'melhor_envio_webhook_event'))
		+ (SELECT count(*) FROM order_status_history WHERE kind = 'carrier_posted')
		+ (SELECT count(*) FROM order_messages WHERE kind = 'shipped')`).Scan(&left); err != nil || left != 0 {
		t.Errorf("objects and rows of 0030 left after down = %d (err %v), want 0", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
