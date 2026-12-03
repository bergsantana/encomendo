package inproc

import (
	"context"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The store page's ports onto the portal, catalog and order contexts. Each
// holds the narrow driving port the other context offers for the store page
// (ForStorefront, StoreQueries), so the dependency is explicit in main.go and
// a context's service type never reaches app/storefront. The method sets
// match, so they translate nothing: every call passes the caller's context
// through unchanged, and the scope, the cache and the authorization are
// those of the context that answers.

// StorefrontPages implements storefront.Pages over the portal's
// ForStorefront.
type StorefrontPages struct{ portal apportal.ForStorefront }

var _ storefront.Pages = (*StorefrontPages)(nil)

// NewStorefrontPages returns the store page's portal port.
func NewStorefrontPages(p apportal.ForStorefront) *StorefrontPages {
	return &StorefrontPages{portal: p}
}

// Page returns the page's settings, without the PIX key.
func (p *StorefrontPages) Page(ctx context.Context) (apportal.PageFacts, error) {
	return p.portal.Page(ctx)
}

// Pix returns the store's PIX key, read live.
func (p *StorefrontPages) Pix(ctx context.Context) (portal.PixKey, error) { return p.portal.Pix(ctx) }

// Photo returns the storage key of the store's logo or cover.
func (p *StorefrontPages) Photo(ctx context.Context, id shared.PhotoID) (string, error) {
	return p.portal.Photo(ctx, id)
}

// StorefrontCatalog implements storefront.Catalog over the catalog's
// StoreQueries.
type StorefrontCatalog struct{ catalog appcatalog.StoreQueries }

var _ storefront.Catalog = (*StorefrontCatalog)(nil)

// NewStorefrontCatalog returns the store page's catalog port.
func NewStorefrontCatalog(c appcatalog.StoreQueries) *StorefrontCatalog {
	return &StorefrontCatalog{catalog: c}
}

// PublicCatalog returns the published catalog.
func (c *StorefrontCatalog) PublicCatalog(ctx context.Context) (appcatalog.StoreCatalog, error) {
	return c.catalog.PublicCatalog(ctx)
}

// PublicKit returns one published kit.
func (c *StorefrontCatalog) PublicKit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error) {
	return c.catalog.PublicKit(ctx, id)
}

// StorePhoto returns the storage key of a photo the store page may show.
func (c *StorefrontCatalog) StorePhoto(ctx context.Context, id shared.PhotoID) (string, error) {
	return c.catalog.StorePhoto(ctx, id)
}

// StorefrontOrders implements storefront.Orders over the order's
// ForStorefront, which authorizes a store page scope itself.
type StorefrontOrders struct{ orders apporder.ForStorefront }

var _ storefront.Orders = (*StorefrontOrders)(nil)

// NewStorefrontOrders returns the store page's order port; main passes
// orderService.Storefront().
func NewStorefrontOrders(o apporder.ForStorefront) *StorefrontOrders {
	return &StorefrontOrders{orders: o}
}

// Quote is Monte o seu's live total.
func (o *StorefrontOrders) Quote(ctx context.Context, in apporder.StoreQuoteInput) (apporder.StoreQuoteView, error) {
	return o.orders.Quote(ctx, in)
}

// Place is "Fazer pedido".
func (o *StorefrontOrders) Place(ctx context.Context, in apporder.StorePlaceInput) (apporder.StorePlacedView, error) {
	return o.orders.Place(ctx, in)
}

// Track is the client's view of the order with that tracking token.
func (o *StorefrontOrders) Track(ctx context.Context, token shared.Secret) (apporder.ClientOrderView, error) {
	return o.orders.Track(ctx, token)
}

// Claim adds the order to the logged-in client's account.
func (o *StorefrontOrders) Claim(ctx context.Context, token shared.Secret) (apporder.ClaimResult, error) {
	return o.orders.Claim(ctx, token)
}

// ShippingQuote is the frete calculator: the options for the cart and the CEP.
func (o *StorefrontOrders) ShippingQuote(ctx context.Context, in apporder.StoreShippingInput) (apporder.StoreShippingView, error) {
	return o.orders.ShippingQuote(ctx, in)
}

// *apptenancy.Service answers StoreDefaults with only a tenant in the scope,
// which is all the store page's Store port asks, so it is wired as it is: a
// wrapper would translate nothing.
var _ storefront.Store = (*apptenancy.Service)(nil)
