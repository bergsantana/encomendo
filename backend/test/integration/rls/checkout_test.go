//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The store page's rules of 0040 (ADR 0046) as 0043 left them (ADR 0048):
// its minimum order, and the checkout term every new store page order
// takes, held at commit by store_order_checkout_check like the sinal's
// check.

// placeCheckout places a store page order of tenant with the columns extra
// and its constraints checked now, and returns the error.
func placeCheckout(t *testing.T, w world, extra map[string]string) error {
	t.Helper()
	app := env.Open(t, pgtest.App)
	return inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		s := newStoreOrder()
		s.extra = extra
		if _, err := place(ctx, tx, w.a, s); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `SET CONSTRAINTS ALL IMMEDIATE`)
		return err
	})
}

func setPaysAtCheckout(t *testing.T, tenant shared.TenantID, on any) {
	t.Helper()
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenant_settings SET pays_at_checkout = $2
		WHERE tenant_id = $1`, tenant.String(), on); err != nil {
		t.Fatal(err)
	}
}

const awaitingFor24h = "'awaiting'"

func checkoutCols(expires string) map[string]string {
	return map[string]string{"checkout_state": awaitingFor24h, "checkout_expires_at": expires}
}

func TestStoreOrderCheckoutCheck_Minimum(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	for _, c := range []struct {
		name, subtotal, want string
	}{
		{"R$ 5,00", "500", ""},
		{"R$ 4,99", "499", "23514"},
	} {
		err := placeCheckout(t, w, map[string]string{"subtotal_cents": c.subtotal})
		if sqlState(err) != c.want || (c.want == "" && err != nil) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	// Staff orders have no minimum (ADR 0046 answer 6).
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `WITH `+cteCustomer+`, `+cteOrder+`, `+cteLine+`, `+cteOrderItem+` SELECT 1`,
			w.a.String()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE orders SET subtotal_cents = 100 WHERE tenant_id = $1`, w.a.String()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `SET CONSTRAINTS ALL IMMEDIATE`)
		return err
	})
	if err != nil {
		t.Errorf("a staff order of R$ 1,00: %v", err)
	}
}

func TestStoreOrderCheckoutCheck_Term(t *testing.T) {
	t.Parallel()
	w := seed(t)
	day := "now() + interval '24 hours'"
	try := func(name string, extra map[string]string, want string) {
		t.Helper()
		err := placeCheckout(t, w, extra)
		if sqlState(err) != want || (want == "" && err != nil) {
			t.Errorf("%s: err = %v, want %q", name, err, want)
		}
	}
	try("no approved account", checkoutCols(day), "23514")
	newAsaasAccount(t, w.a, "approved")
	try("approved, 24 hours", checkoutCols(day), "")
	try("approved, 48 hours", checkoutCols("now() + interval '48 hours'"), "23514")
	try("paid at the insert (the policy refuses it)",
		map[string]string{"checkout_state": "'paid'", "checkout_expires_at": day}, "42501")
	try("a state without its deadline", map[string]string{"checkout_state": awaitingFor24h, "checkout_expires_at": "NULL"}, "23514")
	// Every new store page order takes the term (ADR 0048 section 2, 0043).
	try("approved, placed without the term", map[string]string{"checkout_state": "NULL", "checkout_expires_at": "NULL"}, "23514")
	newAsaasAccount(t, w.a, "rejected")
	try("the account refused", checkoutCols(day), "23514")
}

func TestOrdersCheckout_StaffOrderTakesNoTermAndTheStateMovesForward(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `WITH `+cteCustomer+`, `+cteOrder+` SELECT 1`, w.a.String()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE orders SET checkout_state = 'awaiting', checkout_expires_at = now()
			WHERE tenant_id = $1`, w.a.String())
		return err
	})
	if sqlState(err) != "42501" && sqlState(err) != "23514" {
		t.Errorf("a staff order with a term: %v, want refused", err)
	}

	newAsaasAccount(t, w.a, "approved")
	db := env.Seeder(t).DB()
	ctx := t.Context()
	var id string
	err = inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		s := newStoreOrder()
		s.extra = checkoutCols("now() + interval '24 hours'")
		p, err := place(ctx, tx, w.a, s)
		id = p.order
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, set, want string
	}{
		{"awaiting to paid", "checkout_state = 'paid'", ""},
		{"paid back to awaiting", "checkout_state = 'awaiting'", "23514"},
		{"a late payment on a paid term", "checkout_late_payment = 'refunding'", "23514"},
	} {
		_, err := db.ExecContext(ctx, `UPDATE orders SET `+c.set+` WHERE id = $1`, id)
		if sqlState(err) != c.want || (c.want == "" && err != nil) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	// The deadline is written once.
	err = inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE orders SET checkout_expires_at = now() WHERE id = $1`, id)
		return err
	})
	if sqlState(err) != "42501" {
		t.Errorf("staff moving the deadline: %v, want 42501", err)
	}
}
