//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// seedPlan gives tenant a subscription on plan (monthly, version 1) in
// state, as the superuser, with the dates that state's shape needs (0045's
// subscriptions_state_shape).
func seedPlan(t *testing.T, w *orderWorld, tenant shared.TenantID, user shared.UserID, plan, state string) {
	t.Helper()
	if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle,
			plan_version, period_start, period_end, grace_ends_on, suspended_at, cancel_effective_on, cancel_requested_by,
			cancel_requested_at)
		VALUES ($1, $2, $3, $4, 'monthly', 1,
			CASE WHEN $3 = 'trialing' THEN NULL ELSE current_date - 10 END,
			CASE WHEN $3 = 'trialing' THEN NULL ELSE current_date + 20 END,
			CASE WHEN $3 = 'past_due' THEN current_date + 3 END,
			CASE WHEN $3 = 'suspended' THEN now() END,
			CASE WHEN $3 = 'cancelled' THEN current_date END, CASE WHEN $3 = 'cancelled' THEN $5::uuid END,
			CASE WHEN $3 = 'cancelled' THEN now() END)`,
		tenant.String(), orderedID().String(), state, plan, user.String()); err != nil {
		t.Fatalf("seed a %s subscription on %s: %v", state, plan, err)
	}
}

// storeIncludes asks StorePlan for every feature in scope, in one
// transaction.
func storeIncludes(t *testing.T, w *orderWorld, scope appshared.Scope) (map[billing.Feature]bool, error) {
	t.Helper()
	plan := postgres.NewStorePlan()
	got := map[billing.Feature]bool{}
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
		for _, f := range billing.AllFeatures() {
			in, err := plan.StoreIncludes(ctx, f)
			if err != nil {
				return err
			}
			got[f] = in
		}
		return nil
	})
	return got, err
}

// TestStorePlan_StoreIncludes: the store page reads its own store's plan
// through store_plan() (0046). A store with no subscription row yet is on
// its trial and has every feature (ADR 0049 C26); Básico has none of ads,
// leads and campaigns; Profissional has them all, also while trialing or
// past due; a suspended or cancelled store has none.
func TestStorePlan_StoreIncludes(t *testing.T) {
	w := newOrderWorld(t)
	cases := map[string]struct {
		plan, state string
		want        bool
	}{
		"no subscription":         {want: true},
		"básico, active":          {plan: "basico", state: "active", want: false},
		"básico, trialing":        {plan: "basico", state: "trialing", want: false},
		"profissional, active":    {plan: "profissional", state: "active", want: true},
		"profissional, trialing":  {plan: "profissional", state: "trialing", want: true},
		"profissional, past due":  {plan: "profissional", state: "past_due", want: true},
		"avançado, active":        {plan: "avancado", state: "active", want: true},
		"profissional, suspended": {plan: "profissional", state: "suspended", want: false},
		"profissional, cancelled": {plan: "profissional", state: "cancelled", want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tenant, user := w.store(t)
			if tc.plan != "" {
				seedPlan(t, w, tenant, user, tc.plan, tc.state)
			}
			got, err := storeIncludes(t, w, appshared.Scope{TenantID: tenant, Store: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range billing.AllFeatures() {
				if got[f] != tc.want {
					t.Errorf("StoreIncludes(%s) = %v, want %v", f, got[f], tc.want)
				}
			}
		})
	}
}

// TestStorePlan_ReadsOnlyItsOwnStore: a store page reads its own store's
// plan, never another's: Básico on one store does not turn off the other's
// features.
func TestStorePlan_ReadsOnlyItsOwnStore(t *testing.T) {
	t.Parallel()
	w := newOrderWorld(t)
	basico, user := w.store(t)
	seedPlan(t, w, basico, user, "basico", "active")
	pro, user := w.store(t)
	seedPlan(t, w, pro, user, "profissional", "active")
	for tenant, want := range map[shared.TenantID]bool{basico: false, pro: true} {
		got, err := storeIncludes(t, w, appshared.Scope{TenantID: tenant, Store: true})
		if err != nil {
			t.Fatal(err)
		}
		if got[billing.FeatureAds] != want {
			t.Errorf("store %s: ads = %v, want %v", tenant, got[billing.FeatureAds], want)
		}
	}
}

// TestStorePlan_RefusesOtherScopes: the read is the store page's only. A
// staff or system scope of the store, or no scope, is an error, never an
// answer; outside a transaction too.
func TestStorePlan_RefusesOtherScopes(t *testing.T) {
	t.Parallel()
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	for name, scope := range map[string]appshared.Scope{
		"staff":    {TenantID: tenant, UserID: user},
		"system":   {TenantID: tenant, System: true},
		"no scope": {},
	} {
		if _, err := storeIncludes(t, w, scope); err == nil {
			t.Errorf("%s scope: StoreIncludes answered, want an error", name)
		}
	}
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
	if _, err := postgres.NewStorePlan().StoreIncludes(page, billing.FeatureAds); err == nil {
		t.Error("outside a transaction: StoreIncludes answered, want an error")
	}
}
