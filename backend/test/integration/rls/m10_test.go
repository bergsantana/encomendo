//go:build integration

package rls_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"maps"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The parent rows of a milestone 10 insert, after the order chain, for the
// tenant in $1 (ADR 0039).
const (
	cteCharge = `ch AS (INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency, origin, expires_at, created_by)
		SELECT tenant_id, gen_random_uuid(), id, 'deposit', 50000, 'BRL', 'staff', now() + interval '3 days', gen_random_uuid()
		FROM o RETURNING tenant_id, id)`
	cteAttempt = `att AS (INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, method, amount_cents,
			currency, fee_cents, fee_basis_points)
		SELECT tenant_id, gen_random_uuid(), id, 'pay_' || replace(gen_random_uuid()::text, '-', '_'), 'pix', 50000, 'BRL', 500, 100
		FROM ch RETURNING tenant_id, id)`
)

// m10Tables are the tables of 0029_online_payments: all five under
// system_or_staff, so the worker processes them and a store page scope
// never sees them.
var m10Tables = []tenantTable{
	{
		name: "payment_accounts", column: "tenant_id", grants: "siud", set: "anticipation = true", seeded: true, // delete: ADR 0047
		systemOrStaff: true,
		insert: insertSQL(`INSERT INTO payment_accounts (tenant_id, id, webhook_token_hash, account_ref, installment_cost,
			terms_version, terms_accepted_by, terms_accepted_at)
			VALUES ($1::uuid, gen_random_uuid(), gen_random_bytes(32), replace(gen_random_uuid()::text, '-', ''), 'store',
				'2026-12-02', gen_random_uuid(), now())`),
	},
	{
		name: "charges", column: "tenant_id", grants: "siu", set: "state = 'cancelled'", seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteCharge + ` SELECT 1`),
	},
	{
		name: "charge_attempts", column: "tenant_id", grants: "siu", set: "state = 'cancelled'", seeded: true,
		systemOrStaff: true,
		insert:        insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteCharge + `, ` + cteAttempt + ` SELECT 1`),
	},
	{
		// Append-only: a note of a Cobrança (a cancellation, a refund asked).
		name: "charge_log", column: "tenant_id", grants: "si", set: "kind = 'cancelled'", seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteCharge + `
			INSERT INTO charge_log (tenant_id, id, charge_id, kind, by_user, currency, at)
			SELECT tenant_id, gen_random_uuid(), id, 'cancelled', NULL, 'BRL', now() FROM ch`),
	},
	{
		// Written only by asaas_webhook_event: encomendo_app has no INSERT.
		name: "charge_events", column: "tenant_id", grants: "su", set: "attempts = 1", seeded: true, systemOrStaff: true,
		insert: insertSQL(`INSERT INTO charge_events (tenant_id, id, provider_event_id, event_type, body)
			VALUES ($1::uuid, gen_random_uuid(), 'evt_' || md5(random()::text) || '&1', 'PAYMENT_RECEIVED', '{}')`),
	},
}

// TestM10Tables_NoScopeWithoutAUserOrTheSystem: the sixth case of the
// skill, and the invitation's scope too: a tenant with no user and no
// system mark reads zero rows of the payment tables and writes none, though
// store A's rows exist.
func TestM10Tables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range m10Tables {
		for name, scope := range map[string]appshared.Scope{"store page": storePage(w), "invitation": noUser(w)} {
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				n, err := count(ctx, tx, "SELECT count(*) FROM "+tt.name)
				if err == nil && n != 0 {
					t.Errorf("%s as a %s: %d rows, want 0", tt.name, name, n)
				}
				return err
			})
			if err != nil {
				t.Errorf("select %s as a %s: %v", tt.name, name, err)
			}
			err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				query, args := tt.insert(w, w.a)
				_, err := tx.ExecContext(ctx, query, args...)
				return err
			})
			if !refused(err) {
				t.Errorf("insert into %s as a %s: err = %v, want 42501", tt.name, name, err)
			}
			err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				res, err := tx.ExecContext(ctx, "UPDATE "+tt.name+" SET "+tt.set)
				if err == nil {
					if n, _ := res.RowsAffected(); n != 0 {
						t.Errorf("update of %s as a %s changed %d rows", tt.name, name, n)
					}
				}
				return err
			})
			if err != nil && !refused(err) {
				t.Errorf("update of %s as a %s: %v", tt.name, name, err)
			}
		}
	}
}

// asaasAccount is a store's Asaas account as the tests write it: its
// webhook reference and plain token.
type asaasAccount struct{ ref, token string }

// newAsaasAccount replaces, as the superuser, the account seed gave tenant
// with one in state, whose token and reference it returns.
func newAsaasAccount(t *testing.T, tenant shared.TenantID, state string) asaasAccount {
	t.Helper()
	a := asaasAccount{
		ref:   base64.RawURLEncoding.EncodeToString(pgtest.RandomHash()),
		token: base64.RawURLEncoding.EncodeToString(pgtest.RandomHash()),
	}
	db := env.Seeder(t).DB()
	if _, err := db.ExecContext(t.Context(), `DELETE FROM payment_accounts WHERE tenant_id = $1`, tenant.String()); err != nil {
		t.Fatal(err)
	}
	_, err := db.ExecContext(t.Context(), `INSERT INTO payment_accounts (tenant_id, id, provider_account_id, wallet_id,
		api_key_ciphertext, api_key_key_id, webhook_token_hash, account_ref, state, installment_cost, terms_version,
		terms_accepted_by, terms_accepted_at)
		VALUES ($1, gen_random_uuid(), 'acc_1', 'wallet_1', gen_random_bytes(60), 'k1', $2, $3, $4, 'client', '2026-12-02',
			gen_random_uuid(), now())`, tenant.String(), sha256Of([]byte(a.token)), a.ref, state)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// TestPaymentFunctions_OnlyInTheirScope: the webhook functions answer only
// in an empty scope, the store page's only in a store page scope; every
// other scope gets 42501.
func TestPaymentFunctions_OnlyInTheirScope(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	old := oldStoreOrder(t, w.a)
	scopes := map[string]appshared.Scope{
		"store page": storePage(w), "staff": storeA(w), "system": systemScope(w),
		"client": asClient(w.account), "invitation": noUser(w), "empty": {},
	}
	calls := map[string]struct {
		query string
		args  []any
		in    string
	}{
		"asaas_webhook_account": {`SELECT count(*) FROM asaas_webhook_account('abcdefghijklmnopqrstuvwxyz')`, nil, "empty"},
		"asaas_webhook_event": {`SELECT asaas_webhook_event('abcdefghijklmnopqrstuvwxyz', 'x', 'evt_1', 'PAYMENT_RECEIVED', '{}')`,
			nil, "empty"},
		"store_payment_settings": {`SELECT count(*) FROM store_payment_settings()`, nil, "store page"},
		"store_payment_key":      {`SELECT count(*) FROM store_payment_key($1)`, []any{old.token}, "store page"},
		"store_order_charges":    {`SELECT count(*) FROM store_order_charges($1)`, []any{old.token}, "store page"},
		"store_open_charge": {`SELECT store_open_charge($1, gen_random_uuid(), 'deposit', 100)::text`,
			[]any{old.token}, "store page"},
		"store_add_charge_attempt": {`SELECT store_add_charge_attempt($1, gen_random_uuid(), gen_random_uuid(), 'pay_1', NULL,
			'pix', 1, 0, 1, 100, NULL, NULL, NULL, NULL, NULL, NULL)::text`, []any{old.token}, "store page"},
	}
	for fn, call := range calls {
		for name, scope := range scopes {
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				var out string
				return tx.QueryRowContext(ctx, call.query, call.args...).Scan(&out)
			})
			switch {
			case name == call.in && err != nil:
				t.Errorf("%s in a %s scope: %v, want an answer", fn, name, err)
			case name != call.in && sqlState(err) != "42501":
				t.Errorf("%s in a %s scope: err = %v, want 42501", fn, name, err)
			}
		}
	}
}

// TestAsaasWebhookAccount: the exact reference only, its store and token
// hash, and nothing for any other spelling.
func TestAsaasWebhookAccount(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	a := newAsaasAccount(t, w.a, "under_review")
	newAsaasAccount(t, w.b, "approved")
	for ref, want := range map[string]string{
		a.ref: w.a.String(), a.ref[1:]: "", a.ref + "x": "", a.ref[:30] + "%": "", "": "", "a b": "",
	} {
		err := inScope(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
			var tenant string
			var hash []byte
			err := tx.QueryRowContext(ctx, `SELECT tenant_id, webhook_token_hash FROM asaas_webhook_account($1)`, ref).
				Scan(&tenant, &hash)
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
			if tenant != want {
				t.Errorf("asaas_webhook_account(%q) = %q, want %q", ref, tenant, want)
			}
			if want != "" && !bytes.Equal(hash, sha256Of([]byte(a.token))) {
				t.Errorf("asaas_webhook_account(%q) hash = %x, want the token's SHA-256", ref, hash)
			}
			return err
		})
		if err != nil {
			t.Errorf("asaas_webhook_account(%q): %v", ref, err)
		}
	}
}

// TestAsaasWebhookEvent: an event goes into the inbox of the store whose
// reference and token both match, once per event id and store; a token of
// store B never writes into A, nor A's into B.
func TestAsaasWebhookEvent(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	a, b := newAsaasAccount(t, w.a, "approved"), newAsaasAccount(t, w.b, "approved")
	event := "evt_05b708f961d739ea7eba7e4db318f621&" + base64.RawURLEncoding.EncodeToString(pgtest.RandomHash()[:6])
	call := func(ref, token, id string) (string, error) {
		var out string
		err := inScopeCommit(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT asaas_webhook_event($1, $2, $3, 'PAYMENT_RECEIVED',
				'{"event": "PAYMENT_RECEIVED", "payment": {"id": "pay_080225913252"}}')`, ref, token, id).Scan(&out)
		})
		return out, err
	}
	for _, c := range []struct{ name, ref, token, want string }{
		{"A's own", a.ref, a.token, "stored"},
		{"A's again", a.ref, a.token, "duplicate"},
		{"B's, same event id", b.ref, b.token, "stored"},
		{"A's reference, B's token", a.ref, b.token, "refused"},
		{"B's reference, A's token", b.ref, a.token, "refused"},
		{"an unknown reference", base64.RawURLEncoding.EncodeToString(pgtest.RandomHash()), a.token, "refused"},
		{"no token", a.ref, "", "refused"},
	} {
		got, err := call(c.ref, c.token, event)
		if err != nil || got != c.want {
			t.Errorf("%s: %q (err %v), want %q", c.name, got, err, c.want)
		}
	}
	db := env.Seeder(t).DB()
	for _, tenant := range []shared.TenantID{w.a, w.b} {
		var n int
		var id string
		if err := db.QueryRowContext(t.Context(), `SELECT count(*), min(id::text) FROM charge_events
			WHERE tenant_id = $1 AND provider_event_id = $2 AND processed_at IS NULL AND body ->> 'event' = 'PAYMENT_RECEIVED'`,
			tenant.String(), event).Scan(&n, &id); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("events of %s with that id = %d, want 1", tenant, n)
			continue
		}
		if parsed, err := shared.ParseID(id); err != nil || parsed.Version() != 7 {
			t.Errorf("event id %s: version %d (err %v), want a UUIDv7", id, parsed.Version(), err)
		}
	}
	for name, args := range map[string][]any{
		"no event id":     {a.ref, a.token, "", "PAYMENT_RECEIVED", `{}`},
		"no event type":   {a.ref, a.token, "evt_2", "", `{}`},
		"a body not JSON": {a.ref, a.token, "evt_3", "PAYMENT_RECEIVED", `[1]`},
	} {
		err := inScope(t, app, appshared.Scope{}, func(ctx context.Context, tx *sql.Tx) error {
			var out string
			return tx.QueryRowContext(ctx, `SELECT asaas_webhook_event($1, $2, $3, $4, $5::jsonb)`, args...).Scan(&out)
		})
		if sqlState(err) != "22023" {
			t.Errorf("%s: err = %v, want 22023", name, err)
		}
	}
}

// TestStorePaymentSettings: the store page learns who pays the
// installments, whether its own store's account is approved, and whether
// anticipation is on and who pays it, nothing else, and nothing of another
// store; no row without an account.
func TestStorePaymentSettings(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	newAsaasAccount(t, w.a, "approved")
	newAsaasAccount(t, w.b, "under_review")
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `DELETE FROM payment_accounts WHERE tenant_id = $1`,
		w.c.String()); err != nil {
		t.Fatal(err)
	}
	// Anticipation and who pays it (0042, ADR 0048 choice H).
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE payment_accounts SET anticipation = true,
		anticipation_payer = 'client' WHERE tenant_id = $1`, w.b.String()); err != nil {
		t.Fatal(err)
	}
	for tenant, want := range map[shared.TenantID]string{w.a: "client true false store", w.b: "client false true client", w.c: ""} {
		err := inScope(t, app, storeOf(tenant), func(ctx context.Context, tx *sql.Tx) error {
			var got string
			err := tx.QueryRowContext(ctx, `SELECT installment_cost || ' ' || approved || ' ' || anticipation || ' ' || anticipation_payer
				FROM store_payment_settings()`).Scan(&got)
			if errors.Is(err, sql.ErrNoRows) {
				err = nil
			}
			if got != want {
				t.Errorf("store_payment_settings as %s's page = %q, want %q", tenant, got, want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestStorePaymentKey: the encrypted key comes out only for a token of the
// store's own order that is not cancelled and still owes money, and only
// while the account is approved.
func TestStorePaymentKey(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	newAsaasAccount(t, w.a, "approved")
	newAsaasAccount(t, w.b, "under_review")
	owes, paid, cancelled, ofB := oldStoreOrder(t, w.a), oldStoreOrder(t, w.a), oldStoreOrder(t, w.a), oldStoreOrder(t, w.b)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency,
		method, recorded_at, recorded_by) VALUES ($1, gen_random_uuid(), $2, 'balance', 100000, 'BRL', 'pix', now(), gen_random_uuid())`,
		w.a.String(), paid.order); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu' WHERE id = $1`,
		cancelled.order); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name   string
		tenant shared.TenantID
		token  string
		want   int
	}{
		{"an order that owes", w.a, owes.token, 1},
		{"an order paid in full", w.a, paid.token, 0},
		{"a cancelled order", w.a, cancelled.token, 0},
		{"another store's token", w.a, ofB.token, 0},
		{"A's token on B's page", w.b, owes.token, 0},
		{"B's order, account not approved", w.b, ofB.token, 0},
		{"no token", w.a, "", 0},
	} {
		err := inScope(t, app, storeOf(c.tenant), func(ctx context.Context, tx *sql.Tx) error {
			n, err := count(ctx, tx, `SELECT count(*) FROM store_payment_key($1)
				WHERE octet_length(api_key_ciphertext) = 60 AND api_key_key_id = 'k1' AND provider_account_id = 'acc_1'
				  AND account_id IS NOT NULL`, c.token)
			if err == nil && n != c.want {
				t.Errorf("store_payment_key, %s: %d rows, want %d", c.name, n, c.want)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestStoreCharges_TokenReachesOnlyItsOrder: with an order's tracking token
// the store page opens a Cobrança of what the order still owes and adds its
// attempts, and reads them back; the same token on store B's page, or a
// Cobrança of another order, gets nothing.
func TestStoreCharges_TokenReachesOnlyItsOrder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved") // the store functions charge only for an approved account (0041, ADR 0047)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	mine, other := oldStoreOrder(t, w.a), oldStoreOrder(t, w.a)
	charge, attempt := pgtest.NewID().String(), pgtest.NewID().String()

	err := inScope(t, app, storeOf(w.b), func(ctx context.Context, tx *sql.Tx) error {
		var opened bool
		if err := tx.QueryRowContext(ctx, `SELECT store_open_charge($1, $2, 'deposit', 50000)`, mine.token, charge).
			Scan(&opened); err != nil || opened {
			t.Errorf("store_open_charge with A's token on B's page = %v (err %v), want false", opened, err)
		}
		n, err := count(ctx, tx, `SELECT count(*) FROM store_order_charges($1)`, mine.token)
		if err == nil && n != 0 {
			t.Errorf("store_order_charges with A's token on B's page: %d rows, want 0", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	err = inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var opened, added bool
		if err := tx.QueryRowContext(ctx, `SELECT store_open_charge($1, $2, 'deposit', 50000)`, mine.token, charge).
			Scan(&opened); err != nil || !opened {
			t.Fatalf("store_open_charge = %v (err %v), want true", opened, err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT store_add_charge_attempt($1, $2, $3, 'pay_080225913252', NULL, 'pix', 1,
			0, 500, 100, NULL, NULL, now() + interval '1 hour', '00020101021226820014br.gov.bcb.pix', 'iVBORw0KGgo=', NULL)`,
			mine.token, charge, attempt).Scan(&added); err != nil || !added {
			t.Fatalf("store_add_charge_attempt = %v (err %v), want true", added, err)
		}
		if err := tx.QueryRowContext(ctx, `SELECT store_add_charge_attempt($1, $2, gen_random_uuid(), 'pay_2', NULL, 'pix', 1,
			0, 500, 100, NULL, NULL, NULL, NULL, NULL, NULL)`, other.token, charge).Scan(&added); err != nil || added {
			t.Errorf("an attempt on A's Cobrança with another order's token = %v (err %v), want false", added, err)
		}
		var amount int64
		var state, attemptState, payload string
		if err := tx.QueryRowContext(ctx, `SELECT amount_cents, charge_state, attempt_state, pix_payload
			FROM store_order_charges($1)`, mine.token).Scan(&amount, &state, &attemptState, &payload); err != nil {
			t.Fatalf("store_order_charges: %v", err)
		}
		if amount != 50000 || state != "open" || attemptState != "pending" || payload == "" {
			t.Errorf("store_order_charges = %d %s %s %q, want 50000 open pending with the Pix code", amount, state, attemptState, payload)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var origin, currency string
	var createdBy sql.NullString
	var attemptAmount, fee int64
	if err := db.QueryRowContext(t.Context(), `SELECT c.origin, c.currency, c.created_by, a.amount_cents, a.fee_cents
		FROM charges c JOIN charge_attempts a ON a.tenant_id = c.tenant_id AND a.charge_id = c.id
		WHERE c.tenant_id = $1 AND c.id = $2 AND a.id = $3`, w.a.String(), charge, attempt).
		Scan(&origin, &currency, &createdBy, &attemptAmount, &fee); err != nil {
		t.Fatal(err)
	}
	if origin != "store_page" || currency != "BRL" || createdBy.Valid || attemptAmount != 50000 || fee != 500 {
		t.Errorf("charge %s %s by %v, attempt %d fee %d; want a store page Cobrança in BRL by no one, attempt of 50000",
			origin, currency, createdBy, attemptAmount, fee)
	}
	var actor string
	if err := db.QueryRowContext(t.Context(), `SELECT actor_kind FROM audit_log WHERE tenant_id = $1
		AND table_name = 'charges' AND new_row ->> 'id' = $2`, w.a.String(), charge).Scan(&actor); err != nil || actor != "store" {
		t.Errorf("audit of the store page Cobrança: actor %q (err %v), want store", actor, err)
	}
}

// TestStoreOpenCharge_OnlyWhatTheOrderOwes: the store page cannot ask more
// than the order's total less what was paid, nor anything on a cancelled
// order, nor make up a kind.
func TestStoreOpenCharge_OnlyWhatTheOrderOwes(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved") // the store functions charge only for an approved account (0041, ADR 0047)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	paid, cancelled := oldStoreOrder(t, w.a), oldStoreOrder(t, w.a)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency,
		method, recorded_at, recorded_by) VALUES ($1, gen_random_uuid(), $2, 'deposit', 60000, 'BRL', 'pix', now(), gen_random_uuid())`,
		w.a.String(), paid.order); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE orders SET cancelled_at = now(), cancel_reason = 'Desistiu'
		WHERE id = $1`, cancelled.order); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, token, kind string
		amount            int64
		want              string // "" for a Cobrança made
	}{
		{"what is left", paid.token, "balance", 40000, ""},
		{"more than is left", paid.token, "balance", 40001, "22023"},
		{"a cancelled order", cancelled.token, "deposit", 100, "22023"},
		{"a made-up kind", paid.token, "tip", 100, "22023"},
		{"nothing", paid.token, "balance", 0, "22023"},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var opened bool
			return tx.QueryRowContext(ctx, `SELECT store_open_charge($1, gen_random_uuid(), $2, $3)`, c.token, c.kind, c.amount).
				Scan(&opened)
		})
		if got := sqlState(err); got != c.want || (c.want == "" && err != nil) {
			t.Errorf("%s: err = %v, want code %q", c.name, err, c.want)
		}
	}
}

// TestStoreAddChargeAttempt_OpenUnexpiredOnly: an attempt goes only onto an
// open Cobrança still payable, with the fields of its method; the store
// page never sees a cancelled attempt.
func TestStoreAddChargeAttempt_OpenUnexpiredOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved") // the store functions charge only for an approved account (0041, ADR 0047)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	p := oldStoreOrder(t, w.a)
	expired, closed, open := pgtest.NewID().String(), pgtest.NewID().String(), pgtest.NewID().String()
	for id, cols := range map[string]string{
		expired: `'staff', now() - interval '1 minute', 'open', gen_random_uuid()`,
		closed:  `'store_page', NULL, 'cancelled', NULL`,
		open:    `'staff', now() + interval '3 days', 'open', gen_random_uuid()`,
	} {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency,
			origin, expires_at, state, created_by) VALUES ($1, $2, $3, 'balance', 30000, 'BRL', `+cols+`)`,
			w.a.String(), id, p.order); err != nil {
			t.Fatal(err)
		}
	}
	const add = `SELECT store_add_charge_attempt($1, $2, gen_random_uuid(), 'pay_' || md5(random()::text), $3, $4, $5,
		$6, 300, 100, NULL, NULL, $7::timestamptz, $8, NULL, $9)`
	for _, c := range []struct {
		name   string
		charge string
		args   []any // installment id, method, installments, card cost, pix expiry, pix code, invoice url
		added  bool
		code   string
	}{
		{"an expired staff Cobrança", expired, []any{nil, "pix", 1, 0, nil, "000201", nil}, false, ""},
		{"a cancelled Cobrança", closed, []any{nil, "pix", 1, 0, nil, "000201", nil}, false, ""},
		{"a card in 3x", open, []any{"ins_1", "card", 3, 1086, nil, nil, "https://www.asaas.com/i/080225913252"}, true, ""},
		{"a Pix in 3x", open, []any{nil, "pix", 3, 0, nil, "000201", nil}, false, "22023"},
		{"a card with a Pix code", open, []any{nil, "card", 1, 0, nil, "000201", nil}, false, "22023"},
		{"13 installments", open, []any{nil, "card", 13, 0, nil, nil, nil}, false, "22023"},
		{"a plain invoice address", open, []any{nil, "card", 1, 0, nil, nil, "http://asaas.com/i/1"}, false, "22023"},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var added bool
			args := append([]any{p.token, c.charge}, c.args...)
			if err := tx.QueryRowContext(ctx, add, args...).Scan(&added); err != nil {
				return err
			}
			if added != c.added {
				t.Errorf("%s: added = %v, want %v", c.name, added, c.added)
			}
			return nil
		})
		if sqlState(err) != c.code || (c.code == "" && err != nil) {
			t.Errorf("%s: err = %v, want code %q", c.name, err, c.code)
		}
	}

	if _, err := db.ExecContext(t.Context(), `INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, method,
		amount_cents, currency, fee_cents, fee_basis_points, state) VALUES ($1, gen_random_uuid(), $2, 'pay_cancelled', 'pix', 30000,
		'BRL', 300, 100, 'cancelled')`, w.a.String(), open); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, `SELECT count(*) FROM store_order_charges($1) WHERE charge_id = $2`, p.token, open)
		if err == nil && n != 1 {
			t.Errorf("rows of the open Cobrança with only a cancelled attempt: %d, want 1 (the Cobrança alone)", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// onlineCharge writes, as the superuser, an order of tenant with a staff
// Cobrança and one Pix attempt of 50000, and returns the order and attempt.
func onlineCharge(t *testing.T, tenant shared.TenantID) (order, attempt string) {
	t.Helper()
	err := env.Seeder(t).DB().QueryRowContext(t.Context(), `WITH `+cteCustomer+`, `+cteOrder+`, `+cteCharge+`, `+cteAttempt+`
		SELECT o.id, att.id FROM o, att`, tenant.String()).Scan(&order, &attempt)
	if err != nil {
		t.Fatal(err)
	}
	return order, attempt
}

const insertOnlinePayment = `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency, method, recorded_at,
	recorded_by, charge_attempt_id) VALUES ($1, gen_random_uuid(), $2, 'deposit', 50000, 'BRL', 'pix', now(), $3, $4)`

// TestPayments_TheSystemRecordsOnlyOnlinePayments: the worker's scope
// records a payment only when it carries an attempt, with no author, and
// changes only such payments; a payment by hand stays staff work, and the
// system never reaches another store.
func TestPayments_TheSystemRecordsOnlyOnlinePayments(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	orderA, attemptA := onlineCharge(t, w.a)
	orderB, attemptB := onlineCharge(t, w.b)
	for _, c := range []struct {
		name           string
		order, attempt any
		by             any
		ok             bool
	}{
		{"an Asaas payment", orderA, attemptA, nil, true},
		{"a payment by hand", orderA, nil, nil, false},
		{"an Asaas payment with an author", orderA, attemptA, w.ownerA.String(), false},
		{"store B's Asaas payment", orderB, attemptB, nil, false},
	} {
		tenant := w.a
		if c.order == orderB {
			tenant = w.b
		}
		err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, insertOnlinePayment, tenant.String(), c.order, c.by, c.attempt)
			return err
		})
		switch {
		case c.ok && err != nil:
			t.Errorf("%s as the system: %v", c.name, err)
		// Store B's attempt is not one the system of A can see: the
		// same-order trigger refuses it (23503) before RLS would (42501).
		case !c.ok && !refused(err) && sqlState(err) != "23503":
			t.Errorf("%s as the system: err = %v, want it refused", c.name, err)
		}
	}

	db := env.Seeder(t).DB()
	if _, err := db.ExecContext(t.Context(), insertOnlinePayment, w.a.String(), orderA, nil, attemptA); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency,
		method, recorded_at, recorded_by) VALUES ($1, gen_random_uuid(), $2, 'balance', 100, 'BRL', 'dinheiro', now(), $3)`,
		w.a.String(), orderA, w.ownerA.String()); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE payments SET refunded_cents = 20000 WHERE order_id = $1 AND charge_attempt_id IS NOT NULL`, orderA)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Errorf("a partial refund as the system changed %d payments, want 1", n)
		}
		res, err = tx.ExecContext(ctx, `UPDATE payments SET voided_at = now(), void_reason = 'Erro' WHERE order_id = $1
			AND charge_attempt_id IS NULL`, orderA)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 0 {
			t.Errorf("voiding a payment by hand as the system changed %d payments, want 0", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestPayments_OnlineColumns: a card cost and a refund belong to an online
// payment only, which is by Pix or credit card; a refund never exceeds the
// payment.
func TestPayments_OnlineColumns(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	order, attempt := onlineCharge(t, w.a)
	for name, c := range map[string]struct {
		set     string
		attempt any
	}{
		"a card cost on a payment by hand": {"card_cost_cents = 100", nil},
		"a refund on a payment by hand":    {"refunded_cents = 100", nil},
		"an online payment in cash":        {"method = 'dinheiro'", attempt},
		"a refund above the payment":       {"refunded_cents = 50001", attempt},
	} {
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = tx.ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind, amount_cents, currency,
			method, recorded_at, charge_attempt_id) VALUES ($1, gen_random_uuid(), $2, 'deposit', 50000, 'BRL', 'pix', now(), $3)`,
			w.a.String(), order, c.attempt)
		if err != nil {
			t.Fatalf("%s: the payment itself: %v", name, err)
		}
		_, err = tx.ExecContext(t.Context(), `UPDATE payments SET `+c.set+` WHERE order_id = $1`, order)
		_ = tx.Rollback() // every case rolls back on purpose
		if sqlState(err) != "23514" {
			t.Errorf("%s: err = %v, want 23514", name, err)
		}
	}
}

// TestClientOrderPayments_CountsRefunds: what the client sees as paid is a
// payment less what was refunded of it (ADR 0039, section 7).
func TestClientOrderPayments_CountsRefunds(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	order, attempt := onlineCharge(t, w.a)
	if _, err := db.ExecContext(t.Context(), insertOnlinePayment, w.a.String(), order, nil, attempt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE payments SET refunded_cents = 20000 WHERE order_id = $1`, order); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var paid int64
		if err := tx.QueryRowContext(ctx, `SELECT amount_cents FROM client_order_payments WHERE order_id = $1`, order).
			Scan(&paid); err != nil {
			return err
		}
		if paid != 30000 {
			t.Errorf("paid as the client sees it = %d, want 30000 (50000 less 20000 refunded)", paid)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestStoreScope_PlacesAnOrderWithNoSinal: a store page order goes in at
// 0% (no line asks for a sinal), or at the store's percent while the store
// asks; once "Pedir sinal" is off, only at 0% (ADR 0039, section 9).
func TestStoreScope_PlacesAnOrderWithNoSinal(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	at := func(percent string) storeOrder {
		s := newStoreOrder()
		s.extra = map[string]string{"deposit_percent": percent}
		return s
	}
	placeAt := func(percent string) error {
		return inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := place(ctx, tx, w.a, at(percent))
			return err
		})
	}
	for percent, ok := range map[string]bool{"0": true, "50": true, "10": false} {
		if err := placeAt(percent); ok != (err == nil) || (!ok && !refusedAt(err, "order")) {
			t.Errorf("a store order at %s%% while the store asks 50%%: err = %v, want accepted %v", percent, err, ok)
		}
	}
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenant_settings SET asks_deposit = false
		WHERE tenant_id = $1`, w.a.String()); err != nil {
		t.Fatal(err)
	}
	for percent, ok := range map[string]bool{"0": true, "50": false} {
		if err := placeAt(percent); ok != (err == nil) || (!ok && !refusedAt(err, "order")) {
			t.Errorf("a store order at %s%% once the store asks no sinal: err = %v, want accepted %v", percent, err, ok)
		}
	}
}

// TestPaymentAccounts_AuditNeverHoldsTheKey: the account's audit rows never
// carry its encrypted key, its key id (since 0030, code design section 11,
// M5) or its token hash, and the worker's daily refresh,
// which changes nothing but the refresh time, is no entry (ADR 0039,
// section 11).
func TestPaymentAccounts_AuditNeverHoldsTheKey(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	newAsaasAccount(t, w.a, "under_review")
	audited := func() int {
		var n int
		if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1
			AND table_name = 'payment_accounts'`, w.a.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := audited()
	for _, set := range []string{
		"last_refreshed_at = now(), version = version + 1, updated_at = now()",
		"state = 'approved', last_refreshed_at = now(), version = version + 1, updated_at = now()",
	} {
		if err := inScopeCommit(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE payment_accounts SET `+set)
			return err
		}); err != nil {
			t.Fatalf("%q as the system: %v", set, err)
		}
	}
	if got := audited(); got != before+1 {
		t.Errorf("audit rows after a refresh and a state change = %d, want %d (the state change only)", got, before+1)
	}
	var leaked int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1
		AND table_name = 'payment_accounts' AND (coalesce(old_row, '{}') ?| ARRAY['api_key_ciphertext', 'webhook_token_hash']
			OR coalesce(new_row, '{}') ?| ARRAY['api_key_ciphertext', 'webhook_token_hash']
			OR coalesce(old_row, '{}') ? 'api_key_key_id' OR coalesce(new_row, '{}') ? 'api_key_key_id'
			OR NOT coalesce(new_row, old_row) ? 'state')`, w.a.String()).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Errorf("%d audit rows of the account hold its key, key id or token hash, or lost its other columns", leaked)
	}
}

// TestClientOrders_StorePaysOnlineIsTheOnlyThingTheyLearnOfTheAccount:
// client_orders tells a client account, for its own orders only, whether
// the order's store has an approved Asaas account (Minhas encomendas then
// shows no PIX key); the payment tables themselves stay closed to it, and
// no other scope reads the flag (ADR 0039).
func TestClientOrders_StorePaysOnlineIsTheOnlyThingTheyLearnOfTheAccount(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	newAsaasAccount(t, c.w.a, "approved")
	newAsaasAccount(t, c.w.b, "under_review")
	flags := func(ctx context.Context, tx *sql.Tx) (map[string]bool, error) {
		rows, err := tx.QueryContext(ctx, `SELECT id::text, store_pays_online FROM client_orders`)
		if err != nil {
			return nil, err
		}
		defer func() { _ = rows.Close() }() // read to the end below
		out := map[string]bool{}
		for rows.Next() {
			var id string
			var online bool
			if err := rows.Scan(&id, &online); err != nil {
				return nil, err
			}
			out[id] = online
		}
		return out, rows.Err()
	}
	// The first account has an order in A (approved) and one in B (not);
	// the second only in A.
	for _, tc := range []struct {
		name    string
		account shared.ClientAccountID
		want    map[string]bool
	}{
		{"first", c.first, map[string]bool{c.firstOrders[0]: true, c.firstOrders[1]: false}},
		{"second", c.second, map[string]bool{c.secondOrder: true}},
	} {
		err := inScope(t, app, asClient(tc.account), func(ctx context.Context, tx *sql.Tx) error {
			got, err := flags(ctx, tx)
			if err != nil {
				return err
			}
			if !maps.Equal(got, tc.want) {
				t.Errorf("%s account reads %v, want %v", tc.name, got, tc.want)
			}
			for _, table := range []string{"payment_accounts", "charges", "charge_attempts"} {
				if n, err := count(ctx, tx, "SELECT count(*) FROM "+table); err != nil || n != 0 {
					t.Errorf("%s as the %s client: %d rows (err %v), want 0", table, tc.name, n, err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Store A's page sees its own orders' flag; a client with no order in
	// store C sees nothing of C's account; staff, the system and the rest
	// read no row.
	err := inScope(t, app, storePage(c.w), func(ctx context.Context, tx *sql.Tx) error {
		got, err := flags(ctx, tx)
		if err != nil {
			return err
		}
		for id, online := range got {
			if !online {
				t.Errorf("store A's page reads order %s as not paying online", id)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, scope := range map[string]appshared.Scope{
		"staff": storeA(c.w), "the system": systemScope(c.w), "no scope": {}, "a stranger client": asClient(shared.ClientAccountID(pgtest.NewID())),
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			got, err := flags(ctx, tx)
			if err != nil || len(got) != 0 {
				t.Errorf("client_orders in %s's scope: %v (err %v), want no row", name, got, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestPaymentAccounts_NoPolicyOpensTheKeyToTheStoreFunctionsInAClientScope:
// the flag Minhas encomendas reads comes through encomendo_online_fn, which
// sees an account's state and nothing else. encomendo_store_fn, which holds
// the key's column grant for the store page functions, reads no row of
// payment_accounts in a client account's scope, and encomendo_online_fn
// cannot read the key, the reference or the token hash at all.
func TestPaymentAccounts_NoPolicyOpensTheKeyToTheStoreFunctionsInAClientScope(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	newAsaasAccount(t, c.w.a, "approved")
	db := env.Seeder(t).DB()
	run := func(role, query string) (int, error) {
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }() // read-only
		if _, err := tx.ExecContext(t.Context(), setScopeSQL, "", "", c.first.String(), "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(t.Context(), `SET LOCAL ROLE `+role); err != nil {
			t.Fatal(err)
		}
		return count(t.Context(), tx, query)
	}
	if n, err := run("encomendo_store_fn", `SELECT count(*) FROM payment_accounts`); err != nil || n != 0 {
		t.Errorf("encomendo_store_fn in a client scope reads %d accounts (err %v), want 0", n, err)
	}
	if n, err := run("encomendo_online_fn", `SELECT count(*) FROM payment_accounts WHERE state = 'approved' AND tenant_id = '`+c.w.a.String()+`'`); err != nil || n != 1 {
		t.Errorf("encomendo_online_fn reads %d of store A's approved account (err %v), want 1", n, err)
	}
	for _, column := range []string{"api_key_ciphertext", "account_ref", "webhook_token_hash", "installment_cost"} {
		if _, err := run("encomendo_online_fn", `SELECT count(`+column+`) FROM payment_accounts`); !refused(err) {
			t.Errorf("encomendo_online_fn reads %s: err = %v, want a refusal", column, err)
		}
	}
	// A tenant with no user, client or store page (an invitation's scope):
	// nothing. The staff scope's own read of the table is the table's, not
	// this role's.
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }() // read-only
	if _, err := tx.ExecContext(t.Context(), setScopeSQL, c.w.a.String(), "", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), `SET LOCAL ROLE encomendo_online_fn`); err != nil {
		t.Fatal(err)
	}
	if n, err := count(t.Context(), tx, `SELECT count(*) FROM payment_accounts`); err != nil || n != 0 {
		t.Errorf("encomendo_online_fn in a tenant-only scope reads %d accounts (err %v), want 0", n, err)
	}
}

// TestOnlineFnRole: encomendo_online_fn logs in as nobody, bypasses nothing,
// inherits nothing, is held by encomendo_owner without its grants, owns
// store_takes_online alone, and reads an account's tenant and state only,
// through one policy, and since 0046 a store's id and status, through one
// policy of a client's scope bounded by the client's own orders, whose
// store and client it reads through one more (tenant_isolation opens the
// store page's own row; ADR 0049 C29).
func TestOnlineFnRole(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var login, super, bypass, inherit, ownerInherits bool
	if err := db.QueryRowContext(t.Context(), `SELECT r.rolcanlogin, r.rolsuper, r.rolbypassrls, r.rolinherit,
		m.inherit_option FROM pg_roles r
		JOIN pg_auth_members m ON m.roleid = r.oid AND m.member = 'encomendo_owner'::regrole
		WHERE r.rolname = 'encomendo_online_fn'`).Scan(&login, &super, &bypass, &inherit, &ownerInherits); err != nil {
		t.Fatal(err)
	}
	if login || super || bypass || inherit || ownerInherits {
		t.Errorf("encomendo_online_fn login %v super %v bypassrls %v inherit %v, owner inherits it %v; want all false",
			login, super, bypass, inherit, ownerInherits)
	}
	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"owned": {`SELECT p.proname || ' ' || p.prosecdef FROM pg_proc p WHERE p.proowner = 'encomendo_online_fn'::regrole
			UNION ALL SELECT c.relname FROM pg_class c WHERE c.relowner = 'encomendo_online_fn'::regrole`,
			[]string{"store_takes_online true"}},
		"table grants": {`SELECT table_name || ' ' || privilege_type FROM information_schema.role_table_grants
			WHERE grantee = 'encomendo_online_fn'`, nil},
		"column grants": {`SELECT table_name || '.' || column_name || ' ' || privilege_type FROM information_schema.column_privileges
			WHERE grantee = 'encomendo_online_fn'`, []string{"orders.client_account_id SELECT", "orders.tenant_id SELECT",
			"payment_accounts.state SELECT", "payment_accounts.tenant_id SELECT", "tenants.id SELECT", "tenants.status SELECT"}},
		"policies": {`SELECT tablename || '.' || policyname || ' ' || cmd FROM pg_policies
			WHERE 'encomendo_online_fn' = ANY(roles)`, []string{"orders.online_fn_read SELECT", "payment_accounts.online_fn_read SELECT",
			"tenants.online_fn_read SELECT"}},
		"store_fn's policies on accounts": {`SELECT policyname FROM pg_policies WHERE tablename = 'payment_accounts'
			AND 'encomendo_store_fn' = ANY(roles)`, []string{"store_fn_read"}},
	} {
		if got := tableNames(t, db, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}
