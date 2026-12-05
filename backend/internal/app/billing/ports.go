package billing

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Repository keeps the billing context's rows (0045): the catalogue, the
// store's one subscription, its invoices and their payments, and the
// e-mails already sent. Every method but Catalogue takes the tenant of the
// transaction's scope, a staff or system scope of that store, and refuses
// any other (the store page and the client scopes read none of it). What a
// staff scope may write is narrowed by the database (0045's policies and
// subscriptions_staff_guard); the repository passes its refusals on.
type Repository interface {
	// Catalogue returns the plan catalogue, every version, checked by
	// billing.NewCatalogue. Any scope may read it.
	Catalogue(ctx context.Context) (*billing.Catalogue, error)
	// Subscription returns the store's subscription, or
	// ErrSubscriptionNotFound.
	Subscription(ctx context.Context, tenant shared.TenantID) (*billing.Subscription, error)
	// CreateSubscription stores a store's first subscription with its next
	// action (zero for none). It returns an error matching
	// shared.ErrConflict when the store already has one. A staff scope may
	// store only what billing.New makes.
	CreateSubscription(ctx context.Context, s *billing.Subscription, next time.Time) error
	// SaveSubscription writes the subscription and its next action (zero
	// for none) when its stored version is still s.Version(); the stored
	// version then becomes s.Version()+1. It returns
	// shared.ErrVersionConflict otherwise. From a staff scope the next
	// action only moves earlier, and never from none: a later one is kept.
	SaveSubscription(ctx context.Context, s *billing.Subscription, next time.Time) error
	// ScheduleNext writes only the next action (zero for none), with no
	// version change: exactly from the system scope, and only earlier,
	// never from none, from a staff scope (Pay asks the worker to look in
	// 15 minutes).
	ScheduleNext(ctx context.Context, tenant shared.TenantID, next time.Time) error
	// Ledger returns what the subscription's decisions read: its open
	// invoices, and its paid ones whose period ends after the current
	// period's start (all its paid ones while it has no period), oldest
	// issued first. Void invoices are left out.
	Ledger(ctx context.Context, s *billing.Subscription) ([]*billing.Invoice, error)
	// Invoice returns one invoice of the store, or ErrInvoiceNotFound.
	Invoice(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Invoice, error)
	// InsertInvoice stores a new invoice. It returns an error matching
	// shared.ErrConflict when the subscription already has an invoice of
	// that kind, not void, for that period start. A staff scope may insert
	// only an open proration (subscription active) or reactivation
	// (subscription cancelled).
	InsertInvoice(ctx context.Context, inv *billing.Invoice) error
	// SaveInvoice writes the invoice's period, due date, state, payment
	// time and void reason when its stored version is still inv.Version();
	// the stored version then becomes inv.Version()+1. It returns
	// shared.ErrVersionConflict otherwise. Only the system scope may.
	SaveInvoice(ctx context.Context, inv *billing.Invoice) error
	// Invoices returns a page of the store's invoices, void ones included,
	// newest issued first, at most limit, after cursor (the empty cursor is
	// the first page), and the cursor of the next page ("" on the last). A
	// cursor the repository did not issue is a ValidationError on
	// "cursor".
	Invoices(ctx context.Context, tenant shared.TenantID, cursor string, limit int) ([]*billing.Invoice, string, error)
	// Payment returns one payment of the store, or ErrPaymentNotFound.
	Payment(ctx context.Context, tenant shared.TenantID, id shared.ID) (*billing.Payment, error)
	// PaymentByAsaas returns the store's payment with that Asaas payment
	// id, or that Asaas installment id, or ErrPaymentNotFound.
	PaymentByAsaas(ctx context.Context, tenant shared.TenantID, asaasID string) (*billing.Payment, error)
	// InvoicePayments returns the payments of an invoice, oldest first.
	InvoicePayments(ctx context.Context, tenant shared.TenantID, invoice shared.ID) ([]*billing.Payment, error)
	// InsertPayment stores a new payment. A staff scope may insert only a
	// one-off or installments payment being created, for an open invoice,
	// at its amount. Asaas's ids are unique: another row with the same one
	// is a conflict.
	InsertPayment(ctx context.Context, p *billing.Payment) error
	// SavePayment writes the payment's state, method, Asaas ids, page and
	// confirmation when its stored version is still p.Version(); the stored
	// version then becomes p.Version()+1. It returns
	// shared.ErrVersionConflict otherwise. Only the system scope may.
	SavePayment(ctx context.Context, p *billing.Payment) error
	// Unsettled returns the store's payments the worker still has to settle
	// with Asaas, made before before: creating, pending and refund_due,
	// oldest first, at most limit (0 for all).
	Unsettled(ctx context.Context, tenant shared.TenantID, before time.Time, limit int) ([]*billing.Payment, error)
	// StoreCreatedAt returns when the store was made, the trial's earliest
	// start (ADR 0049 section 2).
	StoreCreatedAt(ctx context.Context, tenant shared.TenantID) (time.Time, error)
	// RecordNotice records that the e-mail kind about day was sent, with
	// id, and reports false, writing nothing, when it already was: each is
	// sent once (billing_notices). Only the system scope may.
	RecordNotice(ctx context.Context, tenant shared.TenantID, id shared.ID, kind NoticeKind, day shared.CivilDate) (bool, error)
	// NoticeSent reports whether the e-mail kind about day was recorded:
	// the worker's e-mails of events, which record theirs only once sent,
	// read it first. Only the system scope may.
	NoticeSent(ctx context.Context, tenant shared.TenantID, kind NoticeKind, day shared.CivilDate) (bool, error)
}

// InboxEvent is one stored event of the parent account's webhook: only
// what is needed to process it, never trusted for money.
type InboxEvent struct {
	ID         shared.ID
	AsaasID    string
	Type       string
	Body       []byte
	ReceivedAt time.Time
	Attempts   int
}

// Inbox is a store's webhook inbox (billing_events), read and closed by the
// worker in the store's system scope. Only asaas_billing_event (0046)
// writes events.
type Inbox interface {
	// Pending returns the events neither processed nor given up on that are
	// due by now, oldest first, at most limit (0 for all).
	Pending(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]InboxEvent, error)
	// Processed closes an event at at and drops its body. An event already
	// closed matches shared.ErrNotFound.
	Processed(ctx context.Context, tenant shared.TenantID, id shared.ID, at time.Time) error
	// Failed counts a failed try, keeps the first 500 characters of the
	// reason, and leaves the event pending until next.
	Failed(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, next time.Time) error
	// Postpone leaves an open event pending until next without counting a
	// try: Asaas was down.
	Postpone(ctx context.Context, tenant shared.TenantID, id shared.ID, next time.Time) error
	// GaveUp counts a last failed try and closes the event at at, as
	// failed, its body dropped.
	GaveUp(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, at time.Time) error
}

// WebhookKind is what a webhook event asks of the worker, decided by the
// adapter that knows Asaas's event names.
type WebhookKind string

// The kinds of webhook event.
const (
	// WebhookOther is stored and ignored.
	WebhookOther WebhookKind = ""
	// WebhookPayment asks for the payment to be read back.
	WebhookPayment WebhookKind = "payment"
)

// WebhookEvent is what the stored body says: which payment to read back,
// nothing more.
type WebhookEvent struct {
	Kind      WebhookKind
	PaymentID string
}

// WebhookParser reads a stored body (adapter/asaas). It returns an error
// for a body that is no event.
type WebhookParser func(body []byte) (WebhookEvent, error)

// Provider is Encomendo's own Asaas account, the parent (ADR 0049 section
// 10), on its key: the adapter holds the key and the webhook token. Errors
// match ErrProviderUnavailable, ErrProviderRefused, ErrProviderNotFound or
// ErrProviderUnsupported. Reads may be retried by the adapter; writes never
// are.
type Provider interface {
	// CreateCustomer registers a store as a customer, with
	// notificationDisabled (Encomendo sends its own e-mails), and returns
	// its id. The document only passes through.
	CreateCustomer(ctx context.Context, in CustomerInput) (string, error)
	// UpdateCustomer replaces the customer's name, document and e-mail.
	UpdateCustomer(ctx context.Context, id string, in CustomerInput) error
	// CreateSubscription makes the subscription that renews the plan
	// (billingType UNDEFINED) and returns its id.
	CreateSubscription(ctx context.Context, in SubscriptionInput) (string, error)
	// FindSubscription returns the active subscription made with that
	// externalReference, or ErrProviderNotFound: what CreateSubscription
	// made before a crash lost its id.
	FindSubscription(ctx context.Context, externalReference string) (ProviderSubscription, error)
	// GetSubscription reads a subscription; a deleted one is
	// ErrProviderNotFound.
	GetSubscription(ctx context.Context, id string) (ProviderSubscription, error)
	// UpdateSubscription changes its value, cycle, next due date and
	// description, updating its pending payments too.
	UpdateSubscription(ctx context.Context, id string, in SubscriptionInput) error
	// DeleteSubscription stops it renewing. A subscription already gone is
	// ErrProviderNotFound.
	DeleteSubscription(ctx context.Context, id string) error
	// SubscriptionPayments reads the payments a subscription generated.
	SubscriptionPayments(ctx context.Context, id string) ([]ProviderPayment, error)
	// CreatePayment makes one payment off the schedule: UNDEFINED for
	// "Pagar", a card in installments (installmentCount, totalValue) for
	// 12x. For installments it returns the first payment, with its
	// installment id.
	CreatePayment(ctx context.Context, in PaymentInput) (ProviderPayment, error)
	// GetPayment reads a payment back: the worker trusts this, never a
	// webhook body.
	GetPayment(ctx context.Context, id string) (ProviderPayment, error)
	// PaymentsByReference returns the payments made with that
	// externalReference, none when there are none.
	PaymentsByReference(ctx context.Context, externalReference string) ([]ProviderPayment, error)
	// CancelPayment deletes a payment nobody paid. One already gone is
	// ErrProviderNotFound.
	CancelPayment(ctx context.Context, id string) error
	// CancelInstallment deletes the unpaid payments of an installment.
	CancelInstallment(ctx context.Context, id string) error
	// RefundPayment refunds a paid payment in full.
	RefundPayment(ctx context.Context, id string) error
	// RefundInstallment refunds a paid card installment in full.
	RefundInstallment(ctx context.Context, id string) error
	// CardRates reads the parent account's card rates (/myAccount/fees), or
	// ErrProviderUnsupported.
	CardRates(ctx context.Context) (charge.Rates, error)
	// EnsureWebhook registers the parent's webhook at in.URL, with the
	// adapter's token, unless one is already there.
	EnsureWebhook(ctx context.Context, in WebhookInput) error
}

// CustomerInput is the store as Asaas bills it: the Dados de cobrança, and
// the subscription's id as externalReference.
type CustomerInput struct {
	ExternalReference string
	Name              string
	Document          customer.Document
	Email             string
}

// SubscriptionInput is the Asaas subscription of a store's plan.
type SubscriptionInput struct {
	CustomerID        string
	ExternalReference string
	Cycle             billing.Cycle
	// AmountCents is the price of each period, in cents of BRL.
	AmountCents int64
	NextDueDate shared.CivilDate
	// Description is "Encomendo, plano Profissional (mensal)".
	Description string
}

// ProviderSubscription is an Asaas subscription as read back.
type ProviderSubscription struct {
	ID          string
	Cycle       billing.Cycle
	AmountCents int64
	NextDueDate shared.CivilDate
}

// PaymentInput asks for one payment off the schedule. AmountCents is the
// total the Dono pays, the "Acréscimo do cartão" included; Installments is
// 1 for "Pagar" (UNDEFINED), 1 to 12 for a card in installments.
type PaymentInput struct {
	CustomerID        string
	ExternalReference string
	AmountCents       int64
	Installments      int
	CardInstallments  bool
	DueDate           shared.CivilDate
	Description       string
}

// PaymentStatus is Asaas's payment status, reduced to what the worker
// branches on.
type PaymentStatus string

// The statuses. A lost chargeback is StatusChargedBack; one still in
// dispute is StatusPaid, the money not yet taken back.
const (
	StatusPending     PaymentStatus = "pending"
	StatusPaid        PaymentStatus = "paid" // confirmed (card) or received
	StatusRefunded    PaymentStatus = "refunded"
	StatusDeleted     PaymentStatus = "deleted"
	StatusChargedBack PaymentStatus = "charged_back"
	StatusOther       PaymentStatus = "other" // overdue, a refund in progress, anything to wait on
)

// ProviderPayment is a payment as Asaas reports it, read back.
type ProviderPayment struct {
	ID                string
	InstallmentID     string
	SubscriptionID    string
	CustomerID        string
	ExternalReference string
	Status            PaymentStatus
	// Method is how it was paid; "" until paid.
	Method      billing.Method
	AmountCents int64
	DueDate     shared.CivilDate
	PaidAt      time.Time
	InvoiceURL  string
}

// WebhookInput is the parent's webhook: the public URL and the e-mail Asaas
// warns when its queue pauses.
type WebhookInput struct {
	URL   string
	Email string
}

// UseCases are the staff use cases of Configurações › Plano (ADR 0049
// section 13), the driving port the HTTP adapter calls. *Service
// implements it.
type UseCases interface {
	Plan(ctx context.Context) (PlanView, error)
	Billing(ctx context.Context) (View, error)
	SetDetails(ctx context.Context, in DetailsRequest) (View, error)
	PreviewChange(ctx context.Context, to billing.PlanRef) (ChangePreviewView, error)
	ChangePlan(ctx context.Context, in ChangeRequest) (View, error)
	CancelChange(ctx context.Context, version int) (View, error)
	RequestCancel(ctx context.Context, version int) (View, error)
	WithdrawCancel(ctx context.Context, version int) (View, error)
	ListInvoices(ctx context.Context, cursor string, limit int) (InvoicePage, error)
	InstallmentLines(ctx context.Context, invoice shared.ID) ([]InstallmentLineView, error)
	Pay(ctx context.Context, in PayRequest) (PayView, error)
}

var _ UseCases = (*Service)(nil)

// WebhookDelivery is one event of the parent account's webhook, as the
// HTTP adapter read its envelope after the token matched: only the event's
// id and type and the Asaas customer it names, and the body to store. Its
// fields are never trusted for money: the worker reads the payment back.
type WebhookDelivery struct {
	CustomerID string
	EventID    string
	EventType  string
	Body       []byte
}

// WebhookOutcome is what became of a delivery.
type WebhookOutcome string

// The outcomes of a delivery. Each answers Asaas 200: an event of a
// customer no store has is dropped without telling the caller.
const (
	// WebhookStored: the event is in the store's inbox.
	WebhookStored WebhookOutcome = "stored"
	// WebhookDuplicate: the store already had that event id.
	WebhookDuplicate WebhookOutcome = "duplicate"
	// WebhookUnknown: no store has that customer, or the event names no
	// object Encomendo made for it; nothing was stored.
	WebhookUnknown WebhookOutcome = "unknown"
)

// Webhook limits, as asaas_billing_event (0046) checks them.
const (
	// MaxWebhookEventID is the longest Asaas event id stored.
	MaxWebhookEventID = 200
	// MaxWebhookEventType is the longest event name stored.
	MaxWebhookEventType = 100
	// MinWebhookToken is the shortest parent webhook token
	// (ASAAS_BILLING_WEBHOOK_TOKEN) accepted: config refuses a shorter one
	// at start, the webhook handler refuses to be built with one, and the
	// Asaas adapter refuses to register one (Asaas takes 32 to 255
	// characters; ADR 0049 sections 10 and 15).
	MinWebhookToken = 32
)
