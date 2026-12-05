package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// planBilling answers for one store, lacking some features, or fails.
type planBilling struct {
	tenant  shared.TenantID
	lacking map[billing.Feature]bool
	err     error
}

func (b *planBilling) Includes(_ context.Context, tenant shared.TenantID, f billing.Feature) (bool, error) {
	if b.err != nil {
		return false, b.err
	}
	return tenant == b.tenant && !b.lacking[f], nil
}

// The port hands the store and the feature to billing and its answer back;
// a plan that cannot be read is the error, never a yes (ADR 0049 section 9).
func TestPlanFeatures_AsksBilling(t *testing.T) {
	t.Parallel()
	store := shared.TenantID{0x0a}
	b := &planBilling{tenant: store, lacking: map[billing.Feature]bool{billing.FeatureAds: true}}
	p := inproc.NewPlanFeatures(b)
	for f, want := range map[billing.Feature]bool{billing.FeatureAds: false, billing.FeatureLeads: true, billing.FeatureCampaigns: true} {
		if in, err := p.Includes(context.Background(), store, f); err != nil || in != want {
			t.Errorf("Includes(%s) = %v, %v; want %v", f, in, err, want)
		}
	}
	if in, _ := p.Includes(context.Background(), shared.TenantID{0x0b}, billing.FeatureLeads); in {
		t.Error("another store's plan answered")
	}
	b.err = errBoom
	if in, err := p.Includes(context.Background(), store, billing.FeatureLeads); in || !errors.Is(err, errBoom) {
		t.Errorf("a failing read = %v, %v", in, err)
	}
}

// With billing not wired every feature is included, for staff and the
// store page, as with BILLING_ENABLED off (C16).
func TestBillingOff_IncludesEverything(t *testing.T) {
	t.Parallel()
	for _, f := range billing.AllFeatures() {
		staff, err := inproc.BillingOff{}.Includes(context.Background(), shared.TenantID{0x0a}, f)
		page, err2 := inproc.BillingOff{}.StoreIncludes(context.Background(), f)
		if !staff || !page || err != nil || err2 != nil {
			t.Errorf("%s: %v %v, %v %v", f, staff, err, page, err2)
		}
	}
}
