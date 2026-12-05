package storefront_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
)

// asking is a storefront.NewsAsking with a fixed answer.
type asking struct {
	on  bool
	err error
}

func (a asking) Asks(context.Context) (bool, error) { return a.on, a.err }

// withNews rebuilds r's service with n (META_ENABLED on, no measuring).
func (r *rig) withNews(n storefront.NewsAsking) {
	r.svc = storefront.NewService(storefront.Deps{
		Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
		Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, BaseDomain: "encomendo.com.br", News: n,
	})
}

// Finalizar asks for the aceite de novidades only on a published page whose
// store asks (ADR 0043, phase 5); it is the only thing of campaigns the
// page carries.
func TestPage_AsksWhatsappNews(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		news        storefront.NewsAsking
		unpublished bool
		want        bool
	}{
		"campaigns off":         {nil, false, false},
		"store does not ask":    {asking{on: false}, false, false},
		"store asks":            {asking{on: true}, false, true},
		"asks, but unpublished": {asking{on: true}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t)
			if c.unpublished {
				r.unpublish()
			}
			r.withNews(c.news)
			got, err := r.svc.Page(r.page())
			if err != nil || got.AsksWhatsappNews != c.want {
				t.Errorf("page = asks %v, %v; want %v", got.AsksWhatsappNews, err, c.want)
			}
		})
	}
	r := newRig(t)
	boom := errors.New("boom")
	r.withNews(asking{err: boom})
	if _, err := r.svc.Page(r.page()); !errors.Is(err, boom) {
		t.Errorf("a failed read = %v", err)
	}
}
