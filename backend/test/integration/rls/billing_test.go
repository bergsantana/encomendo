//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// brToday is the billing day in SQL, as billing.Today gives it in Go and
// subscriptions_staff_guard reads it (0045).
const brToday = `(now() AT TIME ZONE 'America/Sao_Paulo')::date`

// The parent rows of a billing insert for the tenant in $1: the store's
// subscription, made when the store has none (a seeded store already has
// one, and a CTE's read of the table sees the rows from before the
// statement), and a proration, which no unique key holds.
const (
	cteSubscription = `s0 AS (INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version)
			VALUES ($1::uuid, gen_random_uuid(), 'trialing', 'profissional', 'monthly', 1)
			ON CONFLICT (tenant_id) DO NOTHING RETURNING tenant_id, id),
		s AS (SELECT tenant_id, id FROM s0 UNION ALL SELECT tenant_id, id FROM subscriptions WHERE tenant_id = $1::uuid)`
	cteInvoice = `inv AS (INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle,
			plan_version, period_start, period_end, amount_cents, due_date, issued_at)
		SELECT tenant_id, gen_random_uuid(), id, 'proration', 'avancado', 'monthly', 1, d, d + 30, 4000, d, now()
		FROM s, (SELECT current_date - (random() * 100000)::int AS d) day RETURNING tenant_id, id)`
)

// billingTables are the tenant tables of 0045_billing (ADR 0049): all five
// under system_or_staff and the fence. Staff insert only a new store's
// subscription here; what else they may insert is checked below.
var billingTables = []tenantTable{
	{
		name: "subscriptions", column: "tenant_id", grants: "siu", set: "asaas_subscription_id = 'sub_x'", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version)
			VALUES ($1::uuid, gen_random_uuid(), 'trialing', 'profissional', 'monthly', 1)`),
	},
	{
		name: "billing_invoices", column: "tenant_id", grants: "siu", set: "due_date = current_date", seeded: true,
		systemOrStaff: true, systemWrites: true,
		insert: insertSQL(`WITH ` + cteSubscription + `, ` + cteInvoice + ` SELECT 1`),
	},
	{
		name: "billing_payments", column: "tenant_id", grants: "siu", set: "state = 'cancelled'", seeded: true,
		systemOrStaff: true, systemWrites: true,
		insert: insertSQL(`WITH ` + cteSubscription + `, ` + cteInvoice + `
			INSERT INTO billing_payments (tenant_id, id, invoice_id, source, amount_cents)
			SELECT tenant_id, gen_random_uuid(), id, 'one_off', 4000 FROM inv`),
	},
	{
		// Written only by 0046's asaas_billing_event: encomendo_app has no
		// INSERT.
		name: "billing_events", column: "tenant_id", grants: "su", set: "attempts = 1", seeded: true,
		systemOrStaff: true, systemReads: true,
		insert: insertSQL(`INSERT INTO billing_events (tenant_id, id, asaas_event_id, event_type, body)
			VALUES ($1::uuid, gen_random_uuid(), 'evt_' || md5(random()::text), 'PAYMENT_RECEIVED', '{}')`),
	},
	{
		// Append-only: the e-mails sent.
		name: "billing_notices", column: "tenant_id", grants: "si", set: "kind = 'other'", seeded: true,
		systemOrStaff: true, systemReads: true, systemWrites: true,
		insert: insertSQL(`INSERT INTO billing_notices (tenant_id, id, kind, notice_date)
			VALUES ($1::uuid, gen_random_uuid(), 'trial_ending', current_date + (random() * 100000)::int)`),
	},
}

// TestBillingTables_NoScopeWithoutAUserOrTheSystem: the store page, an
// invitation's scope and a client's (with or without a store) read none of
// the billing tables and write none, though store A's rows exist (ADR 0049
// section 12; rule 7: a client never learns of the store's bill).
func TestBillingTables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	scopes := map[string]appshared.Scope{
		"store page": storePage(w), "invitation": noUser(w), "client": {ClientAccountID: w.account},
		"client of the store": {TenantID: w.a, ClientAccountID: w.account},
	}
	for _, tt := range billingTables {
		for name, scope := range scopes {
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

// TestBillingPlans_ReadOnlyEverywhere: the catalogue is read in every scope
// and written in none (C2): a price change is a migration.
func TestBillingPlans_ReadOnlyEverywhere(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for name, scope := range map[string]appshared.Scope{
		"no scope": {}, "store A": storeA(w), "system": {TenantID: w.a, System: true}, "store page": storePage(w),
		"client": {ClientAccountID: w.account},
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			if n, err := count(ctx, tx, "SELECT count(*) FROM billing_plans"); err != nil || n != 6 {
				t.Errorf("billing_plans in %s: %d rows (err %v), want 6", name, n, err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{
			`INSERT INTO billing_plans (key, cycle, version, price_cents, fee_basis_points, rank) VALUES ('basico', 'monthly', 2, 1, 1, 1)`,
			`UPDATE billing_plans SET fee_basis_points = 1`,
			`DELETE FROM billing_plans`,
		} {
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, query)
				return err
			})
			if !refused(err) {
				t.Errorf("%q in %s: err = %v, want 42501", query, name, err)
			}
		}
	}
}

// billingStore is a store with its owner and its subscription, written by
// the superuser and moved to the shape under test by the system scope.
type billingStore struct {
	tenant shared.TenantID
	owner  shared.UserID
	sub    string
}

// newBillingStore makes a store whose subscription is then set, in the
// system scope, by set (an UPDATE's SET clause; empty for the row every
// store starts with); invoices are statements run the same way, with $1
// the store and $2 the subscription.
func newBillingStore(t *testing.T, set string, invoices ...string) billingStore {
	t.Helper()
	s := env.Seeder(t)
	b := billingStore{owner: s.User()}
	b.tenant = s.Tenant(b.owner)
	b.sub = pgtest.NewID().String()
	if _, err := s.DB().ExecContext(t.Context(), `INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle,
		plan_version) VALUES ($1, $2, 'trialing', 'profissional', 'monthly', 1)`, b.tenant.String(), b.sub); err != nil {
		t.Fatal(err)
	}
	var stmts []string
	if set != "" {
		stmts = append(stmts, "UPDATE subscriptions SET "+set+" WHERE tenant_id = $1 AND id = $2")
	}
	b.asSystem(t, append(stmts, invoices...)...)
	return b
}

// asSystem runs stmts as encomendo_app in the store's system scope, the
// worker's, and commits; each may name $1 the store and $2 the
// subscription.
func (b billingStore) asSystem(t *testing.T, stmts ...string) {
	t.Helper()
	app := env.Open(t, pgtest.App)
	err := inScopeCommit(t, app, appshared.Scope{TenantID: b.tenant, System: true}, func(ctx context.Context, tx *sql.Tx) error {
		for _, stmt := range stmts {
			if _, err := tx.ExecContext(ctx, stmt, named(stmt, b.tenant.String(), b.sub)...); err != nil {
				return stmtErr(stmt, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("as the system: %v", err)
	}
}

// staff runs stmt as the store's owner, with $1 the store, $2 the
// subscription and $3 the owner (as many as stmt names: Postgres types
// every argument it is given), and reports the error and the rows it
// changed. It rolls back.
func (b billingStore) staff(t *testing.T, stmt string) (int64, error) {
	t.Helper()
	args := named(stmt, b.tenant.String(), b.sub, b.owner.String())
	var n int64
	err := inScope(t, env.Open(t, pgtest.App), appshared.Scope{TenantID: b.tenant, UserID: b.owner},
		func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, stmt, args...)
			if err != nil {
				return err
			}
			n, err = res.RowsAffected()
			return err
		})
	return n, err
}

// named returns the first args up to the highest $n stmt names: Postgres
// must type every argument it is given.
func named(stmt string, args ...any) []any {
	for len(args) > 0 && !strings.Contains(stmt, fmt.Sprintf("$%d", len(args))) {
		args = args[:len(args)-1]
	}
	return args
}

// invoiceSQL is a system insert of an invoice of the subscription: kind,
// state (with paid_at or void_reason to match) and the period's start as
// SQL expressions; a month long, due on its start, at R$ 50,00.
func invoiceSQL(kind, state, start string) string {
	paid, reason := "NULL::timestamptz", "NULL"
	switch state {
	case "'paid'":
		paid = "now()"
	case "'void'":
		reason = "'reissued'"
	}
	return `INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version,
		period_start, period_end, amount_cents, due_date, state, paid_at, void_reason, issued_at)
		VALUES ($1, gen_random_uuid(), $2, ` + kind + `, 'basico', 'monthly', 1, ` + start + `, (` + start +
		` + interval '1 month')::date, 5000, ` + start + `, ` + state + `, ` + paid + `, ` + reason + `, now())`
}

// The shapes the guard is tested on. A paid period started ten days ago; an
// unpaid one is due today; past due ran two days. Each is on Básico mensal
// unless its function names another plan.
func activePaidOn(plan string) string {
	return `state = 'active', plan_key = '` + plan + `', period_start = ` + brToday + ` - 10,
		period_end = (` + brToday + ` - 10 + interval '1 month')::date`
}

func pastDueOn(plan string) string {
	return `state = 'past_due', plan_key = '` + plan + `', period_start = ` + brToday + ` - 2,
		period_end = (` + brToday + ` - 2 + interval '1 month')::date, grace_ends_on = ` + brToday + ` + 6`
}

// paidEnd is the end of activePaid's period, for a shape's own SET clause,
// which reads the row from before it.
const paidEnd = `(` + brToday + ` - 10 + interval '1 month')::date`

var (
	activePaid        = activePaidOn("basico")
	activePaidInvoice = invoiceSQL("'first'", "'paid'", brToday+" - 10")
	activeUnpaid      = `state = 'active', plan_key = 'basico', period_start = ` + brToday + `,
		period_end = (` + brToday + ` + interval '1 month')::date`
	activeUnpaidInvoice = invoiceSQL("'first'", "'open'", brToday)
	pastDue             = pastDueOn("basico")
	pastDueInvoice      = invoiceSQL("'first'", "'open'", brToday+" - 2")
	trialStarted        = `trial_ends_on = ` + brToday + ` + 10`
)

// TestSubscriptions_StaffGuard: outside the system scope, staff change only
// what ADR 0049 section 12 gives them (subscriptions_staff_guard), with a
// 42501 for everything else.
func TestSubscriptions_StaffGuard(t *testing.T) {
	t.Parallel()
	refusedCases := []struct {
		name, shape, invoice, set string
	}{
		{"a state move", activePaid, activePaidInvoice, `state = 'past_due', grace_ends_on = current_date + 7`},
		{"the trial's end", trialStarted, "", `trial_ends_on = trial_ends_on + 30`},
		{"the period's start", activePaid, activePaidInvoice, `period_start = period_start - 1`},
		{"the period's end", activePaid, activePaidInvoice, `period_end = period_end + 30`},
		{"the grace", pastDue, pastDueInvoice, `grace_ends_on = grace_ends_on + 30`},
		{"the suspension", pastDue, pastDueInvoice, `suspended_at = now()`},
		{"a lower plan on a paid period", activePaidOn("avancado"), activePaidInvoice, `plan_key = 'profissional'`},
		{"another cycle on a paid period", activePaid, activePaidInvoice,
			`plan_key = 'avancado', plan_cycle = 'yearly'`},
		{"a plan during the trial", trialStarted, "", `plan_key = 'avancado'`},
		{"a cancel at once on a paid period", activePaid, activePaidInvoice,
			`state = 'cancelled', cancel_effective_on = ` + brToday + `, cancel_requested_by = $3, cancel_requested_at = now()`},
		{"a cancel at once dated tomorrow", pastDue, pastDueInvoice,
			`state = 'cancelled', grace_ends_on = NULL, cancel_effective_on = ` + brToday + ` + 1, cancel_requested_by = $3,
			cancel_requested_at = now()`},
		{"a cancel for someone else", activePaid, activePaidInvoice,
			`cancel_effective_on = period_end, cancel_requested_by = gen_random_uuid(), cancel_requested_at = now()`},
		{"a cancel after the paid period", activePaid, activePaidInvoice,
			`cancel_effective_on = period_end + 30, cancel_requested_by = $3, cancel_requested_at = now()`},
		{"a cancel at once while active and paid", activePaid, activePaidInvoice,
			`cancel_effective_on = ` + brToday + `, cancel_requested_by = $3, cancel_requested_at = now()`},
		{"a pending cancel moved", activePaid + `, cancel_effective_on = ` + paidEnd + `, cancel_requested_by = gen_random_uuid(),
			cancel_requested_at = now()`, activePaidInvoice, `cancel_effective_on = period_end + 30, cancel_requested_by = $3`},
		{"a cancel withdrawn on its day", activePaid + `, cancel_effective_on = ` + brToday + `,
			cancel_requested_by = gen_random_uuid(), cancel_requested_at = now()`, activePaidInvoice,
			`cancel_effective_on = NULL, cancel_requested_by = NULL, cancel_requested_at = NULL`},
		{"a cancelled subscription's cancel cleared", `state = 'cancelled', cancel_effective_on = ` + brToday + ` - 3,
			cancel_requested_by = gen_random_uuid(), cancel_requested_at = now(), trial_ends_on = ` + brToday + ` - 3`, "",
			`cancel_effective_on = NULL, cancel_requested_by = NULL, cancel_requested_at = NULL`},
		{"another Asaas customer", `asaas_customer_id = 'cus_1'`, "", `asaas_customer_id = 'cus_2'`},
		{"an Asaas subscription", "", "", `asaas_subscription_id = 'sub_of_another_store'`},
		{"an upgrade that moves the period's end", activePaid, activePaidInvoice,
			`plan_key = 'profissional', period_end = period_end + 365`},
		{"an upgrade while a proration is open", activePaid, activePaidInvoice + `;
			` + invoiceSQL("'proration'", "'open'", "current_date"), `plan_key = 'avancado'`},
		{"a cancel while a proration is open", activePaid, activePaidInvoice + `;
			` + invoiceSQL("'proration'", "'open'", "current_date"),
			`cancel_effective_on = period_end, cancel_requested_by = $3, cancel_requested_at = now()`},
		{"terms accepted for someone else", "", "",
			`terms_version = 2, terms_accepted_by = gen_random_uuid(), terms_accepted_at = now()`},
		{"an unpaid period's change without its new end", activeUnpaid, activeUnpaidInvoice,
			`plan_key = 'avancado', plan_cycle = 'yearly'`},
	}
	for _, c := range refusedCases {
		t.Run("refuses "+c.name, func(t *testing.T) {
			t.Parallel()
			b := newBillingStore(t, c.shape, nonEmpty(c.invoice)...)
			if _, err := b.staff(t, `UPDATE subscriptions SET `+c.set+` WHERE tenant_id = $1 AND id = $2`); !refused(err) {
				t.Errorf("staff %s: err = %v, want 42501", c.name, err)
			}
		})
	}
	allowed := []struct {
		name, shape, invoice, set string
	}{
		{"an upgrade on a paid period", activePaid, activePaidInvoice, `plan_key = 'profissional'`},
		{"a cancel at once while past due", pastDue, pastDueInvoice,
			`state = 'cancelled', grace_ends_on = NULL, cancel_effective_on = ` + brToday + `, cancel_requested_by = $3,
			cancel_requested_at = now()`},
		{"a cancel at once with the period's invoice due today", activeUnpaid, activeUnpaidInvoice,
			`state = 'cancelled', cancel_effective_on = ` + brToday + `, cancel_requested_by = $3, cancel_requested_at = now()`},
		{"a change of an unpaid period, with its new end", activeUnpaid, activeUnpaidInvoice,
			`plan_key = 'avancado', plan_cycle = 'yearly', period_end = (period_start + interval '1 year')::date`},
		{"a lower plan while past due, the period kept", pastDueOn("profissional"), pastDueInvoice,
			`plan_key = 'basico'`},
		{"a cancel at the paid period's end", activePaid, activePaidInvoice,
			`cancel_effective_on = period_end, cancel_requested_by = $3, cancel_requested_at = now(), pending_plan_key = NULL`},
		{"a cancel at the trial's end", trialStarted, "",
			`cancel_effective_on = trial_ends_on, cancel_requested_by = $3, cancel_requested_at = now()`},
		{"a cancel withdrawn before its day", activePaid + `, cancel_effective_on = ` + paidEnd + `,
			cancel_requested_by = gen_random_uuid(), cancel_requested_at = now()`, activePaidInvoice,
			`cancel_effective_on = NULL, cancel_requested_by = NULL, cancel_requested_at = NULL`},
		{"a pending change", activePaid, activePaidInvoice, `pending_plan_key = 'basico', pending_plan_cycle = 'yearly',
			pending_plan_version = 1, pending_effective_on = period_end`},
		{"the details, the terms and the Asaas customer", "", "", `billing_name = 'Alta RPM Ltda',
			billing_email = 'dono@altarpm.com.br', billing_document_masked = '**.345.678/0001-**', terms_version = 2,
			terms_accepted_by = $3, terms_accepted_at = now(), asaas_customer_id = 'cus_' || gen_random_uuid(),
			version = version + 1, updated_at = now()`},
	}
	for _, c := range allowed {
		t.Run("allows "+c.name, func(t *testing.T) {
			t.Parallel()
			b := newBillingStore(t, c.shape, nonEmpty(c.invoice)...)
			if n, err := b.staff(t, `UPDATE subscriptions SET `+c.set+` WHERE tenant_id = $1 AND id = $2`); err != nil || n != 1 {
				t.Errorf("staff %s: %d rows, err = %v; want 1 and no error", c.name, n, err)
			}
		})
	}
}

// nonEmpty splits statements joined by ";" and drops empty ones.
func nonEmpty(stmts string) []string {
	var out []string
	for _, stmt := range strings.Split(stmts, ";") {
		if strings.TrimSpace(stmt) != "" {
			out = append(out, stmt)
		}
	}
	return out
}

// TestSubscriptions_StaffNeverPostponeTheWorker: a staff write keeps an
// earlier next_action_at, so it can never put off a past due mark or a
// suspension, nor date a trial not started; an earlier one is taken, and
// the system writes any.
func TestSubscriptions_StaffNeverPostponeTheWorker(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activePaid+`, next_action_at = now() + interval '1 day'`, activePaidInvoice)
	app := env.Open(t, pgtest.App)
	read := func(ctx context.Context, tx *sql.Tx) (string, error) {
		var hours string
		err := tx.QueryRowContext(ctx, `SELECT round(extract(epoch FROM next_action_at - now()) / 3600)::text
			FROM subscriptions WHERE id = $1`, b.sub).Scan(&hours)
		return hours, err
	}
	for set, want := range map[string]string{
		"next_action_at = now() + interval '30 days'": "24", "next_action_at = NULL": "24",
		"next_action_at = now() + interval '2 hours'": "2",
	} {
		err := inScope(t, app, appshared.Scope{TenantID: b.tenant, UserID: b.owner}, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, "UPDATE subscriptions SET "+set+" WHERE id = $1", b.sub); err != nil {
				return err
			}
			got, err := read(ctx, tx)
			if err == nil && got != want {
				t.Errorf("staff %s: next action in %s hours, want %s", set, got, want)
			}
			return err
		})
		if err != nil {
			t.Fatalf("staff %s: %v", set, err)
		}
	}
	err := inScope(t, app, appshared.Scope{TenantID: b.tenant, System: true}, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE subscriptions SET next_action_at = now() + interval '30 days' WHERE id = $1",
			b.sub); err != nil {
			return err
		}
		got, err := read(ctx, tx)
		if err == nil && got != "720" {
			t.Errorf("the system's later next action: in %s hours, want 720", got)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// A trial not started has no next step, which is how the worker finds
	// it: staff cannot take it off that list.
	fresh := newBillingStore(t, "")
	var none bool
	err = inScope(t, app, appshared.Scope{TenantID: fresh.tenant, UserID: fresh.owner}, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET next_action_at = '2099-01-01' WHERE id = $1`, fresh.sub); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT next_action_at IS NULL FROM subscriptions WHERE id = $1`, fresh.sub).Scan(&none)
	})
	if err != nil || !none {
		t.Errorf("staff dating a trial not started: still none %v (err %v), want none", none, err)
	}
}

// TestSubscriptions_StaffInsertOnlyTheNewRow: staff make a store's
// subscription only as billing.New does; anything else is the system's.
func TestSubscriptions_StaffInsertOnlyTheNewRow(t *testing.T) {
	t.Parallel()
	app := env.Open(t, pgtest.App)
	s := env.Seeder(t)
	owner := s.User()
	insert := `INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle, plan_version, trial_ends_on,
		period_start, period_end, billing_name, billing_email, billing_document_masked)
		VALUES ($1, gen_random_uuid(), $2, $3, 'monthly', 1, $4::date, $5::date, $5::date + 30, $6, $7, $8)`
	for name, c := range map[string]struct {
		args []any
		ok   bool
	}{
		"the new row":           {[]any{"trialing", "profissional", nil, nil, nil, nil, nil}, true},
		"a started trial":       {[]any{"trialing", "profissional", "2026-12-31", nil, nil, nil, nil}, false},
		"an active one":         {[]any{"active", "avancado", nil, "2026-12-01", nil, nil, nil}, false},
		"another plan":          {[]any{"trialing", "avancado", nil, nil, nil, nil, nil}, false},
		"the details already":   {[]any{"trialing", "profissional", nil, nil, "Alta RPM", "a@b.com", "***"}, false},
		"an active one, system": {[]any{"active", "avancado", nil, "2026-12-01", nil, nil, nil}, true},
	} {
		tenant := s.Tenant(owner)
		scope := appshared.Scope{TenantID: tenant, UserID: owner}
		if name == "an active one, system" {
			scope = appshared.Scope{TenantID: tenant, System: true}
		}
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, insert, append([]any{tenant.String()}, c.args...)...)
			return err
		})
		switch {
		case c.ok && err != nil:
			t.Errorf("%s: %v", name, err)
		case !c.ok && !refused(err):
			t.Errorf("%s by staff: err = %v, want 42501", name, err)
		}
	}
}

// staffInvoice is a staff insert of an invoice of the subscription: kind,
// plan key, cycle and amount, open unless state says otherwise.
func staffInvoice(kind, plan, cycle, amount, state string) string {
	paid := "NULL::timestamptz"
	if state == "'paid'" {
		paid = "now()"
	}
	return `INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version,
		period_start, period_end, amount_cents, due_date, state, paid_at, issued_at)
		VALUES ($1, gen_random_uuid(), $2, ` + kind + `, ` + plan + `, ` + cycle + `, 1, current_date, current_date + 30, ` +
		amount + `, current_date, ` + state + `, ` + paid + `, now())`
}

var cancelled = `state = 'cancelled', cancel_effective_on = ` + brToday + ` - 3, cancel_requested_by = gen_random_uuid(),
	cancel_requested_at = now(), trial_ends_on = ` + brToday + ` - 3`

// TestBillingInvoices_StaffInsertOnlyOpenProrationsAndReactivations: an
// upgrade's proration while active, the one open reactivation of a
// cancelled subscription at its plan's price, and nothing else (C22).
func TestBillingInvoices_StaffInsertOnlyOpenProrationsAndReactivations(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, shape, insert string
		ok                  bool
	}{
		{"a proration while active", activePaid, staffInvoice("'proration'", "'profissional'", "'monthly'", "4000", "'open'"), true},
		{"a paid proration", activePaid, staffInvoice("'proration'", "'profissional'", "'monthly'", "4000", "'paid'"), false},
		{"a proration during the trial", trialStarted, staffInvoice("'proration'", "'avancado'", "'monthly'", "4000", "'open'"), false},
		{"a renewal", activePaid, staffInvoice("'renewal'", "'basico'", "'monthly'", "5000", "'open'"), false},
		{"a first invoice", activePaid, staffInvoice("'first'", "'basico'", "'monthly'", "5000", "'open'"), false},
		{"a reactivation", cancelled, staffInvoice("'reactivation'", "'avancado'", "'yearly'", "180000", "'open'"), true},
		{"a reactivation below the price", cancelled, staffInvoice("'reactivation'", "'avancado'", "'yearly'", "500", "'open'"), false},
		{"a reactivation while active", activePaid, staffInvoice("'reactivation'", "'basico'", "'monthly'", "5000", "'open'"), false},
	} {
		b := newBillingStore(t, c.shape)
		_, err := b.staff(t, c.insert)
		switch {
		case c.ok && err != nil:
			t.Errorf("staff insert %s: %v", c.name, err)
		case !c.ok && !refused(err):
			t.Errorf("staff insert %s: err = %v, want 42501", c.name, err)
		}
	}
	b := newBillingStore(t, cancelled, staffInvoice("'reactivation'", "'basico'", "'monthly'", "5000", "'open'"))
	if _, err := b.staff(t, staffInvoice("'reactivation'", "'basico'", "'yearly'", "50000", "'open'")); !refused(err) {
		t.Errorf("a second open reactivation: err = %v, want 42501", err)
	}
}

// TestBillingInvoices_UpdatesAreTheSystems: staff change no invoice, the
// system voids one.
func TestBillingInvoices_UpdatesAreTheSystems(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	if n, err := b.staff(t, `UPDATE billing_invoices SET state = 'paid', paid_at = now() WHERE tenant_id = $1 AND subscription_id = $2`); err != nil || n != 0 {
		t.Errorf("staff marking an invoice paid: %d rows, err = %v; want none", n, err)
	}
	b.asSystem(t, `UPDATE billing_invoices SET state = 'void', void_reason = 'reissued' WHERE tenant_id = $1 AND subscription_id = $2`)
}

// TestBillingInvoices_OnePeriodInvoiceUnlessVoid: a replayed step cannot
// issue a period's invoice twice, nor a day's proration
// (billing.ErrUpgradedToday), and a voided one is issued again (0045's
// partial unique index).
func TestBillingInvoices_OnePeriodInvoiceUnlessVoid(t *testing.T) {
	t.Parallel()
	renewal := invoiceSQL("'renewal'", "'open'", "current_date + 20")
	proration := invoiceSQL("'proration'", "'open'", "current_date")
	b := newBillingStore(t, activePaid, activePaidInvoice, renewal, proration)
	app := env.Open(t, pgtest.App)
	for name, again := range map[string]string{"renewal of the same period": renewal, "proration of the same day": proration} {
		err := inScope(t, app, appshared.Scope{TenantID: b.tenant, System: true}, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, again, b.tenant.String(), b.sub)
			return err
		})
		if pgErr := new(pgconn.PgError); !errors.As(err, &pgErr) || pgErr.Code != "23505" {
			t.Errorf("a second %s: err = %v, want 23505", name, err)
		}
	}
	b.asSystem(t,
		`UPDATE billing_invoices SET state = 'void', void_reason = 'reissued' WHERE tenant_id = $1 AND subscription_id = $2
			AND kind IN ('renewal', 'proration')`,
		renewal, proration)
}

// TestBillingPayments_StaffInsertOnlyAPaymentBeingCreated: "Pagar" makes a
// payment being created for an open invoice at its amount, in installments
// only on a yearly plan's; Asaas's answer and the confirmation are the
// system's.
func TestBillingPayments_StaffInsertOnlyAPaymentBeingCreated(t *testing.T) {
	t.Parallel()
	insert := func(source, state, amount, extra string) string {
		return `INSERT INTO billing_payments (tenant_id, id, invoice_id, source, installments, amount_cents, surcharge_cents,
			state, method, confirmed_at, asaas_payment_id)
			SELECT tenant_id, gen_random_uuid(), id, ` + source + `, 1, ` + amount + `, 0, ` + state + `, ` + extra + `
			FROM billing_invoices WHERE tenant_id = $1 AND subscription_id = $2 AND state = 'open'`
	}
	none := "NULL, NULL, NULL"
	for _, c := range []struct {
		name, insert string
		ok           bool
	}{
		{"a one-off payment being created", insert("'one_off'", "'creating'", "5000", none), true},
		{"another amount", insert("'one_off'", "'creating'", "4000", none), false},
		{"a confirmed one", insert("'one_off'", "'confirmed'", "5000", "'pix', now(), 'pay_1'"), false},
		{"a subscription's", insert("'subscription'", "'creating'", "5000", none), false},
		{"in installments on a monthly invoice", insert("'installments'", "'creating'", "5000", none), false},
	} {
		b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
		n, err := b.staff(t, c.insert)
		switch {
		case c.ok && (err != nil || n != 1):
			t.Errorf("staff insert %s: %d rows, err = %v", c.name, n, err)
		case !c.ok && !refused(err):
			t.Errorf("staff insert %s: err = %v, want 42501", c.name, err)
		}
	}
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice, insert("'one_off'", "'creating'", "5000", none))
	if n, err := b.staff(t, `UPDATE billing_payments SET state = 'pending', asaas_payment_id = 'pay_1'`); err != nil || n != 0 {
		t.Errorf("staff updating a payment: %d rows, err = %v; want none", n, err)
	}
	b.asSystem(t, `UPDATE billing_payments SET state = 'pending', asaas_payment_id = 'pay_1', invoice_url = 'https://x'
		WHERE tenant_id = $1`)
}

// TestBillingInboxAndNotices_TheSystemsAlone: staff read neither the inbox
// nor the notices and write neither; the system does.
func TestBillingInboxAndNotices_TheSystemsAlone(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		for _, table := range []string{"billing_events", "billing_notices"} {
			if n, err := count(ctx, tx, "SELECT count(*) FROM "+table); err != nil || n != 0 {
				t.Errorf("staff read %d rows of %s (err %v), want 0", n, table, err)
			}
		}
		res, err := tx.ExecContext(ctx, "UPDATE billing_events SET attempts = 9")
		if err == nil {
			if n, _ := res.RowsAffected(); n != 0 {
				t.Errorf("staff changed %d events", n)
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	notice := `INSERT INTO billing_notices (tenant_id, id, kind, notice_date) VALUES ($1, gen_random_uuid(), 'past_due', current_date)`
	err = inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, notice, w.a.String())
		return err
	})
	if !refused(err) {
		t.Errorf("staff recording a notice: err = %v, want 42501", err)
	}
	err = inScope(t, app, appshared.Scope{TenantID: w.a, System: true}, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, notice, w.a.String()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, notice, w.a.String())
		if pgErr := new(pgconn.PgError); !errors.As(err, &pgErr) || pgErr.Code != "23505" {
			t.Errorf("the same notice twice: err = %v, want 23505", err)
		}
		return nil
	})
	if err != nil {
		t.Errorf("the system recording a notice: %v", err)
	}
}

// TestBillingTables_PlatformColumns: the worker's lists read a
// subscription's store, state and next step, and an inbox event's store and
// progress; nothing else of billing, and nothing of the catalogue.
func TestBillingTables_PlatformColumns(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	for table, want := range map[string][]string{
		"subscriptions":    {"next_action_at", "state", "tenant_id"},
		"billing_events":   {"failed_at", "next_attempt_at", "processed_at", "tenant_id"},
		"billing_invoices": nil, "billing_payments": nil, "billing_notices": nil, "billing_plans": nil,
	} {
		got := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
			WHERE table_name = $1 AND grantee = 'encomendo_platform' AND privilege_type = 'SELECT'`, table)
		if !slices.Equal(got, want) {
			t.Errorf("platform reads %v of %s, want %v", got, table, want)
		}
	}
	platform := env.Open(t, pgtest.Platform)
	ctx := t.Context()
	var n int
	if err := platform.QueryRowContext(ctx, `SELECT count(*) FROM subscriptions
		WHERE tenant_id IN ($1, $2, $3) AND state = 'trialing' AND next_action_at IS NULL`,
		w.a.String(), w.b.String(), w.c.String()).Scan(&n); err != nil || n != 3 {
		t.Errorf("platform lists %d trials not started (err %v), want the three seeded", n, err)
	}
	for _, query := range []string{
		`SELECT plan_key FROM subscriptions LIMIT 1`, `SELECT body FROM billing_events LIMIT 1`,
		`UPDATE subscriptions SET next_action_at = now()`,
	} {
		_, err := platform.ExecContext(ctx, query)
		if pgErr := new(pgconn.PgError); !errors.As(err, &pgErr) || (pgErr.Code != "42501" && pgErr.Code != "25006") {
			t.Errorf("%q as the platform: err = %v, want refused", query, err)
		}
	}
}

// TestBillingFnRole: encomendo_billing_fn logs in as nobody, bypasses
// nothing, inherits nothing, and encomendo_owner holds it without its
// grants; it owns billing_sync_tenant and may only read a store's id,
// status and fee, the rates, and what decides the rate of a subscription
// and its period's invoice, and write the fee and the status.
func TestBillingFnRole(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var login, super, bypass, inherit, ownerInherits bool
	if err := db.QueryRowContext(t.Context(), `SELECT r.rolcanlogin, r.rolsuper, r.rolbypassrls, r.rolinherit,
		m.inherit_option FROM pg_roles r
		JOIN pg_auth_members m ON m.roleid = r.oid AND m.member = 'encomendo_owner'::regrole
		WHERE r.rolname = 'encomendo_billing_fn'`).Scan(&login, &super, &bypass, &inherit, &ownerInherits); err != nil {
		t.Fatal(err)
	}
	if login || super || bypass || inherit || ownerInherits {
		t.Errorf("encomendo_billing_fn login %v super %v bypassrls %v inherit %v, owner inherits it %v; want all false",
			login, super, bypass, inherit, ownerInherits)
	}
	for name, c := range map[string]struct {
		query string
		want  []string
	}{
		"owned": {`SELECT p.proname || ' ' || p.prosecdef FROM pg_proc p WHERE p.proowner = 'encomendo_billing_fn'::regrole
			UNION ALL SELECT c.relname FROM pg_class c WHERE c.relowner = 'encomendo_billing_fn'::regrole`,
			[]string{"billing_sync_tenant true"}},
		"table grants": {`SELECT table_name || ' ' || privilege_type FROM information_schema.role_table_grants
			WHERE grantee = 'encomendo_billing_fn'`, nil},
		"column grants": {`SELECT table_name || '.' || column_name || ' ' || privilege_type FROM information_schema.column_privileges
			WHERE grantee = 'encomendo_billing_fn'`, []string{
			"billing_invoices.kind SELECT", "billing_invoices.period_end SELECT", "billing_invoices.period_start SELECT",
			"billing_invoices.plan_cycle SELECT", "billing_invoices.state SELECT", "billing_invoices.subscription_id SELECT",
			"billing_invoices.tenant_id SELECT",
			"billing_plans.cycle SELECT", "billing_plans.fee_basis_points SELECT", "billing_plans.key SELECT",
			"billing_plans.version SELECT",
			"subscriptions.id SELECT", "subscriptions.period_end SELECT", "subscriptions.period_start SELECT",
			"subscriptions.plan_cycle SELECT",
			"subscriptions.plan_key SELECT", "subscriptions.plan_version SELECT", "subscriptions.state SELECT",
			"subscriptions.tenant_id SELECT", "subscriptions.trial_ends_on SELECT",
			"tenants.fee_basis_points SELECT", "tenants.fee_basis_points UPDATE",
			"tenants.id SELECT", "tenants.status SELECT", "tenants.status UPDATE",
		}},
		"policies": {`SELECT tablename || '.' || policyname || ' ' || cmd FROM pg_policies
			WHERE 'encomendo_billing_fn' = ANY(roles)`, []string{"billing_invoices.billing_fn_read SELECT",
			"subscriptions.billing_fn_read SELECT", "tenants.billing_fn_read SELECT", "tenants.billing_fn_sync UPDATE"}},
		"triggers": {`SELECT c.relname || ' ' || g.tgname FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid
			JOIN pg_proc p ON p.oid = g.tgfoid WHERE p.proowner = 'encomendo_billing_fn'::regrole AND NOT g.tgisinternal`,
			[]string{"billing_invoices billing_sync_tenant", "subscriptions billing_sync_tenant"}},
	} {
		if got := tableNames(t, db, c.query); !slices.Equal(got, c.want) {
			t.Errorf("%s = %v, want %v", name, got, c.want)
		}
	}
}
