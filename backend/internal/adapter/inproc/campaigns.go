package inproc

import (
	"context"
	"fmt"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The campaigns context's ports onto the ads context's access check, the
// store page, tenancy and the catalog, and the order context's port onto
// campaigns (ADR 0043, phase 5). Each maps types; the other side
// authorizes in the caller's scope.

// AccessForCampaigns is what CampaignsAccess needs: *AdsAccess.
type AccessForCampaigns interface {
	AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (appads.Access, error)
}

// CampaignsAccess implements appcampaigns.StaffAccess: the member's
// standing read afresh, as the Meta callback reads it.
type CampaignsAccess struct{ access AccessForCampaigns }

var _ appcampaigns.StaffAccess = (*CampaignsAccess)(nil)

// NewCampaignsAccess returns the port.
func NewCampaignsAccess(a AccessForCampaigns) *CampaignsAccess { return &CampaignsAccess{access: a} }

// MayConnect implements appcampaigns.StaffAccess: ads:connect.
func (c *CampaignsAccess) MayConnect(ctx context.Context, tenant shared.TenantID, user shared.UserID) (bool, error) {
	a, err := c.access.AccessIn(ctx, tenant, user)
	if err != nil {
		return false, err
	}
	return a.Allows(identity.PermAdsConnect), nil
}

// CampaignsStore implements appcampaigns.Store over tenancy's defaults and
// the store page.
type CampaignsStore struct {
	defaults DefaultsForAds
	portal   PortalForAds
}

var _ appcampaigns.Store = (*CampaignsStore)(nil)

// NewCampaignsStore returns the port; portal may be nil where no template
// is made (cmd/worker), and then the page reads as not published.
func NewCampaignsStore(d DefaultsForAds, p PortalForAds) *CampaignsStore {
	return &CampaignsStore{defaults: d, portal: p}
}

// Facts implements appcampaigns.Store.
func (s *CampaignsStore) Facts(ctx context.Context) (appcampaigns.StoreFacts, error) {
	d, err := s.defaults.StoreDefaults(ctx)
	if err != nil {
		return appcampaigns.StoreFacts{}, fmt.Errorf("read the store's defaults: %w", err)
	}
	loc, err := d.TimeZone.Location()
	if err != nil {
		return appcampaigns.StoreFacts{}, fmt.Errorf("the store's time zone: %w", err)
	}
	f := appcampaigns.StoreFacts{Slug: d.Slug, Location: loc}
	if s.portal == nil {
		return f, nil
	}
	page, err := s.portal.Page(ctx)
	if err != nil {
		return appcampaigns.StoreFacts{}, fmt.Errorf("read the store page: %w", err)
	}
	f.Published = page.Published
	return f, nil
}

// CampaignsCatalog implements appcampaigns.Catalog over app/catalog.
type CampaignsCatalog struct{ catalog CatalogForAds }

var _ appcampaigns.Catalog = (*CampaignsCatalog)(nil)

// NewCampaignsCatalog returns the port.
func NewCampaignsCatalog(c CatalogForAds) *CampaignsCatalog { return &CampaignsCatalog{catalog: c} }

// Targets implements appcampaigns.Catalog: whether each item or kit is
// published and archived; nothing else of it.
func (c *CampaignsCatalog) Targets(ctx context.Context, targets []ads.Target) (map[shared.ID]appcampaigns.TargetFacts, error) {
	found, err := NewAdsCatalog(c.catalog).Targets(ctx, targets)
	if err != nil {
		return nil, err
	}
	out := make(map[shared.ID]appcampaigns.TargetFacts, len(found))
	for id, f := range found {
		out[id] = appcampaigns.TargetFacts{Published: f.Published, Archived: f.Archived}
	}
	return out, nil
}

// NewsForOrders is what OrderNews needs of app/campaigns: its
// ForStorefront.
type NewsForOrders interface {
	OpenFromOrder(ctx context.Context, in appcampaigns.OrderConsent) error
}

// OrderNews implements apporder.News over app/campaigns.
type OrderNews struct{ news NewsForOrders }

var _ apporder.News = (*OrderNews)(nil)

// NewOrderNews returns the order context's port.
func NewOrderNews(n NewsForOrders) *OrderNews { return &OrderNews{news: n} }

// OpenFromOrder implements apporder.News.
func (n *OrderNews) OpenFromOrder(ctx context.Context, in apporder.NewsConsent) error {
	return n.news.OpenFromOrder(ctx, appcampaigns.OrderConsent{Order: in.Order, Number: in.Number, Phone: in.Phone, At: in.At})
}
