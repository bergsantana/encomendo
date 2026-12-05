package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// storePlan is what the contexts billing gates ask of a store's plan (ADR
// 0049 section 9): staff and the system through Includes (the PlanFeatures
// ports of app/ads, app/leads and app/campaigns, all the same shape, and
// the router's middleware.PlanFeature), the store page through
// StoreIncludes (their StorePlan ports).
type storePlan interface {
	appads.PlanFeatures
	appads.StorePlan
}

// billingPlans is the plan with billing on: app/billing answers staff and
// the system (through inproc), and store_plan() (0046) the store page,
// whose scope reads no subscription.
type billingPlans struct {
	*inproc.PlanFeatures
	*postgres.StorePlan
}

// buildBilling wires plans and billing (ADR 0049) with BILLING_ENABLED on,
// and returns no service and inproc.BillingOff otherwise: every billing
// route then answers 404, every feature is included and the fee stays the
// per-store value of ADR 0048 (C16). The service is built before every
// context it gates, which read the plan through storePlan; it reaches none
// of them. Asaas is reached with Encomendo's own (parent) key, with or
// without ASAAS_ENABLED.
func buildBilling(cfg config.Billing, log *slog.Logger, base basePorts) (*appbilling.Service, storePlan, error) {
	if !cfg.Enabled {
		return nil, inproc.BillingOff{}, nil
	}
	d, err := billingDeps(cfg, log, base)
	if err != nil {
		return nil, nil, err
	}
	svc, err := appbilling.NewService(d)
	if err != nil {
		return nil, nil, err
	}
	return svc, billingPlans{PlanFeatures: inproc.NewPlanFeatures(svc), StorePlan: postgres.NewStorePlan()}, nil
}

// withBilling returns base with its plan, and the billing service built
// over it (nil with billing off).
func withBilling(cfg config.Billing, log *slog.Logger, base basePorts) (basePorts, *appbilling.Service, error) {
	svc, plan, err := buildBilling(cfg, log, base)
	if err != nil {
		return basePorts{}, nil, err
	}
	base.plan = plan
	return base, svc, nil
}

// billingDeps are the billing service's ports over the parent account.
func billingDeps(cfg config.Billing, log *slog.Logger, base basePorts) (appbilling.Deps, error) {
	client, err := asaas.New(asaas.Config{BaseURL: cfg.BaseURL, ParentKey: appcharge.NewSecret(cfg.APIKey.Value()), Log: log})
	if err != nil {
		return appbilling.Deps{}, fmt.Errorf("asaas client for billing: %w", err)
	}
	provider, err := asaas.NewBilling(client, asaas.BillingConfig{WebhookToken: appcharge.NewSecret(cfg.WebhookToken.Value())})
	if err != nil {
		return appbilling.Deps{}, err
	}
	rates, err := cardRates(cfg.CardRates)
	if err != nil {
		return appbilling.Deps{}, err
	}
	live, err := shared.ParseCivilDate(cfg.LiveSince.Format(time.DateOnly))
	if err != nil {
		return appbilling.Deps{}, fmt.Errorf("BILLING_LIVE_SINCE: %w", err)
	}
	return appbilling.Deps{
		Repo: postgres.NewBillingRepo(), Provider: provider, Idempotency: postgres.NewIdempotency(), Tx: base.tx,
		Clock: base.clock, IDs: base.ids, Events: postgres.NewOutbox(), FallbackRates: rates, Enabled: true, LiveSince: live,
		Webhook: appbilling.WebhookInput{URL: cfg.WebhookURL(), Email: cfg.WebhookEmail},
	}, nil
}

// buildBillingWebhookIf builds the parent account's webhook only with
// BILLING_ENABLED on, and returns nil otherwise, so its route is not
// registered (404). It compares the token with ASAAS_BILLING_WEBHOOK_TOKEN
// and stores each event through asaas_billing_event (0046) in an empty
// scope; cmd/worker processes them (ADR 0049 section 10). Its per-IP limit
// counts with the API's own limiter, keyed by pseudonyms.
func buildBillingWebhookIf(cfg config.Config, log *slog.Logger, db *postgres.DB, svc services) (*handler.BillingWebhook, error) {
	if !cfg.Billing.Enabled {
		return nil, nil
	}
	return handler.NewBillingWebhook(handler.BillingWebhookDeps{
		Inbox: postgres.NewBillingWebhooks(postgres.NewTxManager(db)), Token: cfg.Billing.WebhookToken.Value(),
		Parse: asaas.ParseBillingDelivery, Limiter: svc.limiter, ClientIP: ratelimit.NewClientIP(cfg.TrustedProxies),
		Pseudonyms: svc.pseudonyms, Log: log,
	})
}

// buildBillingHandlerIf builds Configurações › Plano when billing is wired;
// a nil group is mounted as 404s behind authn.
func buildBillingHandlerIf(log *slog.Logger, svc *appbilling.Service) (*handler.Billing, error) {
	if svc == nil {
		return nil, nil
	}
	return handler.NewBilling(handler.BillingDeps{UseCases: svc, Log: log})
}
