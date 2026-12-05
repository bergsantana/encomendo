//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestMigration0046_BackfillIsIdempotent: 0046 gives every store made
// since 0045 its one subscription, trialing on Profissional mensal version
// 1 with no trial end, keeps the subscription a store already has, writes
// no audit entry and changes no fee or status (C26). It goes down, putting
// the 0045 functions back, and up again, where the backfill runs a second
// time and still leaves exactly one subscription per store.
func TestMigration0046_BackfillIsIdempotent(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 45); err != nil {
		t.Fatalf("up to 45: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	execSQL(t, db, `INSERT INTO tenants (id, slug, name, status, fee_basis_points) VALUES
		('01936d1e-8b5a-7c2e-9f3a-00000000a001', 'loja-com-assinatura', 'Loja', 'active', 70),
		('01936d1e-8b5a-7c2e-9f3a-00000000a002', 'loja-nova', 'Loja', 'active', 100),
		('01936d1e-8b5a-7c2e-9f3a-00000000a003', 'loja-suspensa', 'Loja', 'suspended', 42)`)
	execSQL(t, db, `INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version)
		VALUES ('01936d1e-8b5a-7c2e-9f3a-00000000a001', '01936d1e-8b5a-7c2e-9f3a-00000000b001', 'trialing', 'basico', 'yearly', 1)`)

	if _, err := provider.UpTo(ctx, 46); err != nil {
		t.Fatalf("up to 46: %v", err)
	}
	want := []string{
		"loja-com-assinatura active 70 01936d1e-8b5a-7c2e-9f3a-00000000b001 trialing basico yearly 1",
		"loja-nova active 100 new trialing profissional monthly 1",
		"loja-suspensa suspended 42 new trialing profissional monthly 1",
	}
	if got := subscriptionsByStore(t, db); !slices.Equal(got, want) {
		t.Errorf("after 0046 = %v,\nwant %v", got, want)
	}
	// The test's own insert at 45 is audited; the backfill's rows are not.
	if n := scalarInt(t, db, `SELECT count(*) FROM audit_log WHERE table_name = 'subscriptions'
		AND tenant_id <> '01936d1e-8b5a-7c2e-9f3a-00000000a001'`); n != 0 {
		t.Errorf("the backfill wrote %d audit entries, want none", n)
	}

	if _, err := provider.DownTo(ctx, 45); err != nil {
		t.Fatalf("down to 45: %v", err)
	}
	if n := scalarInt(t, db, `SELECT count(*) FROM pg_proc WHERE proname IN ('store_plan', 'asaas_billing_event')
		OR (proname IN ('store_takes_online', 'store_payment_settings', 'store_open_charge', 'store_add_charge_attempt')
			AND prosrc LIKE '%status%')`); n != 0 {
		t.Errorf("after the down, %d of 0046's function bodies are left", n)
	}
	if n := scalarInt(t, db, `SELECT count(*) FROM pg_policies WHERE (tablename IN ('tenants', 'orders') AND policyname = 'online_fn_read')
		OR (tablename = 'subscriptions' AND policyname IN ('store_fn_read', 'webhook_fn_read'))
		OR (tablename IN ('billing_payments', 'billing_events') AND policyname LIKE 'webhook_fn_%')`); n != 0 {
		t.Errorf("after the down, %d of 0046's policies are left", n)
	}
	if n := scalarInt(t, db, `SELECT count(*) FROM (VALUES
			('encomendo_online_fn', 'tenants', 'status', 'SELECT'), ('encomendo_online_fn', 'tenants', 'id', 'SELECT'),
			('encomendo_online_fn', 'orders', 'tenant_id', 'SELECT'), ('encomendo_online_fn', 'orders', 'client_account_id', 'SELECT'),
			('encomendo_store_fn', 'subscriptions', 'state', 'SELECT'), ('encomendo_store_fn', 'subscriptions', 'plan_key', 'SELECT'),
			('encomendo_store_fn', 'billing_plans', 'features', 'SELECT'),
			('encomendo_webhook_fn', 'subscriptions', 'asaas_customer_id', 'SELECT'),
			('encomendo_webhook_fn', 'billing_payments', 'asaas_payment_id', 'SELECT'),
			('encomendo_webhook_fn', 'billing_events', 'body', 'INSERT')) AS g(r, tbl, col, priv)
		WHERE has_column_privilege(r, tbl, col, priv)`); n != 0 {
		t.Errorf("after the down, %d of 0046's column grants are left", n)
	}
	execSQL(t, db, `INSERT INTO tenants (id, slug, name) VALUES ('01936d1e-8b5a-7c2e-9f3a-00000000a004', 'loja-depois', 'Loja')`)
	if _, err := provider.UpTo(ctx, 46); err != nil {
		t.Fatalf("up to 46 again: %v", err)
	}
	again := []string{want[0], "loja-depois active 100 new trialing profissional monthly 1", want[1], want[2]}
	if got := subscriptionsByStore(t, db); !slices.Equal(got, again) {
		t.Errorf("after 0046 again = %v,\nwant %v", got, again)
	}
	// Every store has exactly one subscription.
	if n := scalarInt(t, db, `SELECT count(*) FROM tenants t
		WHERE (SELECT count(*) FROM subscriptions s WHERE s.tenant_id = t.id) <> 1`); n != 0 {
		t.Errorf("%d stores without exactly one subscription", n)
	}
}

// subscriptionsByStore lists each store's status, fee and subscription, its
// id shown only when it is not a new one (ids ending in b0xx are the
// test's).
func subscriptionsByStore(t *testing.T, db *sql.DB) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT t.slug || ' ' || t.status || ' ' || t.fee_basis_points || ' ' ||
			CASE WHEN s.id::text LIKE '%0000b0__' THEN s.id::text ELSE 'new' END || ' ' || s.state || ' ' || s.plan_key || ' ' ||
			s.plan_cycle || ' ' || s.plan_version
			|| CASE WHEN s.trial_ends_on IS NULL AND s.next_action_at IS NULL THEN '' ELSE ' dated' END
		FROM tenants t JOIN subscriptions s ON s.tenant_id = t.id ORDER BY t.slug, s.id`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func execSQL(t *testing.T, db *sql.DB, stmt string) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), stmt); err != nil {
		t.Fatalf("%s: %v", stmt, err)
	}
}

func scalarInt(t *testing.T, db *sql.DB, query string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(t.Context(), query).Scan(&n); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return n
}
