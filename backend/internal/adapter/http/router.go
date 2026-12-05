package http

import (
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Handlers are the handlers the router mounts. Each milestone adds its own.
// A nil group is not mounted.
type Handlers struct {
	Health     *handler.Health
	Auth       *handler.Auth
	Tenancy    *handler.Tenancy
	Catalog    *handler.Catalog
	Suppliers  *handler.Suppliers
	Workflows  *handler.Workflows
	Customers  *handler.Customers
	Orders     *handler.Orders
	Today      *handler.Today
	Finance    *handler.Finance
	Purchasing *handler.Purchasing
	Inventory  *handler.Inventory
	Production *handler.Production
	// ClientAuth and Me are the client accounts' sign-in and account (ADR
	// 0033).
	ClientAuth *handler.ClientAuth
	Me         *handler.Me
	// ClientOrders is Minhas encomendas, under /api/v1/me/orders.
	ClientOrders *handler.ClientOrders
	// Store is the public store page, its checkout and its tracking page,
	// under /api/v1/store (ADR 0033).
	Store *handler.Store
	// Portal is the page builder, under /api/v1/admin/portal, and the niche
	// words.
	Portal *handler.Portal
	// Audit is Atividade da loja and Membership is Minha conta's own
	// membership, both under /api/v1/admin (ADR 0034).
	Audit      *handler.Audit
	Membership *handler.Membership
	// Payments is the owner's Pagamento section and the order's Cobranças,
	// under /api/v1/admin (ADR 0039), and StorePayments the store page's
	// online payment, under /api/v1/store/track/{token}/payment. Both are nil
	// unless ASAAS_ENABLED is on, so their routes answer 404.
	Payments      *handler.Payments
	StorePayments *handler.StorePayments
	// AsaasWebhook is Asaas's webhook, POST /api/v1/webhooks/asaas/{accountRef}
	// (ADR 0039 section 5); nil unless ASAAS_ENABLED is on.
	AsaasWebhook *handler.AsaasWebhook
	// Shipping is Configurações › Envio and the order's shipments, under
	// /api/v1/admin (ADR 0038). It is always set: with MELHOR_ENVIO_ENABLED
	// off, the Tabela de frete and typed codes still work, and the routes that
	// need Melhor Envio answer 404 by their use cases.
	Shipping *handler.Shipping
	// MelhorEnvioCallback is the OAuth callback and MelhorEnvioWebhook the
	// tracking events' webhook (ADR 0038). Both are nil unless
	// MELHOR_ENVIO_ENABLED is on, so their routes answer 404.
	MelhorEnvioCallback *handler.MelhorEnvioCallback
	MelhorEnvioWebhook  *handler.MelhorEnvioWebhook
	// Ads is Configurações › Anúncios under /api/v1/admin/ads and
	// MetaCallback the Meta login's callback (ADR 0043). Both are nil unless
	// META_ENABLED is on: the admin routes then answer 404 behind authn, and
	// the callback is not registered.
	Ads          *handler.Ads
	MetaCallback *handler.MetaCallback
	// Leads is "Interessados" under /api/v1/admin/leads, MetaWebhook Meta's
	// webhook and StorePrivacy the store page's privacy notice (ADR 0043,
	// phase 3). All nil unless META_ENABLED is on: the admin routes then
	// answer 404 behind authn but getLeadsToday, which answers no entry, and
	// the other two are not registered.
	Leads        *handler.Leads
	MetaWebhook  *handler.MetaWebhook
	StorePrivacy *handler.StorePrivacy
	// Campaigns is Campanhas de WhatsApp (ADR 0043, phase 5): the WhatsApp
	// account, the templates, the campaigns and the aceites under the
	// customer and the Interessado. Nil unless campaigns are served
	// (META_ENABLED and META_WHATSAPP_CONFIG_ID): every route then answers
	// 404 behind authn and the suspended-store check.
	Campaigns *handler.Campaigns
	// Billing is Configurações › Plano (ADR 0049 section 13): GET
	// /api/v1/admin/plan and the routes under /api/v1/admin/billing.
	// BillingWebhook is the parent account's webhook. Both are nil unless
	// BILLING_ENABLED is on: the admin routes then answer 404 behind authn
	// and the store checks, and the webhook is not registered.
	Billing        *handler.Billing
	BillingWebhook *handler.BillingWebhook
}

// hasAdmin reports whether any group of /api/v1/admin routes is set.
func (h Handlers) hasAdmin() bool {
	return h.Portal != nil || h.Tenancy != nil || h.Catalog != nil || h.Suppliers != nil || h.Workflows != nil ||
		h.Customers != nil || h.Orders != nil || h.Today != nil || h.Finance != nil || h.Purchasing != nil ||
		h.Inventory != nil || h.Production != nil || h.Audit != nil || h.Membership != nil || h.Payments != nil || h.Shipping != nil ||
		h.Ads != nil || h.Leads != nil || h.Campaigns != nil || h.Billing != nil
}

// gatesPlans reports whether any group the plan gates is served (ADR 0049
// section 9): only then does the router need the plan.
func (h Handlers) gatesPlans() bool { return h.Ads != nil || h.Leads != nil || h.Campaigns != nil }

// RouterOptions configure the middleware stack.
type RouterOptions struct {
	HSTS bool
	// AuthGuard is the cross-origin check of /auth/* (middleware.CrossOrigin,
	// built in main because it validates the admin origin). Required when
	// Handlers.Auth is set.
	AuthGuard middleware.Middleware
	// RateLimits applies the per-IP rules (ADR 0021) and the ceilings on
	// every route (ADR 0034). Always required: even the health routes have
	// a rule.
	RateLimits *middleware.RateLimits
	// Authn checks the access token on /api/v1/admin/*. Required when any
	// admin handler group is set.
	Authn *middleware.Authn
	// Stores refuses a suspended store (ADR 0022) and an unpaid one (ADR
	// 0049 section 8) on every tenant-scoped admin route, but lets the Dono
	// of an unpaid store through on the routes that work while unpaid
	// (worksWhileUnpaid). Required when any admin handler group is set.
	Stores middleware.StoreChecker
	// ClientGuard is the origin check of /auth/client/* and the client
	// writes (middleware.CrossOriginSelf), and ContaGuard the one of the
	// Google routes, served on conta.{base} only (middleware.CrossOriginConta).
	// ClientGuard is required with Handlers.ClientAuth or Handlers.Me, and
	// ContaGuard when ClientAuth serves Google.
	ClientGuard middleware.Middleware
	ContaGuard  middleware.Middleware
	// Storefront resolves the store of a store page Host. Required with
	// Handlers.Store, with Authn and ClientGuard.
	Storefront *middleware.Storefront
	// Plans answers whether a store's plan includes Anúncios, Interessados
	// and Campanhas (ADR 0049 section 9): middleware.PlanFeature asks it on
	// their routes, after the store check. Required when any of those groups
	// is served.
	Plans middleware.PlanFeatures
}

// NewRouter returns the API handler: every route, wrapped in the middleware
// stack. Order matters: the request ID is set first so every log line has it,
// and Logging wraps Recover so a recovered panic is logged as a 500. It
// returns an error when the rate limits are missing, since every route has a
// rule (ADR 0034), and for a handler group without the guards it needs
// (see checkOptions), which would mount routes that fail every request or
// serve without a check.
func NewRouter(log *slog.Logger, h Handlers, opts RouterOptions) (http.Handler, error) {
	router, _, err := buildRouter(log, h, opts)
	return router, err
}

// route is one registered pattern and the rules that limit it, as the
// recording builder saw them. The rules a route lists are what its
// middleware is meant to apply; TestRouter_EveryRouteHasARule proves each
// one with a limiter that refuses it.
type route struct {
	pattern string
	rules   []ratelimit.Rule
}

// routeTable is the one place a route is registered (ADR 0034). It owns the
// mux, which nothing else can reach, so no route is mounted around it, and
// it records every pattern with its rules.
type routeTable struct {
	mux      *http.ServeMux
	recorded []route
}

// handle registers h under pattern behind mws, the first of them the
// outermost, and records rules as the pattern's limits. A route with no rules
// is a deliberate exemption: the two logouts, which must always work.
func (t *routeTable) handle(pattern string, rules []ratelimit.Rule, h http.Handler, mws ...middleware.Middleware) {
	t.recorded = append(t.recorded, route{pattern: pattern, rules: rules})
	t.mux.Handle(pattern, middleware.Chain(h, mws...))
}

// principalRule is the rule of the principal's ceiling that applies to
// pattern: read for a GET, write for any other method (ADR 0034).
func principalRule(pattern string, read, write ratelimit.Rule) ratelimit.Rule {
	method, _, _ := strings.Cut(pattern, " ")
	if ratelimit.ReadMethod(method) {
		return read
	}
	return write
}

// checkOptions refuses handlers without what guards them, so the router
// never mounts a route that would fail every request or serve unmetered.
func checkOptions(h Handlers, opts RouterOptions) error {
	if opts.RateLimits == nil {
		return errors.New("router: every route needs the rate limits (ADR 0034)")
	}
	if h.Auth != nil && opts.AuthGuard == nil {
		return errors.New("router: the /auth routes need the cross-origin check")
	}
	if h.hasAdmin() && (opts.Authn == nil || opts.Stores == nil) {
		return errors.New("router: the admin routes need authn and the suspended-store check")
	}
	if h.gatesPlans() && opts.Plans == nil {
		return errors.New("router: the ads, leads and campaigns routes need the plan (ADR 0049 section 9)")
	}
	if err := checkClientOptions(h, opts); err != nil {
		return err
	}
	return checkStoreOptions(h, opts)
}

// buildRouter is NewRouter, and also returns the routes it registered.
func buildRouter(log *slog.Logger, h Handlers, opts RouterOptions) (http.Handler, []route, error) {
	if err := checkOptions(h, opts); err != nil {
		return nil, nil, err
	}
	routes := &routeTable{mux: http.NewServeMux()}

	routes.handle("GET /healthz", []ratelimit.Rule{ratelimit.HealthByIP}, http.HandlerFunc(h.Health.Live), opts.RateLimits.ByIP(ratelimit.HealthByIP))
	routes.handle("GET /readyz", []ratelimit.Rule{ratelimit.HealthByIP}, http.HandlerFunc(h.Health.Ready), opts.RateLimits.ByIP(ratelimit.HealthByIP))
	if h.Auth != nil {
		mountAuth(routes, h.Auth, opts)
	}
	if h.ClientAuth != nil {
		mountClientAuth(routes, h.ClientAuth, opts)
	}
	if h.Me != nil {
		mountMe(routes, h.Me, h.ClientOrders, opts)
	}
	if h.Store != nil {
		mountStore(routes, h.Store, storeExtras{payments: h.StorePayments, privacy: h.StorePrivacy}, opts)
	}
	if h.hasAdmin() {
		mountAdmin(routes, h, opts, storeChecks{
			active:      middleware.ActiveStore(opts.Stores, log),
			whileUnpaid: middleware.ActiveStoreWhileUnpaid(opts.Stores, log),
			plan: func(f billing.Feature) middleware.Middleware {
				return middleware.PlanFeature(opts.Plans, f, log)
			},
		})
	}
	if h.AsaasWebhook != nil {
		mountWebhook(routes, h.AsaasWebhook)
	}
	if h.MelhorEnvioWebhook != nil {
		mountMelhorEnvioWebhook(routes, h.MelhorEnvioWebhook)
	}
	if h.MelhorEnvioCallback != nil {
		mountMelhorEnvioCallback(routes, h.MelhorEnvioCallback, opts)
	}
	if h.MetaCallback != nil {
		mountMetaCallback(routes, h.MetaCallback, opts)
	}
	if h.MetaWebhook != nil {
		mountMetaWebhook(routes, h.MetaWebhook)
	}
	if h.BillingWebhook != nil {
		mountBillingWebhook(routes, h.BillingWebhook)
	}

	return middleware.Chain(withProblemFallback(routes.mux),
		middleware.RequestID,
		middleware.Logging(log),
		middleware.Recover(log),
		middleware.SecurityHeaders(opts.HSTS),
	), routes.recorded, nil
}

// webhookDeadline bounds one Asaas webhook call: two short statements, so a
// stuck database answers 500 and Asaas retries, well before its own timeout.
const webhookDeadline = 10 * time.Second

// mountWebhook mounts Asaas's webhook. It is public, with no session and no
// store host: the reference in its path names the store. Its two limits, per
// IP and per reference, are counted by the handler itself before it reads
// the body (ratelimit.WebhookByIP, ratelimit.WebhookByRef), so only the
// deadline is in front of it.
func mountWebhook(routes *routeTable, h *handler.AsaasWebhook) {
	routes.handle("POST /api/v1/webhooks/asaas/{accountRef}", []ratelimit.Rule{ratelimit.WebhookByIP, ratelimit.WebhookByRef}, h,
		middleware.Deadline(webhookDeadline))
}

// callbackDeadline bounds the Melhor Envio OAuth callback, which exchanges the
// code and reads the account: two calls to Melhor Envio, each with its own
// timeout, and one transaction that checks the user again.
const callbackDeadline = 30 * time.Second

// mountMelhorEnvioWebhook mounts Melhor Envio's webhook (ADR 0038). It is
// public, with no session and no store host. Its per-IP limit is counted by
// the handler itself before it reads the body (ratelimit.ShippingWebhookByIP),
// so only the deadline is in front of it.
func mountMelhorEnvioWebhook(routes *routeTable, h *handler.MelhorEnvioWebhook) {
	routes.handle("POST /api/v1/webhooks/melhor-envio", []ratelimit.Rule{ratelimit.ShippingWebhookByIP}, h,
		middleware.Deadline(webhookDeadline))
}

// mountMelhorEnvioCallback mounts the OAuth callback (ADR 0038, amendment A6):
// a public navigation on the admin's origin, trusting only its state and its
// cookie, limited per IP before anything is read.
func mountMelhorEnvioCallback(routes *routeTable, h *handler.MelhorEnvioCallback, opts RouterOptions) {
	routes.handle("GET /api/v1/shipping/melhor-envio/callback", []ratelimit.Rule{ratelimit.ShippingCallbackByIP}, h,
		middleware.Deadline(callbackDeadline), opts.RateLimits.ByIP(ratelimit.ShippingCallbackByIP))
}

// mountMetaCallback mounts the Meta login's callback (ADR 0043): a public
// navigation on the admin's origin, trusting only its state and its cookie,
// limited per IP before anything is read. It exchanges the code and reads
// the business: two calls to Meta, so the Melhor Envio callback's deadline.
func mountMetaCallback(routes *routeTable, h *handler.MetaCallback, opts RouterOptions) {
	routes.handle("GET /api/v1/ads/meta/callback", []ratelimit.Rule{ratelimit.MetaCallbackByIP}, h,
		middleware.Deadline(callbackDeadline), opts.RateLimits.ByIP(ratelimit.MetaCallbackByIP))
}

// mountMetaWebhook mounts Meta's webhook (ADR 0043, phase 3): Meta's check
// of the address and its deliveries. Public, with no session and no store
// host; its per-IP limit is counted by the handler itself before it reads
// the body (ratelimit.MetaWebhookByIP), so only the deadline is in front of
// it. It makes no call to Meta.
func mountMetaWebhook(routes *routeTable, h *handler.MetaWebhook) {
	rules := []ratelimit.Rule{ratelimit.MetaWebhookByIP}
	routes.handle("GET /api/v1/webhooks/meta", rules, http.HandlerFunc(h.Verify), middleware.Deadline(webhookDeadline))
	routes.handle("POST /api/v1/webhooks/meta", rules, http.HandlerFunc(h.Receive), middleware.Deadline(webhookDeadline))
}

// mountBillingWebhook mounts the parent account's webhook (ADR 0049 section
// 10). Public, with no session and no store host; its per-IP limit is
// counted by the handler itself before it reads the token or the body
// (ratelimit.BillingWebhookByIP), so only the deadline is in front of it.
func mountBillingWebhook(routes *routeTable, h *handler.BillingWebhook) {
	routes.handle("POST /api/v1/webhooks/asaas-billing", []ratelimit.Rule{ratelimit.BillingWebhookByIP}, h,
		middleware.Deadline(webhookDeadline))
}

// authRoute is one /auth operation and the per-IP rule in front of it, if
// any.
type authRoute struct {
	pattern string
	rule    *ratelimit.Rule
	handle  http.HandlerFunc
}

// authRoutes are the nine /auth operations of the contract. Switching has
// its own per-IP rule, since it has no bearer to key on; logout has no limit,
// because it must always work (ADRs 0021 and 0034).
func authRoutes(a *handler.Auth) []authRoute {
	return []authRoute{
		{"POST /auth/signup", &ratelimit.SignUpByIP, a.SignUp},
		{"POST /auth/login", &ratelimit.LogInByIP, a.LogIn},
		{"POST /auth/refresh", &ratelimit.RefreshByIP, a.Refresh},
		{"POST /auth/switch-tenant", &ratelimit.SwitchTenantByIP, a.SwitchTenant},
		{"POST /auth/logout", nil, a.LogOut},
		{"POST /auth/password-reset", &ratelimit.PasswordResetByIP, a.RequestPasswordReset},
		{"POST /auth/password-reset/confirm", &ratelimit.PasswordResetConfirmByIP, a.ConfirmPasswordReset},
		{"POST /auth/invitations/preview", &ratelimit.InvitationPreviewByIP, a.PreviewInvitation},
		{"POST /auth/invitations/accept", &ratelimit.InvitationAcceptByIP, a.AcceptInvitation},
	}
}

// mountAuth mounts each /auth operation on its own method and path, so a
// wrong method answers 405 before any check runs. The order in front of each
// one matters: the cross-origin check first, so a cross-site page cannot
// spend its visitors' rate-limit budgets; then the deadline; then the
// per-IP limit, before the body is read (ADRs 0010, 0019 and 0021).
func mountAuth(routes *routeTable, a *handler.Auth, opts RouterOptions) {
	mountAuthRoutes(routes, authRoutes(a), opts, opts.AuthGuard)
}

// mountAuthRoutes mounts routes behind guard, the deadline and each one's
// per-IP rule, in that order.
func mountAuthRoutes(routes *routeTable, list []authRoute, opts RouterOptions, guard middleware.Middleware) {
	for _, rt := range list {
		mws := []middleware.Middleware{guard, middleware.Deadline(middleware.AuthDeadline)}
		var rules []ratelimit.Rule
		if rt.rule != nil {
			rules = []ratelimit.Rule{*rt.rule}
			mws = append(mws, opts.RateLimits.ByIP(*rt.rule))
		}
		routes.handle(rt.pattern, rules, rt.handle, mws...)
	}
}

// checkClientOptions refuses client handlers without what guards them:
// routes that would answer every call, or none.
func checkClientOptions(h Handlers, opts RouterOptions) error {
	if h.ClientAuth != nil && opts.ClientGuard == nil {
		return errors.New("router: the /auth/client routes need the client origin check")
	}
	if h.ClientAuth != nil && h.ClientAuth.GoogleEnabled() && opts.ContaGuard == nil {
		return errors.New("router: the Google routes need the conta origin check")
	}
	if h.Me != nil && (opts.ClientGuard == nil || opts.Authn == nil) {
		return errors.New("router: the /api/v1/me routes need the client origin check and authn")
	}
	return nil
}

// clientAuthRoutes are the /auth/client operations of the contract and the
// per-IP rule in front of each (ADRs 0021 and 0033). Logout has no limit:
// it must always work. The Google pair is served only when Google sign-in
// is configured; a local stack without it answers them 404.
func clientAuthRoutes(c *handler.ClientAuth) (self, conta []authRoute) {
	self = []authRoute{
		{"POST /auth/client/email-code", &ratelimit.ClientEmailCodeByIP, c.RequestEmailCode},
		{"POST /auth/client/email-code/verify", &ratelimit.ClientEmailCodeVerifyByIP, c.VerifyEmailCode},
		{"POST /auth/client/refresh", &ratelimit.ClientRefreshByIP, c.Refresh},
		{"POST /auth/client/logout", nil, c.LogOut},
	}
	if c.GoogleEnabled() {
		conta = []authRoute{
			{"POST /auth/client/google/nonce", &ratelimit.ClientGoogleNonceByIP, c.GoogleNonce},
			{"POST /auth/client/google", &ratelimit.ClientGoogleByIP, c.LoginWithGoogle},
		}
	}
	return self, conta
}

// mountClientAuth mounts each /auth/client operation as mountAuth mounts
// the staff ones: the origin check first, so another site or store cannot
// spend a visitor's budgets; then the deadline; then the per-IP limit,
// before the body is read.
func mountClientAuth(routes *routeTable, c *handler.ClientAuth, opts RouterOptions) {
	self, conta := clientAuthRoutes(c)
	mountAuthRoutes(routes, self, opts, opts.ClientGuard)
	mountAuthRoutes(routes, conta, opts, opts.ContaGuard)
}

// mountMe mounts the client account behind the client audience: a staff
// token, or none, is 401. The order in front of each route (ADR 0034):
//  1. on a write, the origin check, so another site cannot spend a client's
//     budget or refuse them;
//  2. the api-ip rule around authn, which counts only a refused token;
//  3. the client account's me-read or me-write ceiling, after authn.
//
// The store page middleware never runs here, so the scope is the account's
// alone (authz.RequireClient). Minhas encomendas, its two reads, goes behind
// the same checks.
func mountMe(routes *routeTable, m *handler.Me, orders *handler.ClientOrders, opts RouterOptions) {
	mine := func(pattern string, h http.HandlerFunc) {
		method, _, _ := strings.Cut(pattern, " ")
		rule := principalRule(pattern, ratelimit.MeReadByClient, ratelimit.MeWriteByClient)
		var mws []middleware.Middleware
		if !ratelimit.ReadMethod(method) {
			mws = append(mws, opts.ClientGuard)
		}
		mws = append(mws,
			opts.RateLimits.ByIPOnRefusal(ratelimit.APIByIP, opts.Authn.RequireClient()),
			opts.RateLimits.ByPrincipal(ratelimit.MeReadByClient, ratelimit.MeWriteByClient))
		routes.handle(pattern, []ratelimit.Rule{ratelimit.APIByIP, rule}, h, mws...)
	}
	mine("GET /api/v1/me", m.Profile)
	mine("PUT /api/v1/me", m.Rename)
	mine("DELETE /api/v1/me", m.DeleteAccount)
	if orders != nil {
		mine("GET /api/v1/me/orders", orders.List)
		mine("GET /api/v1/me/orders/{orderId}", orders.Get)
	}
}

// adminRoutes are every /api/v1/admin operation of every handler group. A
// new group adds its routes here, never through a mount of its own, so each
// one gets authn and the suspended-store check (ADR 0022).
func adminRoutes(h Handlers) map[string]http.HandlerFunc {
	routes := map[string]http.HandlerFunc{}
	if h.Tenancy != nil {
		maps.Copy(routes, tenancyRoutes(h.Tenancy))
	}
	if h.Catalog != nil {
		maps.Copy(routes, catalogRoutes(h.Catalog))
	}
	if h.Suppliers != nil {
		maps.Copy(routes, supplierRoutes(h.Suppliers))
	}
	if h.Workflows != nil {
		routes["GET /api/v1/admin/status-workflows"] = h.Workflows.List
	}
	if h.Customers != nil {
		maps.Copy(routes, customerRoutes(h.Customers))
	}
	if h.Orders != nil {
		maps.Copy(routes, orderRoutes(h.Orders))
	}
	if h.Today != nil {
		routes["GET /api/v1/admin/today"] = h.Today.Get
	}
	if h.Finance != nil {
		routes["GET /api/v1/admin/finance/summary"] = h.Finance.Summary
	}
	if h.Purchasing != nil {
		maps.Copy(routes, purchasingRoutes(h.Purchasing))
	}
	if h.Inventory != nil {
		maps.Copy(routes, inventoryRoutes(h.Inventory))
	}
	if h.Production != nil {
		maps.Copy(routes, productionRoutes(h.Production))
	}
	if h.Portal != nil {
		maps.Copy(routes, portalRoutes(h.Portal))
	}
	if h.Audit != nil {
		routes["GET /api/v1/admin/audit"] = h.Audit.List
	}
	if h.Membership != nil {
		routes["GET /api/v1/admin/membership"] = h.Membership.Get
		routes["PUT /api/v1/admin/membership/notifications"] = h.Membership.SetNotifications
	}
	if h.Shipping != nil {
		maps.Copy(routes, shippingRoutes(h.Shipping))
	}
	maps.Copy(routes, switchedRoutes(h))
	return routes
}

// switchedRoutes are the admin routes of the groups a setting switches on
// (ASAAS_ENABLED, META_ENABLED): their own routes when on, and the same
// patterns answering 404 behind authn when off.
func switchedRoutes(h Handlers) map[string]http.HandlerFunc {
	routes := paymentsOff()
	if h.Payments != nil {
		routes = paymentRoutes(h.Payments)
	}
	ads := adsOff()
	if h.Ads != nil {
		ads = adsRoutes(h.Ads)
	}
	leads := leadsOff()
	if h.Leads != nil {
		leads = leadsRoutes(h.Leads)
	}
	campaigns := campaignsOff()
	if h.Campaigns != nil {
		campaigns = campaignsRoutes(h.Campaigns)
	}
	billingGroup := billingOff()
	if h.Billing != nil {
		billingGroup = billingRoutes(h.Billing)
	}
	maps.Copy(routes, ads)
	maps.Copy(routes, leads)
	maps.Copy(routes, campaigns)
	maps.Copy(routes, billingGroup)
	return routes
}

// billingRoutes are Configurações › Plano (ADR 0049 section 13), served
// with BILLING_ENABLED on: the plan every role reads, and the Dono's
// billing. Staff data only: none is mounted on the store page, tracking or
// client area routes, so a client never learns of the store's bill.
func billingRoutes(b *handler.Billing) map[string]http.HandlerFunc {
	const (
		base    = "/api/v1/admin/billing"
		invoice = base + "/invoices/{invoiceId}"
	)
	return map[string]http.HandlerFunc{
		"GET /api/v1/admin/plan":                b.Plan,
		"GET " + base:                           b.Get,
		"PUT " + base + "/details":              b.SetDetails,
		"POST " + base + "/plan-change/preview": b.PreviewChange,
		"PUT " + base + "/plan":                 b.ChangePlan,
		"DELETE " + base + "/plan-change":       b.CancelChange,
		"POST " + base + "/cancel":              b.RequestCancel,
		"DELETE " + base + "/cancel":            b.WithdrawCancel,
		"GET " + base + "/invoices":             b.ListInvoices,
		"GET " + invoice + "/installments":      b.InstallmentLines,
		"POST " + invoice + "/pay":              b.Pay,
	}
}

// billingOff mounts every billing route with the router's 404 while
// BILLING_ENABLED is off (C16), behind authn and the store checks like
// every admin route. The web reads the 404 of GET /api/v1/admin/plan as
// "everything included".
func billingOff() map[string]http.HandlerFunc {
	// The zero handler only lends its route patterns; none of its methods runs.
	off := billingRoutes(&handler.Billing{})
	for pattern := range off {
		off[pattern] = notFound
	}
	return off
}

// planExempt are the routes of the plan-gated groups that work whatever
// the plan (ADR 0049 section 9): Hoje's count of Interessados, which
// answers no entry; a lead's "Apagar dados" and the aceites (LGPD: an
// erasure or a "Parar de enviar" never waits for the store to pay; marking
// an aceite is gated by its use case); and disconnecting Meta or the
// WhatsApp, so a store that lost the feature can still take its business
// and its number back.
var planExempt = []string{
	"GET /api/v1/admin/leads/today",
	"POST /api/v1/admin/leads/{leadId}/anonymize",
	"DELETE /api/v1/admin/ads/meta/connection",
	"DELETE /api/v1/admin/campaigns/whatsapp/account",
	"GET /api/v1/admin/customers/{customerId}/whatsapp-news",
	"PUT /api/v1/admin/customers/{customerId}/whatsapp-news",
	"GET /api/v1/admin/leads/{leadId}/whatsapp-news",
	"PUT /api/v1/admin/leads/{leadId}/whatsapp-news",
}

// planGates are the admin routes middleware.PlanFeature guards, with the
// feature each needs: every route of the ads, leads and campaigns groups
// that are served, but planExempt. A group not served answers 404 and needs
// no plan.
func planGates(h Handlers) map[string]billing.Feature {
	gates := map[string]billing.Feature{}
	add := func(routes map[string]http.HandlerFunc, f billing.Feature) {
		for pattern := range routes {
			gates[pattern] = f
		}
	}
	if h.Ads != nil {
		add(adsRoutes(h.Ads), billing.FeatureAds)
	}
	if h.Leads != nil {
		add(leadsRoutes(h.Leads), billing.FeatureLeads)
	}
	if h.Campaigns != nil {
		add(campaignsRoutes(h.Campaigns), billing.FeatureCampaigns)
	}
	for _, pattern := range planExempt {
		delete(gates, pattern)
	}
	return gates
}

// campaignsRoutes are Campanhas de WhatsApp (ADR 0043, phase 5), served
// while campaigns are. The templates live under message-templates, not under
// campaigns, where /campaigns/{id}/send would be ambiguous. Staff data only:
// none is mounted on the store page, tracking or client area routes (rule
// 7).
func campaignsRoutes(c *handler.Campaigns) map[string]http.HandlerFunc {
	const (
		wa       = "/api/v1/admin/campaigns/whatsapp"
		tpl      = "/api/v1/admin/message-templates"
		base     = "/api/v1/admin/campaigns"
		campaign = base + "/{campaignId}"
		customer = "/api/v1/admin/customers/{customerId}/whatsapp-news"
		lead     = "/api/v1/admin/leads/{leadId}/whatsapp-news"
	)
	return map[string]http.HandlerFunc{
		"POST " + wa + "/signup":          c.StartSignup,
		"GET " + wa + "/account":          c.GetAccount,
		"POST " + wa + "/account":         c.CompleteSignup,
		"DELETE " + wa + "/account":       c.Disconnect,
		"GET " + tpl:                      c.ListTemplates,
		"POST " + tpl:                     c.CreateTemplate,
		"DELETE " + tpl + "/{templateId}": c.DeleteTemplate,
		"GET " + base:                     c.ListCampaigns,
		"POST " + base:                    c.CreateCampaign,
		"POST " + base + "/audience":      c.PreviewAudience,
		"GET " + campaign:                 c.GetCampaign,
		"PUT " + campaign:                 c.UpdateCampaign,
		"DELETE " + campaign:              c.DeleteCampaign,
		"POST " + campaign + "/send":      c.SendCampaign,
		"POST " + campaign + "/cancel":    c.CancelCampaign,
		"GET " + customer:                 c.GetCustomerNews,
		"PUT " + customer:                 c.SetCustomerNews,
		"GET " + lead:                     c.GetLeadNews,
		"PUT " + lead:                     c.SetLeadNews,
	}
}

// campaignsOff mounts every campaigns route with the router's 404 while
// campaigns are not served, behind authn and the suspended-store check like
// every admin route.
func campaignsOff() map[string]http.HandlerFunc {
	// The zero handler only lends its route patterns; none of its methods runs.
	off := campaignsRoutes(&handler.Campaigns{})
	for pattern := range off {
		off[pattern] = notFound
	}
	return off
}

// adminIPRules are the admin routes with a per-IP rule of their own, counted
// on every request before authn: "Conectar o WhatsApp" starts and finishes a
// signup a person makes once, as the Meta login's callback (ADR 0043, phase
// 5).
var adminIPRules = map[string]ratelimit.Rule{
	"POST /api/v1/admin/campaigns/whatsapp/signup":  ratelimit.WhatsAppSignupByIP,
	"POST /api/v1/admin/campaigns/whatsapp/account": ratelimit.WhatsAppSignupByIP,
}

// adminUserRules are the admin routes with a per-user rule of their own,
// counted after authn and the store checks: "Pagar" on an invoice, which
// may create a payment at Asaas (ADR 0049 section 6).
var adminUserRules = map[string]ratelimit.Rule{
	"POST /api/v1/admin/billing/invoices/{invoiceId}/pay": ratelimit.BillingPayByUser,
}

// leadsRoutes are "Interessados" (ADR 0043, phase 3), served with
// META_ENABLED on. Staff data only: none is mounted on the store page,
// tracking or client area routes (rule 7).
func leadsRoutes(l *handler.Leads) map[string]http.HandlerFunc {
	const (
		base = "/api/v1/admin/leads"
		lead = base + "/{leadId}"
	)
	return map[string]http.HandlerFunc{
		"GET " + base:                 l.List,
		"POST " + base:                l.Create,
		"GET " + base + "/today":      l.Today,
		"GET " + lead:                 l.Get,
		"PUT " + lead:                 l.Update,
		"POST " + lead + "/status":    l.Move,
		"POST " + lead + "/notes":     l.AddNote,
		"POST " + lead + "/anonymize": l.Anonymize,
	}
}

// leadsOff mounts every Interessados route with the router's 404 while
// META_ENABLED is off, behind authn and the suspended-store check, but
// Hoje's count, which answers no entry so Hoje can always ask
// (getLeadsToday).
func leadsOff() map[string]http.HandlerFunc {
	// The zero handler only lends its route patterns; none of its methods runs.
	off := leadsRoutes(&handler.Leads{})
	for pattern := range off {
		off[pattern] = notFound
	}
	off["GET /api/v1/admin/leads/today"] = handler.NoLeadsToday
	return off
}

// adsRoutes are the ads operations of the contract served under
// /api/v1/admin with META_ENABLED on (ADR 0043): Configurações › Anúncios
// and Anúncios itself. Staff data only: none is mounted on the store page,
// tracking or client area routes (rule 7).
func adsRoutes(a *handler.Ads) map[string]http.HandlerFunc {
	const (
		base = "/api/v1/admin/ads"
		meta = base + "/meta"
		ad   = base + "/{adId}"
	)
	return map[string]http.HandlerFunc{
		"POST " + meta + "/connect":       a.StartConnection,
		"GET " + meta + "/connection":     a.GetConnection,
		"PUT " + meta + "/connection":     a.ChooseAssets,
		"DELETE " + meta + "/connection":  a.Disconnect,
		"GET " + meta + "/assets":         a.ListAssets,
		"GET " + meta + "/minimum-budget": a.MinimumBudget,
		"GET " + meta + "/cities":         a.Cities,
		"GET " + base:                     a.ListAds,
		"POST " + base:                    a.CreateAd,
		"GET " + ad:                       a.GetAd,
		"POST " + ad + "/discard":         a.DiscardAd,
		"POST " + ad + "/submit":          a.SubmitAd,
		"POST " + ad + "/pause":           a.PauseAd,
		"POST " + ad + "/resume":          a.ResumeAd,
		"POST " + ad + "/end":             a.EndAd,
		"PUT " + ad + "/budget":           a.ChangeAdBudget,
		"GET " + base + "/settings":       a.GetSettings,
		"PUT " + base + "/settings":       a.SaveSettings,
	}
}

// adsOff mounts every admin ads route with the router's 404 while
// META_ENABLED is off, behind authn and the suspended-store check like
// every admin route, as paymentsOff does (ADR 0043).
func adsOff() map[string]http.HandlerFunc {
	// The zero handler only lends its route patterns; none of its methods runs.
	off := adsRoutes(&handler.Ads{})
	for pattern := range off {
		off[pattern] = notFound
	}
	return off
}

// shippingRoutes are the shipping operations of the contract that the
// shipping handlers serve (ADR 0038): Configurações › Envio and its
// "Remuneração por postagem" (ADR 0040), the Melhor Envio
// connection and the order's shipments. The frete calculator, the typed code,
// the label purchase and the shipment's message are the order handlers', and
// the supplier's code the purchasing handlers'.
func shippingRoutes(s *handler.Shipping) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/shipping"
	const shipments = "/api/v1/admin/orders/{orderId}/shipments"
	return map[string]http.HandlerFunc{
		"GET " + base + "/settings":                   s.GetSettings,
		"PUT " + base + "/settings":                   s.SaveSettings,
		"PUT " + base + "/rules":                      s.SaveRules,
		"GET " + base + "/posting-fee":                s.GetPostingFee,
		"PUT " + base + "/posting-fee":                s.SavePostingFee,
		"GET " + base + "/connection":                 s.GetConnection,
		"POST " + base + "/melhor-envio/connect":      s.StartConnection,
		"DELETE " + base + "/melhor-envio/connection": s.Disconnect,
		"GET " + shipments:                            s.ListShipments,
		"DELETE " + shipments + "/{shipmentId}":       s.RemoveShipment,
		"POST " + shipments + "/{shipmentId}/print":   s.PrintLabel,
		"POST " + shipments + "/{shipmentId}/cancel":  s.CancelLabel,
	}
}

// paymentsOff mounts every admin payment route of the contract with the
// router's 404 while ASAAS_ENABLED is off. The routes stay behind authn and
// the suspended-store check like every admin route, so a caller learns that
// payments are off only after proving who it is: no token is 401 and a
// suspended store 403 (ADR 0022, ADR 0039 section 12).
func paymentsOff() map[string]http.HandlerFunc {
	// The zero handler only lends its route patterns; none of its methods runs.
	off := paymentRoutes(&handler.Payments{})
	for pattern := range off {
		off[pattern] = notFound
	}
	return off
}

// paymentRoutes are the online payment operations of the contract, served
// only with ASAAS_ENABLED on (ADR 0039 section 12): the owner's Pagamento
// section and the order's Cobranças.
func paymentRoutes(p *handler.Payments) map[string]http.HandlerFunc {
	const account = "/api/v1/admin/payments/account"
	const charges = "/api/v1/admin/orders/{orderId}/charges"
	return map[string]http.HandlerFunc{
		"GET " + account:                                p.GetAccount,
		"POST " + account:                               p.OpenAccount,
		"DELETE " + account:                             p.UnlinkAccount,
		"POST " + account + "/refresh":                  p.RefreshAccount,
		"PUT " + account + "/anticipation":              p.SetAnticipation,
		"PUT " + account + "/installment-cost":          p.SetInstallmentCost,
		"PUT " + account + "/anticipation-payer":        p.SetAnticipationPayer,
		"POST " + account + "/terms":                    p.AcceptTerms,
		"GET /api/v1/admin/payments/fees":               p.Fees,
		"GET /api/v1/admin/payments/attention":          p.Attention,
		"GET " + charges:                                p.ListCharges,
		"POST " + charges:                               p.CreateCharge,
		"POST " + charges + "/{chargeId}/cancel":        p.CancelCharge,
		"POST " + charges + "/{chargeId}/tracking-link": p.SendChargeLink,
		"POST " + charges + "/{chargeId}/refund":        p.RefundCharge,
	}
}

// portalRoutes are the twelve page builder operations of the contract and
// the niche words (ADR 0033).
func portalRoutes(p *handler.Portal) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/portal"
	return map[string]http.HandlerFunc{
		"GET " + base:                     p.Get,
		"GET " + base + "/templates":      p.Templates,
		"PUT " + base + "/template":       p.UseTemplate,
		"PUT " + base + "/look":           p.SaveLook,
		"PUT " + base + "/sections":       p.SaveSections,
		"PUT " + base + "/info":           p.SaveInfo,
		"POST " + base + "/photo-uploads": p.RequestPhotoUpload,
		"PUT " + base + "/photos/{slot}":  p.SetPhoto,
		"POST " + base + "/publish":       p.Publish,
		"POST " + base + "/unpublish":     p.Unpublish,
		"GET " + base + "/preview":        p.Preview,
		"GET /api/v1/admin/store-words":   p.Words,
	}
}

func tenancyRoutes(t *handler.Tenancy) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"POST /api/v1/admin/tenants":                      t.CreateTenant,
		"GET /api/v1/admin/settings":                      t.Settings,
		"PUT /api/v1/admin/settings":                      t.UpdateSettings,
		"PUT /api/v1/admin/settings/status-workflow":      t.ChooseWorkflow,
		"GET /api/v1/admin/members":                       t.Members,
		"DELETE /api/v1/admin/members/{userId}":           t.RemoveMember,
		"PUT /api/v1/admin/members/{userId}/role":         t.ChangeRole,
		"GET /api/v1/admin/invitations":                   t.Invitations,
		"POST /api/v1/admin/invitations":                  t.InviteMember,
		"DELETE /api/v1/admin/invitations/{invitationId}": t.RevokeInvitation,
	}
}

// catalogRoutes are the 29 catalog operations of the contract.
func catalogRoutes(c *handler.Catalog) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/catalog"
	return map[string]http.HandlerFunc{
		"GET " + base + "/categories":                         c.ListCategories,
		"POST " + base + "/categories":                        c.CreateCategory,
		"PATCH " + base + "/categories/{categoryId}":          c.UpdateCategory,
		"DELETE " + base + "/categories/{categoryId}":         c.DeleteCategory,
		"GET " + base + "/attributes":                         c.ListAttributes,
		"POST " + base + "/attributes":                        c.CreateAttribute,
		"PUT " + base + "/attributes/{attributeId}":           c.ReplaceAttribute,
		"DELETE " + base + "/attributes/{attributeId}":        c.DeleteAttribute,
		"GET " + base + "/items":                              c.ListItems,
		"POST " + base + "/items":                             c.CreateItem,
		"GET " + base + "/items/{itemId}":                     c.GetItem,
		"PUT " + base + "/items/{itemId}":                     c.ReplaceItem,
		"PUT " + base + "/items/{itemId}/published":           c.SetItemPublished,
		"POST " + base + "/items/{itemId}/archive":            c.ArchiveItem,
		"POST " + base + "/items/{itemId}/restore":            c.RestoreItem,
		"POST " + base + "/items/{itemId}/photos":             c.ConfirmItemPhoto,
		"PUT " + base + "/items/{itemId}/photos/order":        c.OrderItemPhotos,
		"DELETE " + base + "/items/{itemId}/photos/{photoId}": c.DeleteItemPhoto,
		"GET " + base + "/kits":                               c.ListKits,
		"POST " + base + "/kits":                              c.CreateKit,
		"GET " + base + "/kits/{kitId}":                       c.GetKit,
		"PUT " + base + "/kits/{kitId}":                       c.ReplaceKit,
		"PUT " + base + "/kits/{kitId}/published":             c.SetKitPublished,
		"POST " + base + "/kits/{kitId}/archive":              c.ArchiveKit,
		"POST " + base + "/kits/{kitId}/restore":              c.RestoreKit,
		"POST " + base + "/kits/{kitId}/photos":               c.ConfirmKitPhoto,
		"PUT " + base + "/kits/{kitId}/photos/order":          c.OrderKitPhotos,
		"DELETE " + base + "/kits/{kitId}/photos/{photoId}":   c.DeleteKitPhoto,
		"POST " + base + "/photo-uploads":                     c.RequestPhotoUpload,
	}
}

// supplierRoutes are the five supplier operations of the contract.
func supplierRoutes(s *handler.Suppliers) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/v1/admin/suppliers":                    s.List,
		"POST /api/v1/admin/suppliers":                   s.Create,
		"GET /api/v1/admin/suppliers/{supplierId}":       s.Get,
		"PUT /api/v1/admin/suppliers/{supplierId}":       s.Replace,
		"GET /api/v1/admin/suppliers/{supplierId}/items": s.Items,
	}
}

// purchasingRoutes are the nineteen purchasing operations of the contract.
// POST /supplier-orders/preview is its own path: the mux prefers the
// literal word to /supplier-orders/{supplierOrderId}, and an id is never a
// word, as with /orders/quote.
func purchasingRoutes(p *handler.Purchasing) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/purchasing"
	return map[string]http.HandlerFunc{
		"GET " + base + "/to-buy":                                          p.ToBuy,
		"POST " + base + "/restock-lines":                                  p.AddRestockLine,
		"DELETE " + base + "/restock-lines/{lineId}":                       p.RemoveRestockLine,
		"POST " + base + "/supplier-orders/preview":                        p.PreviewSupplierOrder,
		"GET " + base + "/supplier-orders":                                 p.ListSupplierOrders,
		"POST " + base + "/supplier-orders":                                p.SendSupplierOrder,
		"GET " + base + "/supplier-orders/{supplierOrderId}":               p.GetSupplierOrder,
		"PUT " + base + "/supplier-orders/{supplierOrderId}/promised-date": p.RecordPromisedDate,
		"POST " + base + "/supplier-orders/{supplierOrderId}/in-transit":   p.MarkInTransit,
		"PUT " + base + "/supplier-orders/{supplierOrderId}/tracking":      p.SetSupplierOrderTracking,
		"POST " + base + "/supplier-orders/{supplierOrderId}/undo":         p.UndoSupplierOrder,
		"PUT " + base + "/supplier-orders/{supplierOrderId}/paid-prices":   p.RecordPaidPrices,
		"GET " + base + "/to-receive":                                      p.ToReceive,
		"POST " + base + "/receipt-photo-uploads":                          p.RequestReceiptPhotoUpload,
		"POST " + base + "/receipts":                                       p.RecordReceipt,
		"GET " + base + "/notices":                                         p.ListNotices,
		"POST " + base + "/notices/{lineId}/resolve":                       p.ResolveNotice,
		"GET " + base + "/orders/{orderId}/lines":                          p.OrderPurchases,
		"GET " + base + "/today":                                           p.Today,
	}
}

// inventoryRoutes are the seven Estoque operations of the contract.
func inventoryRoutes(i *handler.Inventory) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/inventory"
	return map[string]http.HandlerFunc{
		"GET " + base + "/stock":                            i.ListStock,
		"GET " + base + "/stock/{stockItemId}/movements":    i.ListStockMovements,
		"POST " + base + "/entries":                         i.RecordStockEntry,
		"POST " + base + "/stock/{stockItemId}/adjustments": i.AdjustStock,
		"PUT " + base + "/stock/{stockItemId}/minimum":      i.SetStockMinimum,
		"POST " + base + "/counts":                          i.RecordStockCount,
		"GET " + base + "/today":                            i.Today,
	}
}

// productionRoutes are the thirteen Produção operations of the contract.
func productionRoutes(p *handler.Production) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/production"
	return map[string]http.HandlerFunc{
		"GET " + base + "/board":                              p.Board,
		"GET " + base + "/weeks":                              p.Weeks,
		"POST " + base + "/jobs/{orderItemId}/start":          p.Start,
		"POST " + base + "/jobs/{orderItemId}/next-stage":     p.Next,
		"POST " + base + "/jobs/{orderItemId}/previous-stage": p.Previous,
		"POST " + base + "/jobs/{orderItemId}/finish":         p.Finish,
		"PUT " + base + "/jobs/{orderItemId}/assignee":        p.Assign,
		"POST " + base + "/jobs/{orderItemId}/take":           p.Take,
		"POST " + base + "/jobs/{orderItemId}/drop":           p.Drop,
		"GET " + base + "/stages":                             p.Stages,
		"PUT " + base + "/stages":                             p.SetStages,
		"GET " + base + "/today":                              p.Today,
		"GET " + base + "/orders/{orderId}/jobs":              p.OrderJobs,
	}
}

// customerRoutes are the four customer operations of the contract.
func customerRoutes(c *handler.Customers) map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"GET /api/v1/admin/customers":              c.List,
		"POST /api/v1/admin/customers":             c.Create,
		"GET /api/v1/admin/customers/{customerId}": c.Get,
		"PUT /api/v1/admin/customers/{customerId}": c.Update,
	}
}

// orderRoutes are the twenty-one order operations of the contract. POST
// /orders/quote and /orders/shipping-quote are their own paths: the mux
// prefers the literal word to /orders/{orderId}, and an order id is never a
// word. The four of milestone 11 (ADR 0038) are the frete calculator, a typed
// tracking code, "Comprar etiqueta" and the shipment's wa.me message.
func orderRoutes(o *handler.Orders) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/orders"
	return map[string]http.HandlerFunc{
		"POST " + base + "/quote":                                     o.Quote,
		"POST " + base + "/shipping-quote":                            o.ShippingQuote,
		"POST " + base + "/{orderId}/shipments":                       o.AddTrackingCode,
		"POST " + base + "/{orderId}/shipments/label":                 o.BuyLabel,
		"POST " + base + "/{orderId}/shipments/{shipmentId}/whatsapp": o.SendShipmentMessage,
		"GET " + base:                                                    o.List,
		"POST " + base:                                                   o.Create,
		"GET " + base + "/{orderId}":                                     o.Get,
		"PUT " + base + "/{orderId}":                                     o.Change,
		"POST " + base + "/{orderId}/advance":                            o.Advance,
		"POST " + base + "/{orderId}/release":                            o.Release,
		"POST " + base + "/{orderId}/items/{itemId}/move":                o.MoveItem,
		"POST " + base + "/{orderId}/items/{itemId}/use-backup-supplier": o.UseBackupSupplier,
		"POST " + base + "/{orderId}/items/{itemId}/stock-defect":        o.RecordStockDefect,
		"POST " + base + "/{orderId}/payments":                           o.RecordPayment,
		"POST " + base + "/{orderId}/payments/{paymentId}/void":          o.VoidPayment,
		"PUT " + base + "/{orderId}/delivery-date":                       o.ChangeDeliveryDate,
		"POST " + base + "/{orderId}/tracking-link":                      o.SendTrackingLink,
		"POST " + base + "/{orderId}/unlink-client":                      o.UnlinkClient,
		"POST " + base + "/{orderId}/measurement/stop":                   o.StopMeasurement,
		"POST " + base + "/{orderId}/cancel":                             o.Cancel,
		"GET " + base + "/{orderId}/history":                             o.History,
	}
}

// worksInAStore reports whether an admin route acts in the selected store,
// so the suspended-store check runs on it. Creating a store works without
// one.
func worksInAStore(pattern string) bool { return pattern != "POST /api/v1/admin/tenants" }

// unpaidAccountRoutes are Minha conta's routes, which the Dono of an unpaid
// store still reaches (ADR 0049 section 8).
var unpaidAccountRoutes = map[string]bool{
	"GET /api/v1/admin/membership":               true,
	"PUT /api/v1/admin/membership/notifications": true,
}

// worksWhileUnpaid reports whether the Dono of an unpaid store may still
// call an admin route (ADR 0049 section 8): Configurações › Plano, that is
// exactly the routes billingRoutes mounts (GET /api/v1/admin/plan and the
// Dono's billing), and Minha conta. Every other admin route answers the
// Dono 403 tenant_unpaid too, and every route answers it to every other
// role. The session routes (/auth/login, /auth/refresh, /auth/switch-tenant,
// /auth/logout) are not admin routes and never pass the store check: an
// unpaid store stays selectable, so the Dono lands in it and can pay.
func worksWhileUnpaid(pattern string) bool {
	// The zero handler only lends its route patterns.
	if _, plan := billingRoutes(&handler.Billing{})[pattern]; plan {
		return true
	}
	return unpaidAccountRoutes[pattern]
}

// storeChecks are the store checks of the admin routes: the one every
// route gets, the one of the routes that work while unpaid, and the plan's,
// which runs after either on the routes planGates names.
type storeChecks struct {
	active, whileUnpaid middleware.Middleware
	plan                func(billing.Feature) middleware.Middleware
}

// forRoute returns the store check of pattern.
func (c storeChecks) forRoute(pattern string) middleware.Middleware {
	if worksWhileUnpaid(pattern) {
		return c.whileUnpaid
	}
	return c.active
}

// mountAdmin mounts every admin route behind authn for the backoffice
// audience: a client account's token is a 401 here, and so is none
// (docs/architecture.md section 5.1). The order in front of each route
// (ADR 0034):
//  1. the api-ip rule around authn, which counts only a refused token;
//  2. the staff user's admin-read or admin-write ceiling, after authn and
//     before the suspended-store check, so a suspended store's staff cannot
//     hammer the API for free;
//  3. the suspended-store check on every route that works in a store (ADR
//     0022), which also refuses an unpaid store except to its Dono on the
//     routes that work while unpaid (ADR 0049 section 8);
//  4. the plan's check on the routes of Anúncios, Interessados and
//     Campanhas (ADR 0049 section 9), after the store is known;
//  5. a route's own per-user rule, such as billing-pay.
//
// Bearer tokens are not sent by the browser on its own, so these routes
// need no cross-origin check.
func mountAdmin(routes *routeTable, h Handlers, opts RouterOptions, checks storeChecks) {
	staff := opts.Authn.Require(shared.AudienceBackoffice)
	gates := planGates(h)
	for pattern, h := range adminRoutes(h) {
		rule := principalRule(pattern, ratelimit.AdminReadByUser, ratelimit.AdminWriteByUser)
		mws := []middleware.Middleware{
			opts.RateLimits.ByIPOnRefusal(ratelimit.APIByIP, staff),
			opts.RateLimits.ByPrincipal(ratelimit.AdminReadByUser, ratelimit.AdminWriteByUser),
		}
		if worksInAStore(pattern) {
			mws = append(mws, checks.forRoute(pattern))
		}
		if f, gated := gates[pattern]; gated {
			mws = append(mws, checks.plan(f))
		}
		rules := []ratelimit.Rule{ratelimit.APIByIP, rule}
		if own, ok := adminIPRules[pattern]; ok {
			mws = append([]middleware.Middleware{opts.RateLimits.ByIP(own)}, mws...)
			rules = append(rules, own)
		}
		if own, ok := adminUserRules[pattern]; ok {
			mws = append(mws, opts.RateLimits.ByPrincipal(own, own))
			rules = append(rules, own)
		}
		routes.handle(pattern, rules, h, mws...)
	}
}

// routeMethods are the methods checked when a request matches no route, to
// tell "no such path" (404) from "path exists, wrong method" (405).
var routeMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete,
}

// withProblemFallback serves matched requests through mux and answers
// unmatched ones with problem+json instead of the mux's plain-text errors.
func withProblemFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}

		var allowed []string
		for _, m := range routeMethods {
			probe := r.Clone(r.Context())
			probe.Method = m
			if _, pattern := mux.Handler(probe); pattern != "" {
				allowed = append(allowed, m)
			}
		}
		if len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			respond.Write(w, respond.Problem{
				Status: http.StatusMethodNotAllowed, Code: respond.CodeMethodNotAllowed,
				Title: "Método não permitido", Instance: r.URL.Path,
			})
			return
		}
		notFound(w, r)
	})
}

// notFound answers the router's 404 problem for a path it does not serve.
func notFound(w http.ResponseWriter, r *http.Request) {
	respond.Write(w, respond.Problem{
		Status: http.StatusNotFound, Code: respond.CodeNotFound,
		Title: "Não encontrado", Instance: r.URL.Path,
	})
}
