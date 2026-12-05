package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// billingPlans is the plan with billing on: app/billing answers the
// system paths (campaign sends, conversions), and store_plan() (0046) any
// store page scope.
type billingPlans struct {
	*inproc.PlanFeatures
	*postgres.StorePlan
}

// billingSide is what the worker builds of billing (ADR 0049): the plan
// the gated contexts ask, and, with BILLING_ENABLED on, the System the
// billing loop runs (docs/plans/plans-and-billing.md, PR 9).
type billingSide struct {
	plan   storePlan
	system *appbilling.System
}

// portsWithBilling is the worker's shared ports with the plan wired, before
// every context it gates. The billing loop that runs the System is
// docs/plans/plans-and-billing.md's PR 9.
func portsWithBilling(d workerDeps, docs postgres.DocumentBox) (workerPorts, error) {
	ports := newWorkerPorts(d.db, d.cache, docs, d.log)
	billing, err := buildBilling(d.cfg.Billing, ports, d.log)
	if err != nil {
		return workerPorts{}, err
	}
	ports.plan = billing.plan
	return ports, nil
}

// buildBilling wires billing with BILLING_ENABLED on over Encomendo's own
// (parent) Asaas account and the webhook inbox, and returns
// inproc.BillingOff and no System otherwise: every feature is included and
// nothing of billing runs (C16).
func buildBilling(cfg config.Billing, p workerPorts, log *slog.Logger) (billingSide, error) {
	if !cfg.Enabled {
		return billingSide{plan: inproc.BillingOff{}}, nil
	}
	d, err := billingDeps(cfg, p, log)
	if err != nil {
		return billingSide{}, err
	}
	svc, err := appbilling.NewService(d)
	if err != nil {
		return billingSide{}, err
	}
	system, err := appbilling.NewSystem(d)
	if err != nil {
		return billingSide{}, err
	}
	return billingSide{
		plan: billingPlans{PlanFeatures: inproc.NewPlanFeatures(svc), StorePlan: postgres.NewStorePlan()}, system: system,
	}, nil
}

// billingDeps are the ports of the billing Service and System as the
// worker runs them.
func billingDeps(cfg config.Billing, p workerPorts, log *slog.Logger) (appbilling.Deps, error) {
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
		return appbilling.Deps{}, fmt.Errorf("ASAAS_CARD_RATES: %w", err)
	}
	live, err := shared.ParseCivilDate(cfg.LiveSince.Format(time.DateOnly))
	if err != nil {
		return appbilling.Deps{}, fmt.Errorf("BILLING_LIVE_SINCE: %w", err)
	}
	return appbilling.Deps{
		Repo: postgres.NewBillingRepo(), Provider: provider, Idempotency: postgres.NewIdempotency(), Tx: p.tx,
		Clock: p.clock, IDs: p.ids, Events: postgres.NewOutbox(), FallbackRates: rates, Enabled: true,
		Inbox: postgres.NewBillingInbox(), Parse: asaas.ParseBillingWebhook, LiveSince: live,
		Webhook: appbilling.WebhookInput{URL: cfg.WebhookURL(), Email: cfg.WebhookEmail},
	}, nil
}
