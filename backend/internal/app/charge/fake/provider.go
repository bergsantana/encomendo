package fake

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

// Call is one call the Provider fake took, with the key it was made with
// (empty for CreateAccount), so a test sees which store's key was used.
type Call struct {
	Method string
	Key    string
	// Arg is the payment, installment or customer id the call named.
	Arg string
}

// Provider is an in-memory appcharge.Provider: payments live in a map, and
// the test makes the "client" pay or the owner refund with Pay and Refund.
// It follows the port's rules: money is cents, a key it did not issue (or
// one told to be rejected) is ErrProviderUnauthorized, an unknown payment is
// ErrNotFound, and errors carry no secret.
type Provider struct {
	mu        sync.Mutex
	clock     appshared.Clock
	n         int
	calls     []Call
	keys      map[string]string // the keys issued, to their account id
	rejected  map[string]bool
	failures  map[string]error
	payments  map[string]*appcharge.ProviderPayment
	order     []string
	customers []appcharge.CustomerInput
	accounts  []appcharge.AccountInput
	status    appcharge.AccountStatus
	fees      *appcharge.Fees
	antic     *bool
	// DropReturn makes CreatePayment answer ReturnDropped for a card.
	DropReturn bool
	// WalletID is the wallet CreateAccount answers.
	WalletID string
	// OnCreatePayment, when set, runs inside CreatePayment, so a test can
	// change the world while a payment is being made.
	OnCreatePayment func()
}

var _ appcharge.Provider = (*Provider)(nil)

// NewProvider returns a provider with no account, whose account status is
// approved once an account is opened, with no fees and no anticipation
// endpoint (both ErrUnsupported until SetFees and SetAnticipationState).
func NewProvider(clock appshared.Clock) *Provider {
	return &Provider{
		clock: clock, keys: map[string]string{}, rejected: map[string]bool{}, failures: map[string]error{},
		payments: map[string]*appcharge.ProviderPayment{}, WalletID: "wallet-store",
		status: appcharge.AccountStatus{State: appcharge.AccountApproved},
	}
}

// FailWith makes every later call of method (such as "CreatePayment") return
// err; nil heals it.
func (p *Provider) FailWith(method string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		delete(p.failures, method)
		return
	}
	p.failures[method] = err
}

// RejectKey makes the provider refuse key from now on, as Asaas does for a
// key disabled for lack of use.
func (p *Provider) RejectKey(key string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rejected[key] = true
}

// SetStatus sets what AccountStatus answers.
func (p *Provider) SetStatus(s appcharge.AccountStatus) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.status = s
}

// SetFees makes AccountFees answer f; nil makes it ErrUnsupported again.
func (p *Provider) SetFees(f *appcharge.Fees) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fees = f
}

// SetAnticipationState makes the anticipation endpoints answer, with the
// state on; nil makes them ErrUnsupported.
func (p *Provider) SetAnticipationState(on *bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.antic = on
}

// Calls returns every call so far, oldest first.
func (p *Provider) Calls() []Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.calls)
}

// Count returns how many calls of method were made.
func (p *Provider) Count(method string) int {
	n := 0
	for _, c := range p.Calls() {
		if c.Method == method {
			n++
		}
	}
	return n
}

// Customers returns the payers created, with their documents, so a test can
// check they reached the provider and nothing else.
func (p *Provider) Customers() []appcharge.CustomerInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.customers)
}

// Accounts returns the account inputs CreateAccount took.
func (p *Provider) Accounts() []appcharge.AccountInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.accounts)
}

// Payment returns a copy of the payment, and whether it exists.
func (p *Provider) Payment(id string) (appcharge.ProviderPayment, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pay, ok := p.payments[id]
	if !ok {
		return appcharge.ProviderPayment{}, false
	}
	return clone(*pay), true
}

func clone(p appcharge.ProviderPayment) appcharge.ProviderPayment {
	p.Splits = slices.Clone(p.Splits)
	p.Refunds = slices.Clone(p.Refunds)
	return p
}

// enter records the call and returns the injected failure, or the rejection
// of key.
func (p *Provider) enter(method, key, arg string) error {
	p.calls = append(p.calls, Call{Method: method, Key: key, Arg: arg})
	if err := p.failures[method]; err != nil {
		return err
	}
	if method == "CreateAccount" {
		return nil
	}
	if _, ok := p.keys[key]; !ok || p.rejected[key] {
		return fmt.Errorf("fake provider: %w", appcharge.ErrProviderUnauthorized)
	}
	return nil
}

func (p *Provider) next(prefix string) string {
	p.n++
	return fmt.Sprintf("%s_%04d", prefix, p.n)
}

func (p *Provider) now() time.Time { return p.clock.Now() }

// CreateAccount implements appcharge.Provider.
func (p *Provider) CreateAccount(_ context.Context, in appcharge.AccountInput) (appcharge.CreatedAccount, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("CreateAccount", "", ""); err != nil {
		return appcharge.CreatedAccount{}, err
	}
	key, id := p.next("$aact_key"), p.next("acc")
	p.keys[key] = id
	p.accounts = append(p.accounts, in)
	return appcharge.CreatedAccount{ProviderAccountID: id, WalletID: p.WalletID, APIKey: appcharge.NewSecret(key)}, nil
}

// AccountStatus implements appcharge.Provider.
func (p *Provider) AccountStatus(_ context.Context, key appcharge.Secret) (appcharge.AccountStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("AccountStatus", key.Reveal(), ""); err != nil {
		return appcharge.AccountStatus{}, err
	}
	return p.status, nil
}

// AccountFees implements appcharge.Provider.
func (p *Provider) AccountFees(_ context.Context, key appcharge.Secret) (appcharge.Fees, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("AccountFees", key.Reveal(), ""); err != nil {
		return appcharge.Fees{}, err
	}
	if p.fees == nil {
		return appcharge.Fees{}, appcharge.ErrUnsupported
	}
	return *p.fees, nil
}

// Anticipation implements appcharge.Provider.
func (p *Provider) Anticipation(_ context.Context, key appcharge.Secret) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("Anticipation", key.Reveal(), ""); err != nil {
		return false, err
	}
	if p.antic == nil {
		return false, appcharge.ErrUnsupported
	}
	return *p.antic, nil
}

// SetAnticipation implements appcharge.Provider.
func (p *Provider) SetAnticipation(_ context.Context, key appcharge.Secret, enabled bool) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("SetAnticipation", key.Reveal(), ""); err != nil {
		return false, err
	}
	if p.antic == nil {
		return false, appcharge.ErrUnsupported
	}
	*p.antic = enabled
	return enabled, nil
}

// CreateCustomer implements appcharge.Provider.
func (p *Provider) CreateCustomer(_ context.Context, key appcharge.Secret, in appcharge.CustomerInput) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("CreateCustomer", key.Reveal(), ""); err != nil {
		return "", err
	}
	p.customers = append(p.customers, in)
	return p.next("cus"), nil
}

// CreatePayment implements appcharge.Provider. A card in installments is one
// installment of that many payments, the cents going to the first.
func (p *Provider) CreatePayment(_ context.Context, key appcharge.Secret, in appcharge.PaymentInput) (appcharge.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("CreatePayment", key.Reveal(), in.ExternalReference); err != nil {
		return appcharge.ProviderPayment{}, err
	}
	if p.OnCreatePayment != nil {
		p.OnCreatePayment()
	}
	n := max(in.Installments, 1)
	installment := ""
	if n > 1 {
		installment = p.next("ins")
	}
	each := in.AmountCents / int64(n)
	var first appcharge.ProviderPayment
	for i := 1; i <= n; i++ {
		amount := each
		if i == 1 {
			amount = in.AmountCents - each*int64(n-1)
		}
		pay := &appcharge.ProviderPayment{
			ID: p.next("pay"), InstallmentID: installment, InstallmentNumber: i, CustomerID: in.CustomerID, Status: appcharge.StatusPending,
			RawStatus: "PENDING", Method: in.Method, AmountCents: amount, DueDate: in.DueDate, ExternalReference: in.ExternalReference,
			Splits: []appcharge.ProviderSplit{{ID: p.next("spl"), WalletID: in.Split.WalletID, AmountCents: in.Split.FeeCents / int64(n)}},
		}
		if in.Method == appcharge.MethodCard {
			pay.InvoiceURL = "https://asaas.test/i/" + pay.ID
		}
		p.payments[pay.ID] = pay
		p.order = append(p.order, pay.ID)
		if i == 1 {
			first = clone(*pay)
			first.ReturnDropped = in.Method == appcharge.MethodCard && p.DropReturn
		}
	}
	return first, nil
}

// PixCode implements appcharge.Provider: a code that lasts until 23:59 of
// the day, as Asaas does for an account with no Pix key.
func (p *Provider) PixCode(_ context.Context, key appcharge.Secret, id string) (appcharge.PixCode, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("PixCode", key.Reveal(), id); err != nil {
		return appcharge.PixCode{}, err
	}
	if _, ok := p.payments[id]; !ok {
		return appcharge.PixCode{}, appcharge.ErrNotFound
	}
	now := p.now()
	end := time.Date(now.Year(), now.Month(), now.Day(), 23, 59, 59, 0, time.UTC)
	return appcharge.PixCode{Payload: "00020126-" + id, ImagePNGBase64: "iVBORw0KGgo=", ExpiresAt: end}, nil
}

// GetPayment implements appcharge.Provider.
func (p *Provider) GetPayment(_ context.Context, key appcharge.Secret, id string) (appcharge.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("GetPayment", key.Reveal(), id); err != nil {
		return appcharge.ProviderPayment{}, err
	}
	pay, ok := p.payments[id]
	if !ok {
		return appcharge.ProviderPayment{}, appcharge.ErrNotFound
	}
	return clone(*pay), nil
}

// ListInstallmentPayments implements appcharge.Provider.
func (p *Provider) ListInstallmentPayments(_ context.Context, key appcharge.Secret, id string) ([]appcharge.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("ListInstallmentPayments", key.Reveal(), id); err != nil {
		return nil, err
	}
	var out []appcharge.ProviderPayment
	for _, pid := range p.order {
		if pay := p.payments[pid]; pay.InstallmentID == id {
			out = append(out, clone(*pay))
		}
	}
	if len(out) == 0 {
		return nil, appcharge.ErrNotFound
	}
	return out, nil
}

// CancelPayment implements appcharge.Provider: a paid payment is refused.
func (p *Provider) CancelPayment(_ context.Context, key appcharge.Secret, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("CancelPayment", key.Reveal(), id); err != nil {
		return err
	}
	pay, ok := p.payments[id]
	if !ok {
		return appcharge.ErrNotFound
	}
	if pay.Status != appcharge.StatusPending && pay.Status != appcharge.StatusOverdue {
		return &appcharge.RefusedError{Reasons: []string{"A cobrança não pode ser removida."}}
	}
	pay.Status, pay.RawStatus, pay.Deleted = appcharge.StatusDeleted, "DELETED", true
	return nil
}

// CancelInstallment implements appcharge.Provider.
func (p *Provider) CancelInstallment(_ context.Context, key appcharge.Secret, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("CancelInstallment", key.Reveal(), id); err != nil {
		return err
	}
	found := false
	for _, pay := range p.payments {
		if pay.InstallmentID != id {
			continue
		}
		found = true
		if pay.Status == appcharge.StatusPending {
			pay.Status, pay.RawStatus, pay.Deleted = appcharge.StatusDeleted, "DELETED", true
		}
	}
	if !found {
		return appcharge.ErrNotFound
	}
	return nil
}

// RefundPayment implements appcharge.Provider: it records a done refund of
// the amount (everything when zero) with the split refunds named.
func (p *Provider) RefundPayment(_ context.Context, key appcharge.Secret, id string, in appcharge.RefundInput) (appcharge.ProviderPayment, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("RefundPayment", key.Reveal(), id); err != nil {
		return appcharge.ProviderPayment{}, err
	}
	pay, ok := p.payments[id]
	if !ok {
		return appcharge.ProviderPayment{}, appcharge.ErrNotFound
	}
	if !pay.Status.IsPaid() {
		return appcharge.ProviderPayment{}, &appcharge.RefusedError{Reasons: []string{"Só é possível devolver uma cobrança paga."}}
	}
	p.refundLocked(pay, in.AmountCents, in.SplitRefunds)
	return clone(*pay), nil
}

func (p *Provider) refundLocked(pay *appcharge.ProviderPayment, cents int64, splits []appcharge.SplitRefund) {
	if cents == 0 {
		cents = pay.AmountCents - pay.RefundedCents()
	}
	pay.Refunds = append(pay.Refunds, appcharge.ProviderRefund{AmountCents: cents, Done: true, At: p.now(), Splits: slices.Clone(splits)})
	if pay.RefundedCents() >= pay.AmountCents {
		pay.Status, pay.RawStatus = appcharge.StatusRefunded, "REFUNDED"
	}
}

// RefundInstallment implements appcharge.Provider: every payment goes back
// whole.
func (p *Provider) RefundInstallment(_ context.Context, key appcharge.Secret, id string, _ appcharge.RefundInput) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.enter("RefundInstallment", key.Reveal(), id); err != nil {
		return err
	}
	found := false
	for _, pay := range p.payments {
		if pay.InstallmentID == id && pay.Status.IsPaid() {
			found = true
			p.refundLocked(pay, 0, nil)
		}
	}
	if !found {
		return appcharge.ErrNotFound
	}
	return nil
}

// Pay makes the client pay: a payment, or every payment of the installment
// it belongs to, becomes confirmed (a card) or received (a Pix).
func (p *Provider) Pay(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setPaid(id, false)
}

// Receive makes the money of a confirmed payment (and its installment) land.
func (p *Provider) Receive(id string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setPaid(id, true)
}

func (p *Provider) setPaid(id string, settled bool) {
	base := p.payments[id]
	if base == nil {
		return
	}
	for _, pay := range p.payments {
		if pay.ID != id && (base.InstallmentID == "" || pay.InstallmentID != base.InstallmentID) {
			continue
		}
		status, raw := appcharge.StatusConfirmed, "CONFIRMED"
		if pay.Method == appcharge.MethodPix || settled {
			status, raw = appcharge.StatusReceived, "RECEIVED"
		}
		pay.Status, pay.RawStatus, pay.PaidAt = status, raw, p.now()
	}
}

// SetPaymentStatus sets one payment's status, for the cases Pay does not
// cover (overdue, chargeback and the like).
func (p *Provider) SetPaymentStatus(id string, s appcharge.PaymentStatus) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pay := p.payments[id]; pay != nil {
		pay.Status = s
	}
}

// Refund records, as if done in Asaas itself, a refund of cents on a
// payment, with the fee given back.
func (p *Provider) Refund(id string, cents int64, fee int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pay := p.payments[id]
	if pay == nil {
		return
	}
	var splits []appcharge.SplitRefund
	if fee > 0 && len(pay.Splits) > 0 {
		splits = []appcharge.SplitRefund{{SplitID: pay.Splits[0].ID, AmountCents: fee}}
	}
	p.refundLocked(pay, cents, splits)
}

// Tamper changes a stored payment in place, for a test that needs Asaas to
// say something the use cases must not trust.
func (p *Provider) Tamper(id string, change func(*appcharge.ProviderPayment)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if pay := p.payments[id]; pay != nil {
		change(pay)
	}
}
