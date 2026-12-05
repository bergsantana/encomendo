package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type providerSub struct {
	in      appbilling.SubscriptionInput
	deleted bool
}

// Provider is Encomendo's Asaas parent account in memory: customers,
// subscriptions and payments, with knobs to fail a call and to move a
// payment as the Dono or Asaas would (Pay, ChargeBack, Generate). It
// records every call by method name, so a test can check that nothing
// reached Asaas.
type Provider struct {
	mu        sync.Mutex
	prefix    string
	seq       int
	customers map[string]appbilling.CustomerInput
	subs      map[string]*providerSub
	payments  map[string]*appbilling.ProviderPayment
	rates     charge.Rates
	webhooks  []appbilling.WebhookInput
	fail      map[string]error
	calls     []string
}

var _ appbilling.Provider = (*Provider)(nil)

// NewProvider returns an empty parent account with no card rates of its
// own (CardRates is ErrProviderUnsupported until SetRates).
func NewProvider() *Provider {
	return &Provider{
		customers: map[string]appbilling.CustomerInput{}, subs: map[string]*providerSub{},
		payments: map[string]*appbilling.ProviderPayment{}, fail: map[string]error{},
	}
}

// WithPrefix makes the ids it hands out start with prefix, so several
// fakes over one database never hand out the same id. It returns p.
func (p *Provider) WithPrefix(prefix string) *Provider {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prefix = prefix
	return p
}

// SetRates makes CardRates answer r.
func (p *Provider) SetRates(r charge.Rates) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rates = r
}

// Fail makes every later call of method fail with err; a nil err clears it.
func (p *Provider) Fail(method string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		delete(p.fail, method)
		return
	}
	p.fail[method] = err
}

// Calls returns the method names called so far, in order.
func (p *Provider) Calls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calls)
}

// Customer returns a customer as last sent.
func (p *Provider) Customer(id string) (appbilling.CustomerInput, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	c, ok := p.customers[id]
	return c, ok
}

// Subscription returns a subscription as last sent, and whether it is
// live (made and not deleted).
func (p *Provider) Subscription(id string) (appbilling.SubscriptionInput, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.subs[id]
	if !ok {
		return appbilling.SubscriptionInput{}, false
	}
	return s.in, !s.deleted
}

// Payment returns a payment as Asaas has it.
func (p *Provider) Payment(id string) (appbilling.ProviderPayment, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pp, ok := p.payments[id]
	if !ok {
		return appbilling.ProviderPayment{}, false
	}
	return *pp, true
}

// Payments returns every payment, in the order they were made.
func (p *Provider) Payments() []appbilling.ProviderPayment {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]appbilling.ProviderPayment, 0, len(p.payments))
	for _, pp := range p.payments {
		out = append(out, *pp)
	}
	slices.SortFunc(out, func(a, b appbilling.ProviderPayment) int { return strings.Compare(a.ID, b.ID) }) // ids are fixed width
	return out
}

// Pay marks a payment paid by method at at, as the Dono paying on Asaas's
// page would.
func (p *Provider) Pay(id string, method billing.Method, at time.Time) {
	p.set(id, func(pp *appbilling.ProviderPayment) {
		pp.Status, pp.Method, pp.PaidAt = appbilling.StatusPaid, method, at
	})
}

// ChargeBack marks a paid payment as charged back and lost.
func (p *Provider) ChargeBack(id string) {
	p.set(id, func(pp *appbilling.ProviderPayment) { pp.Status = appbilling.StatusChargedBack })
}

func (p *Provider) set(id string, fn func(*appbilling.ProviderPayment)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pp, ok := p.payments[id]; ok {
		fn(pp)
	}
}

// begin records a call and returns its injected failure.
func (p *Provider) begin(method string) error {
	p.calls = append(p.calls, method)
	return p.fail[method]
}

func (p *Provider) newID(prefix string) string {
	p.seq++
	return fmt.Sprintf("%s%s_%06d", p.prefix, prefix, p.seq)
}

func notFound(what, id string) error {
	return fmt.Errorf("%s %s: %w", what, id, appbilling.ErrProviderNotFound)
}

// CreateCustomer implements appbilling.Provider.
func (p *Provider) CreateCustomer(_ context.Context, in appbilling.CustomerInput) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("CreateCustomer"); err != nil {
		return "", err
	}
	id := p.newID("cus")
	p.customers[id] = in
	return id, nil
}

// UpdateCustomer implements appbilling.Provider.
func (p *Provider) UpdateCustomer(_ context.Context, id string, in appbilling.CustomerInput) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("UpdateCustomer"); err != nil {
		return err
	}
	if _, ok := p.customers[id]; !ok {
		return notFound("customer", id)
	}
	p.customers[id] = in
	return nil
}

// CreateSubscription implements appbilling.Provider.
func (p *Provider) CreateSubscription(_ context.Context, in appbilling.SubscriptionInput) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("CreateSubscription"); err != nil {
		return "", err
	}
	id := p.newID("sub")
	p.subs[id] = &providerSub{in: in}
	return id, nil
}

func (p *Provider) providerSub(id string, s *providerSub) appbilling.ProviderSubscription {
	return appbilling.ProviderSubscription{ID: id, Cycle: s.in.Cycle, AmountCents: s.in.AmountCents, NextDueDate: s.in.NextDueDate}
}

// FindSubscription implements appbilling.Provider.
func (p *Provider) FindSubscription(_ context.Context, ref string) (appbilling.ProviderSubscription, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("FindSubscription"); err != nil {
		return appbilling.ProviderSubscription{}, err
	}
	for id, s := range p.subs {
		if !s.deleted && s.in.ExternalReference == ref {
			return p.providerSub(id, s), nil
		}
	}
	return appbilling.ProviderSubscription{}, notFound("subscription of", ref)
}

// GetSubscription implements appbilling.Provider.
func (p *Provider) GetSubscription(_ context.Context, id string) (appbilling.ProviderSubscription, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("GetSubscription"); err != nil {
		return appbilling.ProviderSubscription{}, err
	}
	s, ok := p.subs[id]
	if !ok || s.deleted {
		return appbilling.ProviderSubscription{}, notFound("subscription", id)
	}
	return p.providerSub(id, s), nil
}

// UpdateSubscription implements appbilling.Provider.
func (p *Provider) UpdateSubscription(_ context.Context, id string, in appbilling.SubscriptionInput) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("UpdateSubscription"); err != nil {
		return err
	}
	s, ok := p.subs[id]
	if !ok || s.deleted {
		return notFound("subscription", id)
	}
	s.in = in
	for _, pp := range p.payments {
		if pp.SubscriptionID == id && pp.Status == appbilling.StatusPending {
			pp.AmountCents = in.AmountCents // updatePendingPayments
		}
	}
	return nil
}

// DeleteSubscription implements appbilling.Provider.
func (p *Provider) DeleteSubscription(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("DeleteSubscription"); err != nil {
		return err
	}
	s, ok := p.subs[id]
	if !ok || s.deleted {
		return notFound("subscription", id)
	}
	s.deleted = true
	return nil
}

// SubscriptionPayments implements appbilling.Provider.
func (p *Provider) SubscriptionPayments(_ context.Context, id string) ([]appbilling.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("SubscriptionPayments"); err != nil {
		return nil, err
	}
	var out []appbilling.ProviderPayment
	for _, pp := range p.payments {
		if pp.SubscriptionID == id {
			out = append(out, *pp)
		}
	}
	return out, nil
}

// CreatePayment implements appbilling.Provider.
func (p *Provider) CreatePayment(_ context.Context, in appbilling.PaymentInput) (appbilling.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("CreatePayment"); err != nil {
		return appbilling.ProviderPayment{}, err
	}
	if _, ok := p.customers[in.CustomerID]; !ok {
		return appbilling.ProviderPayment{}, &appbilling.RefusedError{Reasons: []string{"Cliente inexistente."}}
	}
	pp := &appbilling.ProviderPayment{
		ID: p.newID("pay"), CustomerID: in.CustomerID, ExternalReference: in.ExternalReference, Status: appbilling.StatusPending,
		AmountCents: in.AmountCents, DueDate: in.DueDate,
	}
	pp.InvoiceURL = "https://asaas.test/i/" + pp.ID
	if in.CardInstallments {
		pp.InstallmentID = p.newID("ins")
	}
	p.payments[pp.ID] = pp
	return *pp, nil
}

// Generate makes the subscription generate a pending payment due on due,
// as Asaas does before each period, and returns it.
func (p *Provider) Generate(subID string, due shared.CivilDate) appbilling.ProviderPayment {
	p.mu.Lock()
	defer p.mu.Unlock()
	pp := appbilling.ProviderPayment{DueDate: due}
	pp.ID, pp.SubscriptionID, pp.Status = p.newID("pay"), subID, appbilling.StatusPending
	if s, ok := p.subs[subID]; ok {
		pp.CustomerID, pp.AmountCents = s.in.CustomerID, s.in.AmountCents
	}
	pp.InvoiceURL = "https://asaas.test/i/" + pp.ID
	p.payments[pp.ID] = &pp
	return pp
}

// GetPayment implements appbilling.Provider.
func (p *Provider) GetPayment(_ context.Context, id string) (appbilling.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("GetPayment"); err != nil {
		return appbilling.ProviderPayment{}, err
	}
	pp, ok := p.payments[id]
	if !ok {
		return appbilling.ProviderPayment{}, notFound("payment", id)
	}
	return *pp, nil
}

// PaymentsByReference implements appbilling.Provider.
func (p *Provider) PaymentsByReference(_ context.Context, ref string) ([]appbilling.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("PaymentsByReference"); err != nil {
		return nil, err
	}
	var out []appbilling.ProviderPayment
	for _, pp := range p.payments {
		if pp.ExternalReference == ref {
			out = append(out, *pp)
		}
	}
	return out, nil
}

func (p *Provider) each(match func(*appbilling.ProviderPayment) bool, fn func(*appbilling.ProviderPayment) error) error {
	n := 0
	for _, pp := range p.payments {
		if match(pp) {
			n++
			if err := fn(pp); err != nil {
				return err
			}
		}
	}
	if n == 0 {
		return notFound("payment", "")
	}
	return nil
}

func cancelUnpaid(pp *appbilling.ProviderPayment) error {
	switch pp.Status {
	case appbilling.StatusDeleted:
		return notFound("payment", pp.ID)
	case appbilling.StatusPending, appbilling.StatusOther:
		pp.Status = appbilling.StatusDeleted
		return nil
	}
	return &appbilling.RefusedError{Reasons: []string{"Só é possível remover cobranças não pagas."}}
}

func refundPaid(pp *appbilling.ProviderPayment) error {
	if pp.Status != appbilling.StatusPaid {
		return &appbilling.RefusedError{Reasons: []string{"Só é possível estornar cobranças pagas."}}
	}
	pp.Status = appbilling.StatusRefunded
	return nil
}

// CancelPayment implements appbilling.Provider.
func (p *Provider) CancelPayment(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("CancelPayment"); err != nil {
		return err
	}
	return p.each(func(pp *appbilling.ProviderPayment) bool { return pp.ID == id }, cancelUnpaid)
}

// CancelInstallment implements appbilling.Provider.
func (p *Provider) CancelInstallment(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("CancelInstallment"); err != nil {
		return err
	}
	return p.each(func(pp *appbilling.ProviderPayment) bool { return pp.InstallmentID == id }, cancelUnpaid)
}

// RefundPayment implements appbilling.Provider.
func (p *Provider) RefundPayment(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("RefundPayment"); err != nil {
		return err
	}
	return p.each(func(pp *appbilling.ProviderPayment) bool { return pp.ID == id }, refundPaid)
}

// RefundInstallment implements appbilling.Provider.
func (p *Provider) RefundInstallment(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("RefundInstallment"); err != nil {
		return err
	}
	return p.each(func(pp *appbilling.ProviderPayment) bool { return pp.InstallmentID == id }, refundPaid)
}

// CardRates implements appbilling.Provider.
func (p *Provider) CardRates(context.Context) (charge.Rates, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("CardRates"); err != nil {
		return charge.Rates{}, err
	}
	if len(p.rates.Bands()) == 0 {
		return charge.Rates{}, appbilling.ErrProviderUnsupported
	}
	return p.rates, nil
}

// EnsureWebhook implements appbilling.Provider.
func (p *Provider) EnsureWebhook(_ context.Context, in appbilling.WebhookInput) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.begin("EnsureWebhook"); err != nil {
		return err
	}
	for _, w := range p.webhooks {
		if w.URL == in.URL {
			return nil
		}
	}
	p.webhooks = append(p.webhooks, in)
	return nil
}

// Webhooks returns the webhooks registered.
func (p *Provider) Webhooks() []appbilling.WebhookInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.webhooks)
}
