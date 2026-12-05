// Command api is the Encomendo HTTP API and the composition root: the only
// place that knows every concrete type. It reads config, opens Postgres and
// Redis, builds the adapters and services, and serves until SIGINT/SIGTERM.
package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // the store's time zone is loaded by name; a slim image has no zone files, so a store's "today" never depends on the host

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	apihttp "github.com/bergsantana/encomendo/backend/internal/adapter/http"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/notify"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	"github.com/bergsantana/encomendo/backend/internal/adapter/storage"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appclientarea "github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	appstorefront "github.com/bergsantana/encomendo/backend/internal/app/storefront"
	appsupplier "github.com/bergsantana/encomendo/backend/internal/app/supplier"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/internal/platform/logger"
)

// readinessTimeout bounds each /readyz dependency check.
const readinessTimeout = 2 * time.Second

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	if err := apihttp.CheckTimeouts(cfg.HTTP); err != nil {
		return err
	}
	log := logger.New(os.Stdout, cfg.Log, "api")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := postgres.Open(ctx, cfg.Database, log)
	if err != nil {
		return err
	}
	defer closeAndLog(log, "postgres", db.Close)

	cache, err := redis.Open(cfg.Redis)
	if err != nil {
		return err
	}
	defer closeAndLog(log, "redis", cache.Close)

	mail, err := notify.NewSMTP(notify.SMTPConfig{
		Addr: cfg.SMTP.Addr, From: cfg.SMTP.From, FromName: cfg.SMTP.FromName,
		Username: cfg.SMTP.Username, Password: cfg.SMTP.Password, AdminOrigin: cfg.Origins.Admin,
		Timeout: cfg.SMTP.Timeout, RequireTLS: cfg.SMTP.RequireTLS,
	}, log)
	if err != nil {
		return err
	}
	// Reset and sign-in codes go out off the request path: wait for them,
	// or a code in flight is lost at shutdown (ADRs 0011 and 0033).
	defer mail.Wait()

	docs, err := secretbox.New(cfg.PersonalDataKeys.Keys(), cfg.PersonalDataKeys.CurrentID())
	if err != nil {
		return fmt.Errorf("personal data keys: %w", err)
	}
	router, err := buildRouter(cfg, log, wiring{db: db, cache: cache, mail: mail, docs: docs})
	if err != nil {
		return err
	}
	log.Info("starting api", "env", cfg.Env)
	return apihttp.NewServer(cfg.HTTP, router, log).Run(ctx)
}

// wiring is what the router's dependencies are built on.
type wiring struct {
	db    *postgres.DB
	cache *redis.Client
	mail  *notify.SMTP
	// docs seals the clients' CPFs and CNPJs (PERSONAL_DATA_KEYS, ADR 0042).
	docs postgres.DocumentBox
}

// services are the use cases and the adapters the handlers stand on.
type services struct {
	identity   *appidentity.Service
	clients    *appidentity.ClientService
	tenancy    *apptenancy.Service
	catalog    *appcatalog.Service
	suppliers  *appsupplier.Service
	workflows  *appworkflow.Service
	customers  *appcustomer.Service
	orders     *apporder.Service
	purchasing *apppurchasing.Service
	inventory  *appinventory.Service
	production *appproduction.Service
	portal     *apportal.Service
	storefront *appstorefront.Service
	clientarea *appclientarea.Service
	audit      *appaudit.Service
	// charge is online payments through Asaas (ADR 0039); nil unless
	// ASAAS_ENABLED is on, and then no payment route is registered.
	charge *appcharge.Service
	// shipping is the shipping context (ADR 0038), built before the order
	// service that asks it; names gives staff names to its handlers.
	shipping *appshipping.Service
	names    handler.ActorNames
	// ads is Anúncios na Meta (ADR 0043); nil unless META_ENABLED is on, and
	// then every ads route answers 404.
	ads *appads.Service
	// leads is Interessados and the privacy notice (ADR 0043, phase 3); nil
	// unless META_ENABLED is on.
	leads *appleads.Service
	// campaigns is Campanhas de WhatsApp (ADR 0043, phase 5); nil unless
	// META_ENABLED is on, and its routes are served only with
	// META_WHATSAPP_CONFIG_ID too.
	campaigns *appcampaigns.Service
	// billing is plans and billing (ADR 0049); nil unless BILLING_ENABLED
	// is on, and then every billing route answers 404. plan answers the
	// router's plan check: app/billing's, or every feature with billing off.
	billing    *appbilling.Service
	plan       storePlan
	photos     *storage.S3
	tokens     *auth.AccessTokens
	limiter    ratelimit.Limiter
	pseudonyms ratelimit.Pseudonyms
}

func buildRouter(cfg config.Config, log *slog.Logger, w wiring) (http.Handler, error) {
	pseudonyms, err := ratelimit.NewPseudonyms(ratelimit.DerivePseudonymKey(cfg.Auth.ResetCodeKey))
	if err != nil {
		return nil, err
	}
	limiter := redis.NewRateLimiter(w.cache, system.NewClock(), log)
	svc, err := buildServices(cfg, log, w, limits{limiter: limiter, pseudonyms: pseudonyms})
	if err != nil {
		return nil, err
	}
	svc.pseudonyms, svc.limiter = pseudonyms, limiter
	h, err := buildHandlers(cfg, log, svc)
	if err != nil {
		return nil, err
	}
	if err := buildSwitchedHandlers(cfg, log, w.db, svc, &h); err != nil {
		return nil, err
	}
	h.Health = handler.NewHealth(log, readinessTimeout,
		handler.Check{Name: "postgres", Run: w.db.Ping},
		handler.Check{Name: "redis", Run: w.cache.Ping},
	)
	guard, err := middleware.CrossOrigin(cfg.Origins.Admin, log)
	if err != nil {
		return nil, err
	}
	ipLimits := middleware.NewRateLimits(svc.limiter, ratelimit.NewClientIP(cfg.TrustedProxies), svc.pseudonyms, log)
	if !cfg.Env.IsLocal() {
		ipLimits.WarnOnPrivateClients()
	}
	// The store hosts are the slugs sign-up accepts, under the base domain;
	// the store page routes resolve them too.
	hosts, err := middleware.NewStoreHosts(cfg.Origins.BaseDomain, cfg.Origins.StoreHTTPS(), slugPolicy(cfg))
	if err != nil {
		return nil, err
	}
	// A store page host's store is found with no scope set, then kept for a
	// minute (ADR 0033).
	stores, err := middleware.NewCachedStores(
		postgres.NewStoreResolver(postgres.NewTxManager(w.db), postgres.NewTenants()), redis.NewCache(w.cache, log), log)
	if err != nil {
		return nil, err
	}
	storefront, err := middleware.NewStorefront(stores, hosts, log)
	if err != nil {
		return nil, err
	}
	return apihttp.NewRouter(log, h, apihttp.RouterOptions{
		HSTS: cfg.HTTP.HSTS, AuthGuard: guard, RateLimits: ipLimits,
		Authn:       middleware.NewAuthn(svc.tokens, redis.NewDenylist(w.cache, log), log),
		Stores:      svc.tenancy,
		ClientGuard: middleware.CrossOriginSelf(hosts, log),
		ContaGuard:  middleware.CrossOriginConta(hosts, log),
		Storefront:  storefront,
		Plans:       svc.plan,
	})
}

// buildSwitchedHandlers builds onto h the handlers a setting switches on
// (ASAAS_ENABLED, MELHOR_ENVIO_ENABLED, META_ENABLED, BILLING_ENABLED): the
// public webhooks and callbacks, Anúncios and Interessados, and
// Configurações › Plano. Each stays nil with its setting off.
func buildSwitchedHandlers(cfg config.Config, log *slog.Logger, db *postgres.DB, svc services, h *apihttp.Handlers) error {
	var err error
	if h.AsaasWebhook, err = buildWebhookIf(cfg, log, db, svc); err != nil {
		return err
	}
	if h.MelhorEnvioCallback, h.MelhorEnvioWebhook, err = buildMelhorEnvioIf(cfg, log, db, svc); err != nil {
		return err
	}
	if err := buildMetaHandlersIf(cfg, log, db, svc, h); err != nil {
		return err
	}
	if h.Billing, err = buildBillingHandlerIf(log, svc.billing); err != nil {
		return err
	}
	h.BillingWebhook, err = buildBillingWebhookIf(cfg, log, db, svc)
	return err
}

// slugPolicy is the one rule of store addresses: the reserved labels plus
// the admin and API hosts' labels. Sign-up checks new slugs with it, and
// the store host middleware the Host headers.
func slugPolicy(cfg config.Config) tenancy.SlugPolicy {
	return tenancy.NewSlugPolicy(cfg.Origins.HostLabels()...)
}

// limits are the rate limiter and the pseudonyms it keys on, which the
// handlers and the client sign-in send limit share (ADR 0021).
type limits struct {
	limiter    *redis.RateLimiter
	pseudonyms ratelimit.Pseudonyms
}

func buildHandlers(cfg config.Config, log *slog.Logger, svc services) (apihttp.Handlers, error) {
	cookie, err := handler.NewRefreshCookie(cfg.Auth.RefreshCookie)
	if err != nil {
		return apihttp.Handlers{}, err
	}
	authH, err := handler.NewAuth(handler.AuthDeps{
		UseCases: svc.identity, Verifier: svc.tokens, Limiter: svc.limiter, Pseudonyms: svc.pseudonyms, Cookie: cookie, Log: log,
	})
	if err != nil {
		return apihttp.Handlers{}, err
	}
	tenancyH, err := handler.NewTenancy(handler.TenancyDeps{UseCases: svc.tenancy, Limiter: svc.limiter, Pseudonyms: svc.pseudonyms, Log: log})
	if err != nil {
		return apihttp.Handlers{}, err
	}
	catalogH, err := handler.NewCatalog(handler.CatalogDeps{UseCases: svc.catalog, Limiter: svc.limiter, Log: log})
	if err != nil {
		return apihttp.Handlers{}, err
	}
	suppliersH, err := handler.NewSuppliers(handler.SuppliersDeps{UseCases: svc.suppliers, Items: svc.catalog, Log: log})
	if err != nil {
		return apihttp.Handlers{}, err
	}
	orderH, err := buildOrderHandlers(log, svc)
	if err != nil {
		return apihttp.Handlers{}, err
	}
	if orderH.Shipping, err = buildShippingHandler(cfg, log, shippingSide{service: svc.shipping, names: svc.names}); err != nil {
		return apihttp.Handlers{}, err
	}
	orderH.Auth, orderH.Tenancy, orderH.Catalog, orderH.Suppliers = authH, tenancyH, catalogH, suppliersH
	if orderH.Purchasing, err = handler.NewPurchasing(handler.PurchasingDeps{UseCases: svc.purchasing, Limiter: svc.limiter, Log: log}); err != nil {
		return apihttp.Handlers{}, err
	}
	if orderH.Inventory, err = handler.NewInventory(handler.InventoryDeps{UseCases: svc.inventory, Log: log}); err != nil {
		return apihttp.Handlers{}, err
	}
	if orderH.Production, err = handler.NewProduction(handler.ProductionDeps{UseCases: svc.production, Log: log}); err != nil {
		return apihttp.Handlers{}, err
	}
	if orderH.Audit, err = handler.NewAudit(handler.AuditDeps{UseCases: svc.audit, Log: log}); err != nil {
		return apihttp.Handlers{}, err
	}
	if orderH.Membership, err = handler.NewMembership(handler.MembershipDeps{UseCases: svc.tenancy, Leads: cfg.Meta.Enabled, Log: log}); err != nil {
		return apihttp.Handlers{}, err
	}
	if err = buildPaymentHandlers(log, svc, &orderH); err != nil {
		return apihttp.Handlers{}, err
	}
	if orderH.ClientAuth, orderH.Me, err = buildClientHandlers(cfg, log, svc); err != nil {
		return apihttp.Handlers{}, err
	}
	if err = buildStoreHandlers(cfg, log, svc, &orderH); err != nil {
		return apihttp.Handlers{}, err
	}
	return orderH, nil
}

// buildPaymentHandlers builds the payment handlers only when online payments
// are on (ADR 0039 section 12); a nil group is not mounted, so with
// ASAAS_ENABLED off its routes answer 404.
func buildPaymentHandlers(log *slog.Logger, svc services, h *apihttp.Handlers) error {
	if svc.charge == nil {
		return nil
	}
	var err error
	if h.Payments, err = handler.NewPayments(handler.PaymentsDeps{UseCases: svc.charge, Links: svc.orders, Log: log}); err != nil {
		return err
	}
	h.StorePayments, err = handler.NewStorePayments(handler.StorePaymentsDeps{UseCases: svc.charge.Storefront(), Log: log})
	return err
}

// buildStoreHandlers builds the store page, Minhas encomendas and the page
// builder (ADR 0033). The logo of an order in the client area is read from
// its store's own host, and the wa.me links go through the one builder.
func buildStoreHandlers(cfg config.Config, log *slog.Logger, svc services, h *apihttp.Handlers) error {
	var err error
	origins := dto.StoreOrigins{Template: cfg.Origins.StoreTemplate}
	links := notify.NewWhatsAppLinks()
	if h.Store, err = handler.NewStore(handler.StoreDeps{
		UseCases: svc.storefront, Limiter: svc.limiter, Pseudonyms: svc.pseudonyms, Photos: svc.photos, Log: log,
		ClientIP: ratelimit.NewClientIP(cfg.TrustedProxies),
	}); err != nil {
		return err
	}
	if h.ClientOrders, err = handler.NewClientOrders(handler.ClientOrdersDeps{
		UseCases: svc.clientarea, Links: links, Origins: origins, Log: log,
	}); err != nil {
		return err
	}
	portalDeps := handler.PortalDeps{
		UseCases: svc.portal, Pages: svc.portal, Catalog: svc.catalog, Links: links, Limiter: svc.limiter, Origins: origins, Log: log,
		PrivacyNotice: cfg.Meta.Enabled,
	}
	if svc.charge != nil { // a nil *Service would not be a nil interface
		portalDeps.Online = svc.charge
	}
	h.Portal, err = handler.NewPortal(portalDeps)
	return err
}

// buildClientHandlers builds client sign-in and the client account (ADR
// 0033). The client cookie is the __Secure- one on the base domain when
// store hosts are https, which the configuration requires outside
// development.
func buildClientHandlers(cfg config.Config, log *slog.Logger, svc services) (*handler.ClientAuth, *handler.Me, error) {
	cookie, err := handler.NewClientCookie(cfg.Origins.BaseDomain, cfg.Origins.StoreHTTPS())
	if err != nil {
		return nil, nil, err
	}
	clientAuth, err := handler.NewClientAuth(handler.ClientAuthDeps{
		UseCases: svc.clients, Limiter: svc.limiter, Pseudonyms: svc.pseudonyms,
		ClientIP: ratelimit.NewClientIP(cfg.TrustedProxies), Cookie: cookie, Google: cfg.Google.Enabled(), Log: log,
	})
	if err != nil {
		return nil, nil, err
	}
	me, err := handler.NewMe(handler.MeDeps{UseCases: svc.clients, Cookie: cookie, Log: log})
	return clientAuth, me, err
}

// buildOrderHandlers builds the handlers of the status workflows,
// customers, orders, Hoje and Financeiro (milestone 4).
func buildOrderHandlers(log *slog.Logger, svc services) (apihttp.Handlers, error) {
	var h apihttp.Handlers
	var err error
	if h.Workflows, err = handler.NewWorkflows(handler.WorkflowsDeps{UseCases: svc.workflows, Log: log}); err != nil {
		return h, err
	}
	if h.Customers, err = handler.NewCustomers(handler.CustomersDeps{UseCases: svc.customers, Log: log}); err != nil {
		return h, err
	}
	if h.Orders, err = handler.NewOrders(handler.OrdersDeps{UseCases: svc.orders, Names: svc.names, Log: log}); err != nil {
		return h, err
	}
	if h.Today, err = handler.NewToday(handler.TodayDeps{UseCases: svc.orders, Log: log}); err != nil {
		return h, err
	}
	h.Finance, err = handler.NewFinance(handler.FinanceDeps{UseCases: svc.orders, Log: log})
	return h, err
}

// buildTokens builds the access tokens and the password hasher.
func buildTokens(cfg config.Config, log *slog.Logger, clock appshared.Clock) (*auth.AccessTokens, *auth.Hasher, error) {
	keys, err := auth.LoadKeys(cfg.Auth.SigningSeed, cfg.Auth.VerifySeeds, cfg.Env.IsLocal())
	if err != nil {
		return nil, nil, err
	}
	// The kids are safe to show, and tell which keys an instance runs with
	// during a rotation (ADR 0019).
	log.Info("access token keys", "signing_kid", keys.KID(), "kids", keys.KIDs())
	tokens, err := auth.NewAccessTokens(keys, cfg.Auth.Issuer, clock)
	if err != nil {
		return nil, nil, err
	}
	hasher, err := auth.NewHasher(auth.DefaultArgon2Params(), auth.DefaultMaxConcurrentHashes, auth.DefaultMaxHashWait)
	return tokens, hasher, err
}

func buildServices(cfg config.Config, log *slog.Logger, w wiring, l limits) (services, error) {
	clock := system.NewClock()
	tokens, hasher, err := buildTokens(cfg, log, clock)
	if err != nil {
		return services{}, err
	}
	base, billing, err := withBilling(cfg.Billing, log, basePortsOf(w, log, clock))
	if err != nil {
		return services{}, err
	}
	users := postgres.NewUsers()
	workflows := appworkflow.NewService(postgres.NewWorkflows(), base.tx, base.cache)
	tenancyDeps := buildTenancyDeps(cfg, w, base, users, workflows)
	lookup := apptenancy.NewLookup(tenancyDeps)
	identityDeps := identityDepsFor(cfg, w, base, identityParts{users: users, lookup: lookup, hasher: hasher, tokens: tokens, log: log})
	identity, clients, err := buildIdentity(cfg, identityDeps, w, l)
	if err != nil {
		return services{}, err
	}
	tenancySvc := apptenancy.NewService(tenancyDeps)
	photos, err := newPhotoStore(cfg.Storage, log)
	if err != nil {
		return services{}, err
	}
	suppliers, catalog := buildCatalog(photos, base, tenancySvc)
	portal := buildPortal(base, tenancySvc, catalog, workflows, photos)
	meta, err := buildMetaSide(cfg, log, base, w, campaignsContexts{users: users, tenancy: tenancySvc, catalog: catalog, portal: portal})
	if err != nil {
		return services{}, err
	}
	customers, leads, campaigns, measuring := meta.customers, meta.leads, meta.campaigns, meta.measuring
	oc := orderContexts{tenancy: tenancySvc, catalog: catalog, customers: customers, workflows: workflows, leads: orderLeads(leads),
		measuring: orderMeasuring(cfg, measuring), news: orderNews(campaigns), online: orderOnline(cfg)}
	shippingSide, side, err := buildShippingAndOrders(cfg, log, base, w, l, users, oc)
	if err != nil {
		return services{}, err
	}
	inventory, orders, production := side.inventory, side.orders, side.production
	purchasing, err := buildPurchasing(base, purchasingContexts{tenancy: tenancySvc, suppliers: suppliers, orders: orders, stock: inventory, photos: photos})
	if err != nil {
		return services{}, err
	}
	store, err := buildStore(cfg, base, storeContexts{
		tenancy: tenancySvc, catalog: catalog, workflows: workflows, orders: orders, stock: inventory, photos: photos,
		mail: w.mail, limits: l, log: log, measuring: pageMeasuring(cfg, measuring), portal: portal, news: pageNews(campaigns),
	})
	if err != nil {
		return services{}, err
	}
	audit, ads, err := buildAuditAndAds(cfg, log, base, w, auditContexts{users: users, tenancy: tenancySvc, orders: orders,
		catalog: catalog, suppliers: suppliers, customers: customers, purchasing: purchasing, inventory: inventory,
		portal: store.portal, shipping: shippingSide.service, photos: photos})
	if err != nil {
		return services{}, err
	}
	return services{
		ads: ads, leads: leads, campaigns: campaigns, identity: identity, clients: clients, tenancy: tenancySvc, catalog: catalog, suppliers: suppliers,
		workflows: workflows, customers: customers, orders: orders, purchasing: purchasing, inventory: inventory, production: production, tokens: tokens,
		portal: store.portal, storefront: store.storefront, clientarea: store.clientarea, photos: photos, audit: audit,
		charge: store.charge, shipping: shippingSide.service, names: shippingSide.names, billing: billing, plan: base.plan,
	}, nil
}

// basePortsOf are the shared ports over w and clock, before billing gives
// them the plan.
func basePortsOf(w wiring, log *slog.Logger, clock appshared.Clock) basePorts {
	return basePorts{
		tx: postgres.NewTxManager(w.db), ids: system.NewIDs(), cache: redis.NewCache(w.cache, log), clock: clock,
		secrets: auth.NewSecrets(), docs: w.docs,
	}
}

// identityParts are what the identity context is built from besides the
// shared ports.
type identityParts struct {
	users  *postgres.Users
	lookup *apptenancy.Lookup
	hasher *auth.Hasher
	tokens *auth.AccessTokens
	log    *slog.Logger
}

// identityDepsFor are the identity context's ports.
func identityDepsFor(cfg config.Config, w wiring, base basePorts, p identityParts) appidentity.Deps {
	return appidentity.Deps{
		Users: p.users, Refresh: postgres.NewRefreshTokens(), ResetCodes: postgres.NewResetCodes(),
		Memberships: inproc.NewIdentityMemberships(p.lookup), Invitations: inproc.NewIdentityInvitations(p.lookup),
		Hasher: p.hasher, Tokens: p.tokens, Denylist: redis.NewDenylist(w.cache, p.log), Mailer: w.mail,
		Tx: base.tx, Clock: base.clock, IDs: base.ids, Secrets: base.secrets, ResetCodeKey: cfg.Auth.ResetCodeKey,
	}
}

// buildShippingAndOrders builds the shipping context first and the order side
// over it: app/order depends on app/shipping through inproc.OrderShipping and
// never the reverse (ADR 0038).
func buildShippingAndOrders(cfg config.Config, log *slog.Logger, base basePorts, w wiring, l limits, users *postgres.Users, c orderContexts) (shippingSide, orderSide, error) {
	ship, err := buildShipping(cfg.Shipping, log, base, w, shippingDeps{limiter: l.limiter, users: users})
	if err != nil {
		return shippingSide{}, orderSide{}, err
	}
	c.shipping = inproc.NewOrderShipping(ship.service)
	side, err := buildOrderSide(cfg.Origins.StoreTemplate, base, c)
	return ship, side, err
}

// storeContexts are the services the store page stands on, through inproc
// ports: it depends on them, and none of them on it (ADR 0033).
type storeContexts struct {
	tenancy   *apptenancy.Service
	catalog   *appcatalog.Service
	workflows *appworkflow.Service
	orders    *apporder.Service
	photos    *storage.S3
	stock     *appinventory.Service
	mail      *notify.SMTP
	limits    limits
	log       *slog.Logger
	// measuring is nil with META_ENABLED off (ADR 0043, phase 4).
	measuring appstorefront.AdMeasuring
	// portal is built before the campaigns context, which reads it.
	portal *apportal.Service
	// news is nil without the campaigns context (ADR 0043, phase 5).
	news appstorefront.NewsAsking
}

// storeSide is the portal, the store page and Minhas encomendas, and online
// payments, which the store page asks whether the store's account is
// approved (nil with ASAAS_ENABLED off).
type storeSide struct {
	portal     *apportal.Service
	storefront *appstorefront.Service
	clientarea *appclientarea.Service
	charge     *appcharge.Service
}

// buildStore wires the portal, the store page and Minhas encomendas. The
// portal is built first: the store page reads it, and it never reads the
// store page. The confirmation email goes out through the SMTP adapter, off
// the request path, with a per-recipient limit that fails closed; the store
// page's wa.me links use the one builder (ADR 0033).
func buildStore(cfg config.Config, base basePorts, c storeContexts) (storeSide, error) {
	// Online payments stand on the order side and are built first: the store
	// page asks what the account takes online.
	charges, err := buildChargeIf(cfg, c.log, base, chargeContexts{
		tenancy: c.tenancy, catalog: c.catalog, workflows: c.workflows, orders: c.orders, stock: c.stock, limits: c.limits,
	})
	if err != nil {
		return storeSide{}, err
	}
	portal := c.portal
	confirmations, err := redis.NewConfirmationLimiter(c.limits.limiter, c.limits.pseudonyms)
	if err != nil {
		return storeSide{}, err
	}
	store := appstorefront.NewService(appstorefront.Deps{
		Pages: inproc.NewStorefrontPages(portal), Catalog: inproc.NewStorefrontCatalog(c.catalog),
		Orders: inproc.NewStorefrontOrders(c.orders.Storefront()), Store: c.tenancy, Confirmations: c.mail,
		Links: notify.NewWhatsAppLinks(), Limiter: confirmations, Payments: onlinePayments(charges != nil, base), BaseDomain: cfg.Origins.BaseDomain,
		Measuring: c.measuring, News: c.news,
	})
	return storeSide{
		portal: portal, storefront: store, clientarea: appclientarea.NewService(inproc.NewClientAreaOrders(c.orders)), charge: charges,
	}, nil
}

// buildPortal wires Página da loja's settings. It is built early: the store
// page and the campaigns context read it, and it reads neither.
func buildPortal(base basePorts, tenancySvc *apptenancy.Service, catalog *appcatalog.Service, workflows *appworkflow.Service, photos *storage.S3) *apportal.Service {
	return apportal.NewService(apportal.Deps{
		Repo: postgres.NewStorefronts(), Catalog: inproc.NewPortalCatalog(catalog), Tenancy: inproc.NewPortalTenancy(tenancySvc),
		Workflows: inproc.NewPortalWorkflows(workflows), Photos: storage.NewPortalStore(photos),
		Cache: base.cache, Tx: base.tx, Clock: base.clock, IDs: base.ids, Events: postgres.NewOutbox(),
	})
}

// buildIdentity builds staff sign-in and client sign-in on the same ports.
func buildIdentity(cfg config.Config, d appidentity.Deps, w wiring, l limits) (*appidentity.Service, *appidentity.ClientService, error) {
	staff, err := appidentity.NewService(d)
	if err != nil {
		return nil, nil, err
	}
	clients, err := buildClients(cfg, d, w, l)
	return staff, clients, err
}

// googleKeysTimeout bounds each fetch of Google's key set.
const googleKeysTimeout = 5 * time.Second

// buildClients wires client sign-in (ADR 0033) on the staff identity ports:
// client accounts and codes in Postgres, the nonce and googleLink in Redis,
// the per-email send limit on the shared rate limiter, and sign-in codes
// stored under a key derived from the reset code key. Google ID tokens are
// checked against Google's keys, or refused on a local stack without
// GOOGLE_CLIENT_ID, where the router does not serve the Google routes.
func buildClients(cfg config.Config, d appidentity.Deps, w wiring, l limits) (*appidentity.ClientService, error) {
	codeKey, err := auth.DeriveLoginCodeKey(cfg.Auth.ResetCodeKey)
	if err != nil {
		return nil, err
	}
	sendLimit, err := redis.NewCodeSendLimiter(l.limiter, l.pseudonyms)
	if err != nil {
		return nil, err
	}
	var google appidentity.GoogleVerifier = auth.GoogleOff{}
	if cfg.Google.Enabled() {
		jwks, err := auth.NewHTTPJWKS(cfg.Google.JWKSURL, &http.Client{Timeout: googleKeysTimeout}, d.Clock)
		if err != nil {
			return nil, err
		}
		if google, err = auth.NewGoogleVerifier(cfg.Google.ClientID, jwks, d.Clock); err != nil {
			return nil, err
		}
	}
	return appidentity.NewClientService(d, appidentity.ClientDeps{
		Accounts: postgres.NewClientAccounts(d.IDs), Codes: postgres.NewLoginCodes(), Google: google,
		Mailer: w.mail, OneTime: redis.NewOneTimeTokens(w.cache), SendLimit: sendLimit, LoginCodeKey: codeKey,
	})
}

// basePorts are the adapters every context's service is built on.
type basePorts struct {
	tx      appshared.TxManager
	ids     appshared.IDGenerator
	cache   appshared.Cache
	clock   appshared.Clock
	secrets appshared.SecretGenerator
	// docs seals the clients' CPFs and CNPJs (PERSONAL_DATA_KEYS, ADR 0042).
	docs postgres.DocumentBox
	// plan is what the contexts billing gates ask of a store's plan (ADR
	// 0049 section 9), built first by buildBilling.
	plan storePlan
}

// orderContexts are the services the order context reads through inproc
// ports: it depends on them, and none of them on it (ADR 0030).
type orderContexts struct {
	tenancy   *apptenancy.Service
	catalog   *appcatalog.Service
	customers *appcustomer.Service
	workflows *appworkflow.Service
	// stock is what the order holds stock through: app/inventory is built
	// first, so the order service always has its reserver (ADR 0032).
	stock appinventory.ForOrders
	// shipping is the order's port to the shipping context, built first
	// (ADR 0038).
	shipping apporder.Shipping
	// leads is "Criar pedido"'s port to the leads context, nil with
	// META_ENABLED off (ADR 0043, phase 3).
	leads apporder.Leads
	// measuring answers whether the store measures its Meta ads, nil with
	// META_ENABLED off (ADR 0043, phase 4).
	measuring apporder.AdMeasuring
	// news opens the aceite of a checked Finalizar box, nil without the
	// campaigns context (ADR 0043, phase 5).
	news apporder.News
	// online says whether the store's Asaas account is approved, nil with
	// ASAAS_ENABLED off, when no store page takes orders (ADR 0048).
	online apporder.OnlineAccount
}

// orderMeasuring is the order's port to app/ads' measuring, nil (an untyped
// nil, so the service sees none) with META_ENABLED off.
func orderMeasuring(cfg config.Config, m *appads.Measuring) apporder.AdMeasuring {
	if !cfg.Meta.Enabled {
		return nil
	}
	return m
}

// pageMeasuring is the store page's port to app/ads' measuring, nil with
// META_ENABLED off: no page then measures or links to the privacy notice.
func pageMeasuring(cfg config.Config, m *appads.Measuring) appstorefront.AdMeasuring {
	if !cfg.Meta.Enabled {
		return nil
	}
	return m
}

// buildOrders wires the order context. Tracking links are made from the
// store origin template; WhatsApp messages are wa.me links only, so nothing
// here can send one.
func buildOrders(storeTemplate string, base basePorts, c orderContexts) (*apporder.Service, error) {
	tracking, err := auth.NewTrackingURLs(storeTemplate)
	if err != nil {
		return nil, err
	}
	return apporder.NewService(apporder.Deps{
		Repo: postgres.NewOrders(base.ids, base.docs), Catalog: inproc.NewOrderCatalog(c.catalog),
		Customers: inproc.NewOrderCustomers(c.customers).WithStoreCustomers(postgres.NewCustomers(base.docs)), Workflows: inproc.NewOrderWorkflows(c.tenancy, c.workflows),
		Store: inproc.NewOrderStore(c.tenancy), Stock: inproc.NewStockReserver(c.stock), Shipping: c.shipping, Tracking: tracking, WhatsApp: notify.NewWhatsAppLinks(),
		Idempotency: postgres.NewIdempotency(), Secrets: base.secrets, Tx: base.tx, Events: postgres.NewOutbox(),
		Clock: base.clock, IDs: base.ids, Leads: c.leads, Measuring: c.measuring, Measurements: postgres.NewMeasurements(),
		News: c.news, Online: c.online,
	})
}

// orderOnline is the order's port to the store's Asaas approval, nil (an
// untyped nil) with ASAAS_ENABLED off, when no store page takes orders (ADR
// 0048 choice I).
func orderOnline(cfg config.Config) apporder.OnlineAccount {
	if !cfg.Payments.Enabled {
		return nil
	}
	return postgres.NewOnlineAccounts()
}

// orderSide is the services that stand on the order's data: Estoque, which
// the order holds stock through, the order itself, and Produção, which moves
// its in-house items.
type orderSide struct {
	inventory  *appinventory.Service
	orders     *apporder.Service
	production *appproduction.Service
}

// buildOrderSide builds them in the one order that has no cycle: Estoque
// first, so the order service always has its reserver, then the order, then
// Produção over it (ADR 0032).
func buildOrderSide(storeTemplate string, base basePorts, c orderContexts) (orderSide, error) {
	inventory, err := buildInventory(base, c.tenancy, c.catalog)
	if err != nil {
		return orderSide{}, err
	}
	c.stock = inventory
	orders, err := buildOrders(storeTemplate, base, c)
	if err != nil {
		return orderSide{}, err
	}
	production, err := buildProduction(base, c.tenancy, orders)
	if err != nil {
		return orderSide{}, err
	}
	return orderSide{inventory: inventory, orders: orders, production: production}, nil
}

// buildInventory wires Estoque. It is built before the order service, which
// holds stock through it, and reads the catalog and the store's settings
// through inproc ports, so the dependency runs one way (ADR 0032).
func buildInventory(base basePorts, tenancySvc *apptenancy.Service, catalog *appcatalog.Service) (*appinventory.Service, error) {
	return appinventory.NewService(appinventory.Deps{
		Repo: postgres.NewInventory(), Catalog: inproc.NewInventoryCatalog(catalog),
		Store: inproc.NewInventoryStore(tenancySvc, base.clock), Idempotency: postgres.NewIdempotency(),
		Tx: base.tx, Clock: base.clock, IDs: base.ids,
	})
}

// buildProduction wires Produção. It is built after the order service, which
// it reads the board from and moves in-house items through; orders never
// know it (ADR 0032).
func buildProduction(base basePorts, tenancySvc *apptenancy.Service, orders *apporder.Service) (*appproduction.Service, error) {
	return appproduction.NewService(appproduction.Deps{
		Repo: postgres.NewProduction(), Orders: inproc.NewProductionOrders(orders),
		Members: inproc.NewProductionMembers(tenancySvc), Store: inproc.NewProductionStore(tenancySvc),
		Tx: base.tx, IDs: base.ids,
	})
}

// purchasingContexts are the services the purchasing context reads through
// inproc ports: it depends on them, and none of them on it (ADR 0031).
type purchasingContexts struct {
	tenancy   *apptenancy.Service
	suppliers *appsupplier.Service
	orders    *apporder.Service
	stock     appinventory.ForPurchasing
	photos    *storage.S3
}

// buildPurchasing wires Compras and Receber itens. It is built after the
// order service, which it moves items through; nothing depends on it but the
// router. Supplier messages are wa.me links, so nothing here can send one,
// and the receiving photos go to the same bucket as the catalog's, under
// their own keys (ADR 0028).
func buildPurchasing(base basePorts, c purchasingContexts) (*apppurchasing.Service, error) {
	return apppurchasing.NewService(apppurchasing.Deps{
		Repo: postgres.NewPurchasing(), Orders: inproc.NewPurchasingOrders(c.orders),
		Suppliers: inproc.NewPurchasingSuppliers(c.suppliers), Store: inproc.NewPurchasingStore(c.tenancy, base.clock),
		Stock: inproc.NewPurchasingStock(c.stock),
		Links: notify.NewWhatsAppLinks(), Photos: storage.NewReceiptStore(c.photos),
		Idempotency: postgres.NewIdempotency(), Tx: base.tx, Clock: base.clock, IDs: base.ids,
	})
}

// buildCatalog wires the supplier and catalog contexts over the photo
// bucket. The catalog reads supplier names and the store's defaults through
// inproc ports, so the dependency runs one way, catalog to supplier and
// tenancy (ADR 0025).
func buildCatalog(photos *storage.S3, base basePorts, tenancySvc *apptenancy.Service) (*appsupplier.Service, *appcatalog.Service) {
	suppliers := appsupplier.NewService(appsupplier.Deps{Suppliers: postgres.NewSuppliers(), Tx: base.tx, IDs: base.ids})
	catalog := appcatalog.NewService(appcatalog.Deps{
		Categories: postgres.NewCategories(), Attributes: postgres.NewAttributes(), Items: postgres.NewItems(),
		Kits: postgres.NewKits(), Photos: postgres.NewPhotos(), Storage: photos,
		Suppliers: inproc.NewCatalogSuppliers(suppliers), Defaults: inproc.NewCatalogDefaults(tenancySvc),
		Cache: base.cache, Tx: base.tx, IDs: base.ids,
	})
	return suppliers, catalog
}

// newPhotoStore opens the photo bucket's client. The secret goes straight
// from the configuration's Secret into the client. Neither the
// configuration nor storage.Config is logged or printed: both redact the
// secret, but the client is the only place that needs its value.
func newPhotoStore(c config.Storage, log *slog.Logger) (*storage.S3, error) {
	return storage.New(storage.Config{
		Endpoint: c.Endpoint, PublicEndpoint: c.PublicEndpoint, Bucket: c.Bucket, Region: c.Region,
		AccessKey: c.AccessKey, SecretKey: c.SecretKey.Value(), UseSSL: c.UseSSL,
	}, log)
}

func closeAndLog(log *slog.Logger, name string, closeFn func() error) {
	if err := closeFn(); err != nil {
		log.Error("close failed", "resource", name, "err", err)
	}
}

// auditContexts are what Atividade da loja reads: the account directory for
// names, and each context's own read use case for labels (ADR 0034).
type auditContexts struct {
	users      *postgres.Users
	tenancy    *apptenancy.Service
	orders     *apporder.Service
	catalog    *appcatalog.Service
	suppliers  *appsupplier.Service
	customers  *appcustomer.Service
	purchasing *apppurchasing.Service
	inventory  *appinventory.Service
	// portal, shipping and photos are read by the ads context only, built
	// beside the audit (buildAuditAndAds).
	portal   *apportal.Service
	shipping *appshipping.Service
	photos   *storage.S3
}

// buildAudit wires app/audit. Its cursor and entry-id key is derived from the
// reset-code key, so no new secret is configured (ADR 0021, ADR 0034).
func buildAudit(cfg config.Config, base basePorts, c auditContexts) (*appaudit.Service, error) {
	key, err := appaudit.DeriveKey(cfg.Auth.ResetCodeKey)
	if err != nil {
		return nil, err
	}
	labels, err := inproc.NewAuditLabels(inproc.AuditLabelSources{
		Orders: c.orders, Catalog: c.catalog, Suppliers: c.suppliers, Customers: c.customers,
		Purchasing: c.purchasing, Stock: c.inventory,
	})
	if err != nil {
		return nil, err
	}
	return appaudit.NewService(
		postgres.NewAuditRows(), inproc.NewAuditNames(inproc.NewTenancyUsers(appidentity.NewDirectory(c.users))), labels, inproc.NewAuditStoreZone(c.tenancy),
		base.tx, base.clock, key)
}

// buildTenancyDeps are the ports of the tenancy service. The members' email
// switch is stored through the same repository as the memberships (ADR 0034).
func buildTenancyDeps(cfg config.Config, w wiring, base basePorts, users *postgres.Users, workflows *appworkflow.Service) apptenancy.Deps {
	return apptenancy.Deps{
		Tenants: postgres.NewTenants(), Members: postgres.NewMembers(), Invitations: postgres.NewInvitations(),
		Users: inproc.NewTenancyUsers(appidentity.NewDirectory(users)), Notices: postgres.NewMembers(),
		Workflows: inproc.NewTenancyWorkflows(workflows),
		Mailer:    w.mail, Tx: base.tx, Clock: base.clock, IDs: base.ids, Secrets: base.secrets, Events: postgres.NewOutbox(),
		Slugs: slugPolicy(cfg),
	}
}
