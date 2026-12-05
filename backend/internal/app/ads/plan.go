package ads

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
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

// StorePlan says, in a store page scope, whether the store's plan includes
// a feature now. Postgres answers it through store_plan() (0046), since the
// store page scope reads no subscription.
type StorePlan interface {
	StoreIncludes(ctx context.Context, f billing.Feature) (bool, error)
}

// require authorizes perm and then asks the plan, in that order (ADR 0049
// section 9): a role without the permission gets 403 forbidden whatever the
// plan, and a plan without Anúncios gets billing.ErrFeatureNotInPlan (403
// plan_feature_unavailable).
func (s *Service) require(ctx context.Context, perm identity.Permission) (shared.Principal, error) {
	by, err := authz.Require(ctx, perm)
	if err != nil {
		return shared.Principal{}, err
	}
	if err := s.inPlan(ctx, by.TenantID()); err != nil {
		return shared.Principal{}, err
	}
	return by, nil
}

// inPlan refuses with billing.ErrFeatureNotInPlan when the store's plan does
// not include Anúncios now.
func (s *Service) inPlan(ctx context.Context, tenant shared.TenantID) error {
	in, err := s.d.Plan.Includes(ctx, tenant, billing.FeatureAds)
	if err != nil {
		return fmt.Errorf("read the store's plan: %w", err)
	}
	if !in {
		return billing.ErrFeatureNotInPlan
	}
	return nil
}

// PauseResult counts what one PauseForPlan did.
type PauseResult struct {
	// Paused are the ads switched to PAUSED at Meta and held for the cause.
	Paused int
	// Unreachable are the ads that run at Meta but could not be paused
	// there: the store has no usable connection (Desconectar leaves ads
	// running at Meta, and a token Meta refuses cannot switch them). The
	// Dono pauses them in Meta's Ads Manager.
	Unreachable int
}

// PauseForPlan runs in the store's system scope when its plan no longer
// includes Anúncios (billing.features_removed: a downgrade, the trial's end
// on Básico) or it became unpaid (billing.store_suspended), with the cause
// the screen words (ADR 0049 section 9, C13). Each active or in-review ad
// has its campaign switched to PAUSED at Meta first, then is saved held for
// the cause, so it never says paused while it still spends. It is
// idempotent: an ad already held changes nothing and Meta is not called for
// it. Nothing resumes on an upgrade. Meta unavailable or busy is the error,
// and the outbox tries again; a token Meta refuses marks the connection
// needs_reconnect and leaves the rest Unreachable.
func (s *Service) PauseForPlan(ctx context.Context, cause ads.PauseCause) (PauseResult, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return PauseResult{}, err
	}
	if s.d.Publisher == nil {
		return PauseResult{}, ErrMetaOff
	}
	running, err := s.toPause(ctx, cause)
	if err != nil || len(running) == 0 {
		return PauseResult{}, err
	}
	c, found, err := s.read(ctx)
	if err != nil {
		return PauseResult{}, err
	}
	if !found || !c.Usable(s.d.Clock.Now()) || c.State() != ads.ConnectionConnected {
		return PauseResult{Unreachable: len(running)}, nil
	}
	access, err := s.open(c.Tenant(), c.Token())
	if err != nil {
		return PauseResult{}, err
	}
	return s.pauseAll(ctx, linked{conn: c, access: access}, running, cause)
}

// toPause returns the store's ads that PauseFor would change: tried on the
// copies read, never saved here.
func (s *Service) toPause(ctx context.Context, cause ads.PauseCause) ([]*ads.Ad, error) {
	var due []*ads.Ad
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		due, err = s.d.Ads.ToPoll(ctx, s.d.Clock.Now())
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list the ads to pause: %w", err)
	}
	var out []*ads.Ad
	for _, a := range due {
		if changed, err := a.PauseFor(cause, s.d.Clock.Now()); err != nil || changed {
			if err != nil {
				return nil, err
			}
			out = append(out, a)
		}
	}
	return out, nil
}

// pauseAll pauses each ad at Meta, then saves it held for cause.
func (s *Service) pauseAll(ctx context.Context, l linked, running []*ads.Ad, cause ads.PauseCause) (PauseResult, error) {
	var out PauseResult
	for i, a := range running {
		err := s.d.Publisher.SetStatus(ctx, l.access, a.Meta().CampaignID, RunPaused)
		if errors.Is(err, ErrMetaUnauthorized) {
			// No retry would get further: the token stays refused until a
			// new login, which the plan no longer offers.
			s.markRefused(ctx, l.conn.Version())
			out.Unreachable += len(running) - i
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("pause ad %s for the plan: %w", a.ID(), err)
		}
		if err := s.holdFor(ctx, a.ID(), cause); err != nil {
			return out, err
		}
		out.Paused++
	}
	return out, nil
}

// holdFor saves the ad, as stored now, held for cause.
func (s *Service) holdFor(ctx context.Context, id shared.ID, cause ads.PauseCause) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		a, err := s.d.Ads.ByID(ctx, id)
		if err != nil {
			return err
		}
		changed, err := a.PauseFor(cause, s.d.Clock.Now())
		if err != nil || !changed {
			return err
		}
		if err := s.d.Ads.Update(ctx, a); err != nil {
			return fmt.Errorf("save ad %s paused for the plan: %w", id, err)
		}
		return nil
	})
}
