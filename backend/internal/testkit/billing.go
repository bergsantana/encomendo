package testkit

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// BillingPlanSeed returns the plan catalogue at version 1 exactly as ADR
// 0049 section 1 gives it and 0045_billing seeds it: prices in cents, rates
// in basis points, ranks 1 to 3, and every feature for Profissional and
// Avançado. domain/billing's tests and the migration test compare against
// it, so a drifting seed fails there.
func BillingPlanSeed(t testing.TB) []billing.PlanPrice {
	t.Helper()
	all := billing.AllFeatures()
	row := func(key billing.PlanKey, cycle billing.Cycle, cents int64, bp, rank int, features []billing.Feature) billing.PlanPrice {
		return billing.PlanPrice{
			Ref:   billing.PlanRef{Key: key, Cycle: cycle, Version: 1},
			Price: BRL(t, cents), FeeBasisPoints: bp, Rank: rank, Features: features,
		}
	}
	return []billing.PlanPrice{
		row(billing.PlanBasico, billing.CycleMonthly, 5_000, 100, 1, nil),
		row(billing.PlanBasico, billing.CycleYearly, 50_000, 85, 1, nil),
		row(billing.PlanProfissional, billing.CycleMonthly, 11_000, 70, 2, all),
		row(billing.PlanProfissional, billing.CycleYearly, 80_000, 60, 2, all),
		row(billing.PlanAvancado, billing.CycleMonthly, 22_000, 25, 3, all),
		row(billing.PlanAvancado, billing.CycleYearly, 180_000, 21, 3, all),
	}
}

// BillingCatalogue returns the catalogue of BillingPlanSeed, failing t if
// it does not pass billing.NewCatalogue.
func BillingCatalogue(t testing.TB) *billing.Catalogue {
	t.Helper()
	cat, err := billing.NewCatalogue(BillingPlanSeed(t))
	if err != nil {
		t.Fatal(err)
	}
	return cat
}
