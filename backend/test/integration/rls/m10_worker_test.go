//go:build integration

package rls_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestPaymentTables_PlatformColumns: the worker's store lists (0029, step
// 10.6) read which stores have webhook events due and which have an Asaas
// account and in what state; never an event's type or body, an account's
// key, reference, token hash or Asaas ids.
func TestPaymentTables_PlatformColumns(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	for table, want := range map[string][]string{
		"charge_events":    {"failed_at", "next_attempt_at", "processed_at", "tenant_id"},
		"payment_accounts": {"state", "tenant_id"},
		"charges":          nil,
		"charge_attempts":  nil,
	} {
		got := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
			WHERE table_name = $1 AND grantee = 'encomendo_platform' AND privilege_type = 'SELECT'`, table)
		if !slices.Equal(got, want) {
			t.Errorf("platform reads %v of %s, want %v", got, table, want)
		}
	}
}

// TestPlatformRole_ListsStoresWithAsaasWork: as encomendo_platform, the
// worker finds every store with an event due and every account's state,
// reads nothing else of the payment tables, and writes none of them.
func TestPlatformRole_ListsStoresWithAsaasWork(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.b, "approved")
	platform := env.Open(t, pgtest.Platform)
	ctx := t.Context()
	var due int
	if err := platform.QueryRowContext(ctx, `SELECT count(DISTINCT e.tenant_id) FROM charge_events e
		JOIN tenants t ON t.id = e.tenant_id AND t.status = 'active'
		WHERE e.tenant_id IN ($1, $2, $3) AND e.processed_at IS NULL AND e.failed_at IS NULL
		  AND (e.next_attempt_at IS NULL OR e.next_attempt_at <= now())`, w.a.String(), w.b.String(), w.c.String()).Scan(&due); err != nil {
		t.Fatalf("list the stores with events due: %v", err)
	}
	if due != 3 {
		t.Errorf("%d stores with an event due, want the three seeded", due)
	}
	var state string
	if err := platform.QueryRowContext(ctx, `SELECT state FROM payment_accounts WHERE tenant_id = $1`, w.b.String()).Scan(&state); err != nil ||
		state != "approved" {
		t.Errorf("store b's account state = %q, %v", state, err)
	}
	for _, query := range []string{
		"SELECT body FROM charge_events LIMIT 1",
		"SELECT event_type FROM charge_events LIMIT 1",
		"SELECT provider_event_id FROM charge_events LIMIT 1",
		"SELECT last_error FROM charge_events LIMIT 1",
		"SELECT api_key_ciphertext FROM payment_accounts LIMIT 1",
		"SELECT account_ref FROM payment_accounts LIMIT 1",
		"SELECT webhook_token_hash FROM payment_accounts LIMIT 1",
		"SELECT provider_account_id FROM payment_accounts LIMIT 1",
		"SELECT wallet_id FROM payment_accounts LIMIT 1",
		"SELECT count(*) FROM charges",
		"SELECT count(*) FROM charge_attempts",
		"SELECT count(*) FROM payments",
	} {
		if _, err := platform.ExecContext(ctx, query); !refused(err) {
			t.Errorf("%q as encomendo_platform: err = %v, want 42501", query, err)
		}
	}
	for _, query := range []string{
		"UPDATE charge_events SET next_attempt_at = now() WHERE tenant_id = $1",
		"UPDATE payment_accounts SET state = 'rejected' WHERE tenant_id = $1",
		"DELETE FROM charge_events WHERE tenant_id = $1",
	} {
		_, err := platform.ExecContext(ctx, query, w.a.String())
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || (pgErr.Code != "42501" && pgErr.Code != "25006") {
			t.Errorf("%q as encomendo_platform: err = %v, want refused", query, err)
		}
	}
}
