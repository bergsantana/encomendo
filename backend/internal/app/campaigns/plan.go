package campaigns

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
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

// StorePlan says, in a store page scope, whether the store's plan includes
// a feature now. Postgres answers it through store_plan() (0046), since the
// store page scope reads no subscription.
type StorePlan interface {
	StoreIncludes(ctx context.Context, f billing.Feature) (bool, error)
}

// inPlan refuses with billing.ErrFeatureNotInPlan (403
// plan_feature_unavailable) when the store's plan does not include
// Campanhas now.
func (s *Service) inPlan(ctx context.Context, tenant shared.TenantID) error {
	in, err := s.d.Plan.Includes(ctx, tenant, billing.FeatureCampaigns)
	if err != nil {
		return fmt.Errorf("read the store's plan: %w", err)
	}
	if !in {
		return billing.ErrFeatureNotInPlan
	}
	return nil
}

// CancelForPlan runs in the store's system scope when its plan no longer
// includes Campanhas (billing.features_removed: a downgrade, the trial's end
// on Básico, reason campaigns.CancelPlan) or it became unpaid
// (billing.store_suspended, campaigns.CancelStoreSuspended), and reports
// whether it cancelled one (ADR 0049 section 9, C13). The store's sending
// campaign, queued or waiting for its window or limit, is cancelled and its
// people not sent yet are never sent; a round sending right now stops at
// its next person, as for "Cancelar envio". Templates, aceites and results
// are kept. It is idempotent: with no sending campaign it does nothing.
// Nothing resumes on an upgrade.
func (s *Service) CancelForPlan(ctx context.Context, reason campaigns.CancelReason) (bool, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return false, err
	}
	if reason != campaigns.CancelPlan && reason != campaigns.CancelStoreSuspended {
		return false, fmt.Errorf("cancel for the plan with reason %q: %w", reason, shared.ErrInvalid)
	}
	var cancelled bool
	err := s.inTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Campaigns.Sending(ctx)
		if err != nil || !found {
			return err
		}
		cancelled = true
		return s.cancel(ctx, c, reason, shared.UserID{})
	})
	if err != nil {
		return false, fmt.Errorf("cancel the campaign for the plan: %w", err)
	}
	return cancelled, nil
}

// planHolds cancels the sending campaign, in the caller's transaction, when
// the store's plan no longer includes Campanhas: the send is a system path
// the plan gates too, so a campaign the event missed stops at its next
// round (ADR 0049 section 9).
func (s *Service) planHolds(ctx context.Context, c *campaigns.Campaign) (bool, error) {
	err := s.inPlan(ctx, c.TenantID())
	if !errors.Is(err, billing.ErrFeatureNotInPlan) {
		return false, err
	}
	return true, s.cancel(ctx, c, campaigns.CancelPlan, shared.UserID{})
}
