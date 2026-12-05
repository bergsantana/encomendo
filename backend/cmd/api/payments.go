package main

import (
	"fmt"
	"log/slog"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appstorefront "github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// chargeContexts are the services online payments stand on, through inproc
// ports: the charge context depends on them, and none of them on it (ADR
// 0039).
type chargeContexts struct {
	tenancy   *apptenancy.Service
	catalog   *appcatalog.Service
	workflows *appworkflow.Service
	orders    *apporder.Service
	stock     *appinventory.Service
	limits    limits
}

// buildChargeIf builds online payments only when ASAAS_ENABLED is on, and
// returns nil otherwise.
func buildChargeIf(cfg config.Config, log *slog.Logger, base basePorts, c chargeContexts) (*appcharge.Service, error) {
	if !cfg.Payments.Enabled {
		return nil, nil
	}
	return buildCharge(cfg.Payments, log, base, dto.StoreOrigins{Template: cfg.Origins.StoreTemplate}, c)
}

// buildCharge wires online payments through Asaas (ADR 0039). It is called
// only with ASAAS_ENABLED on: with it off nothing here is built, the admin's
// Pagamento section and the store page's payment routes are not registered
// (404), and the store page takes no orders (ADR 0048).
//
// The account keys are sealed with the configured key ring (adapter/secretbox),
// Asaas is reached with Encomendo's own key only to open subaccounts, and
// the order is read and written through app/order and its system writes by an
// inproc port. The server only creates and reads: the webhook handler and
// the worker jobs live elsewhere.
func buildCharge(cfg config.Payments, log *slog.Logger, base basePorts, origins dto.StoreOrigins, c chargeContexts) (*appcharge.Service, error) {
	provider, err := asaas.New(asaas.Config{
		BaseURL: cfg.BaseURL, ParentKey: appcharge.NewSecret(cfg.APIKey.Value()), Log: log,
	})
	if err != nil {
		return nil, fmt.Errorf("asaas client: %w", err)
	}
	vault, err := secretbox.New(cfg.AccountKeys.Keys(), cfg.AccountKeys.CurrentID())
	if err != nil {
		return nil, fmt.Errorf("payment account keys: %w", err)
	}
	rates, err := cardRates(cfg.CardRates)
	if err != nil {
		return nil, err
	}
	anticipation, err := anticipationRates(cfg.AnticipationRates)
	if err != nil {
		return nil, err
	}
	system, err := apporder.NewSystem(apporder.SystemDeps{
		Repo: postgres.NewOrders(base.ids, base.docs), Measurements: postgres.NewMeasurements(),
		Catalog: inproc.NewOrderCatalog(c.catalog), Stock: inproc.NewStockReserver(c.stock),
		Workflows: inproc.NewOrderWorkflows(c.tenancy, c.workflows), Store: inproc.NewOrderStore(c.tenancy),
		Tx: base.tx, Events: postgres.NewOutbox(), Clock: base.clock, IDs: base.ids,
	})
	if err != nil {
		return nil, fmt.Errorf("order system: %w", err)
	}
	checks, err := redis.NewChargeCheckLimiter(c.limits.limiter)
	if err != nil {
		return nil, err
	}
	return appcharge.NewService(appcharge.Deps{
		Provider: provider, Vault: vault, Accounts: postgres.NewPaymentAccounts(), Charges: postgres.NewCharges(),
		StoreCharges: postgres.NewStoreCharges(), Reports: postgres.NewChargeReports(),
		Orders: inproc.NewChargeOrders(system, c.orders, c.orders.Storefront()), Store: inproc.NewChargeStore(c.tenancy),
		Actors:  inproc.NewProductionMembers(c.tenancy),
		Secrets: base.secrets, Idempotency: postgres.NewIdempotency(), Tx: base.tx, Clock: base.clock, IDs: base.ids,
		Events: postgres.NewOutbox(), Cache: base.cache, Limiter: checks, FallbackRates: rates,
		FallbackAnticipation: anticipation, OrderDocuments: postgres.NewStoreOrderDocuments(base.docs),
		WebhookBaseURL: cfg.WebhookBaseURL, StoreOrigin: origins.Origin, FeeWalletID: cfg.WalletID,
	})
}

// buildWebhookIf builds Asaas's webhook only when ASAAS_ENABLED is on, and
// returns nil otherwise, so its route is not registered (404). It stores
// each event through 0029's webhook functions in an empty scope
// (postgres.AsaasWebhooks); cmd/worker processes them (ADR 0039 section 5).
// Its two limits count with the API's own limiter, keyed by pseudonyms.
func buildWebhookIf(cfg config.Config, log *slog.Logger, db *postgres.DB, svc services) (*handler.AsaasWebhook, error) {
	if !cfg.Payments.Enabled {
		return nil, nil
	}
	return handler.NewAsaasWebhook(handler.AsaasWebhookDeps{
		Inbox: postgres.NewAsaasWebhooks(postgres.NewTxManager(db)), Parse: asaas.ParseWebhook,
		Limiter: svc.limiter, ClientIP: ratelimit.NewClientIP(cfg.TrustedProxies), Pseudonyms: svc.pseudonyms, Log: log,
	})
}

// cardRates turns the configured rates table into the domain's: the three
// bands of Asaas's public table, 1x, 2 to 6x and 7 to 12x, and the fixed
// amount a payment.
func cardRates(c config.CardRates) (charge.Rates, error) {
	rates, err := charge.NewRates([]charge.RateBand{
		{UpTo: 1, BasisPoints: c.OneBP}, {UpTo: 6, BasisPoints: c.UpToSixBP}, {UpTo: charge.MaxInstallments, BasisPoints: c.UpToTwelveBP},
	}, c.FixedCents)
	if err != nil {
		return charge.Rates{}, fmt.Errorf("ASAAS_CARD_RATES: %w", err)
	}
	return rates, nil
}

// anticipationRates turns the configured anticipation table
// (ASAAS_ANTICIPATION_RATES) into the domain's, once at start: a value the
// domain refuses stops the API from starting (ADR 0048 choice F).
func anticipationRates(c config.AnticipationRates) (charge.AnticipationRates, error) {
	rates, err := charge.NewAnticipationTable(c.OneBP, c.InstallmentBP)
	if err != nil {
		return charge.AnticipationRates{}, fmt.Errorf("ASAAS_ANTICIPATION_RATES: %w", err)
	}
	return rates, nil
}

// onlinePayments is the store page's port for "is the store's Asaas account
// approved", or nil with online payments off, when the store takes nothing
// online. It returns a nil interface, never a typed nil, so the store page
// can tell.
func onlinePayments(enabled bool, base basePorts) appstorefront.OnlinePayments {
	if !enabled {
		return nil
	}
	return inproc.NewStorefrontPayments(postgres.NewStoreCharges(), base.tx)
}
