//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// 0043 (ADR 0048): store page orders are paid only through Asaas. Staff
// insert no payment by hand on one, old or new, even with raw SQL; the
// worker's system scope still records Asaas payments on them; staff still
// void an old payment by hand; and the store page places an order only
// under the checkout term while the store's account is approved.

// takesOrders gives store A an approved Asaas account, so its page takes
// orders (store_order_checkout_check, 0043).
func takesOrders(t *testing.T, w world) {
	t.Helper()
	newAsaasAccount(t, w.a, "approved")
}

// placeNew commits a store page order of store A under the checkout term,
// as Place writes it, and returns it.
func placeNew(t *testing.T, w world) placed {
	t.Helper()
	var p placed
	err := inScopeCommit(t, env.Open(t, pgtest.App), storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var err error
		p, err = place(ctx, tx, w.a, newStoreOrder())
		return err
	})
	if err != nil {
		t.Fatalf("a new store page order: %v", err)
	}
	return p
}

// attemptFor writes, as the superuser, a staff Cobrança of order with one
// Pix attempt of 50000, and returns the attempt.
func attemptFor(t *testing.T, tenant shared.TenantID, order string) string {
	t.Helper()
	var attempt string
	err := env.Seeder(t).DB().QueryRowContext(t.Context(), `WITH ch AS (INSERT INTO charges (tenant_id, id, order_id, kind,
			amount_cents, currency, origin, expires_at, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'deposit', 50000, 'BRL', 'staff', now() + interval '3 days', gen_random_uuid())
		RETURNING tenant_id, id), `+cteAttempt+` SELECT att.id FROM att`, tenant.String(), order).Scan(&attempt)
	if err != nil {
		t.Fatal(err)
	}
	return attempt
}

const insertByHand = `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency, method, recorded_at, recorded_by)
	VALUES ($1, gen_random_uuid(), $2, 'deposit', 500, 'BRL', 'dinheiro', now(), $3)`

func TestPayments_StaffInsertNoPaymentByHandOnAStorePageOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a) // placed before ADR 0048: no checkout term
	fresh := placeNew(t, w)
	var staffOrder string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `WITH `+cteCustomer+`, `+cteOrder+` SELECT id FROM o`,
		w.a.String()).Scan(&staffOrder); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, order string
		ok          bool
	}{
		{"an old store page order", old.order, false},
		{"a new store page order", fresh.order, false},
		{"an order made by the team", staffOrder, true},
	} {
		for _, role := range []struct {
			name  string
			scope appshared.Scope
		}{{"the owner", storeA(w)}, {"a staff member", appshared.Scope{TenantID: w.a, UserID: w.both}}} {
			err := inScope(t, app, role.scope, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, insertByHand, w.a.String(), c.order, w.ownerA.String())
				return err
			})
			switch {
			case c.ok && err != nil:
				t.Errorf("%s, by %s: %v", c.name, role.name, err)
			case !c.ok && !refused(err):
				t.Errorf("%s, by %s: err = %v, want 42501", c.name, role.name, err)
			}
		}
	}
}

func TestPayments_TheSystemStillRecordsAsaasPaymentsOnStorePageOrders(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	for name, order := range map[string]string{"old": oldStoreOrder(t, w.a).order, "new": placeNew(t, w).order} {
		attempt := attemptFor(t, w.a, order)
		err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, insertOnlinePayment, w.a.String(), order, nil, attempt)
			return err
		})
		if err != nil {
			t.Errorf("an Asaas payment on the %s store page order, as the system: %v", name, err)
		}
	}
}

func TestPayments_StaffStillVoidAnOldPaymentByHandOnAStorePageOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	// Recorded by hand before 0043, as the superuser writes it here.
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), insertByHand, w.a.String(), old.order, w.ownerA.String()); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE payments SET voided_at = now(), voided_by = $2, void_reason = 'Lançado errado',
			updated_at = now() WHERE order_id = $1 AND charge_attempt_id IS NULL`, old.order, w.ownerA.String())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Errorf("the void changed %d payments, want 1", n)
		}
		return nil
	})
	if err != nil {
		t.Errorf("voiding an old payment by hand: %v", err)
	}
	// The void is final: un-voided, the payment by hand would count again,
	// which the staff INSERT policy refuses on a store page order.
	db := env.Seeder(t).DB()
	if _, err := db.ExecContext(t.Context(), `UPDATE payments SET voided_at = now(), voided_by = $2, void_reason = 'Lançado errado'
		WHERE order_id = $1`, old.order, w.ownerA.String()); err != nil {
		t.Fatal(err)
	}
	for name, set := range map[string]string{
		"un-void":            "voided_at = NULL, voided_by = NULL, void_reason = NULL",
		"rewrite the reason": "void_reason = 'Outro motivo'",
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE payments SET `+set+` WHERE order_id = $1`, old.order)
			return err
		})
		if sqlState(err) != "23514" {
			t.Errorf("%s a voided payment: err = %v, want 23514", name, err)
		}
	}
}

func TestStoreOrderCheckoutCheck_EveryNewStorePageOrderTakesTheTerm(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	commit := func(extra map[string]string) error {
		return inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			s := newStoreOrder()
			s.extra = extra
			_, err := place(ctx, tx, w.a, s)
			return err
		})
	}
	noTerm := map[string]string{"checkout_state": "NULL", "checkout_expires_at": "NULL"}
	if err := commit(nil); sqlState(err) != "23514" {
		t.Errorf("no approved account: err = %v, want 23514 at commit", err)
	}
	newAsaasAccount(t, w.a, "under_review")
	if err := commit(nil); sqlState(err) != "23514" {
		t.Errorf("an account under review: err = %v, want 23514 at commit", err)
	}
	takesOrders(t, w)
	if err := commit(noTerm); sqlState(err) != "23514" {
		t.Errorf("approved, without the term: err = %v, want 23514 at commit", err)
	}
	if err := commit(nil); err != nil {
		t.Errorf("approved, under the term: %v", err)
	}
	// "Pagar ao fazer o pedido" is not read any more: the store's old
	// choice changes nothing (ADR 0048 section 2).
	setPaysAtCheckout(t, w.a, false)
	if err := commit(nil); err != nil {
		t.Errorf("approved, under the term, the old option off: %v", err)
	}
}

// encomendo_store_fn no longer reads "Pagar ao fazer o pedido" (0043).
func TestStoreFn_NoLongerReadsPaysAtCheckout(t *testing.T) {
	t.Parallel()
	var can bool
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(),
		`SELECT has_column_privilege('encomendo_store_fn', 'tenant_settings', 'pays_at_checkout', 'SELECT')`).Scan(&can); err != nil {
		t.Fatal(err)
	}
	if can {
		t.Error("encomendo_store_fn still reads tenant_settings.pays_at_checkout")
	}
}
