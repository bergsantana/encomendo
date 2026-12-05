//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// storeFeeAndStatus reads, as the superuser, the store's Taxa do Encomendo
// and status.
func storeFeeAndStatus(t *testing.T, tenant shared.TenantID) (int, string) {
	t.Helper()
	var fee int
	var status string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT fee_basis_points, status FROM tenants WHERE id = $1`,
		tenant.String()).Scan(&fee, &status); err != nil {
		t.Fatal(err)
	}
	return fee, status
}

// TestBillingSyncTenant_FeeAndStatusFollowTheSubscription: billing_sync_tenant
// writes the plan's rate (Profissional mensal's during the trial) and makes
// the store unpaid while suspended or cancelled, active otherwise (C3, C4).
func TestBillingSyncTenant_FeeAndStatusFollowTheSubscription(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, "")
	steps := []struct {
		name, set string
		fee       int
		status    string
	}{
		{"the trial started", trialStarted, 70, "active"},
		// The first invoice is not paid yet: never below the trial's rate,
		// and Básico's is higher anyway.
		{"the trial ended on Básico mensal", activePaid + `, trial_ends_on = NULL`, 100, "active"},
		{"its first invoice paid", "", 100, "active"},
		// An upgrade on the paid period, in its cycle (C3).
		{"Avançado mensal", `plan_key = 'avancado'`, 25, "active"},
		{"past due", `state = 'past_due', grace_ends_on = current_date + 7`, 25, "active"},
		{"suspended", `state = 'suspended', suspended_at = now()`, 25, "unpaid"},
		{"paid again", `state = 'active', suspended_at = NULL, grace_ends_on = NULL`, 25, "active"},
		{"Profissional mensal", `plan_key = 'profissional', plan_cycle = 'monthly'`, 70, "active"},
		{"cancelled", `state = 'cancelled', cancel_effective_on = current_date, cancel_requested_by = gen_random_uuid(),
			cancel_requested_at = now()`, 70, "unpaid"},
	}
	for _, step := range steps {
		stmt := "UPDATE subscriptions SET " + step.set + " WHERE tenant_id = $1 AND id = $2"
		if step.set == "" {
			stmt = activePaidInvoice
		}
		b.asSystem(t, stmt)
		if fee, status := storeFeeAndStatus(t, b.tenant); fee != step.fee || status != step.status {
			t.Errorf("%s: fee %d, status %s; want %d, %s", step.name, fee, status, step.fee, step.status)
		}
	}
}

// TestBillingSyncTenant_NoLowerRateWhileUnpaid: a change on an unpaid period
// applies at once (Reissues) but never lowers the store's rate until the
// period's invoice, issued again at the new price, is paid (ADR 0049 C25).
func TestBillingSyncTenant_NoLowerRateWhileUnpaid(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	check := func(when string, want int) {
		t.Helper()
		if fee, status := storeFeeAndStatus(t, b.tenant); fee != want || status != "active" {
			t.Errorf("%s: fee %d, status %s; want %d and active", when, fee, status, want)
		}
	}
	check("Básico mensal, its invoice due today", 100)
	// The floor is the store's rate as it stands, not the column's default.
	setStoreFee(t, b.tenant, 150)
	b.switchUnpaidPeriod(t, "avancado", "yearly")
	check("Avançado anual, unpaid", 150)
	b.asSystem(t,
		`UPDATE billing_invoices SET state = 'void', void_reason = 'reissued' WHERE tenant_id = $1 AND subscription_id = $2`,
		`INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version, period_start,
			period_end, amount_cents, due_date, issued_at)
		SELECT tenant_id, gen_random_uuid(), id, 'first', 'avancado', 'yearly', 1, period_start, period_end, 180000,
			period_start, now() FROM subscriptions WHERE tenant_id = $1 AND id = $2`)
	check("its invoice issued again", 150)
	b.asSystem(t, `UPDATE billing_invoices SET state = 'paid', paid_at = now()
		WHERE tenant_id = $1 AND subscription_id = $2 AND state = 'open'`)
	check("the invoice paid", 21)
}

// setStoreFee sets, as the superuser, the store's rate.
func setStoreFee(t *testing.T, tenant shared.TenantID, fee int) {
	t.Helper()
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenants SET fee_basis_points = $2 WHERE id = $1`,
		tenant.String(), fee); err != nil {
		t.Fatal(err)
	}
}

// switchUnpaidPeriod is the Dono's change of an unpaid period to plan and
// cycle, applied at once with the period's end for the new cycle
// (Reissues), committed.
func (b billingStore) switchUnpaidPeriod(t *testing.T, plan, cycle string) {
	t.Helper()
	app := env.Open(t, pgtest.App)
	err := inScopeCommit(t, app, appshared.Scope{TenantID: b.tenant, UserID: b.owner}, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE subscriptions SET plan_key = $2, plan_cycle = $3,
			period_end = (period_start + CASE $3 WHEN 'yearly' THEN interval '1 year' ELSE interval '1 month' END)::date
			WHERE id = $1`, b.sub, plan, cycle)
		return err
	})
	if err != nil {
		t.Fatalf("the Dono switches to %s %s: %v", plan, cycle, err)
	}
}

// wantFee checks the store's rate and status.
func (b billingStore) wantFee(t *testing.T, when string, fee int, status string) {
	t.Helper()
	if gotFee, gotStatus := storeFeeAndStatus(t, b.tenant); gotFee != fee || gotStatus != status {
		t.Errorf("%s: fee %d, status %s; want %d and %s", when, gotFee, gotStatus, fee, status)
	}
}

// payOld marks, as the system, the invoice of the subscription's first
// plan paid, as the worker would on a payment Asaas confirmed.
const payOld = `UPDATE billing_invoices SET state = 'paid', paid_at = now()
	WHERE tenant_id = $1 AND subscription_id = $2 AND plan_key = 'basico' AND kind <> 'proration'`

// TestBillingSyncTenant_TheStaleInvoicePaidKeepsTheFloor: the old invoice
// of a period whose plan changed while unpaid, paid before the worker
// voided it, no longer prices the period (another cycle, another end): the
// rate stays where it was. ApplyPaid refuses such an invoice; this is the
// database's own guard behind it.
func TestBillingSyncTenant_TheStaleInvoicePaidKeepsTheFloor(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	b.switchUnpaidPeriod(t, "avancado", "yearly")
	b.asSystem(t, payOld)
	b.wantFee(t, "the old R$ 50,00 invoice paid", 100, "active")
}

// TestBillingSyncTenant_FloorWhilePastDue: past due, the period's invoice
// overdue, a change to Avançado keeps the store's rate.
func TestBillingSyncTenant_FloorWhilePastDue(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, pastDue, pastDueInvoice)
	b.switchUnpaidPeriod(t, "avancado", "monthly")
	b.wantFee(t, "past due on Avançado mensal", 100, "active")
}

// TestBillingSyncTenant_FloorWhileUnpaidStores: suspended or cancelled
// after a change on an unpaid period, the rate stays the floor (ADR 0049
// section 7): an unpaid store takes no payment, and nothing paid lowered it.
func TestBillingSyncTenant_FloorWhileUnpaidStores(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, pastDue, pastDueInvoice)
	b.switchUnpaidPeriod(t, "avancado", "monthly")
	b.asSystem(t, `UPDATE subscriptions SET state = 'suspended', suspended_at = now() WHERE tenant_id = $1 AND id = $2`)
	b.wantFee(t, "suspended", 100, "unpaid")
	c := newBillingStore(t, pastDue, pastDueInvoice)
	c.switchUnpaidPeriod(t, "avancado", "monthly")
	c.asSystem(t, `UPDATE subscriptions SET state = 'cancelled', grace_ends_on = NULL, cancel_effective_on = current_date,
		cancel_requested_by = gen_random_uuid(), cancel_requested_at = now() WHERE tenant_id = $1 AND id = $2`)
	c.wantFee(t, "cancelled at once", 100, "unpaid")
}

// TestBillingSyncTenant_APeriodRollReadsTheNewPeriod: the period's start is
// one of the trigger's columns, so a roll onto a period already paid lowers
// a rate held up by the last one.
func TestBillingSyncTenant_APeriodRollReadsTheNewPeriod(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	b.switchUnpaidPeriod(t, "avancado", "monthly")
	b.asSystem(t, `INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version,
			period_start, period_end, amount_cents, due_date, state, paid_at, issued_at)
		SELECT tenant_id, gen_random_uuid(), id, 'renewal', 'avancado', 'monthly', 1, period_end,
			(period_end + interval '1 month')::date, 22000, period_end, 'paid', now(), now()
		FROM subscriptions WHERE tenant_id = $1 AND id = $2`)
	b.wantFee(t, "the next period paid, this one not", 100, "active")
	b.asSystem(t, `UPDATE subscriptions SET period_start = period_end, period_end = (period_end + interval '1 month')::date
		WHERE tenant_id = $1 AND id = $2`)
	b.wantFee(t, "rolled onto the paid period", 25, "active")
}

// TestBillingSyncTenant_AChargebackKeepsThePlansRate: a paid invoice opened
// again by a lost chargeback raises nothing: the floor only stops a fall,
// so the plan's rate runs through the grace (ADR 0049 section 7).
func TestBillingSyncTenant_AChargebackKeepsThePlansRate(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activePaidOn("avancado"), invoiceSQL("'first'", "'paid'", brToday+" - 10"))
	b.wantFee(t, "Avançado paid", 25, "active")
	b.asSystem(t, `UPDATE billing_invoices SET state = 'open', paid_at = NULL, due_date = current_date
		WHERE tenant_id = $1 AND subscription_id = $2`)
	b.wantFee(t, "the chargeback reopened the invoice", 25, "active")
}

// TestBillingSyncTenant_AProrationNeverPaysThePeriod: a proration starting
// on the period's first day, paid or open, is not the period's invoice.
func TestBillingSyncTenant_AProrationNeverPaysThePeriod(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	b.switchUnpaidPeriod(t, "avancado", "monthly")
	b.asSystem(t, `INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version,
			period_start, period_end, amount_cents, due_date, state, paid_at, issued_at)
		SELECT tenant_id, gen_random_uuid(), id, 'proration', 'avancado', 'monthly', 1, period_start, period_end, 17000,
			period_start, 'paid', now(), now() FROM subscriptions WHERE tenant_id = $1 AND id = $2`)
	b.asSystem(t, `UPDATE subscriptions SET plan_version = plan_version WHERE tenant_id = $1 AND id = $2`)
	b.wantFee(t, "a paid proration on the period's first day", 100, "active")
}

// TestBillingSyncTenant_AnInvoicePaidOnAPlatformSuspendedStore: the invoice
// trigger, like the subscription's, never touches a store the platform
// suspended.
func TestBillingSyncTenant_AnInvoicePaidOnAPlatformSuspendedStore(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(),
		`UPDATE tenants SET status = 'suspended', fee_basis_points = 42 WHERE id = $1`, b.tenant.String()); err != nil {
		t.Fatal(err)
	}
	b.asSystem(t, payOld)
	b.wantFee(t, "an invoice paid while the platform suspended the store", 42, "suspended")
}

// TestBillingSyncTenant_NothingBeforeTheTrial: while billing is off no
// trial starts, so the per-store fee of ADR 0048 stays whatever the row
// says (C16).
func TestBillingSyncTenant_NothingBeforeTheTrial(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, "")
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE tenants SET fee_basis_points = 42 WHERE id = $1`,
		b.tenant.String()); err != nil {
		t.Fatal(err)
	}
	b.asSystem(t, `UPDATE subscriptions SET plan_key = 'avancado', state = 'trialing' WHERE tenant_id = $1 AND id = $2`)
	if fee, status := storeFeeAndStatus(t, b.tenant); fee != 42 || status != "active" {
		t.Errorf("a trial not started: fee %d, status %s; want 42 and active", fee, status)
	}
}

// TestBillingSyncTenant_NeverTouchesAPlatformSuspension: a store the
// platform suspended (ADR 0022) keeps its status and fee whatever its
// subscription does; that suspension wins over billing.
func TestBillingSyncTenant_NeverTouchesAPlatformSuspension(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, "")
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(),
		`UPDATE tenants SET status = 'suspended', fee_basis_points = 42 WHERE id = $1`, b.tenant.String()); err != nil {
		t.Fatal(err)
	}
	for _, set := range []string{trialStarted, activePaid + `, trial_ends_on = NULL`, `state = 'suspended', suspended_at = now()`} {
		b.asSystem(t, "UPDATE subscriptions SET "+set+" WHERE tenant_id = $1 AND id = $2")
		if fee, status := storeFeeAndStatus(t, b.tenant); fee != 42 || status != "suspended" {
			t.Errorf("after %q: fee %d, status %s; want 42 and suspended", set, fee, status)
		}
	}
}

// TestBillingSyncTenant_AnUpgradeChangesTheFeeAtOnce: a staff upgrade moves
// the store's rate in its own transaction (ADR 0049 section 4), though
// encomendo_app may never write the rate itself.
func TestBillingSyncTenant_AnUpgradeChangesTheFeeAtOnce(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activePaid, activePaidInvoice)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, appshared.Scope{TenantID: b.tenant, UserID: b.owner}, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE subscriptions SET plan_key = 'avancado' WHERE id = $1`, b.sub); err != nil {
			return err
		}
		var fee int
		if err := tx.QueryRowContext(ctx, `SELECT fee_basis_points FROM tenants WHERE id = $1`, b.tenant.String()).Scan(&fee); err != nil {
			return err
		}
		if fee != 25 {
			t.Errorf("after the upgrade the store reads fee %d, want 25", fee)
		}
		_, err := tx.ExecContext(ctx, `UPDATE tenants SET fee_basis_points = 1 WHERE id = $1`, b.tenant.String())
		if !refused(err) {
			t.Errorf("staff writing the fee: err = %v, want 42501", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestSubscriptions_AuditSkipsTheWorkersNextStep: a change of the plan is an
// entry in Atividade; the worker moving only its next step is not.
func TestSubscriptions_AuditSkipsTheWorkersNextStep(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, "")
	entries := func() int {
		var n int
		if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log
			WHERE tenant_id = $1 AND table_name = 'subscriptions'`, b.tenant.String()).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := entries()
	b.asSystem(t, `UPDATE subscriptions SET next_action_at = now(), version = version + 1, updated_at = now()
		WHERE tenant_id = $1 AND id = $2`)
	if got := entries(); got != before {
		t.Errorf("the next step alone wrote %d entries", got-before)
	}
	b.asSystem(t, `UPDATE subscriptions SET `+trialStarted+` WHERE tenant_id = $1 AND id = $2`)
	if got := entries(); got != before+1 {
		t.Errorf("the trial's start wrote %d entries, want 1", got-before)
	}
}

// TestBillingSyncTenant_ConcurrentSyncsSeeEachOther: two transactions, one
// paying the period's invoice and one upgrading the plan, each sync the
// store. The sync locks the store's row before it reads, so the second
// waits for the first and reads its committed rows: the store ends on the
// paid plan's rate. Without the lock each reads the other's change as not
// made, and the floor would stay.
func TestBillingSyncTenant_ConcurrentSyncsSeeEachOther(t *testing.T) {
	t.Parallel()
	b := newBillingStore(t, activeUnpaid, activeUnpaidInvoice)
	b.switchUnpaidPeriod(t, "basico", "yearly") // a cycle change keeps the period unpaid, at 100
	b.asSystem(t, `UPDATE billing_invoices SET state = 'void', void_reason = 'reissued' WHERE tenant_id = $1`,
		`INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version,
			period_start, period_end, amount_cents, due_date, issued_at)
		SELECT tenant_id, gen_random_uuid(), id, 'first', 'basico', 'yearly', 1, period_start, period_end, 50000,
			period_start, now() FROM subscriptions WHERE tenant_id = $1 AND id = $2`)
	b.wantFee(t, "Básico anual, unpaid", 100, "active")

	ctx := t.Context()
	app := env.Open(t, pgtest.App)
	begin := func() *sql.Tx {
		tx, err := app.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.ExecContext(ctx, setScopeSQL, b.tenant.String(), "", "", "on", ""); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	pay, upgrade := begin(), begin()
	defer func() { _, _ = pay.Rollback(), upgrade.Rollback() }()
	if _, err := pay.ExecContext(ctx, `UPDATE billing_invoices SET state = 'paid', paid_at = now()
		WHERE tenant_id = $1 AND state = 'open'`, b.tenant.String()); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := upgrade.ExecContext(ctx, `UPDATE subscriptions SET plan_key = 'avancado' WHERE id = $1`, b.sub)
		done <- err
	}()
	// Let the upgrade reach the store's lock before the payment commits.
	waitForLock(t, b.tenant)
	if err := pay.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the upgrade: %v", err)
	}
	if err := upgrade.Commit(); err != nil {
		t.Fatal(err)
	}
	b.wantFee(t, "the invoice paid and the plan upgraded at once", 21, "active")
}

// waitForLock waits until a transaction waits for a lock (the store's row,
// held by the other one).
func waitForLock(t *testing.T, tenant shared.TenantID) {
	t.Helper()
	db := env.Seeder(t).DB()
	for range 100 {
		var waiting bool
		if err := db.QueryRowContext(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = 'encomendo' AND wait_event_type = 'Lock' AND query LIKE 'UPDATE subscriptions SET plan_key%')`).
			Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Logf("no transaction waited for store %s's lock", tenant)
}
