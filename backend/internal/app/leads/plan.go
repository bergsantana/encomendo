package leads

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PlanFeatures says whether the store's plan includes a feature now
// (app/billing through adapter/inproc, ADR 0049 section 9), in a staff or
// system scope of the store, in the caller's transaction or its own. Every
// feature is included while billing is off (C16); none while the store is
// unpaid.
type PlanFeatures interface {
	Includes(ctx context.Context, tenant shared.TenantID, f billing.Feature) (bool, error)
}

// require authorizes perm and then asks the plan, in that order (ADR 0049
// section 9): a role without the permission gets 403 forbidden whatever the
// plan, and a plan without Interessados gets billing.ErrFeatureNotInPlan
// (403 plan_feature_unavailable). The webhook's leads are still stored
// (ApplyEvents) and erased on time (AnonymizeDue): those are the system's,
// so no lead is lost and none is kept past its time.
func (s *Service) require(ctx context.Context, perm identity.Permission) (shared.Principal, error) {
	by, err := authz.Require(ctx, perm)
	if err != nil {
		return shared.Principal{}, err
	}
	in, err := s.inPlan(ctx, by.TenantID())
	if err != nil {
		return shared.Principal{}, err
	}
	if !in {
		return shared.Principal{}, billing.ErrFeatureNotInPlan
	}
	return by, nil
}

// inPlan reports whether the store's plan includes Interessados now.
func (s *Service) inPlan(ctx context.Context, tenant shared.TenantID) (bool, error) {
	in, err := s.d.Plan.Includes(ctx, tenant, billing.FeatureLeads)
	if err != nil {
		return false, fmt.Errorf("read the store's plan: %w", err)
	}
	return in, nil
}
