//go:build integration

package postgres_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestMigration0029_ExistingStoresStillAskForASinal: the optional sinal
// (ADR 0039, section 9) arrives on, for an existing store and an existing
// item, so nothing changes for them; the down migration takes the columns
// and the payment tables away again with an account and a Cobrança written.
func TestMigration0029_ExistingStoresStillAskForASinal(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 28); err != nil {
		t.Fatalf("up to 28: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	var tenant string
	if err := db.QueryRowContext(ctx, `
		WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-sinal', 'Loja') RETURNING id),
		s AS (INSERT INTO tenant_settings (tenant_id, status_workflow_id, status_workflow_version)
			SELECT t.id, w.id, w.version FROM t, status_workflows w WHERE w.is_default RETURNING tenant_id)
		INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days)
		SELECT tenant_id, gen_random_uuid(), 'Banco de couro', 'to_order', 120000, 'BRL', 15 FROM s
		RETURNING tenant_id`).Scan(&tenant); err != nil {
		t.Fatalf("seed a store and an item: %v", err)
	}

	if _, err := provider.UpTo(ctx, 29); err != nil {
		t.Fatalf("up to 29: %v", err)
	}
	var store, item bool
	if err := db.QueryRowContext(ctx, `SELECT (SELECT asks_deposit FROM tenant_settings WHERE tenant_id = $1),
		(SELECT asks_deposit FROM items WHERE tenant_id = $1)`, tenant).Scan(&store, &item); err != nil {
		t.Fatal(err)
	}
	if !store || !item {
		t.Errorf("after 0029: store asks %v, item asks %v; want both true", store, item)
	}

	if _, err := db.ExecContext(ctx, `INSERT INTO payment_accounts (tenant_id, id, webhook_token_hash, account_ref,
		installment_cost, terms_version, terms_accepted_by, terms_accepted_at)
		VALUES ($1, gen_random_uuid(), gen_random_bytes(32), 'ref-0123456789abcdefghijkl', 'store', '2026-12-02',
			gen_random_uuid(), now())`, tenant); err != nil {
		t.Fatalf("write an account: %v", err)
	}
	if _, err := provider.DownTo(ctx, 28); err != nil {
		t.Fatalf("down to 28 with an account written: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM information_schema.columns WHERE column_name IN ('asks_deposit', 'charge_attempt_id',
			'card_cost_cents', 'refunded_cents') AND table_name IN ('tenant_settings', 'items', 'payments'))
		+ (SELECT count(*) FROM information_schema.tables WHERE table_name IN ('payment_accounts', 'charges',
			'charge_attempts', 'charge_events'))`).Scan(&left); err != nil || left != 0 {
		t.Errorf("columns and tables of 0029 left after down = %d (err %v), want 0", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
