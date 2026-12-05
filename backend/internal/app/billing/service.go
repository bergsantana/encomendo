package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const (
	// idempotencyTTL is how long a key is remembered (ADR 0030).
	idempotencyTTL = 24 * time.Hour
	// settleAfter is how long a payment waits for its webhook before the
	// worker reads it back (ADR 0049 section 11), and how soon Pay asks the
	// worker to look.
	settleAfter = 15 * time.Minute
	// maxSteps bounds the domain's catch-up loops (Advance, Reconcile) in
	// one transaction. Each answers StepNone within a few steps; more means
	// a bug, never a reason to spin.
	maxSteps = 24
	// invoicePageMax is the longest page of Faturas.
	invoicePageMax = 100
)

// Deps are the ports of Service and System.
type Deps struct {
	Repo        Repository
	Provider    Provider
	Idempotency appshared.Idempotency
	Tx          appshared.TxManager
	Clock       appshared.Clock
	IDs         appshared.IDGenerator
	Events      appshared.EventPublisher
	// FallbackRates is the configured card rates table (ASAAS_CARD_RATES),
	// for when the parent's /myAccount/fees gives none (C11).
	FallbackRates charge.Rates
	// Enabled is BILLING_ENABLED (C16). Off, every staff use case answers
	// ErrBillingOff, Features includes everything and System does nothing.
	Enabled bool

	// The System's alone.

	// Inbox and Parse read the parent's webhook events.
	Inbox Inbox
	Parse WebhookParser
	// LiveSince is BILLING_LIVE_SINCE: no trial starts before it.
	LiveSince shared.CivilDate
	// Webhook is the parent's webhook EnsureWebhook registers.
	Webhook WebhookInput
}

// core holds what Service and System share: the ports and the steps that
// load, change and save a subscription.
type core struct{ d Deps }

type dep struct {
	name    string
	missing bool
}

// missing names the first dependency d lacks. A System with billing off
// runs only CreateSubscription (C26), so it needs no Asaas: Provider,
// FallbackRates, Inbox and Parse are required only with billing on.
func (d Deps) missing(system bool) error {
	checks := []dep{
		{"Repo", d.Repo == nil}, {"Tx", d.Tx == nil}, {"Clock", d.Clock == nil},
		{"IDs", d.IDs == nil}, {"Events", d.Events == nil},
	}
	if d.Enabled || !system {
		checks = append(checks, dep{"Provider", d.Provider == nil}, dep{"FallbackRates", len(d.FallbackRates.Bands()) == 0})
	}
	if system && d.Enabled {
		checks = append(checks, dep{"Inbox", d.Inbox == nil}, dep{"Parse", d.Parse == nil})
	} else if !system {
		checks = append(checks, dep{"Idempotency", d.Idempotency == nil})
	}
	for _, c := range checks {
		if c.missing {
			return fmt.Errorf("billing: %s is required", c.name)
		}
	}
	return nil
}

// state is a subscription with what its decisions read.
type state struct {
	cat      *billing.Catalogue
	sub      *billing.Subscription
	invoices []*billing.Invoice
}

// load reads the catalogue, the store's subscription and its ledger, in
// the transaction of ctx.
func (c core) load(ctx context.Context, tenant shared.TenantID) (*state, error) {
	cat, err := c.d.Repo.Catalogue(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the plan catalogue: %w", err)
	}
	sub, err := c.d.Repo.Subscription(ctx, tenant)
	if err != nil {
		return nil, err
	}
	invoices, err := c.d.Repo.Ledger(ctx, sub)
	if err != nil {
		return nil, fmt.Errorf("read the invoices: %w", err)
	}
	return &state{cat: cat, sub: sub, invoices: invoices}, nil
}

// changes is what one or more transitions ask to save and publish.
type changes struct {
	changed bool
	issued  []*billing.Invoice
	dirty   []*billing.Invoice
	events  []appshared.Event
	// subscriptionChanged is published once, last.
	subscriptionChanged bool
}

// take adds a transition's outcome, and its new invoice to st's ledger.
func (ch *changes) take(st *state, out billing.Outcome) {
	if !out.Changed() {
		return
	}
	ch.changed = true
	if out.Issued != nil {
		ch.issued = append(ch.issued, out.Issued)
		st.invoices = append(st.invoices, out.Issued)
	}
	ch.dirty = append(ch.dirty, out.Voided...)
	for _, e := range out.Events {
		if _, ok := e.(billing.SubscriptionChanged); ok {
			ch.subscriptionChanged = true
			continue
		}
		ch.events = append(ch.events, e)
	}
}

// touch marks an invoice changed in place (paid, re-dated, reopened).
func (ch *changes) touch(inv *billing.Invoice) {
	ch.changed = true
	ch.dirty = append(ch.dirty, inv)
}

// save writes what ch holds, in this order: the subscription first, since
// subscriptions_staff_guard refuses a plan change while a proration is
// open and reads the subscription a proration insert checks (0045); then
// the invoices changed, so a voided one frees its period for the one
// issued again; then the new invoices; then the events, the subscription's
// change last. It writes nothing when nothing changed.
func (c core) save(ctx context.Context, st *state, ch *changes) error {
	if !ch.changed {
		return nil
	}
	if err := c.d.Repo.SaveSubscription(ctx, st.sub, st.sub.NextActionAt(st.invoices)); err != nil {
		return fmt.Errorf("save the subscription: %w", err)
	}
	seen := map[shared.ID]bool{}
	for _, inv := range ch.dirty {
		if seen[inv.ID()] {
			continue
		}
		seen[inv.ID()] = true
		if err := c.d.Repo.SaveInvoice(ctx, inv); err != nil {
			return fmt.Errorf("save invoice %s: %w", inv.ID(), err)
		}
	}
	for _, inv := range ch.issued {
		if err := c.d.Repo.InsertInvoice(ctx, inv); err != nil {
			return fmt.Errorf("issue a %s invoice: %w", inv.Kind(), err)
		}
	}
	return c.publish(ctx, ch)
}

func (c core) publish(ctx context.Context, ch *changes) error {
	for _, e := range ch.events {
		if err := c.d.Events.Publish(ctx, e); err != nil {
			return err
		}
	}
	if ch.subscriptionChanged {
		return c.d.Events.Publish(ctx, billing.SubscriptionChanged{})
	}
	return nil
}

// newID is a fresh id for an invoice or a payment.
func (c core) newID() shared.ID { return c.d.IDs.NewID() }

// rates returns Encomendo's own card rates, from the parent account when
// Asaas gives them, else the configured table (C11). It never fails: the
// Dono's price is the same kind of number either way.
func (c core) rates(ctx context.Context) charge.Rates {
	r, err := c.d.Provider.CardRates(ctx)
	if err != nil || len(r.Bands()) == 0 {
		return c.d.FallbackRates
	}
	return r
}

// Service implements the staff use cases of Configurações › Plano, and
// Features for the other contexts. Plan needs settings:read; everything
// else billing:manage, the Dono's alone (C14).
type Service struct{ core }

// NewService returns a Service over d, or an error naming the first
// dependency missing.
func NewService(d Deps) (*Service, error) {
	if err := d.missing(false); err != nil {
		return nil, err
	}
	return &Service{core{d: d}}, nil
}

// staff authorizes the caller for perm and refuses while billing is off.
func (s *Service) staff(ctx context.Context, perm identity.Permission) (shared.Principal, error) {
	by, err := authz.Require(ctx, perm)
	if err != nil {
		return shared.Principal{}, err
	}
	if !s.d.Enabled {
		return shared.Principal{}, ErrBillingOff
	}
	return by, nil
}

// System implements the worker's billing steps, each in one store's system
// scope (authz.RequireSystem), refusing any other store.
type System struct{ core }

// NewSystem returns a System over d, or an error naming the first
// dependency missing. With d.Enabled false it needs only Repo, Tx, Clock,
// IDs and Events: every step but CreateSubscription then does nothing.
func NewSystem(d Deps) (*System, error) {
	if err := d.missing(true); err != nil {
		return nil, err
	}
	return &System{core{d: d}}, nil
}

// requireStore checks that the caller is tenant's system principal, in
// that store's system scope.
func requireStore(ctx context.Context, tenant shared.TenantID) error {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return err
	}
	if p.TenantID() != tenant {
		return fmt.Errorf("billing: call for another store: %w", shared.ErrForbidden)
	}
	return nil
}

// asSystem returns ctx with the store's system principal and scope: the
// one staff path that needs it is Pay recording Asaas's answer, since only
// the system updates a payment (0045).
func asSystem(ctx context.Context, tenant shared.TenantID) (context.Context, error) {
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		return nil, err
	}
	return authz.WithPrincipal(ctx, p), nil
}

// isNotFound reports whether err says an object is gone at Asaas.
func isNotFound(err error) bool { return errors.Is(err, ErrProviderNotFound) }
