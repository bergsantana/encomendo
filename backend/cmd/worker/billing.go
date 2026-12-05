package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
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
// the gated contexts ask, the System and whether billing is on. With
// BILLING_ENABLED off the System needs no Asaas and does one thing: give
// each new store its subscription row (C26); the billing loop does not run.
type billingSide struct {
	plan    storePlan
	system  *appbilling.System
	enabled bool
}

// portsWithBilling is the worker's shared ports with the plan wired, before
// every context it gates, and the billing side.
func portsWithBilling(d workerDeps, docs postgres.DocumentBox) (workerPorts, billingSide, error) {
	ports := newWorkerPorts(d.db, d.cache, docs, d.log)
	billing, err := buildBilling(d.cfg.Billing, ports, d.log)
	if err != nil {
		return workerPorts{}, billingSide{}, err
	}
	ports.plan = billing.plan
	return ports, billing, nil
}

// buildBilling wires billing with BILLING_ENABLED on over Encomendo's own
// (parent) Asaas account and the webhook inbox. Off, the plan is
// inproc.BillingOff, so every feature is included (C16), and the System
// has no Asaas.
func buildBilling(cfg config.Billing, p workerPorts, log *slog.Logger) (billingSide, error) {
	if !cfg.Enabled {
		system, err := appbilling.NewSystem(appbilling.Deps{
			Repo: postgres.NewBillingRepo(), Tx: p.tx, Clock: p.clock, IDs: p.ids, Events: postgres.NewOutbox(),
		})
		return billingSide{plan: inproc.BillingOff{}, system: system}, err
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
		plan: billingPlans{PlanFeatures: inproc.NewPlanFeatures(svc), StorePlan: postgres.NewStorePlan()}, system: system, enabled: true,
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

// addBilling gives w its billing loop with billing on, and the relay its
// billing consumers whatever the switch says: the new store's subscription
// row (C26), Reconcile (which does nothing while off) and the e-mails to
// the Dono, so an event already in the outbox when billing went off is
// still told. A consumer of an event planHandlers already answers
// (billing.store_suspended) runs after it.
func (d workerDeps) addBilling(ports workerPorts, side billingSide, w *worker, consumers map[string]relay.Handler) error {
	notices, err := buildBillingNotices(ports, d.mail, d.cfg.AdminOrigin)
	if err != nil {
		return err
	}
	for name, h := range billingHandlers(side.system, notices) {
		consumers[name] = chain(consumers[name], h)
	}
	if side.enabled {
		w.billing = &billingJobs{stores: postgres.NewPlatformStores(d.platformDB), system: side.system, clock: ports.clock, log: d.log}
	}
	return nil
}

// buildBillingNotices wires the e-mails to the Dono: billing's rows, the
// store's owners through tenancy, and the SMTP mailer.
func buildBillingNotices(p workerPorts, mail appbilling.Mailer, adminOrigin string) (*appbilling.Notices, error) {
	tenancy, err := apptenancy.NewNotices(apptenancy.Deps{
		Tenants: postgres.NewTenants(), Notices: postgres.NewMembers(), Members: postgres.NewMembers(),
		Users: inproc.NewTenancyUsers(appidentity.NewDirectory(postgres.NewUsers())), Tx: p.tx,
	})
	if err != nil {
		return nil, err
	}
	return appbilling.NewNotices(appbilling.NoticeDeps{
		Repo: postgres.NewBillingRepo(), Audience: inproc.NewOwnerRecipients(tenancy), Mail: mail,
		Tx: p.tx, Clock: p.clock, IDs: p.ids, AdminOrigin: adminOrigin,
	})
}

// billingRelaySteps are the System's answers to the outbox
// (appbilling.System).
type billingRelaySteps interface {
	CreateSubscription(ctx context.Context, tenant shared.TenantID) error
	Reconcile(ctx context.Context, tenant shared.TenantID) (appbilling.ReconcileRun, error)
}

// billingMailer sends the e-mails to the Dono (appbilling.Notices).
type billingMailer interface {
	TrialStarted(ctx context.Context, e billing.TrialStarted) error
	Reminder(ctx context.Context, e appbilling.ReminderDue) error
	InvoiceIssued(ctx context.Context, e billing.InvoiceIssued) error
	InvoicePaid(ctx context.Context, e billing.InvoicePaid) error
	PaymentRefunded(ctx context.Context, e appbilling.PaymentRefundDue) error
	StoreSuspended(ctx context.Context, e billing.StoreSuspended) error
	CancelRequested(ctx context.Context, e billing.CancelRequested) error
}

// billingHandlers are the outbox's billing consumers (ADR 0049 sections 2,
// 11 and C22, C26), each acting on the relay's scope's store, never on one
// a payload names:
//   - tenancy.tenant_created gives the new store its one subscription row,
//     with billing on or off; a replay finds it made;
//   - billing.subscription_changed runs Reconcile (C22), which is
//     idempotent;
//   - the others e-mail the Dono, once each (billing_notices).
func billingHandlers(system billingRelaySteps, mail billingMailer) map[string]relay.Handler {
	return map[string]relay.Handler{
		"tenancy.tenant_created": func(ctx context.Context, _ json.RawMessage) error {
			tenant, err := scopeStore(ctx)
			if err != nil {
				return err
			}
			return system.CreateSubscription(ctx, tenant)
		},
		"billing.subscription_changed": func(ctx context.Context, _ json.RawMessage) error {
			tenant, err := scopeStore(ctx)
			if err != nil {
				return err
			}
			_, err = system.Reconcile(ctx, tenant)
			return err
		},
		"billing.trial_started":      notice("billing.trial_started", mail.TrialStarted),
		"billing.reminder_due":       notice("billing.reminder_due", mail.Reminder),
		"billing.invoice_issued":     notice("billing.invoice_issued", mail.InvoiceIssued),
		"billing.invoice_paid":       notice("billing.invoice_paid", mail.InvoicePaid),
		"billing.payment_refund_due": notice("billing.payment_refund_due", mail.PaymentRefunded),
		"billing.store_suspended":    notice("billing.store_suspended", mail.StoreSuspended),
		"billing.cancel_requested":   notice("billing.cancel_requested", mail.CancelRequested),
	}
}

// notice decodes the event name's payload as E and hands it to send, in
// the relay's system scope.
func notice[E any](name string, send func(ctx context.Context, e E) error) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		if _, err := scopeStore(ctx); err != nil {
			return err
		}
		var e E
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode %s: %w", name, err)
		}
		return send(ctx, e)
	}
}

// chain runs first, when there is one, then next, and fails when either
// did: both run, so one failing holds up neither, and the relay retries
// the event whole, which each allows (both are idempotent).
func chain(first, next relay.Handler) relay.Handler {
	if first == nil {
		return next
	}
	return func(ctx context.Context, payload json.RawMessage) error {
		return errors.Join(first(ctx, payload), next(ctx, payload))
	}
}
