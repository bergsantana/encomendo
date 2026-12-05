package charge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Secret is a text that must never be printed or logged: an Asaas API key, a
// webhook token, a CPF or CNPJ. Every format verb and slog show
// "[redacted]"; Reveal returns the text for the one call that needs it.
// domain/shared.Secret is a fixed 32-byte token, so it cannot hold these.
type Secret struct{ text string }

// NewSecret wraps text as a Secret.
func NewSecret(text string) Secret { return Secret{text: text} }

// Reveal returns the secret text. Call it only where it is sent to Asaas or
// sealed by a KeyVault.
func (s Secret) Reveal() string { return s.text }

// IsZero reports whether the secret is empty.
func (s Secret) IsZero() bool { return s.text == "" }

// String hides the secret from %s and %v.
func (Secret) String() string { return shared.Redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return "charge.Secret(" + shared.Redacted + ")" }

// LogValue hides the secret from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// MarshalText hides the secret from encoding/json and every text encoder, so
// a secret that slips into a logged struct never reaches the output.
func (Secret) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// Errors every Provider and KeyVault returns, always wrapped with context
// (use errors.Is). None of their texts carries a secret.
var (
	// ErrProviderUnavailable means the provider could not be reached or
	// failed on its side: a timeout, a connection error, a 5xx or a 429. It
	// matches shared.ErrUnavailable, so the API answers 503, and the call may
	// be retried later. After a timeout on a write the payment may exist at
	// the provider: look it up by its external reference before creating
	// another.
	ErrProviderUnavailable = fmt.Errorf("charge: payment provider unavailable: %w", shared.ErrUnavailable)
	// ErrProviderRefused means the provider understood the request and said
	// no (HTTP 400, or 403 for a rule). The error is a *RefusedError holding
	// the provider's own reasons, which the owner may read.
	ErrProviderRefused = errors.New("charge: payment provider refused the request")
	// ErrProviderUnauthorized means the provider does not accept the key: it
	// was disabled for lack of use, expired or revoked. The store's account
	// then needs attention; retrying will not help.
	ErrProviderUnauthorized = errors.New("charge: payment provider rejected the account key")
	// ErrUnsupported means the provider cannot answer this for the account,
	// such as AccountFees on an account whose fees the API does not give.
	// The caller falls back to configuration.
	ErrUnsupported = errors.New("charge: not supported by the payment provider")
	// ErrNotFound means the provider has no such object for this account
	// (Asaas also answers 404 for an id of another account). It matches
	// shared.ErrNotFound.
	ErrNotFound = fmt.Errorf("charge: provider object not found: %w", shared.ErrNotFound)
)

// RefusedError is the provider's refusal, with its reasons in pt-BR as the
// provider wrote them. It matches ErrProviderRefused. Reasons have digit
// runs of 11 or more and key-like text masked, so a CPF the provider echoes
// back never reaches an error string or a log.
type RefusedError struct {
	Reasons []string
	// Codes are the provider's own error codes (invalid_value and the
	// like), for adapters and logs; nothing shown to a user.
	Codes []string
	// DocumentTaken is set by the adapter when the provider refused to open
	// an account because the CPF or CNPJ already has one (ADR 0047); the
	// error then also matches ErrDocumentHasAccount.
	DocumentTaken bool
}

// Error describes the refusal in English, for logs: the reasons are
// provider text and not translated.
func (e *RefusedError) Error() string {
	return "charge: payment provider refused the request: " + strings.Join(e.Reasons, "; ")
}

// Is makes errors.Is(err, ErrProviderRefused) true, and
// errors.Is(err, ErrDocumentHasAccount) when DocumentTaken is set.
func (e *RefusedError) Is(target error) bool {
	return target == ErrProviderRefused || (e.DocumentTaken && target == ErrDocumentHasAccount)
}

// Message is what the owner reads: "O Asaas recusou estes dados: {motivo}."
// (ADR 0039 section 13, check 9).
func (e *RefusedError) Message() string {
	return "O Asaas recusou estes dados: " + strings.Join(e.Reasons, " ") + "."
}

// Currency is the only currency every amount in this package is in.
const Currency = "BRL"

// Method is how the client pays.
type Method string

// The ways to pay an Asaas payment.
const (
	// MethodPix is a Pix charge with a QR code.
	MethodPix Method = "pix"
	// MethodCard is a card charge paid on Asaas's invoice page.
	MethodCard Method = "card"
)

// AccountState is where a store's Asaas account is in its approval
// (ADR 0039 section 1).
type AccountState string

// The account states, read from Asaas.
const (
	AccountAwaitingDocuments AccountState = "awaiting_documents"
	AccountUnderReview       AccountState = "under_review"
	AccountApproved          AccountState = "approved"
	AccountRejected          AccountState = "rejected"
)

// PaymentStatus is the provider's payment status, reduced to what the
// worker branches on. Raw keeps the provider's own word.
type PaymentStatus string

// The payment statuses. Asaas's REFUND_REQUESTED and REFUND_IN_PROGRESS are
// both StatusRefundInProgress; statuses the worker ignores are StatusOther.
const (
	StatusPending                    PaymentStatus = "pending"
	StatusConfirmed                  PaymentStatus = "confirmed" // paid, money not yet available (card)
	StatusReceived                   PaymentStatus = "received"  // paid, money available (Pix) or settled
	StatusOverdue                    PaymentStatus = "overdue"
	StatusRefundInProgress           PaymentStatus = "refund_in_progress"
	StatusRefunded                   PaymentStatus = "refunded"
	StatusChargebackRequested        PaymentStatus = "chargeback_requested"
	StatusChargebackDispute          PaymentStatus = "chargeback_dispute"
	StatusAwaitingChargebackReversal PaymentStatus = "awaiting_chargeback_reversal"
	StatusDeleted                    PaymentStatus = "deleted"
	StatusOther                      PaymentStatus = "other"
)

// IsPaid reports whether the status means the client's money was accepted:
// a card is "confirmed", a Pix "received" (ADR 0039; Asaas notes, item 4).
func (s PaymentStatus) IsPaid() bool { return s == StatusConfirmed || s == StatusReceived }

// Provider is the payment provider, Asaas in v1 (ADR 0039 section 15). Every
// method that takes key acts on one store's own account with that store's
// key; CreateAccount alone uses Encomendo's key, which the adapter holds.
// Errors match ErrProviderUnavailable, ErrProviderRefused,
// ErrProviderUnauthorized, ErrUnsupported or ErrNotFound; none carries a
// secret. Reads may be retried by the adapter; writes never are.
type Provider interface {
	// CreateAccount opens a subaccount for a store and, in the same call,
	// registers its webhook and sets its site, so the key returned once is
	// never needed before it is stored.
	CreateAccount(ctx context.Context, in AccountInput) (CreatedAccount, error)
	// AccountStatus reads the account's approval state.
	AccountStatus(ctx context.Context, key Secret) (AccountStatus, error)
	// AccountFees reads the account's own card rates, or ErrUnsupported.
	AccountFees(ctx context.Context, key Secret) (Fees, error)
	// Anticipation reads whether automatic anticipation of card receivables
	// is on, or ErrUnsupported.
	Anticipation(ctx context.Context, key Secret) (bool, error)
	// SetAnticipation turns automatic anticipation on or off and returns the
	// state the provider now reports.
	SetAnticipation(ctx context.Context, key Secret, enabled bool) (bool, error)
	// CreateCustomer registers the payer and returns the provider's id. The
	// CPF or CNPJ only passes through (ADR 0039 section 11).
	CreateCustomer(ctx context.Context, key Secret, in CustomerInput) (string, error)
	// CreatePayment creates one Pix or card payment, with the Taxa do
	// Encomendo as a split. A card in more than one installment is one
	// provider installment holding that many payments; the first is returned.
	CreatePayment(ctx context.Context, key Secret, in PaymentInput) (ProviderPayment, error)
	// PixCode reads the QR code and the "copia e cola" code of a payment.
	PixCode(ctx context.Context, key Secret, paymentID string) (PixCode, error)
	// GetPayment reads a payment back; the worker trusts this and never a
	// webhook body.
	GetPayment(ctx context.Context, key Secret, paymentID string) (ProviderPayment, error)
	// ListInstallmentPayments reads every payment of a provider installment,
	// in installment order.
	ListInstallmentPayments(ctx context.Context, key Secret, installmentID string) ([]ProviderPayment, error)
	// CancelPayment removes a payment nobody paid.
	CancelPayment(ctx context.Context, key Secret, paymentID string) error
	// CancelInstallment removes the unpaid payments of an installment.
	CancelInstallment(ctx context.Context, key Secret, installmentID string) error
	// RefundPayment refunds a paid payment, in full or in part, and returns
	// it with its refunds.
	RefundPayment(ctx context.Context, key Secret, paymentID string, in RefundInput) (ProviderPayment, error)
	// RefundInstallment refunds a card installment; the provider refunds it
	// as a whole when in.AmountCents is zero. Read the payments back to see
	// each refund.
	RefundInstallment(ctx context.Context, key Secret, installmentID string, in RefundInput) error
}

// KeyVault seals the secrets the charge context keeps at rest, such as a
// store's Asaas key (ADR 0039 section 11). adapter/secretbox implements it
// with AES-256-GCM, and ADR 0038's Melhor Envio tokens reuse it with a key
// of their own. Plaintext is bytes so the vault knows nothing of Secret.
type KeyVault interface {
	// Seal encrypts plain under the vault's current key and returns the
	// ciphertext with the id of that key, both to be stored. bind names the
	// owner of the secret and is authenticated with it: for a store's Asaas
	// key it is the tenant id bytes followed by the payment account id
	// bytes (see AccountBind).
	Seal(plain, bind []byte) (ciphertext []byte, keyID string, err error)
	// Open decrypts a ciphertext with the key named keyID and the bind it
	// was sealed with. It fails, with no partial plaintext, for a ciphertext
	// that was altered or truncated, one sealed for another owner (a wrong
	// bind), and for a key id the vault does not hold.
	Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error)
}

// AccountInput is what Asaas needs to open a store's subaccount
// (docs/plans/m10-asaas-api-notes.md, item 2). Sensitive values are Secrets.
type AccountInput struct {
	Name        string
	Email       string
	CPFCNPJ     Secret
	BirthDate   time.Time // zero for a company
	CompanyType string    // MEI, LIMITED, INDIVIDUAL or ASSOCIATION; empty for a person
	Phone       string
	MobilePhone string
	// IncomeCents is the monthly income or revenue, in cents of BRL.
	IncomeCents int64
	Street      string
	Number      string
	Complement  string
	District    string
	PostalCode  string
	// Site is the store page's address, the host callback.successUrl uses
	// (ADR 0039 section 1, check 4).
	Site string
	// WebhookURL is the public URL Asaas posts events to, and WebhookToken
	// the token it sends back in the asaas-access-token header. Encomendo
	// keeps only the token's hash.
	WebhookURL   string
	WebhookToken Secret
	// WebhookEmail is where Asaas warns about a paused queue.
	WebhookEmail string
}

// CreatedAccount is what Asaas returns when it opens an account. APIKey is
// shown once: the caller seals and stores it before doing anything else.
type CreatedAccount struct {
	ProviderAccountID string
	WalletID          string
	APIKey            Secret
}

// AccountStatus is the account's approval, as read from Asaas. The mapping
// from Asaas's `general` status to State is in adapter/asaas/assumptions.go.
type AccountStatus struct {
	State AccountState
	// General, Commercial, BankAccount and Documentation are Asaas's own
	// words (APPROVED, PENDING, AWAITING_APPROVAL, REJECTED), for the
	// owner's detail view and for logs.
	General, Commercial, BankAccount, Documentation string
}

// Fees are an account's own card rates. Percentages are in basis points
// (hundredths of a percent): 2,99% is 299. A band's rate applies to every
// installment count up to its limit.
type Fees struct {
	// CardFixedCents is the amount charged on every card payment.
	CardFixedCents int64
	// CardOneBP is the rate for 1x; CardUpToSixBP for 2 to 6x;
	// CardUpToTwelveBP for 7 to 12x.
	CardOneBP, CardUpToSixBP, CardUpToTwelveBP int
	// AnticipationOneBP and AnticipationInstallmentBP are the monthly rates
	// of anticipating a card receivable, in basis points per month: 249 is
	// 2,49% a month, for a card in 1x and in installments. Zero when the
	// account's answer has none (the owner's screen then shows no cost).
	AnticipationOneBP, AnticipationInstallmentBP int
}

// CustomerInput is the payer. CPFCNPJ is required by Asaas (ADR 0039 section
// 13, check 1) and never stored by Encomendo.
type CustomerInput struct {
	Name    string
	CPFCNPJ Secret
	Email   string
}

// Split is the Taxa do Encomendo: a fixed amount that goes to Encomendo's
// wallet when the payment is paid. The adapter picks Asaas's field for it
// (fixedValue, or totalFixedValue for a card in installments).
type Split struct {
	WalletID    string
	FeeCents    int64
	Description string
}

// PaymentInput asks for one payment. AmountCents is everything the client
// pays in all, card cost included: for a card in installments Asaas
// spreads it over Installments payments.
type PaymentInput struct {
	CustomerID string
	Method     Method
	// AmountCents is the total the client pays, in cents of BRL.
	AmountCents int64
	// Installments is 1 for a Pix and for a card in full, 2 to 12 otherwise.
	Installments int
	// DueDate is the day the payment is made, in the store's time zone.
	DueDate           time.Time
	Description       string
	ExternalReference string
	Split             Split
	// SuccessURL is where Asaas returns the client after paying, a tracking
	// page on the store's own host (ADR 0039 section 13, check 4).
	SuccessURL string
}

// ProviderPayment is a payment as the provider reports it. Never trust it
// from a webhook body: read it back.
type ProviderPayment struct {
	ID string
	// InstallmentID is set when the payment belongs to a provider
	// installment; InstallmentNumber is its place in it, from 1.
	InstallmentID     string
	InstallmentNumber int
	CustomerID        string
	Status            PaymentStatus
	RawStatus         string
	Method            Method // MethodPix, MethodCard or empty while the client has not chosen
	// AmountCents is the payment's value; NetCents what is left after the
	// provider's fee, zero while the provider has not computed it.
	AmountCents       int64
	NetCents          int64
	DueDate           time.Time
	PaidAt            time.Time // zero while unpaid
	ExternalReference string
	InvoiceURL        string
	Deleted           bool
	Splits            []ProviderSplit
	Refunds           []ProviderRefund
	// Chargeback is Asaas's chargeback status, empty when there is none.
	Chargeback string
	// ReturnDropped is set by CreatePayment when Asaas refused the
	// SuccessURL and the payment was made without it: the page then opens
	// the invoice in a new tab and keeps checking (ADR 0039, answer 22).
	ReturnDropped bool
}

// RefundedCents sums the refunds that are done.
func (p ProviderPayment) RefundedCents() int64 {
	var sum int64
	for _, r := range p.Refunds {
		if r.Done {
			sum += r.AmountCents
		}
	}
	return sum
}

// ProviderSplit is a split of a payment. Its ID names it in a refund's
// SplitRefund.
type ProviderSplit struct {
	ID          string
	WalletID    string
	AmountCents int64
	Status      string
}

// ProviderRefund is one refund of a payment; only a Done one counts.
type ProviderRefund struct {
	AmountCents int64
	Done        bool
	At          time.Time
	// Splits are the split amounts given back with it.
	Splits []SplitRefund
}

// SplitRefund names how much one split receiver gives back in a refund.
type SplitRefund struct {
	SplitID     string
	AmountCents int64
}

// RefundInput asks for a refund. AmountCents zero refunds in full.
// SplitRefunds name the Taxa do Encomendo to give back, computed by
// Encomendo as the fee × the amount refunded ÷ the amount paid (ADR 0039
// section 14).
type RefundInput struct {
	AmountCents  int64
	Description  string
	SplitRefunds []SplitRefund
}

// PixCode is the Pix to show: the image and the "copia e cola" text.
type PixCode struct {
	// Payload is the "copia e cola" text.
	Payload string
	// ImagePNGBase64 is the QR code as base64 of a PNG, without a data: prefix.
	ImagePNGBase64 string
	ExpiresAt      time.Time
}

// WebhookKind is what a webhook event asks of the worker. The adapter that
// knows the provider's event names decides it, so the worker never
// branches on them.
type WebhookKind string

// The kinds of webhook event.
const (
	// WebhookOther is an event the worker stores and ignores: one the
	// webhook was not registered for, or one without the id it needs.
	WebhookOther WebhookKind = ""
	// WebhookPayment asks for the payment to be read back (ApplyPayment).
	WebhookPayment WebhookKind = "payment"
	// WebhookAccount asks for the account's state to be read
	// (RefreshStore).
	WebhookAccount WebhookKind = "account"
)

// WebhookEvent is what Asaas's webhook body says, and nothing the worker
// should trust for money: it only says what to read back.
type WebhookEvent struct {
	// ID is Asaas's event id, opaque (it contains '&'); the inbox dedupes on it.
	ID   string
	Type string
	// Kind is what the event asks of the worker.
	Kind WebhookKind
	// AccountID is Asaas's id of the (sub)account the event is about.
	AccountID string
	// PaymentID and InstallmentID are set on payment events, when present.
	PaymentID     string
	InstallmentID string
}
