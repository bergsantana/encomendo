package storefront_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
)

// measuring is a storefront.AdMeasuring with a fixed answer.
type measuring struct {
	on  bool
	err error
}

func (m measuring) Measures(context.Context) (bool, error) { return m.on, m.err }

// withMeasuring rebuilds r's service with m (META_ENABLED on).
func (r *rig) withMeasuring(m storefront.AdMeasuring) {
	r.svc = storefront.NewService(storefront.Deps{
		Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
		Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, BaseDomain: "encomendo.com.br", Measuring: m,
	})
}

// The page links to the privacy notice and shows the measuring notice only
// while META_ENABLED is on and the page is published; measuresAds also
// needs the store to measure (ADR 0043, phase 4).
func TestPage_PrivacyNoticeAndMeasuresAds(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		measuring         storefront.AdMeasuring
		unpublished       bool
		privacy, measures bool
	}{
		"META_ENABLED off":           {nil, false, false, false},
		"on, not measuring":          {measuring{on: false}, false, true, false},
		"on and measuring":           {measuring{on: true}, false, true, true},
		"on, measuring, unpublished": {measuring{on: true}, true, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			if c.unpublished {
				r.unpublish()
			}
			r.withMeasuring(c.measuring)
			got, err := r.svc.Page(r.page())
			if err != nil || got.PrivacyNotice != c.privacy || got.MeasuresAds != c.measures {
				t.Errorf("page = privacy %v, measures %v, %v", got.PrivacyNotice, got.MeasuresAds, err)
			}
		})
	}
	r := newRig(t)
	boom := errors.New("boom")
	r.withMeasuring(measuring{err: boom})
	if _, err := r.svc.Page(r.page()); !errors.Is(err, boom) {
		t.Errorf("a failed read = %v", err)
	}
}
