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
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/notify"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/storage"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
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
	// Reset codes go out off the request path: wait for them, or a code
	// in flight is lost at shutdown (ADR 0011).
	defer mail.Wait()

	router, err := buildRouter(cfg, log, wiring{db: db, cache: cache, mail: mail})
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
}

// services are the use cases and the adapters the handlers stand on.
type services struct {
	identity   *appidentity.Service
	tenancy    *apptenancy.Service
	catalog    *appcatalog.Service
	suppliers  *appsupplier.Service
	workflows  *appworkflow.Service
	customers  *appcustomer.Service
	orders     *apporder.Service
	purchasing *apppurchasing.Service
	inventory  *appinventory.Service
	production *appproduction.Service
	tokens     *auth.AccessTokens
	limiter    ratelimit.Limiter
	pseudonyms ratelimit.Pseudonyms
}

func buildRouter(cfg config.Config, log *slog.Logger, w wiring) (http.Handler, error) {
	svc, err := buildServices(cfg, log, w)
	if err != nil {
		return nil, err
	}
	svc.pseudonyms, err = ratelimit.NewPseudonyms(ratelimit.DerivePseudonymKey(cfg.Auth.ResetCodeKey))
	if err != nil {
		return nil, err
	}
	svc.limiter = redis.NewRateLimiter(w.cache, system.NewClock(), log)
	h, err := buildHandlers(cfg, log, svc)
	if err != nil {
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
	limits := middleware.NewRateLimits(svc.limiter, ratelimit.NewClientIP(cfg.TrustedProxies), svc.pseudonyms, log)
	if !cfg.Env.IsLocal() {
		limits.WarnOnPrivateClients()
	}
	return apihttp.NewRouter(log, h, apihttp.RouterOptions{
		HSTS: cfg.HTTP.HSTS, AuthGuard: guard, RateLimits: limits,
		Authn:  middleware.NewAuthn(svc.tokens, redis.NewDenylist(w.cache, log), log),
		Stores: svc.tenancy,
	})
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
	return orderH, nil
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
	if h.Orders, err = handler.NewOrders(handler.OrdersDeps{UseCases: svc.orders, Log: log}); err != nil {
		return h, err
	}
	if h.Today, err = handler.NewToday(handler.TodayDeps{UseCases: svc.orders, Log: log}); err != nil {
		return h, err
	}
	h.Finance, err = handler.NewFinance(handler.FinanceDeps{UseCases: svc.orders, Log: log})
	return h, err
}

func buildServices(cfg config.Config, log *slog.Logger, w wiring) (services, error) {
	keys, err := auth.LoadKeys(cfg.Auth.SigningSeed, cfg.Auth.VerifySeeds, cfg.Env.IsLocal())
	if err != nil {
		return services{}, err
	}
	// The kids are safe to show, and tell which keys an instance runs with
	// during a rotation (ADR 0019).
	log.Info("access token keys", "signing_kid", keys.KID(), "kids", keys.KIDs())
	clock, ids, secrets := system.NewClock(), system.NewIDs(), auth.NewSecrets()
	tokens, err := auth.NewAccessTokens(keys, cfg.Auth.Issuer, clock)
	if err != nil {
		return services{}, err
	}
	hasher, err := auth.NewHasher(auth.DefaultArgon2Params(), auth.DefaultMaxConcurrentHashes, auth.DefaultMaxHashWait)
	if err != nil {
		return services{}, err
	}
	tx := postgres.NewTxManager(w.db)
	base := basePorts{tx: tx, ids: ids, cache: redis.NewCache(w.cache, log), clock: clock, secrets: secrets}
	users := postgres.NewUsers()
	workflows := appworkflow.NewService(postgres.NewWorkflows(), tx, base.cache)
	tenancyDeps := apptenancy.Deps{
		Tenants: postgres.NewTenants(), Members: postgres.NewMembers(), Invitations: postgres.NewInvitations(),
		Users: inproc.NewTenancyUsers(appidentity.NewDirectory(users)), Workflows: inproc.NewTenancyWorkflows(workflows),
		Mailer: w.mail, Tx: tx, Clock: clock, IDs: ids, Secrets: secrets, Events: postgres.NewOutbox(),
		Slugs: tenancy.NewSlugPolicy(cfg.Origins.HostLabels()...),
	}
	lookup := apptenancy.NewLookup(tenancyDeps)
	identity, err := appidentity.NewService(appidentity.Deps{
		Users: users, Refresh: postgres.NewRefreshTokens(), ResetCodes: postgres.NewResetCodes(),
		Memberships: inproc.NewIdentityMemberships(lookup), Invitations: inproc.NewIdentityInvitations(lookup),
		Hasher: hasher, Tokens: tokens, Denylist: redis.NewDenylist(w.cache, log), Mailer: w.mail,
		Tx: tx, Clock: clock, IDs: ids, Secrets: secrets, ResetCodeKey: cfg.Auth.ResetCodeKey,
	})
	if err != nil {
		return services{}, err
	}
	tenancySvc := apptenancy.NewService(tenancyDeps)
	photos, err := newPhotoStore(cfg.Storage, log)
	if err != nil {
		return services{}, err
	}
	suppliers, catalog := buildCatalog(photos, base, tenancySvc)
	customers := appcustomer.NewService(postgres.NewCustomers(), tx, ids)
	side, err := buildOrderSide(cfg.Origins.StoreTemplate, base, orderContexts{
		tenancy: tenancySvc, catalog: catalog, customers: customers, workflows: workflows,
	})
	if err != nil {
		return services{}, err
	}
	inventory, orders, production := side.inventory, side.orders, side.production
	purchasing, err := buildPurchasing(base, purchasingContexts{tenancy: tenancySvc, suppliers: suppliers, orders: orders, stock: inventory, photos: photos})
	if err != nil {
		return services{}, err
	}
	return services{
		identity: identity, tenancy: tenancySvc, catalog: catalog, suppliers: suppliers,
		workflows: workflows, customers: customers, orders: orders, purchasing: purchasing, inventory: inventory, production: production, tokens: tokens,
	}, nil
}

// basePorts are the adapters every context's service is built on.
type basePorts struct {
	tx      appshared.TxManager
	ids     appshared.IDGenerator
	cache   appshared.Cache
	clock   appshared.Clock
	secrets appshared.SecretGenerator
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
		Repo: postgres.NewOrders(base.ids), Catalog: inproc.NewOrderCatalog(c.catalog),
		Customers: inproc.NewOrderCustomers(c.customers), Workflows: inproc.NewOrderWorkflows(c.tenancy, c.workflows),
		Store: inproc.NewOrderStore(c.tenancy), Stock: inproc.NewStockReserver(c.stock), Tracking: tracking, WhatsApp: notify.NewWhatsAppLinks(),
		Idempotency: postgres.NewIdempotency(), Secrets: base.secrets, Tx: base.tx, Events: postgres.NewOutbox(),
		Clock: base.clock, IDs: base.ids,
	})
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
