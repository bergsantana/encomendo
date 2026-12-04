package http

import (
	"errors"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
)

// checkStoreOptions refuses store page handlers without what guards them: a
// store route that ran without its Host resolution would serve no scope.
// The rate limits are checked for every route by checkOptions (ADR 0034).
func checkStoreOptions(h Handlers, opts RouterOptions) error {
	if h.Store != nil && (opts.Storefront == nil || opts.Authn == nil || opts.ClientGuard == nil) {
		return errors.New("router: the /api/v1/store routes need the store host middleware, authn and the client origin check")
	}
	if h.ClientOrders != nil && (opts.Authn == nil || h.Me == nil) {
		return errors.New("router: the /api/v1/me/orders routes need authn and the /api/v1/me handlers they mount with")
	}
	return nil
}

// storeRoute is one /api/v1/store operation: the per-IP rule in front of it,
// whether a suspended store still serves it (tracking, and the claim that
// adds an already placed order to the client's account: both belong to
// following an order, which a suspension never cuts, ADR 0033), whether it reads a client bearer, and whether it is a client
// write that checks its origin (ADR 0033).
type storeRoute struct {
	pattern   string
	rule      ratelimit.Rule
	suspended bool
	bearer    bool
	origin    bool
	handle    http.HandlerFunc
}

// storeExtras are the store page handlers that are switched on and off:
// payments with ASAAS_ENABLED (ADR 0039 section 12), the privacy notice with
// META_ENABLED (ADR 0043). A nil one's routes are not registered.
type storeExtras struct {
	payments *handler.StorePayments
	privacy  *handler.StorePrivacy
}

// storeRoutes are the /api/v1/store operations of the contract. The photo,
// head and privacy routes read no bearer: a photo is public, a bad token
// must never turn the head fragment into an error, and the privacy notice is
// the same for everyone.
func storeRoutes(s *handler.Store, x storeExtras) []storeRoute {
	const base = "/api/v1/store"
	routes := []storeRoute{
		{pattern: "GET " + base + "/page", rule: ratelimit.StorePageByIP, bearer: true, handle: s.Page},
		{pattern: "GET " + base + "/catalog", rule: ratelimit.StorePageByIP, bearer: true, handle: s.Catalog},
		{pattern: "GET " + base + "/kits/{kitId}", rule: ratelimit.StorePageByIP, bearer: true, handle: s.Kit},
		{pattern: "POST " + base + "/quote", rule: ratelimit.StoreQuoteByIP, bearer: true, handle: s.Quote},
		{pattern: "POST " + base + "/shipping/quote", rule: ratelimit.StoreFreightByIP, bearer: true, handle: s.ShippingQuote},
		{pattern: "POST " + base + "/orders", rule: ratelimit.StoreOrderByIP, bearer: true, handle: s.Place},
		{pattern: "GET " + base + "/track/{token}", rule: ratelimit.StoreTrackingByIP, suspended: true, bearer: true, handle: s.Track},
		{
			pattern: "POST " + base + "/track/{token}/claim", rule: ratelimit.StoreTrackingByIP, suspended: true, bearer: true,
			origin: true, handle: s.Claim,
		},
		{pattern: "GET " + base + "/photos/{photoId}", rule: ratelimit.StorePhotoByIP, handle: s.Photo},
	}
	if x.privacy != nil {
		// Unpublished stores answer it too: a Meta form may link to it while
		// the page is off the air (getStorePrivacy); a suspended one is 404.
		routes = append(routes, storeRoute{pattern: "GET " + base + "/privacy", rule: ratelimit.StorePageByIP, handle: x.privacy.Get})
	}
	if x.payments == nil {
		return routes
	}
	return append(routes, storePaymentRoutes(x.payments)...)
}

// storePaymentRoutes are the online payment operations of the store page,
// by tracking token (ADR 0039 section 2). Reading the block and checking a
// payment already made work for a suspended store, like tracking; opening a
// new Pix code or card payment does not. The three writes check their origin
// like a client write, so another site cannot spend a visitor's budget or
// open a payment for them. No route reads a bearer: paying needs no
// account, and the store page never reads a staff token.
func storePaymentRoutes(p *handler.StorePayments) []storeRoute {
	const base = "/api/v1/store/track/{token}/payment"
	return []storeRoute{
		{pattern: "GET " + base, rule: ratelimit.StorePaymentReadByIP, suspended: true, handle: p.Get},
		{pattern: "POST " + base + "/pix", rule: ratelimit.StorePaymentByIP, origin: true, handle: p.Pix},
		{pattern: "POST " + base + "/card", rule: ratelimit.StorePaymentByIP, origin: true, handle: p.Card},
		{pattern: "POST " + base + "/check", rule: ratelimit.StorePaymentReadByIP, suspended: true, origin: true, handle: p.Check},
	}
}

// mountStore mounts the store page routes. The order in front of each one
// matters: the origin check first on a client write, so another site cannot
// spend a visitor's budget; the per-IP limit before anything is read; then
// the Host's store, which sets the store page scope and must run before the
// client bearer is read, which leaves that scope as it is (ADR 0033).
func mountStore(routes *routeTable, s *handler.Store, x storeExtras, opts RouterOptions) {
	for _, rt := range storeRoutes(s, x) {
		var mws []middleware.Middleware
		if rt.origin {
			mws = append(mws, opts.ClientGuard)
		}
		mws = append(mws, opts.RateLimits.ByIP(rt.rule))
		if rt.suspended {
			mws = append(mws, opts.Storefront.EvenSuspended())
		} else {
			mws = append(mws, opts.Storefront.Open())
		}
		if rt.bearer {
			mws = append(mws, opts.Authn.OptionalClient())
		}
		routes.handle(rt.pattern, []ratelimit.Rule{rt.rule}, rt.handle, mws...)
	}
	// The head fragment answers 200 with tags whatever the middleware says,
	// so its fallback wraps the limit and the store resolution.
	routes.handle("GET /api/v1/store/head", []ratelimit.Rule{ratelimit.StorePageByIP}, http.HandlerFunc(s.Head),
		handler.HeadFallback, opts.RateLimits.ByIP(ratelimit.StorePageByIP), opts.Storefront.Open())
}
