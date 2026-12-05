package main

import (
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
)

// storePlan is what the contexts billing gates ask of a store's plan (ADR
// 0049 section 9): staff and the system through Includes (the PlanFeatures
// ports of app/ads, app/leads and app/campaigns, all the same shape), the
// store page through StoreIncludes (their StorePlan ports).
type storePlan interface {
	appads.PlanFeatures
	appads.StorePlan
}

// billingPlan returns the plan the API's contexts and the router's
// middleware.PlanFeature ask. Billing is not wired into the API yet
// (docs/plans/plans-and-billing.md, PR 8), so every feature is included, as
// ADR 0049 C16 says of BILLING_ENABLED off. PR 8 answers Includes with
// inproc.NewPlanFeatures over app/billing and StoreIncludes with the
// store_plan() reader of 0046, before the flag may be turned on.
func billingPlan() storePlan { return inproc.BillingOff{} }
