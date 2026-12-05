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
		{"Avançado anual", `plan_key = 'avancado', plan_cycle = 'yearly'`, 21, "active"},
		{"past due", `state = 'past_due', grace_ends_on = current_date + 7`, 21, "active"},
		{"suspended", `state = 'suspended', suspended_at = now()`, 21, "unpaid"},
		{"paid again", `state = 'active', suspended_at = NULL, grace_ends_on = NULL`, 21, "active"},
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
	app := env.Open(t, pgtest.App)
	err := inScopeCommit(t, app, appshared.Scope{TenantID: b.tenant, UserID: b.owner}, func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE subscriptions SET plan_key = 'avancado', plan_cycle = 'yearly',
			period_end = (period_start + interval '1 year')::date WHERE id = $1`, b.sub)
		return err
	})
	if err != nil {
		t.Fatalf("the Dono switches to Avançado anual: %v", err)
	}
	check("Avançado anual, unpaid", 100)
	b.asSystem(t,
		`UPDATE billing_invoices SET state = 'void', void_reason = 'reissued' WHERE tenant_id = $1 AND subscription_id = $2`,
		`INSERT INTO billing_invoices (tenant_id, id, subscription_id, kind, plan_key, plan_cycle, plan_version, period_start,
			period_end, amount_cents, due_date, issued_at)
		SELECT tenant_id, gen_random_uuid(), id, 'first', 'avancado', 'yearly', 1, period_start, period_end, 180000,
			period_start, now() FROM subscriptions WHERE tenant_id = $1 AND id = $2`)
	check("its invoice issued again", 100)
	b.asSystem(t, `UPDATE billing_invoices SET state = 'paid', paid_at = now()
		WHERE tenant_id = $1 AND subscription_id = $2 AND state = 'open'`)
	check("the invoice paid", 21)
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
