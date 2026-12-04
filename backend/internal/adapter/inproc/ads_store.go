package inproc

import (
	"context"
	"fmt"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The ads context's ports onto the catalog, the store page, tenancy and
// shipping (ADR 0043, phase 2). Each maps types; the other side authorizes
// in the caller's scope. None of them carries a price, a cost or a
// supplier into the ads context.

// CatalogForAds is what AdsCatalog needs of app/catalog:
// *appcatalog.Service.
type CatalogForAds interface {
	AdTargets(ctx context.Context, items []shared.ItemID, kits []shared.KitID) ([]appcatalog.AdTarget, error)
}

// AdsCatalog implements appads.Catalog over app/catalog (catalog:read,
// which every staff role has).
type AdsCatalog struct{ catalog CatalogForAds }

var _ appads.Catalog = (*AdsCatalog)(nil)

// NewAdsCatalog returns the ads context's catalog port.
func NewAdsCatalog(c CatalogForAds) *AdsCatalog { return &AdsCatalog{catalog: c} }

// Targets implements appads.Catalog.
func (c *AdsCatalog) Targets(ctx context.Context, targets []ads.Target) (map[shared.ID]appads.TargetFacts, error) {
	var items []shared.ItemID
	var kits []shared.KitID
	for _, t := range targets {
		switch t.Kind {
		case ads.TargetItem:
			items = append(items, shared.ItemID(t.ID))
		case ads.TargetKit:
			kits = append(kits, shared.KitID(t.ID))
		}
	}
	out := map[shared.ID]appads.TargetFacts{}
	if len(items)+len(kits) == 0 {
		return out, nil
	}
	found, err := c.catalog.AdTargets(ctx, items, kits)
	if err != nil {
		return nil, err
	}
	for _, f := range found {
		photos := make([]appads.PhotoFile, 0, len(f.Photos))
		for _, p := range f.Photos {
			photos = append(photos, appads.PhotoFile{ID: p.ID, Key: p.Key})
		}
		out[f.ID] = appads.TargetFacts{Name: f.Name, Published: f.Published, Archived: f.Archived, Photos: photos}
	}
	return out, nil
}

// PortalForAds is what AdsStore needs of app/portal: the store page's facts
// (apportal.ForStorefront), which any scope of the store reads.
type PortalForAds interface {
	Page(ctx context.Context) (apportal.PageFacts, error)
}

// DefaultsForAds is what AdsStore needs of app/tenancy: the store's slug and
// time zone (*apptenancy.Defaults), which any scope of the store reads.
type DefaultsForAds interface {
	StoreDefaults(ctx context.Context) (apptenancy.StoreDefaultsView, error)
}

// ShippingForAds is what AdsStore needs of app/shipping: the city and UF of
// Configurações › Envio › Endereço de envio (*appshipping.Service,
// settings:read), never the sender's document or phone.
type ShippingForAds interface {
	OriginCity(ctx context.Context) (city, uf string, err error)
}

// AdsStore implements appads.Store over the store page, tenancy and
// shipping.
type AdsStore struct {
	portal   PortalForAds
	defaults DefaultsForAds
	shipping ShippingForAds
}

var _ appads.Store = (*AdsStore)(nil)

// NewAdsStore returns the ads context's store port.
func NewAdsStore(p PortalForAds, d DefaultsForAds, s ShippingForAds) *AdsStore {
	return &AdsStore{portal: p, defaults: d, shipping: s}
}

// Facts implements appads.Store: the page's state and cover, with the key
// the portal stores the cover under, and the store's slug, zone and
// WhatsApp number.
func (s *AdsStore) Facts(ctx context.Context) (appads.StoreFacts, error) {
	d, loc, err := s.defaultsOf(ctx)
	if err != nil {
		return appads.StoreFacts{}, err
	}
	page, err := s.portal.Page(ctx)
	if err != nil {
		return appads.StoreFacts{}, fmt.Errorf("read the store page: %w", err)
	}
	f := appads.StoreFacts{Published: page.Published, Slug: d.Slug, Location: loc, WhatsApp: d.WhatsAppPhone}
	if page.Cover != nil {
		tenant := appshared.ScopeFrom(ctx).TenantID
		f.Cover = &appads.PhotoFile{ID: *page.Cover, Key: portal.PortalPhotoKey(tenant, portal.SlotCover, *page.Cover)}
	}
	return f, nil
}

// Location implements appads.Store.
func (s *AdsStore) Location(ctx context.Context) (*time.Location, error) {
	_, loc, err := s.defaultsOf(ctx)
	return loc, err
}

func (s *AdsStore) defaultsOf(ctx context.Context) (apptenancy.StoreDefaultsView, *time.Location, error) {
	d, err := s.defaults.StoreDefaults(ctx)
	if err != nil {
		return apptenancy.StoreDefaultsView{}, nil, fmt.Errorf("read the store's defaults: %w", err)
	}
	loc, err := d.TimeZone.Location()
	if err != nil {
		return apptenancy.StoreDefaultsView{}, nil, fmt.Errorf("the store's time zone: %w", err)
	}
	return d, loc, nil
}

// City implements appads.Store: the Endereço de envio's city and UF, or
// none without an address.
func (s *AdsStore) City(ctx context.Context) (string, string, error) {
	city, uf, err := s.shipping.OriginCity(ctx)
	if err != nil {
		return "", "", fmt.Errorf("read the Endereço de envio: %w", err)
	}
	return city, uf, nil
}
