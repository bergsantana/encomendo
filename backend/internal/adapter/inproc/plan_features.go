package inproc

import (
	"context"
	"fmt"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// planSource is what PlanFeatures reads of app/billing
// (*appbilling.Service).
type planSource interface {
	Includes(ctx context.Context, tenant shared.TenantID, f billing.Feature) (bool, error)
}

// PlanFeatures implements the PlanFeatures ports of app/ads, app/leads and
// app/campaigns, and the router's middleware.PlanFeature, over app/billing
// (ADR 0049 section 9): the contexts billing gates depend on it through
// this adapter, and billing reaches them only through the outbox. It reads
// in the caller's staff or system scope; billing answers every feature
// while BILLING_ENABLED is off, and none while the store is unpaid.
type PlanFeatures struct{ billing planSource }

var (
	_ appads.PlanFeatures       = (*PlanFeatures)(nil)
	_ appleads.PlanFeatures     = (*PlanFeatures)(nil)
	_ appcampaigns.PlanFeatures = (*PlanFeatures)(nil)
)

// NewPlanFeatures returns the port over the billing service.
func NewPlanFeatures(b planSource) *PlanFeatures { return &PlanFeatures{billing: b} }

// Includes reports whether the store's plan includes f now. A plan that
// cannot be read is the error, never a yes.
func (p *PlanFeatures) Includes(ctx context.Context, tenant shared.TenantID, f billing.Feature) (bool, error) {
	in, err := p.billing.Includes(ctx, tenant, f)
	if err != nil {
		return false, fmt.Errorf("read the plan of store %s: %w", tenant, err)
	}
	return in, nil
}

// BillingOff is the plan of a process that does not wire billing: every
// feature is included, for staff, the system and the store page alike, as
// ADR 0049 C16 says of BILLING_ENABLED off. cmd/api and cmd/worker use it
// until the billing wiring (docs/plans/plans-and-billing.md, PR 8) gives
// them PlanFeatures and the store_plan() reader of 0046; BILLING_ENABLED
// must not be turned on while it is wired.
type BillingOff struct{}

var (
	_ appads.PlanFeatures       = BillingOff{}
	_ appleads.PlanFeatures     = BillingOff{}
	_ appcampaigns.PlanFeatures = BillingOff{}
	_ appads.StorePlan          = BillingOff{}
	_ appcampaigns.StorePlan    = BillingOff{}
)

// Includes implements the PlanFeatures ports: always true.
func (BillingOff) Includes(context.Context, shared.TenantID, billing.Feature) (bool, error) {
	return true, nil
}

// StoreIncludes implements the StorePlan ports: always true.
func (BillingOff) StoreIncludes(context.Context, billing.Feature) (bool, error) {
	return true, nil
}
