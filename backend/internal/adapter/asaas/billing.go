package asaas

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	domcharge "github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// BillingConfig is what the billing client needs besides the Client.
type BillingConfig struct {
	// WebhookToken is the authToken of the parent's webhook: Asaas sends it
	// back in the asaas-access-token header of every event, and the API
	// compares it in constant time (ADR 0049 section 10). Only
	// EnsureWebhook reads it.
	WebhookToken charge.Secret
}

// Billing implements appbilling.Provider on Encomendo's own Asaas account,
// the parent (ADR 0049 section 10): every call carries the Client's parent
// key and no subaccount key, and nothing is split. It shares the Client's
// transport, timeouts and retry rules: reads are retried, writes never are.
type Billing struct {
	c     *Client
	token charge.Secret
}

var _ appbilling.Provider = (*Billing)(nil)

// NewBilling returns the billing provider over c. It fails when c is nil or
// was built without a parent key, which no billing call can do without.
func NewBilling(c *Client, cfg BillingConfig) (*Billing, error) {
	if c == nil {
		return nil, errors.New("asaas: billing needs a client")
	}
	if c.parentKey.IsZero() {
		return nil, errors.New("asaas: billing needs the parent key")
	}
	return &Billing{c: c, token: cfg.WebhookToken}, nil
}

// providerError marks a failure with one of the port's sentinels while
// keeping the transport's own error and its text.
type providerError struct{ kind, cause error }

func (e *providerError) Error() string   { return e.cause.Error() }
func (e *providerError) Unwrap() []error { return []error{e.kind, e.cause} }

// billingErr turns the charge sentinels `do` returns into the port's. A
// refusal keeps only Asaas's reasons, already masked of any document or
// key. A key Asaas rejects (401, 403) is the operator's problem, not the
// Dono's: it is an outage here, so the worker retries and the log shows the
// status.
func billingErr(err error) error {
	var refused *charge.RefusedError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &refused):
		return fmt.Errorf("asaas billing: %w", &appbilling.RefusedError{Reasons: refused.Reasons})
	case errors.Is(err, charge.ErrNotFound):
		return &providerError{appbilling.ErrProviderNotFound, err}
	case errors.Is(err, charge.ErrUnsupported):
		return &providerError{appbilling.ErrProviderUnsupported, err}
	case errors.Is(err, charge.ErrProviderUnauthorized), errors.Is(err, charge.ErrProviderUnavailable):
		return &providerError{appbilling.ErrProviderUnavailable, err}
	}
	return err
}

func notFound(what string) error {
	return fmt.Errorf("asaas billing: %s: %w", what, appbilling.ErrProviderNotFound)
}

// unusable is an answer that is not what the call needs, such as no id.
func unusable(what string) error {
	return fmt.Errorf("asaas billing: %s: %w: unusable answer", what, appbilling.ErrProviderUnavailable)
}

func (b *Billing) send(ctx context.Context, c call) error {
	return billingErr(b.c.do(ctx, c))
}

// Customers.

type billingCustomerRequest struct {
	Name                 string `json:"name"`
	CPFCNPJ              string `json:"cpfCnpj,omitempty"`
	Email                string `json:"email,omitempty"`
	ExternalReference    string `json:"externalReference,omitempty"`
	NotificationDisabled bool   `json:"notificationDisabled"`
}

func customerRequestOf(in appbilling.CustomerInput) billingCustomerRequest {
	return billingCustomerRequest{
		Name: in.Name, CPFCNPJ: in.Document.Reveal(), Email: in.Email,
		ExternalReference: in.ExternalReference,
		// Encomendo sends its own e-mails (ADR 0049 section 10).
		NotificationDisabled: true,
	}
}

// CreateCustomer registers a store with notificationDisabled and its
// subscription id as externalReference. The document is sent and never kept.
func (b *Billing) CreateCustomer(ctx context.Context, in appbilling.CustomerInput) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := b.send(ctx, call{method: http.MethodPost, path: "/customers", body: customerRequestOf(in), out: &out}); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", unusable("create customer")
	}
	return out.ID, nil
}

// UpdateCustomer replaces the customer's name, document and e-mail.
func (b *Billing) UpdateCustomer(ctx context.Context, id string, in appbilling.CustomerInput) error {
	return b.send(ctx, call{method: http.MethodPut, path: "/customers/" + url.PathEscape(id), body: customerRequestOf(in)})
}

// Subscriptions.

type billingSubscriptionRequest struct {
	Customer              string      `json:"customer,omitempty"`
	BillingType           string      `json:"billingType,omitempty"`
	Value                 json.Number `json:"value,omitempty"`
	NextDueDate           string      `json:"nextDueDate,omitempty"`
	Cycle                 string      `json:"cycle,omitempty"`
	Description           string      `json:"description,omitempty"`
	ExternalReference     string      `json:"externalReference,omitempty"`
	UpdatePendingPayments *bool       `json:"updatePendingPayments,omitempty"`
}

type subscriptionDTO struct {
	ID                string `json:"id"`
	Customer          string `json:"customer"`
	Value             money  `json:"value"`
	NextDueDate       string `json:"nextDueDate"`
	Cycle             string `json:"cycle"`
	Status            string `json:"status"`
	Deleted           bool   `json:"deleted"`
	ExternalReference string `json:"externalReference"`
}

// active is a subscription that still renews.
func (d subscriptionDTO) active() bool { return !d.Deleted && (d.Status == "" || d.Status == "ACTIVE") }

func (d subscriptionDTO) toProvider(what string) (appbilling.ProviderSubscription, error) {
	due, err := dateOfAsaas(d.NextDueDate)
	if err != nil || d.ID == "" {
		return appbilling.ProviderSubscription{}, unusable(what)
	}
	return appbilling.ProviderSubscription{ID: d.ID, Cycle: cycleOf(d.Cycle), AmountCents: d.Value.cents, NextDueDate: due}, nil
}

func subscriptionRequestOf(in appbilling.SubscriptionInput) (billingSubscriptionRequest, error) {
	cycle := billingCycle(in.Cycle)
	if cycle == "" {
		return billingSubscriptionRequest{}, fmt.Errorf("asaas billing: unknown cycle %q", in.Cycle)
	}
	if in.NextDueDate.IsZero() {
		return billingSubscriptionRequest{}, errors.New("asaas billing: a subscription needs its next due date")
	}
	return billingSubscriptionRequest{
		Value: FormatCents(in.AmountCents), NextDueDate: in.NextDueDate.String(), Cycle: cycle,
		Description: in.Description,
	}, nil
}

// CreateSubscription makes the subscription that renews the plan, with
// billingType UNDEFINED, and returns its id. After a timeout the caller
// looks it up with FindSubscription before trying again.
func (b *Billing) CreateSubscription(ctx context.Context, in appbilling.SubscriptionInput) (string, error) {
	req, err := subscriptionRequestOf(in)
	if err != nil {
		return "", err
	}
	req.Customer, req.BillingType, req.ExternalReference = in.CustomerID, undefinedBillingType, in.ExternalReference
	var out subscriptionDTO
	if err := b.send(ctx, call{method: http.MethodPost, path: "/subscriptions", body: req, out: &out}); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", unusable("create subscription")
	}
	return out.ID, nil
}

// FindSubscription returns the active subscription made with that
// externalReference. It reads the reference of each answer itself, so a
// filter Asaas ignores can never return another store's subscription.
func (b *Billing) FindSubscription(ctx context.Context, externalReference string) (appbilling.ProviderSubscription, error) {
	if externalReference == "" {
		return appbilling.ProviderSubscription{}, errors.New("asaas billing: find a subscription by an empty reference")
	}
	all, err := listAll[subscriptionDTO](ctx, b, "/subscriptions", url.Values{"externalReference": {externalReference}})
	if err != nil {
		return appbilling.ProviderSubscription{}, err
	}
	for _, d := range all {
		if d.ExternalReference == externalReference && d.active() {
			return d.toProvider("find subscription")
		}
	}
	return appbilling.ProviderSubscription{}, notFound("no active subscription with that reference")
}

// GetSubscription reads a subscription; a deleted one is ErrProviderNotFound
// whether Asaas answers 404 or the object with deleted true.
func (b *Billing) GetSubscription(ctx context.Context, id string) (appbilling.ProviderSubscription, error) {
	var out subscriptionDTO
	if err := b.send(ctx, call{method: http.MethodGet, path: "/subscriptions/" + url.PathEscape(id), out: &out}); err != nil {
		return appbilling.ProviderSubscription{}, err
	}
	if out.Deleted {
		return appbilling.ProviderSubscription{}, notFound("subscription " + id + " is deleted")
	}
	return out.toProvider("get subscription")
}

// UpdateSubscription changes the value, cycle, next due date and description
// of a subscription, and of its pending payments with it.
func (b *Billing) UpdateSubscription(ctx context.Context, id string, in appbilling.SubscriptionInput) error {
	req, err := subscriptionRequestOf(in)
	if err != nil {
		return err
	}
	yes := updatePendingPayments
	req.UpdatePendingPayments = &yes
	return b.send(ctx, call{method: http.MethodPut, path: "/subscriptions/" + url.PathEscape(id), body: req})
}

// DeleteSubscription stops a subscription renewing. One already deleted is
// ErrProviderNotFound.
func (b *Billing) DeleteSubscription(ctx context.Context, id string) error {
	return b.deleted(ctx, "/subscriptions/"+url.PathEscape(id), "o Asaas não removeu a assinatura")
}

// SubscriptionPayments lists the payments a subscription generated, oldest
// due date first.
func (b *Billing) SubscriptionPayments(ctx context.Context, id string) ([]appbilling.ProviderPayment, error) {
	all, err := listAll[paymentDTO](ctx, b, "/subscriptions/"+url.PathEscape(id)+"/payments", nil)
	if err != nil {
		return nil, err
	}
	return billingPayments(all)
}

// Payments.

type billingPaymentRequest struct {
	Customer          string      `json:"customer"`
	BillingType       string      `json:"billingType"`
	Value             json.Number `json:"value,omitempty"`
	InstallmentCount  int         `json:"installmentCount,omitempty"`
	TotalValue        json.Number `json:"totalValue,omitempty"`
	DueDate           string      `json:"dueDate"`
	Description       string      `json:"description,omitempty"`
	ExternalReference string      `json:"externalReference,omitempty"`
}

func (b *Billing) paymentRequest(in appbilling.PaymentInput) (billingPaymentRequest, error) {
	n := max(in.Installments, 1)
	if n > domcharge.MaxInstallments {
		return billingPaymentRequest{}, fmt.Errorf("asaas billing: %d installments, at most %d", n, domcharge.MaxInstallments)
	}
	if n > 1 && !in.CardInstallments {
		return billingPaymentRequest{}, errors.New("asaas billing: only a card is paid in installments")
	}
	req := billingPaymentRequest{
		Customer: in.CustomerID, BillingType: undefinedBillingType, DueDate: b.dueDate(in.DueDate),
		Description: in.Description, ExternalReference: in.ExternalReference,
	}
	if in.CardInstallments {
		req.BillingType = cardBillingType
	}
	if n > 1 {
		req.InstallmentCount, req.TotalValue = n, FormatCents(in.AmountCents)
	} else {
		req.Value = FormatCents(in.AmountCents)
	}
	return req, nil
}

// dueDate is the requested day, or today when none was asked or it has
// passed: Asaas refuses a due date in the past (invalid_dueDate).
func (b *Billing) dueDate(requested shared.CivilDate) string {
	today := shared.DateOf(b.c.now(), zone)
	if requested.IsZero() || requested.Before(today) {
		return today.String()
	}
	return requested.String()
}

// CreatePayment makes one payment off the schedule: billingType UNDEFINED
// for "Pagar", or a card in installments with installmentCount and
// totalValue for 12x. For installments it returns the first payment, with
// its installment id. After a timeout the caller looks the payment up with
// PaymentsByReference before trying again.
func (b *Billing) CreatePayment(ctx context.Context, in appbilling.PaymentInput) (appbilling.ProviderPayment, error) {
	req, err := b.paymentRequest(in)
	if err != nil {
		return appbilling.ProviderPayment{}, err
	}
	var out paymentDTO
	if err := b.send(ctx, call{method: http.MethodPost, path: "/payments", body: req, out: &out}); err != nil {
		return appbilling.ProviderPayment{}, err
	}
	return billingPayment(out, "create payment")
}

// GetPayment reads a payment back.
func (b *Billing) GetPayment(ctx context.Context, id string) (appbilling.ProviderPayment, error) {
	var out paymentDTO
	if err := b.send(ctx, call{method: http.MethodGet, path: "/payments/" + url.PathEscape(id), out: &out}); err != nil {
		return appbilling.ProviderPayment{}, err
	}
	return billingPayment(out, "get payment")
}

// PaymentsByReference lists the payments made with that externalReference:
// every payment of an installment carries it. It compares the reference of
// each answer, as FindSubscription does.
func (b *Billing) PaymentsByReference(ctx context.Context, externalReference string) ([]appbilling.ProviderPayment, error) {
	if externalReference == "" {
		return nil, errors.New("asaas billing: look payments up by an empty reference")
	}
	all, err := listAll[paymentDTO](ctx, b, "/payments", url.Values{"externalReference": {externalReference}})
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(d paymentDTO) bool { return d.ExternalReference != externalReference })
	return billingPayments(all)
}

// CancelPayment deletes a payment nobody paid. One already deleted is
// ErrProviderNotFound.
func (b *Billing) CancelPayment(ctx context.Context, id string) error {
	return b.deleted(ctx, "/payments/"+url.PathEscape(id), "o Asaas não removeu a cobrança")
}

// CancelInstallment deletes the unpaid payments of an installment.
func (b *Billing) CancelInstallment(ctx context.Context, id string) error {
	return b.deleted(ctx, "/installments/"+url.PathEscape(id)+installmentCancelPath, "o Asaas não removeu o parcelamento")
}

// deleted sends a DELETE and checks Asaas says it deleted.
func (b *Billing) deleted(ctx context.Context, path, refusal string) error {
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := b.send(ctx, call{method: http.MethodDelete, path: path, out: &out}); err != nil {
		return err
	}
	if !out.Deleted {
		return fmt.Errorf("asaas billing: %w", &appbilling.RefusedError{Reasons: []string{refusal}})
	}
	return nil
}

// RefundPayment refunds a paid payment in full.
func (b *Billing) RefundPayment(ctx context.Context, id string) error {
	return b.send(ctx, call{method: http.MethodPost, path: "/payments/" + url.PathEscape(id) + "/refund", body: refundRequest{}})
}

// RefundInstallment refunds a paid card installment in full.
func (b *Billing) RefundInstallment(ctx context.Context, id string) error {
	return b.send(ctx, call{method: http.MethodPost, path: "/installments/" + url.PathEscape(id) + "/refund", body: refundRequest{}})
}

// Card rates and webhook.

// CardRates reads the parent's card rates from GET /myAccount/fees. When
// Asaas does not give them it is ErrProviderUnsupported, and the caller
// prices with the configured table.
func (b *Billing) CardRates(ctx context.Context) (domcharge.Rates, error) {
	fees, err := b.c.AccountFees(ctx, b.c.parentKey)
	if err != nil {
		return domcharge.Rates{}, billingErr(err)
	}
	rates, err := domcharge.NewRates([]domcharge.RateBand{
		{UpTo: 1, BasisPoints: fees.CardOneBP},
		{UpTo: 6, BasisPoints: fees.CardUpToSixBP},
		{UpTo: domcharge.MaxInstallments, BasisPoints: fees.CardUpToTwelveBP},
	}, fees.CardFixedCents)
	if err != nil {
		return domcharge.Rates{}, fmt.Errorf("asaas billing: card rates: %w: %w", appbilling.ErrProviderUnsupported, err)
	}
	return rates, nil
}

type webhookDTO struct {
	URL string `json:"url"`
}

// EnsureWebhook registers the parent's webhook at in.URL, with the token and
// the events billing needs, unless a webhook with that URL is already there.
func (b *Billing) EnsureWebhook(ctx context.Context, in appbilling.WebhookInput) error {
	if len(b.token.Reveal()) < appbilling.MinWebhookToken {
		return fmt.Errorf("asaas billing: the webhook token must have at least %d characters", appbilling.MinWebhookToken)
	}
	if in.URL == "" {
		return errors.New("asaas billing: the webhook needs a URL")
	}
	hooks, err := listAll[webhookDTO](ctx, b, "/webhooks", nil)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(hooks, func(h webhookDTO) bool { return h.URL == in.URL }) {
		return nil
	}
	return b.send(ctx, call{method: http.MethodPost, path: "/webhooks", body: webhookRequest{
		Name: billingWebhookName, URL: in.URL, Email: in.Email, Enabled: true, Interrupted: false,
		APIVersion: webhookAPIVer, AuthToken: b.token.Reveal(), SendType: webhookSendType, Events: BillingEvents(),
	}})
}

// Lists and payments.

// listPageSize is the most Asaas allows in a page.
const listPageSize = 100

// pageOf is one page of Asaas's list answers.
type pageOf[T any] struct {
	HasMore bool `json:"hasMore"`
	Data    []T  `json:"data"`
}

// listAll reads a list endpoint page by page.
func listAll[T any](ctx context.Context, b *Billing, path string, query url.Values) ([]T, error) {
	var all []T
	for offset := 0; ; offset += listPageSize {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("offset", strconv.Itoa(offset))
		q.Set("limit", strconv.Itoa(listPageSize))
		var page pageOf[T]
		if err := b.send(ctx, call{method: http.MethodGet, path: path, query: q, out: &page}); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if !page.HasMore || len(page.Data) == 0 {
			return all, nil
		}
	}
}

func billingPayments(all []paymentDTO) ([]appbilling.ProviderPayment, error) {
	out := make([]appbilling.ProviderPayment, 0, len(all))
	for _, d := range all {
		p, err := billingPayment(d, "payment")
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b appbilling.ProviderPayment) int {
		return cmp.Or(compareDates(a.DueDate, b.DueDate), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func compareDates(a, b shared.CivilDate) int {
	switch {
	case a.Before(b):
		return -1
	case b.Before(a):
		return 1
	}
	return 0
}

// billingPayment converts one Asaas payment to the port's. The method is
// known once the payment is paid; an unreadable answer is an outage, as for
// charges.
func billingPayment(d paymentDTO, what string) (appbilling.ProviderPayment, error) {
	if d.ID == "" {
		return appbilling.ProviderPayment{}, unusable(what)
	}
	due, err := dateOfAsaas(d.DueDate)
	if err != nil {
		return appbilling.ProviderPayment{}, unusable(what)
	}
	p := appbilling.ProviderPayment{
		ID: d.ID, InstallmentID: d.Installment, SubscriptionID: d.Subscription, CustomerID: d.Customer,
		ExternalReference: d.ExternalReference, AmountCents: d.Value.cents, DueDate: due, InvoiceURL: d.InvoiceURL,
	}
	cb := ""
	if d.Chargeback != nil {
		cb = d.Chargeback.Status
	}
	p.Status = billingStatusFor(d.Status, d.Deleted, cb, d.Chargeback != nil)
	switch p.Status {
	case appbilling.StatusPaid, appbilling.StatusRefunded, appbilling.StatusChargedBack:
		p.Method = methodOf(d.BillingType)
	}
	for _, text := range []string{d.PaymentDate, d.ClientPaymentDate, d.ConfirmedDate} {
		if text == "" {
			continue
		}
		if p.PaidAt, err = parseTime(text); err != nil {
			return appbilling.ProviderPayment{}, unusable(what)
		}
		break
	}
	return p, nil
}

// dateOfAsaas reads a day as Asaas writes it; the empty text is the zero
// date.
func dateOfAsaas(text string) (shared.CivilDate, error) {
	if text == "" {
		return shared.CivilDate{}, nil
	}
	return shared.ParseCivilDate(text)
}
