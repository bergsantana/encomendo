package inproc

import (
	"context"
	"errors"
	"strings"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

type adsCatalogStub struct {
	items []shared.ItemID
	kits  []shared.KitID
}

func (c *adsCatalogStub) AdTargets(_ context.Context, items []shared.ItemID, kits []shared.KitID) ([]appcatalog.AdTarget, error) {
	c.items, c.kits = items, kits
	return []appcatalog.AdTarget{{ID: shared.ID(items[0]), Name: "Banco", Published: true,
		Photos: []appcatalog.AdPhoto{{ID: shared.PhotoID{9}, Key: "t/x/items/k"}}}}, nil
}

func TestAdsCatalog_SplitsItemsAndKits(t *testing.T) {
	t.Parallel()
	stub := &adsCatalogStub{}
	c := NewAdsCatalog(stub)
	item, kit := shared.ID{1}, shared.ID{2}
	got, err := c.Targets(t.Context(), []ads.Target{{Kind: ads.TargetItem, ID: item}, {Kind: ads.TargetKit, ID: kit}, {Kind: ads.TargetPage}})
	if err != nil || len(stub.items) != 1 || len(stub.kits) != 1 || got[item].Name != "Banco" || got[item].Photos[0].Key != "t/x/items/k" {
		t.Errorf("targets = %+v (%v), asked %v %v", got, err, stub.items, stub.kits)
	}
	if none, err := c.Targets(t.Context(), []ads.Target{{Kind: ads.TargetBuild}}); err != nil || len(none) != 0 {
		t.Errorf("no item or kit = %v, %v", none, err)
	}
}

type adsPortalStub struct{ cover *shared.PhotoID }

func (p adsPortalStub) Page(context.Context) (apportal.PageFacts, error) {
	return apportal.PageFacts{Published: true, Cover: p.cover}, nil
}

type adsDefaultsStub struct{ zone tenancy.TimeZone }

func (d adsDefaultsStub) StoreDefaults(context.Context) (apptenancy.StoreDefaultsView, error) {
	return apptenancy.StoreDefaultsView{Slug: "alta-rpm", TimeZone: d.zone, WhatsAppPhone: "5592991234567"}, nil
}

type adsShippingStub struct {
	city, uf string
	err      error
}

func (s adsShippingStub) OriginCity(context.Context) (string, string, error) {
	return s.city, s.uf, s.err
}

func TestAdsStore_FactsZoneAndCity(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID{7}
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: shared.UserID{8}})
	cover := shared.PhotoID{3}
	s := NewAdsStore(adsPortalStub{cover: &cover}, adsDefaultsStub{zone: "America/Manaus"},
		adsShippingStub{city: "Manaus", uf: "AM"})
	f, err := s.Facts(ctx)
	if err != nil || !f.Published || f.Slug != "alta-rpm" || f.Location.String() != "America/Manaus" || f.WhatsApp != "5592991234567" ||
		f.Cover == nil || !strings.Contains(f.Cover.Key, tenant.String()) || !strings.Contains(f.Cover.Key, "cover") {
		t.Fatalf("facts = %+v, %v", f, err)
	}
	if city, uf, err := s.City(ctx); city != "Manaus" || uf != "AM" || err != nil {
		t.Errorf("city = %q %q %v", city, uf, err)
	}
	if city, _, err := NewAdsStore(adsPortalStub{}, adsDefaultsStub{}, adsShippingStub{}).City(ctx); city != "" || err != nil {
		t.Errorf("no address = %q, %v", city, err)
	}
	refused := errors.New("forbidden")
	if _, _, err := NewAdsStore(adsPortalStub{}, adsDefaultsStub{}, adsShippingStub{err: refused}).City(ctx); !errors.Is(err, refused) {
		t.Errorf("a refused read = %v", err)
	}
	if _, err := NewAdsStore(adsPortalStub{}, adsDefaultsStub{zone: "Nowhere/Land"}, adsShippingStub{}).Location(ctx); err == nil {
		t.Error("a bad zone was read")
	}
	var _ appads.Store = s
}
