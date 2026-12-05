package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appsupplier "github.com/bergsantana/encomendo/backend/internal/app/supplier"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// workerPorts are the ports every part of the worker shares.
type workerPorts struct {
	tx       *postgres.TxManager
	clock    system.Clock
	ids      *system.IDs
	cache    appshared.Cache
	defaults *apptenancy.Defaults
	// docs opens the orders' CPFs and CNPJs (PERSONAL_DATA_KEYS, ADR 0042).
	docs postgres.DocumentBox
	// plan is what the contexts billing gates ask of a store's plan (ADR
	// 0049 section 9): the campaign sends and the conversions check it.
	plan storePlan
}

// storePlan is the plan ports of app/ads, app/leads and app/campaigns, all
// the same shape: Includes for the system, StoreIncludes for the store page.
type storePlan interface {
	appads.PlanFeatures
	appads.StorePlan
}

func newWorkerPorts(db *postgres.DB, cache *redis.Client, docs postgres.DocumentBox, log *slog.Logger) workerPorts {
	tx := postgres.NewTxManager(db)
	return workerPorts{
		tx: tx, clock: system.NewClock(), ids: system.NewIDs(), cache: redis.NewCache(cache, log),
		defaults: apptenancy.NewDefaults(postgres.NewTenants(), tx), docs: docs,
		// Billing is not wired into the worker yet (docs/plans/plans-and-billing.md,
		// PR 9): every feature is included, as ADR 0049 C16 says of
		// BILLING_ENABLED off. PR 9 gives it inproc.NewPlanFeatures over
		// app/billing before the flag may be turned on.
		plan: inproc.BillingOff{},
	}
}

// buildOrderSystem wires the order writes the worker makes as the system
// (ADR 0039): an online payment recorded, its refund, and the release of
// an order with no sinal due. They run the staff write path, so they need
// the catalog's sourcing (with its supplier names), the stock and the
// store's workflows, as cmd/api wires them; the catalog's photo storage is
// never reached and stays nil.
func buildOrderSystem(p workerPorts) (*apporder.System, error) {
	suppliers := appsupplier.NewService(appsupplier.Deps{Suppliers: postgres.NewSuppliers(), Tx: p.tx, IDs: p.ids})
	catalog := appcatalog.NewService(appcatalog.Deps{
		Categories: postgres.NewCategories(), Attributes: postgres.NewAttributes(), Items: postgres.NewItems(),
		Kits: postgres.NewKits(), Photos: postgres.NewPhotos(), Suppliers: inproc.NewCatalogSuppliers(suppliers),
		Defaults: inproc.NewCatalogDefaults(p.defaults), Cache: p.cache, Tx: p.tx, IDs: p.ids,
	})
	stock, err := appinventory.NewService(appinventory.Deps{
		Repo: postgres.NewInventory(), Catalog: inproc.NewInventoryCatalog(catalog),
		Store: inproc.NewInventoryStore(p.defaults, p.clock), Idempotency: postgres.NewIdempotency(),
		Tx: p.tx, Clock: p.clock, IDs: p.ids,
	})
	if err != nil {
		return nil, err
	}
	workflows := appworkflow.NewService(postgres.NewWorkflows(), p.tx, p.cache)
	return apporder.NewSystem(apporder.SystemDeps{
		Repo: postgres.NewOrders(p.ids, p.docs), Measurements: postgres.NewMeasurements(),
		Catalog: inproc.NewOrderCatalog(catalog), Stock: inproc.NewStockReserver(stock),
		Workflows: inproc.NewOrderWorkflows(p.defaults, workflows), Store: inproc.NewOrderStore(p.defaults),
		Tx: p.tx, Events: postgres.NewOutbox(), Clock: p.clock, IDs: p.ids,
	})
}

// buildCharges wires the charge context as the API does, over the Asaas
// client and the key vault of cfg: the worker runs its system use cases
// (appcharge.ForSystem) and the webhook inbox's processor. Only built when
// ASAAS_ENABLED is on.
func buildCharges(cfg config.Payments, p workerPorts, orders *apporder.System, log *slog.Logger) (*appcharge.Service, *appcharge.InboxProcessor, error) {
	provider, err := asaas.New(asaas.Config{BaseURL: cfg.BaseURL, ParentKey: appcharge.NewSecret(cfg.APIKey.Value()), Log: log})
	if err != nil {
		return nil, nil, err
	}
	vault, err := secretbox.New(cfg.AccountKeys.Keys(), cfg.AccountKeys.CurrentID())
	if err != nil {
		return nil, nil, err
	}
	rates, err := cardRates(cfg.CardRates)
	if err != nil {
		return nil, nil, err
	}
	anticipation, err := anticipationRates(cfg.AnticipationRates)
	if err != nil {
		return nil, nil, err
	}
	svc, err := appcharge.NewService(appcharge.Deps{
		Provider: provider, Vault: vault, Accounts: postgres.NewPaymentAccounts(), Charges: postgres.NewCharges(),
		StoreCharges: postgres.NewStoreCharges(), Reports: postgres.NewChargeReports(),
		Orders: inproc.NewChargeOrders(orders, systemOnly{}, systemOnly{}), Store: inproc.NewChargeStore(p.defaults), Secrets: auth.NewSecrets(), Idempotency: postgres.NewIdempotency(),
		Tx: p.tx, Clock: p.clock, IDs: p.ids, Events: postgres.NewOutbox(), Cache: p.cache, FallbackRates: rates,
		FallbackAnticipation: anticipation, WebhookBaseURL: cfg.WebhookBaseURL, FeeWalletID: cfg.WalletID,
		// The worker opens no account and makes no card payment, the two
		// use cases that build a store page address; it has no
		// STORE_ORIGIN_TEMPLATE to build one from.
		StoreOrigin: func(string) string { return "" },
	})
	if err != nil {
		return nil, nil, err
	}
	inbox, err := appcharge.NewInboxProcessor(appcharge.InboxDeps{
		Inbox: postgres.NewChargeInbox(), Parse: asaas.ParseWebhook, System: svc, Tx: p.tx, Clock: p.clock,
	})
	if err != nil {
		return nil, nil, err
	}
	return svc, inbox, nil
}

// systemOnly stands for the staff and store page reads of an order, which
// the worker never makes: it runs in a store's system scope alone, where
// inproc.ChargeOrders reads through apporder.System. A call in another scope
// would be a wiring bug, so it is refused rather than answered.
type systemOnly struct{}

func (systemOnly) Get(context.Context, shared.OrderID) (apporder.View, error) {
	return apporder.View{}, fmt.Errorf("worker: an order read outside the system scope: %w", shared.ErrForbidden)
}

func (systemOnly) DueFor(context.Context, shared.OrderID) (apporder.OrderDue, error) {
	return apporder.OrderDue{}, fmt.Errorf("worker: an order read outside the system scope: %w", shared.ErrForbidden)
}

// cardRates converts the configured fallback card rates (ASAAS_CARD_RATES)
// into the charge domain's table.
func cardRates(c config.CardRates) (charge.Rates, error) {
	return charge.NewRates([]charge.RateBand{
		{UpTo: 1, BasisPoints: c.OneBP},
		{UpTo: 6, BasisPoints: c.UpToSixBP},
		{UpTo: charge.MaxInstallments, BasisPoints: c.UpToTwelveBP},
	}, c.FixedCents)
}

// anticipationRates converts the configured anticipation table
// (ASAAS_ANTICIPATION_RATES) into the charge domain's, once at start: a
// value the domain refuses stops the worker (ADR 0048 choice F).
func anticipationRates(c config.AnticipationRates) (charge.AnticipationRates, error) {
	rates, err := charge.NewAnticipationTable(c.OneBP, c.InstallmentBP)
	if err != nil {
		return charge.AnticipationRates{}, fmt.Errorf("ASAAS_ANTICIPATION_RATES: %w", err)
	}
	return rates, nil
}
