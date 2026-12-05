//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestPaymentAccounts_OnlyTheStoresStaffDeletes: "Desvincular conta do
// Asaas" (ADR 0047) deletes the account's row, and only a staff scope of the
// store may: the restrictive staff_delete policy keeps the worker's system
// scope out, the 0021 fence the store page, and RLS every other scope.
func TestPaymentAccounts_OnlyTheStoresStaffDeletes(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved")
	app := env.Open(t, pgtest.App)
	const del = `DELETE FROM payment_accounts WHERE tenant_id = $1`
	for name, scope := range map[string]appshared.Scope{
		"system": systemScope(w), "store page": storePage(w), "invitation": noUser(w), "empty": {},
		"store B's staff": {TenantID: w.b, UserID: w.ownerB},
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, del, w.a.String())
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 0 {
				t.Errorf("%s deleted %d of store A's accounts", name, n)
			}
			return nil
		})
		if err != nil && !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, del, w.a.String())
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				t.Errorf("store A's staff deleted %d accounts, want 1", n)
			}
		}
		return err
	})
	if err != nil {
		t.Errorf("store A's staff: %v", err)
	}
}

// TestPaymentAccounts_AnUnlinkedAccountIsForgotten: once the row is gone,
// its webhook reference is refused like an unknown one, the store page sees
// no account and takes no online payment, the store functions open no
// Cobrança, and the store's Cobranças stay.
func TestPaymentAccounts_AnUnlinkedAccountIsForgotten(t *testing.T) {
	t.Parallel()
	w := seed(t)
	acc := newAsaasAccount(t, w.a, "approved")
	order := oldStoreOrder(t, w.a)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	var charges int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM charges WHERE tenant_id = $1`, w.a.String()).Scan(&charges); err != nil {
		t.Fatal(err)
	}
	if err := inScopeCommit(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM payment_accounts WHERE tenant_id = $1`, w.a.String())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	expectOne := func(scope appshared.Scope, what, query string, want any, args ...any) {
		t.Helper()
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			var got any
			if err := tx.QueryRowContext(ctx, query, args...).Scan(&got); err != nil {
				return err
			}
			if got != want {
				t.Errorf("%s = %v, want %v", what, got, want)
			}
			return nil
		})
		if err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	expectOne(appshared.Scope{}, "the webhook account", `SELECT count(*) FROM asaas_webhook_account($1)`, int64(0), acc.ref)
	expectOne(appshared.Scope{}, "the webhook event", `SELECT asaas_webhook_event($1, $2, 'evt_after', 'PAYMENT_RECEIVED', '{}')`,
		"refused", acc.ref, acc.token)
	expectOne(storePage(w), "the store page settings", `SELECT count(*) FROM store_payment_settings()`, int64(0))
	expectOne(storePage(w), "store_takes_online", `SELECT store_takes_online($1)`, false, w.a.String())
	expectOne(storePage(w), "store_open_charge", `SELECT store_open_charge($1, gen_random_uuid(), 'deposit', 100)`, false, order.token)
	var after int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM charges WHERE tenant_id = $1`, w.a.String()).Scan(&after); err != nil || after != charges {
		t.Errorf("charges after unlinking = %d (%v), want %d", after, err, charges)
	}
}
