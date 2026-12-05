package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// adsPauser pauses a store's ads at Meta when its plan loses Anúncios
// (appads.ForSystem).
type adsPauser interface {
	PauseForPlan(ctx context.Context, cause ads.PauseCause) (appads.PauseResult, error)
}

// campaignsCanceller cancels a store's sending campaign when its plan loses
// Campanhas (appcampaigns.ForSystem).
type campaignsCanceller interface {
	CancelForPlan(ctx context.Context, reason campaigns.CancelReason) (bool, error)
}

// planHandlers are the outbox's consumers of the plan's effects (ADR 0049
// section 9, C13): when the features go, by a downgrade or the trial's end
// on Básico (billing.features_removed) or by a suspension or a cancel taking
// effect (billing.store_suspended, either reason), the store's running ads
// are paused at Meta and its sending campaign is cancelled. Both are
// idempotent, so a replay changes nothing; an upgrade or a reactivation has
// no consumer, since nothing resumes by itself. pauser is nil while
// META_ENABLED is off: no ad can be switched at Meta then. The store is the
// relay's system scope, never a field of the payload.
func planHandlers(pauser adsPauser, canceller campaignsCanceller) map[string]relay.Handler {
	return map[string]relay.Handler{
		"billing.features_removed": featuresRemoved(pauser, canceller),
		"billing.store_suspended":  storeSuspended(pauser, canceller),
	}
}

// featuresRemoved runs the effects of the features the payload names
// (billing.FeaturesRemoved).
func featuresRemoved(pauser adsPauser, canceller campaignsCanceller) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		if _, err := scopeStore(ctx); err != nil {
			return err
		}
		var e billing.FeaturesRemoved
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode billing.features_removed: %w", err)
		}
		var errs []error
		if slices.Contains(e.Features, billing.FeatureAds) {
			errs = append(errs, pauseAds(ctx, pauser, ads.PausePlan))
		}
		if slices.Contains(e.Features, billing.FeatureCampaigns) {
			errs = append(errs, cancelCampaign(ctx, canceller, campaigns.CancelPlan))
		}
		return errors.Join(errs...)
	}
}

// storeSuspended runs the effects of every feature: an unpaid store's plan
// includes none (billing.StoreSuspended, whatever its reason).
func storeSuspended(pauser adsPauser, canceller campaignsCanceller) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		if _, err := scopeStore(ctx); err != nil {
			return err
		}
		var e billing.StoreSuspended
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode billing.store_suspended: %w", err)
		}
		// Both run: a Meta that does not answer must not hold up the
		// campaign's cancel, and the relay tries the event again whole.
		return errors.Join(
			pauseAds(ctx, pauser, ads.PauseStoreSuspended),
			cancelCampaign(ctx, canceller, campaigns.CancelStoreSuspended),
		)
	}
}

func pauseAds(ctx context.Context, pauser adsPauser, cause ads.PauseCause) error {
	if pauser == nil {
		return nil
	}
	if _, err := pauser.PauseForPlan(ctx, cause); err != nil {
		return fmt.Errorf("pause the ads for the plan: %w", err)
	}
	return nil
}

func cancelCampaign(ctx context.Context, canceller campaignsCanceller, reason campaigns.CancelReason) error {
	if _, err := canceller.CancelForPlan(ctx, reason); err != nil {
		return fmt.Errorf("cancel the campaign for the plan: %w", err)
	}
	return nil
}
