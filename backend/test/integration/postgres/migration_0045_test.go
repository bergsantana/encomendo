//go:build integration

package postgres_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestMigration0045_UpDownUp: 0045 stops with a clear message while
// encomendo_billing_fn is missing; with it, it seeds the catalogue exactly
// as testkit.BillingPlanSeed and gives every store one subscription,
// trialing on Profissional mensal version 1 with no trial end, changing no
// fee or status (C16). It goes down with an unpaid store, which is active
// again, and comes up again, as CI runs it.
func TestMigration0045_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 44); err != nil {
		t.Fatalf("up to 44: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	if _, err := db.ExecContext(ctx, `INSERT INTO tenants (id, slug, name, status, fee_basis_points) VALUES
		(gen_random_uuid(), 'loja-ativa', 'Loja', 'active', 100),
		(gen_random_uuid(), 'loja-suspensa', 'Loja', 'suspended', 42)`); err != nil {
		t.Fatalf("write two stores at 44: %v", err)
	}

	if _, err := db.ExecContext(ctx, `DROP ROLE encomendo_billing_fn`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 45); err == nil || !strings.Contains(err.Error(), "encomendo_billing_fn does not exist") {
		t.Fatalf("up to 45 without the role: err = %v, want the role named", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE ROLE encomendo_billing_fn NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT;
		GRANT encomendo_billing_fn TO encomendo_owner WITH INHERIT FALSE`); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 45); err != nil {
		t.Fatalf("up to 45: %v", err)
	}

	if got, want := seededPlans(t, fresh), testkit.BillingPlanSeed(t); !slices.EqualFunc(got, want, samePlan) {
		t.Errorf("billing_plans = %+v,\nwant testkit's %+v", got, want)
	}
	rows, err := db.QueryContext(ctx, `SELECT t.slug, t.status, t.fee_basis_points, s.state, s.plan_key, s.plan_cycle,
		s.plan_version, s.trial_ends_on IS NULL, s.next_action_at IS NULL, s.version
		FROM tenants t JOIN subscriptions s ON s.tenant_id = t.id ORDER BY t.slug`)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for rows.Next() {
		var slug, status, state, plan, cycle string
		var fee, planVersion, version int
		var noTrial, noAction bool
		if err := rows.Scan(&slug, &status, &fee, &state, &plan, &cycle, &planVersion, &noTrial, &noAction, &version); err != nil {
			t.Fatal(err)
		}
		if state != "trialing" || plan != "profissional" || cycle != "monthly" || planVersion != 1 || !noTrial || !noAction ||
			version != 1 {
			t.Errorf("%s's subscription: %s %s %s v%d, no trial end %v, no next step %v, version %d", slug, state, plan, cycle,
				planVersion, noTrial, noAction, version)
		}
		got = append(got, fmt.Sprintf("%s %s %d", slug, status, fee))
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"loja-ativa active 100", "loja-suspensa suspended 42"}; !slices.Equal(got, want) {
		t.Errorf("stores after 0045 = %v, want one subscription each and the fee and status unchanged (%v)", got, want)
	}

	if _, err := db.ExecContext(ctx, `UPDATE tenants SET status = 'unpaid' WHERE slug = 'loja-ativa'`); err != nil {
		t.Fatalf("an unpaid store at 45: %v", err)
	}
	if _, err := provider.DownTo(ctx, 44); err != nil {
		t.Fatalf("down to 44: %v", err)
	}
	var status string
	var tables int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT status FROM tenants WHERE slug = 'loja-ativa'),
		(SELECT count(*) FROM pg_class WHERE relname IN ('billing_plans', 'subscriptions', 'billing_invoices',
			'billing_payments', 'billing_events', 'billing_notices'))`).Scan(&status, &tables); err != nil {
		t.Fatal(err)
	}
	if status != "active" || tables != 0 {
		t.Errorf("after the down: loja-ativa %s, %d billing tables left; want active and none", status, tables)
	}
	if _, err := provider.UpTo(ctx, 45); err != nil {
		t.Fatalf("up to 45 again: %v", err)
	}
}

// seededPlans reads billing_plans as catalogue rows, in the seed's order.
func seededPlans(t *testing.T, e *pgtest.Env) []billing.PlanPrice {
	t.Helper()
	rows, err := e.Open(t, pgtest.Superuser).QueryContext(t.Context(), `SELECT key, cycle, version, price_cents, currency,
		fee_basis_points, rank, features FROM billing_plans ORDER BY rank, cycle, version`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []billing.PlanPrice
	for rows.Next() {
		var key, cycle, currency, features string
		var version, fee, rank int
		var cents int64
		if err := rows.Scan(&key, &cycle, &version, &cents, &currency, &fee, &rank, &features); err != nil {
			t.Fatal(err)
		}
		p := billing.PlanPrice{
			Ref:   billing.PlanRef{Key: billing.PlanKey(key), Cycle: billing.Cycle(cycle), Version: version},
			Price: testkit.BRL(t, cents), FeeBasisPoints: fee, Rank: rank,
		}
		if currency != "BRL" {
			t.Errorf("%s %s: currency %q", key, cycle, currency)
		}
		for _, f := range strings.FieldsFunc(strings.Trim(features, "{}"), func(r rune) bool { return r == ',' }) {
			p.Features = append(p.Features, billing.Feature(f))
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func samePlan(a, b billing.PlanPrice) bool {
	return a.Ref == b.Ref && a.Price == b.Price && a.FeeBasisPoints == b.FeeBasisPoints && a.Rank == b.Rank &&
		slices.Equal(a.Features, b.Features)
}
