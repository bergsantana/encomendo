//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The fixes of 0029's security review (ADR 0039, Decided during the build).

// TestPayments_StaffNeverTouchOnlinePayments: staff record and void
// payments by hand as before, but never claim an attempt, void or change
// an online payment, or write a refund or a card cost.
func TestPayments_StaffNeverTouchOnlinePayments(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	order, attempt := onlineCharge(t, w.a)
	staff := storeA(w)
	err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, insertOnlinePayment, w.a.String(), order, w.ownerA.String(), attempt)
		return err
	})
	if !refused(err) {
		t.Errorf("staff recording a payment that claims an attempt: err = %v, want 42501", err)
	}
	if _, err := db.ExecContext(t.Context(), insertOnlinePayment, w.a.String(), order, nil, attempt); err != nil {
		t.Fatal(err)
	}
	const byHand = `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency, method, recorded_at, recorded_by)
		VALUES ($1, gen_random_uuid(), $2, 'balance', 100, 'BRL', 'dinheiro', now(), $3)`
	if err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, byHand, w.a.String(), order, w.ownerA.String())
		return err
	}); err != nil {
		t.Errorf("staff recording a payment by hand: %v", err)
	}
	if _, err := db.ExecContext(t.Context(), byHand, w.a.String(), order, w.ownerA.String()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, query string
		want        probeWant
	}{
		{"void the online payment", `UPDATE payments SET voided_at = now(), void_reason = 'Erro'
			WHERE order_id = $1 AND charge_attempt_id IS NOT NULL RETURNING id`, wantNone},
		{"write the online payment's refund", `UPDATE payments SET refunded_cents = 10
			WHERE order_id = $1 AND charge_attempt_id IS NOT NULL RETURNING id`, wantNone},
		{"write a refund on a payment by hand", `UPDATE payments SET refunded_cents = 10
			WHERE order_id = $1 AND charge_attempt_id IS NULL RETURNING id`, "23514"},
		{"claim the attempt for a payment by hand", `UPDATE payments SET charge_attempt_id =
			(SELECT a.id FROM charge_attempts a JOIN charges c ON c.id = a.charge_id WHERE c.order_id = $1)
			WHERE order_id = $1 AND charge_attempt_id IS NULL RETURNING id`, "42501"},
		{"void the payment by hand", `UPDATE payments SET voided_at = now(), void_reason = 'Erro'
			WHERE order_id = $1 AND charge_attempt_id IS NULL RETURNING id`, wantRows},
	} {
		runProbe(t, app, releaseProbe{"staff: " + c.name, staff, c.query, []any{order}, c.want})
	}
}

// TestPayments_TheAttemptIsOfTheSameOrder: the system cannot hang an
// online payment on an attempt of another order's Cobrança.
func TestPayments_TheAttemptIsOfTheSameOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	_, attempt := onlineCharge(t, w.a)
	other, _ := onlineCharge(t, w.a)
	err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, insertOnlinePayment, w.a.String(), other, nil, attempt)
		return err
	})
	if sqlState(err) != "23503" {
		t.Errorf("a payment of one order on another order's attempt: err = %v, want 23503", err)
	}
}

// TestStoreOpenCharge_OneOpenPerKind: a second "Pagar" on the same order
// and kind makes no second Cobrança (false; the app reuses the open one),
// another kind does, and once the open one is closed a new one may open.
func TestStoreOpenCharge_OneOpenPerKind(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved") // the store functions charge only for an approved account (0041, ADR 0047)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	p := oldStoreOrder(t, w.a)
	open := func(kind string, amount int64) bool {
		var opened bool
		err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_open_charge($1, gen_random_uuid(), $2, $3)`, p.token, kind, amount).
				Scan(&opened)
		})
		if err != nil {
			t.Fatalf("store_open_charge(%s, %d): %v", kind, amount, err)
		}
		return opened
	}
	if !open("deposit", 50000) {
		t.Fatal("the first sinal Cobrança: false, want true")
	}
	if open("deposit", 50000) || open("deposit", 30000) {
		t.Error("a second open sinal Cobrança was made; want false, to reuse the open one")
	}
	if !open("balance", 100000) {
		t.Error("a Cobrança of the whole order beside the sinal's: false, want true")
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE charges SET state = 'cancelled' WHERE order_id = $1 AND kind = 'deposit'`,
		p.order); err != nil {
		t.Fatal(err)
	}
	if !open("deposit", 50000) {
		t.Error("a sinal Cobrança after the open one was cancelled: false, want true")
	}
}

// TestStoreCharges_StopAtOnce: once the order is cancelled, or owes less
// than a Cobrança asks, the store page neither sees it nor adds attempts
// to it, before the worker cancels anything.
func TestStoreCharges_StopAtOnce(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved") // the store functions charge only for an approved account (0041, ADR 0047)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	reduced, cancelled := oldStoreOrder(t, w.a), oldStoreOrder(t, w.a)
	charges := map[string]string{}
	for name, p := range map[string]placed{"reduced": reduced, "cancelled": cancelled} {
		id := pgtest.NewID().String()
		err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var opened bool
			return tx.QueryRowContext(ctx, `SELECT store_open_charge($1, $2, 'deposit', 50000)`, p.token, id).Scan(&opened)
		})
		if err != nil {
			t.Fatal(err)
		}
		charges[name] = id
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency,
		method, recorded_at, recorded_by) VALUES ($1, gen_random_uuid(), $2, 'balance', 60000, 'BRL', 'pix', now(), gen_random_uuid())`,
		w.a.String(), reduced.order); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu' WHERE id = $1`,
		cancelled.order); err != nil {
		t.Fatal(err)
	}
	const add = `SELECT store_add_charge_attempt($1, $2, gen_random_uuid(), 'pay_' || md5(random()::text), NULL, 'pix', 1,
		0, 500, 100, NULL, NULL, NULL, '000201', NULL, NULL)`
	for name, p := range map[string]placed{"reduced": reduced, "cancelled": cancelled} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var added bool
			if err := tx.QueryRowContext(ctx, add, p.token, charges[name]).Scan(&added); err != nil {
				return err
			}
			if added {
				t.Errorf("an attempt on the %s order's Cobrança: true, want false", name)
			}
			n, err := count(ctx, tx, `SELECT count(*) FROM store_order_charges($1)`, p.token)
			if want := map[string]int{"reduced": 1, "cancelled": 0}[name]; err == nil && n != want {
				t.Errorf("store_order_charges of the %s order: %d rows, want %d", name, n, want)
			}
			return err
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// TestAsaasWebhookEvent_BodyTooLarge: a body over the inbox's 256 KB is a
// bad argument (22023), never a stored event.
func TestAsaasWebhookEvent_BodyTooLarge(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	a := newAsaasAccount(t, w.a, "approved")
	body := `{"padding": "` + strings.Repeat("x", 262200) + `"}`
	err := inScope(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
		var out string
		return tx.QueryRowContext(ctx, `SELECT asaas_webhook_event($1, $2, 'evt_big', 'PAYMENT_RECEIVED', $3::jsonb)`,
			a.ref, a.token, body).Scan(&out)
	})
	if sqlState(err) != "22023" {
		t.Errorf("a body over 256 KB: err = %v, want 22023", err)
	}
}

// TestWebhookFnRole: encomendo_webhook_fn logs in as nobody, bypasses
// nothing, inherits nothing, and encomendo_owner holds it without its
// grants; it owns the two webhook functions, reads an account's reference,
// store and token hash only, writes only the inbox, each through one policy
// of an empty scope; and encomendo_store_fn no longer reads either webhook
// column.
func TestWebhookFnRole(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var login, super, bypass, inherit, ownerInherits bool
	if err := db.QueryRowContext(t.Context(), `SELECT r.rolcanlogin, r.rolsuper, r.rolbypassrls, r.rolinherit,
		m.inherit_option FROM pg_roles r
		JOIN pg_auth_members m ON m.roleid = r.oid AND m.member = 'encomendo_owner'::regrole
		WHERE r.rolname = 'encomendo_webhook_fn'`).Scan(&login, &super, &bypass, &inherit, &ownerInherits); err != nil {
		t.Fatal(err)
	}
	if login || super || bypass || inherit || ownerInherits {
		t.Errorf("encomendo_webhook_fn login %v super %v bypassrls %v inherit %v, owner inherits it %v; want all false",
			login, super, bypass, inherit, ownerInherits)
	}
	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"owned": {`SELECT p.proname || ' ' || p.prosecdef FROM pg_proc p WHERE p.proowner = 'encomendo_webhook_fn'::regrole
			UNION ALL SELECT c.relname FROM pg_class c WHERE c.relowner = 'encomendo_webhook_fn'::regrole`,
			[]string{"asaas_billing_event true", "asaas_webhook_account true", "asaas_webhook_event true", "melhor_envio_webhook_event true"}},
		"table grants": {`SELECT table_name || ' ' || privilege_type FROM information_schema.role_table_grants
			WHERE grantee = 'encomendo_webhook_fn'`, nil},
		"column grants": {`SELECT table_name || '.' || column_name || ' ' || privilege_type FROM information_schema.column_privileges
			WHERE grantee = 'encomendo_webhook_fn'`, []string{
			"billing_events.asaas_event_id INSERT", "billing_events.body INSERT", "billing_events.event_type INSERT",
			"billing_events.id INSERT", "billing_events.tenant_id INSERT",
			"billing_payments.asaas_installment_id SELECT", "billing_payments.asaas_payment_id SELECT",
			"billing_payments.id SELECT", "billing_payments.tenant_id SELECT",
			"charge_events.body INSERT", "charge_events.event_type INSERT", "charge_events.id INSERT",
			"charge_events.provider_event_id INSERT", "charge_events.tenant_id INSERT",
			"payment_accounts.account_ref SELECT", "payment_accounts.tenant_id SELECT",
			"payment_accounts.webhook_token_hash SELECT",
			"shipment_events.id INSERT", "shipment_events.kind INSERT", "shipment_events.occurred_at INSERT",
			"shipment_events.shipment_id INSERT", "shipment_events.source INSERT", "shipment_events.tenant_id INSERT",
			"shipment_events.tracking_code INSERT",
			"shipments.id SELECT", "shipments.kind SELECT", "shipments.provider_order_id SELECT", "shipments.tenant_id SELECT",
			"subscriptions.asaas_customer_id SELECT", "subscriptions.asaas_subscription_id SELECT", "subscriptions.id SELECT",
			"subscriptions.tenant_id SELECT",
		}},
		"policies": {`SELECT tablename || '.' || policyname || ' ' || cmd || ' ' || coalesce(qual, with_check) FROM pg_policies
			WHERE 'encomendo_webhook_fn' = ANY(roles)`, []string{
			"billing_events.webhook_fn_insert INSERT " + emptyScopeQual,
			"billing_payments.webhook_fn_read SELECT " + emptyScopeQual,
			"charge_events.webhook_fn_insert INSERT " + emptyScopeQual,
			"payment_accounts.webhook_fn_read SELECT " + emptyScopeQual,
			"shipment_events.webhook_fn_insert INSERT " + emptyScopeQual,
			"shipments.webhook_fn_read SELECT " + emptyScopeQual,
			"subscriptions.webhook_fn_read SELECT " + emptyScopeQual,
		}},
		"store_fn's webhook columns": {`SELECT c FROM unnest(ARRAY['account_ref', 'webhook_token_hash']) AS c
			WHERE has_column_privilege('encomendo_store_fn', 'payment_accounts', c, 'SELECT')`, nil},
	} {
		if got := tableNames(t, db, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}

// emptyScopeQual is the webhook role's one condition: no tenant, user,
// client, store page or system.
const emptyScopeQual = "((current_tenant_id() IS NULL) AND (current_user_id() IS NULL) AND " +
	"(current_client_account_id() IS NULL) AND (NOT current_is_store()) AND (NOT current_is_system()))"

// catalogItem writes, as the superuser, a catalog item of tenant that asks
// for a sinal or not, and returns its id.
func catalogItem(t *testing.T, tenant shared.TenantID, asks bool) string {
	t.Helper()
	return pick(t, `INSERT INTO items (tenant_id, id, name, sourcing_mode, price_cents, currency, ready_days, asks_deposit)
		VALUES ($1, gen_random_uuid(), 'Banco', 'to_order', 100000, 'BRL', 15, $2) RETURNING id`, tenant.String(), asks)
}

func snapshotOf(item string) string {
	return `'{"name": "Banco", "catalogItem": "` + item + `"}'`
}

// TestStoreOrderDepositCheck: at commit, a store page order's percent is
// the store's while the store asks and any of its items does (a kit's
// items each count), and 0 otherwise; an item that names no catalog item
// of the store asks (order.DepositPercentFor; ADR 0039, section 9).
func TestStoreOrderDepositCheck(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	no, yes := catalogItem(t, w.a, false), catalogItem(t, w.a, true)
	unknown := pgtest.NewID().String()
	type tc struct {
		name    string
		percent string
		items   []string // the catalog items of the order's items, on one line
		want    string   // "" accepted, else the SQLSTATE at commit
	}
	run := func(c tc) {
		t.Helper()
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			s := newStoreOrder()
			s.extra = map[string]string{"deposit_percent": c.percent}
			s.snapshot = snapshotOf(c.items[0])
			p, err := place(ctx, tx, w.a, s)
			if err != nil {
				return err
			}
			for _, item := range c.items[1:] {
				more := newStoreOrder()
				more.snapshot = snapshotOf(item)
				if _, err := tx.ExecContext(ctx, more.itemSQL(), w.a.String(), p.order, p.line); err != nil {
					return err
				}
			}
			_, err = tx.ExecContext(ctx, `SET CONSTRAINTS ALL IMMEDIATE`)
			return err
		})
		if sqlState(err) != c.want || (c.want == "" && err != nil) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	for _, c := range []tc{
		{"no item asks, 0%", "0", []string{no}, ""},
		{"no item asks, the store's 50%", "50", []string{no}, "23514"},
		{"an item asks, 50%", "50", []string{yes}, ""},
		{"an item asks, 0%", "0", []string{yes}, "23514"},
		{"an unknown catalog item, 0%", "0", []string{unknown}, "23514"},
		{"a kit with one item asking, 0%", "0", []string{no, yes}, "23514"},
		{"a kit with one item asking, 50%", "50", []string{no, yes}, ""},
		{"a kit where none asks, 0%", "0", []string{no, no}, ""},
	} {
		run(c)
	}
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenant_settings SET asks_deposit = false
		WHERE tenant_id = $1`, w.a.String()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []tc{
		{"the store asks no sinal, an item asks, 0%", "0", []string{yes}, ""},
		{"the store asks no sinal, an item asks, 50% (the policy refuses it)", "50", []string{yes}, "42501"},
	} {
		run(c)
	}
	// Staff set any percent (order:manage): the check is the store page's.
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `WITH `+cteCustomer+`, `+cteOrder+`, `+cteLine+`, `+cteOrderItem+` SELECT 1`,
			w.a.String()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `SET CONSTRAINTS ALL IMMEDIATE`)
		return err
	})
	if err != nil {
		t.Errorf("a staff order at 50%% with the store asking no sinal: %v", err)
	}
}
