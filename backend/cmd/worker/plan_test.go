package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// planRecorder records the plan's effects, with the store of the scope
// each ran in, and answers err.
type planRecorder struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (r *planRecorder) note(ctx context.Context, what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, _ := authz.PrincipalFrom(ctx)
	r.calls = append(r.calls, what+"@"+p.TenantID().String())
}

func (r *planRecorder) PauseForPlan(ctx context.Context, cause ads.PauseCause) (appads.PauseResult, error) {
	r.note(ctx, "pause:"+string(cause))
	return appads.PauseResult{}, r.err
}

func (r *planRecorder) CancelForPlan(ctx context.Context, reason campaigns.CancelReason) (bool, error) {
	r.note(ctx, "cancel:"+string(reason))
	return false, r.err
}

// Each event runs the effects of what it removes, in the relay's store
// (ADR 0049 section 9, C13): a downgrade only what it took away, a
// suspension or a cancel taking effect everything.
func TestPlanHandlers_RunTheEffectsOfWhatWent(t *testing.T) {
	t.Parallel()
	at := "@" + storeA.String()
	for _, c := range []struct {
		name  string
		event string
		body  any
		want  []string
	}{
		{"Básico", "billing.features_removed", billing.FeaturesRemoved{Features: billing.AllFeatures()},
			[]string{"pause:plan" + at, "cancel:plan" + at}},
		{"Anúncios only", "billing.features_removed", billing.FeaturesRemoved{Features: []billing.Feature{billing.FeatureAds}},
			[]string{"pause:plan" + at}},
		{"Interessados only", "billing.features_removed", billing.FeaturesRemoved{Features: []billing.Feature{billing.FeatureLeads}}, nil},
		{"unpaid", "billing.store_suspended", billing.StoreSuspended{Reason: billing.SuspendUnpaid},
			[]string{"pause:store_suspended" + at, "cancel:store_suspended" + at}},
		{"cancelled", "billing.store_suspended", billing.StoreSuspended{Reason: billing.SuspendCancelled},
			[]string{"pause:store_suspended" + at, "cancel:store_suspended" + at}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := &planRecorder{}
			h := planHandlers(r, r)[c.event]
			if err := h(inSystem(t, storeA), payload(t, c.body)); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(r.calls, c.want) {
				t.Errorf("calls = %v, want %v", r.calls, c.want)
			}
		})
	}
}

// Nothing resumes by itself: an upgrade or a reactivation has no consumer.
func TestPlanHandlers_OnlyWhenFeaturesGo(t *testing.T) {
	t.Parallel()
	got := planHandlers(&planRecorder{}, &planRecorder{})
	for _, name := range []string{"billing.plan_changed", "billing.store_reactivated"} {
		if _, ok := got[name]; ok {
			t.Errorf("%s has a consumer", name)
		}
	}
	if len(got) != 2 {
		t.Errorf("%d consumers, want 2", len(got))
	}
}

// With META_ENABLED off no ad can be switched at Meta: the campaign's
// cancel still runs.
func TestPlanHandlers_NoAdsWithMetaOff(t *testing.T) {
	t.Parallel()
	r := &planRecorder{}
	h := planHandlers(nil, r)["billing.store_suspended"]
	if err := h(inSystem(t, storeA), payload(t, billing.StoreSuspended{Reason: billing.SuspendUnpaid})); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.calls, []string{"cancel:store_suspended@" + storeA.String()}) {
		t.Errorf("calls = %v", r.calls)
	}
}

// A failing effect is the handler's error, so the relay tries the event
// again; the other effect still ran. A payload that does not decode, or a
// scope that is not the system's, runs nothing.
func TestPlanHandlers_Refusals(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	failing, other := &planRecorder{err: boom}, &planRecorder{}
	h := planHandlers(failing, other)["billing.store_suspended"]
	if err := h(inSystem(t, storeA), payload(t, billing.StoreSuspended{Reason: billing.SuspendUnpaid})); !errors.Is(err, boom) {
		t.Errorf("error = %v, want the pause's", err)
	}
	if len(other.calls) != 1 {
		t.Errorf("the cancel did not run: %v", other.calls)
	}
	for name, h := range planHandlers(other, other) {
		before := len(other.calls)
		if err := h(context.Background(), payload(t, billing.StoreSuspended{})); err == nil {
			t.Errorf("%s ran with no system scope", name)
		}
		if err := h(inSystem(t, storeA), []byte(`{"features":`)); err == nil {
			t.Errorf("%s accepted a broken payload", name)
		}
		if len(other.calls) != before {
			t.Errorf("%s ran a refused event", name)
		}
	}
}
