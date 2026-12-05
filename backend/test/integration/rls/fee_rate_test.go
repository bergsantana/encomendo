//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestTenants_FeeRateIsThePlatforms: the store's Taxa do Encomendo
// (tenants.fee_basis_points, 0042) is read wherever tenants is read, starts
// at 1%, and only the platform sets it: encomendo_app may neither update it
// nor name it when it inserts a store, and the column holds 1 to 1000 only
// (ADR 0048 choice E).
func TestTenants_FeeRateIsThePlatforms(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for name, scope := range map[string]appshared.Scope{"staff": storeA(w), "store page": storePage(w), "system": systemScope(w)} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			n, err := count(ctx, tx, `SELECT fee_basis_points FROM tenants WHERE id = $1`, w.a.String())
			if err == nil && n != 100 {
				t.Errorf("%s reads the rate %d, want 100", name, n)
			}
			return err
		})
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, stmt := range map[string]string{
		"update": `UPDATE tenants SET fee_basis_points = 1 WHERE id = $1`,
		"insert": `INSERT INTO tenants (id, slug, name, fee_basis_points) VALUES ($1, 'loja-taxa', 'Loja', 1)`,
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt, w.a.String())
			return err
		})
		if !refused(err) {
			t.Errorf("the owner's %s of the rate: err = %v, want 42501", name, err)
		}
	}
	db := env.Seeder(t).DB()
	for _, bp := range []int{0, 1001} {
		if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET fee_basis_points = $2 WHERE id = $1`, w.a.String(), bp); sqlState(err) != "23514" {
			t.Errorf("a rate of %d basis points: err = %v, want 23514", bp, err)
		}
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET fee_basis_points = 250 WHERE id = $1`, w.a.String()); err != nil {
		t.Errorf("the platform sets 2,5%%: %v", err)
	}
}

// TestPaymentAccounts_AnticipationPayer: who pays anticipation (0042, ADR
// 0048 choice H) starts as the store, takes store or client only, and is
// changed only by the store's own staff; the audit trigger records it.
func TestPaymentAccounts_AnticipationPayer(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved")
	app := env.Open(t, pgtest.App)
	if got := pick(t, `SELECT anticipation_payer FROM payment_accounts WHERE tenant_id = $1`, w.a.String()); got != "store" {
		t.Errorf("a new account's anticipation payer = %q, want store", got)
	}
	const set = `UPDATE payment_accounts SET anticipation_payer = $2 WHERE tenant_id = $1`
	for name, scope := range map[string]appshared.Scope{
		"store B's staff": {TenantID: w.b, UserID: w.ownerB}, "store page": storePage(w), "invitation": noUser(w), "empty": {},
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, set, w.a.String(), "client")
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 0 {
				t.Errorf("%s changed %d of store A's accounts", name, n)
			}
			return nil
		})
		if err != nil && !refused(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, set, w.a.String(), "both")
		return err
	})
	if sqlState(err) != "23514" {
		t.Errorf("an unknown payer: err = %v, want 23514", err)
	}
	err = inScopeCommit(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, set, w.a.String(), "client")
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				t.Errorf("store A's staff changed %d accounts, want 1", n)
			}
		}
		return err
	})
	if err != nil {
		t.Fatalf("store A's staff: %v", err)
	}
	if got := pick(t, `SELECT count(*)::text FROM audit_log WHERE tenant_id = $1 AND table_name = 'payment_accounts'
		AND action = 'update' AND new_row ->> 'anticipation_payer' = 'client' AND old_row ->> 'anticipation_payer' = 'store'`,
		w.a.String()); got != "1" {
		t.Errorf("audit entries of the change = %s, want 1", got)
	}
}

// TestStoreAddChargeAttempt_FeeRateAndAnticipation: the store page records
// an attempt only at the store's own fee rate, and its anticipation
// estimate and source both or neither, on a card only, above zero (0042,
// ADR 0048 choices E and G); a refusal is 22023.
func TestStoreAddChargeAttempt_FeeRateAndAnticipation(t *testing.T) {
	t.Parallel()
	w := seed(t)
	newAsaasAccount(t, w.a, "approved")
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	p := oldStoreOrder(t, w.a)
	open := pick(t, `INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency, origin, expires_at, state, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'balance', 30000, 'BRL', 'staff', now() + interval '3 days', 'open', gen_random_uuid())
		RETURNING id`, w.a.String(), p.order)
	const add = `SELECT store_add_charge_attempt($1, $2, gen_random_uuid(), 'pay_' || md5(random()::text), $3, $4, $5,
		$6, 300, $7, $8, $9, NULL, $10, NULL, $11)`
	type args struct {
		method                 string
		installments, cardCost int
		rate                   any
		anticipation, source   any
		installment, code, url any
	}
	card := func(rate, anticipation, source any) args {
		return args{"card", 3, 1086, rate, anticipation, source, "ins_1", nil, "https://www.asaas.com/i/1"}
	}
	pix := func(rate, anticipation, source any) args {
		return args{"pix", 1, 0, rate, anticipation, source, nil, "000201", nil}
	}
	try := func(a args) error {
		return inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			var added bool
			if err := tx.QueryRowContext(ctx, add, p.token, open, a.installment, a.method, a.installments, a.cardCost,
				a.rate, a.anticipation, a.source, a.code, a.url).Scan(&added); err != nil {
				return err
			}
			if !added {
				t.Errorf("%+v: added = false, want true", a)
			}
			return nil
		})
	}
	for name, c := range map[string]struct {
		a    args
		code string
	}{
		"a Pix at the store's rate":              {pix(100, nil, nil), ""},
		"a card with its estimate":               {card(100, 1086, "table"), ""},
		"a card with Asaas's rates":              {card(100, 900, "asaas"), ""},
		"a card with no estimate":                {card(100, nil, nil), ""},
		"a rate that is not the store's":         {pix(250, nil, nil), "22023"},
		"a rate of zero":                         {pix(0, nil, nil), "22023"},
		"no rate":                                {pix(nil, nil, nil), "22023"},
		"an estimate without its source":         {card(100, 1086, nil), "22023"},
		"a source without its estimate":          {card(100, nil, "table"), "22023"},
		"an estimate on a Pix":                   {pix(100, 300, "table"), "22023"},
		"an estimate of zero":                    {card(100, 0, "table"), "22023"},
		"an unknown source":                      {card(100, 1086, "guess"), "22023"},
		"an estimate above what the client pays": {card(100, 40000, "table"), "22023"},
	} {
		if err := try(c.a); sqlState(err) != c.code || (c.code == "" && err != nil) {
			t.Errorf("%s: err = %v, want code %q", name, err, c.code)
		}
	}

	// A committed attempt keeps what the store page sent.
	err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var added bool
		return tx.QueryRowContext(ctx, `SELECT store_add_charge_attempt($1, $2, gen_random_uuid(), 'pay_kept', 'ins_kept', 'card',
			3, 1086, 300, 100, 1500, 'asaas', NULL, NULL, NULL, 'https://www.asaas.com/i/kept')`, p.token, open).Scan(&added)
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := pick(t, `SELECT fee_basis_points || ' ' || anticipation_cents || ' ' || anticipation_source FROM charge_attempts
		WHERE tenant_id = $1 AND provider_payment_id = 'pay_kept'`, w.a.String()); got != "100 1500 asaas" {
		t.Errorf("stored attempt = %q, want 100 1500 asaas", got)
	}

	// Once the platform sets the store's rate, the store page prices with it
	// and the old rate is refused.
	if _, err := db.ExecContext(t.Context(), `UPDATE tenants SET fee_basis_points = 250 WHERE id = $1`, w.a.String()); err != nil {
		t.Fatal(err)
	}
	if err := try(pix(250, nil, nil)); err != nil {
		t.Errorf("an attempt at the store's new rate: %v", err)
	}
	if err := try(pix(100, nil, nil)); sqlState(err) != "22023" {
		t.Errorf("an attempt at the store's old rate: err = %v, want 22023", err)
	}
}

// TestChargeAttempts_FeeRateColumns: every attempt names its rate (no
// default after the backfill of 0042); encomendo_app changes neither the
// rate nor the estimate of a stored attempt, and the store page's role
// writes them but reads neither.
func TestChargeAttempts_FeeRateColumns(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	_, err := db.ExecContext(t.Context(), `WITH `+cteCustomer+`, `+cteOrder+`, `+cteCharge+`
		INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, method, amount_cents, currency, fee_cents)
		SELECT tenant_id, gen_random_uuid(), id, 'pay_norate', 'pix', 50000, 'BRL', 500 FROM ch`, w.a.String())
	if sqlState(err) != "23502" {
		t.Errorf("an attempt with no rate: err = %v, want 23502", err)
	}
	got := tableNames(t, db, `SELECT r || ' ' || c || ' ' || p FROM unnest(ARRAY['encomendo_app', 'encomendo_store_fn']) AS r,
		unnest(ARRAY['fee_basis_points', 'anticipation_cents', 'anticipation_source']) AS c,
		unnest(ARRAY['SELECT', 'INSERT', 'UPDATE']) AS p
		WHERE has_column_privilege(r, 'charge_attempts', c, p)`)
	want := []string{
		"encomendo_app anticipation_cents INSERT", "encomendo_app anticipation_cents SELECT",
		"encomendo_app anticipation_source INSERT", "encomendo_app anticipation_source SELECT",
		"encomendo_app fee_basis_points INSERT", "encomendo_app fee_basis_points SELECT",
		"encomendo_store_fn anticipation_cents INSERT", "encomendo_store_fn anticipation_source INSERT",
		"encomendo_store_fn fee_basis_points INSERT",
	}
	if len(got) != len(want) {
		t.Fatalf("privileges = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("privileges = %v, want %v", got, want)
			break
		}
	}
	var storeFn string
	if err := db.QueryRowContext(t.Context(), `SELECT string_agg(c, ' ' ORDER BY c) FROM unnest(ARRAY['anticipation',
		'anticipation_payer', 'installment_cost']) AS c WHERE has_column_privilege('encomendo_store_fn', 'payment_accounts', c,
		'SELECT')`).Scan(&storeFn); err != nil || storeFn != "anticipation anticipation_payer installment_cost" {
		t.Errorf("encomendo_store_fn reads %q of the account (%v)", storeFn, err)
	}
	if err := db.QueryRowContext(t.Context(), `SELECT has_column_privilege('encomendo_store_fn', 'tenants', 'fee_basis_points',
		'SELECT')::text || ' ' || has_column_privilege('encomendo_store_fn', 'tenants', 'fee_basis_points', 'UPDATE')::text`).
		Scan(&storeFn); err != nil || storeFn != "true false" {
		t.Errorf("encomendo_store_fn's read and update of the store's rate = %q (%v), want true false", storeFn, err)
	}
}

// TestMigration0042_UpDownUp: 0042 backfills every attempt made before it
// at 1% and leaves no default behind, starts every store at 1% and every
// account with the store paying anticipation; it goes down with an
// estimate stored, giving back 0041's store functions and grants, and comes
// up again, as CI runs it.
func TestMigration0042_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 41); err != nil {
		t.Fatalf("up to 41: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	tenant := pgtest.NewID().String()
	if _, err := db.ExecContext(ctx, `INSERT INTO tenants (id, slug, name) VALUES ($1, 'loja-taxa', 'Loja')`, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `WITH `+cteCustomer+`, `+cteOrder+`, `+cteCharge+`,
		att AS (INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, method, installments, amount_cents,
			currency, card_cost_cents, fee_cents)
		SELECT tenant_id, gen_random_uuid(), id, 'pay_before', 'card', 3, 50000, 'BRL', 1500, 515 FROM ch)
		INSERT INTO payment_accounts (tenant_id, id, webhook_token_hash, account_ref, installment_cost, terms_version,
			terms_accepted_by, terms_accepted_at)
		VALUES ($1, gen_random_uuid(), gen_random_bytes(32), 'ref_0123456789abcdefghijkl', 'store', '2026-12-02',
			gen_random_uuid(), now())`, tenant); err != nil {
		t.Fatalf("write an attempt and an account at 41: %v", err)
	}
	if _, err := provider.UpTo(ctx, 42); err != nil {
		t.Fatalf("up to 42: %v", err)
	}
	var got string
	if err := db.QueryRowContext(ctx, `SELECT a.fee_basis_points || ' ' || (a.anticipation_cents IS NULL) || ' ' ||
			t.fee_basis_points || ' ' || p.anticipation_payer || ' ' ||
			(SELECT count(*) FROM information_schema.columns WHERE table_name = 'charge_attempts'
				AND column_name = 'fee_basis_points' AND column_default IS NULL)
		FROM charge_attempts a, tenants t, payment_accounts p
		WHERE a.provider_payment_id = 'pay_before' AND t.id = $1 AND p.tenant_id = $1`, tenant).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "100 true 100 store 1" {
		t.Errorf("after 0042: %q, want the attempt at 100 with no estimate, the store at 100 paid by the store, no default", got)
	}
	if _, err := db.ExecContext(ctx, `UPDATE charge_attempts SET anticipation_cents = 1300, anticipation_source = 'table'
		WHERE provider_payment_id = 'pay_before'`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 41); err != nil {
		t.Fatalf("down to 41: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM information_schema.columns WHERE table_schema = 'public'
			AND column_name IN ('fee_basis_points', 'anticipation_cents', 'anticipation_source', 'anticipation_payer'))
		+ (SELECT count(*) FROM pg_proc WHERE proname = 'store_add_charge_attempt' AND pronargs <> 13)
		+ (SELECT count(*) FROM pg_proc WHERE proname = 'store_payment_settings' AND array_length(proallargtypes, 1) <> 2)
		+ (SELECT count(*) FROM pg_proc WHERE proname IN ('store_add_charge_attempt', 'store_payment_settings')
			AND proowner <> 'encomendo_store_fn'::regrole)
		+ (SELECT count(*) FROM pg_proc WHERE proname IN ('store_add_charge_attempt', 'store_payment_settings')
			AND NOT has_function_privilege('encomendo_app', oid, 'EXECUTE'))
		+ (CASE WHEN has_column_privilege('encomendo_store_fn', 'payment_accounts', 'anticipation', 'SELECT') THEN 1 ELSE 0 END)
		+ (CASE WHEN has_table_privilege('encomendo_app', 'tenants', 'INSERT') THEN 0 ELSE 1 END)`).Scan(&left); err != nil || left != 0 {
		t.Errorf("objects of 0042 left after down = %d (err %v), want 0", left, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}
