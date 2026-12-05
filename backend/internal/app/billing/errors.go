package billing

import (
	"errors"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the use cases. The domain's own (billing.ErrProrationOpen and
// the rest) pass through unchanged.
var (
	// ErrBillingOff means billing is switched off (BILLING_ENABLED, C16):
	// every staff use case but Features answers it. It matches
	// shared.ErrNotFound; the router answers 404 before reaching here.
	ErrBillingOff = fmt.Errorf("billing: switched off: %w", shared.ErrNotFound)
	// ErrSubscriptionNotFound means the store has no subscription row yet
	// (a store made after 0045, before the worker's insert, C26). It
	// matches shared.ErrNotFound.
	ErrSubscriptionNotFound = fmt.Errorf("billing: subscription not found: %w", shared.ErrNotFound)
	// ErrInvoiceNotFound means no invoice of the store has the id. It
	// matches shared.ErrNotFound.
	ErrInvoiceNotFound = fmt.Errorf("billing: invoice not found: %w", shared.ErrNotFound)
	// ErrPaymentNotFound means no payment of the store has the id or the
	// Asaas id. It matches shared.ErrNotFound.
	ErrPaymentNotFound = fmt.Errorf("billing: payment not found: %w", shared.ErrNotFound)
	// ErrIdempotencyKeyRequired means a call that creates or changes
	// something at Asaas came without an Idempotency-Key. It matches
	// shared.ErrInvalid; the API answers idempotency_key_required.
	ErrIdempotencyKeyRequired = fmt.Errorf("billing: idempotency key required: %w", shared.ErrInvalid)
	// ErrPaymentMismatch means Asaas answered a payment that is not the one
	// the row was made for (another externalReference or customer): it is
	// never applied, and the worker gives its event up.
	ErrPaymentMismatch = errors.New("billing: the provider's payment does not match its row")
)

// Errors every Provider returns, always wrapped with context (use
// errors.Is). None of their texts carries a CPF, a CNPJ or a key.
var (
	// ErrProviderUnavailable means Asaas could not be reached or failed on
	// its side: a timeout, a connection error, a 5xx or a 429. It matches
	// shared.ErrUnavailable (503 provider_unavailable). After a timeout on a
	// write the object may exist: look it up by its externalReference
	// before creating another.
	ErrProviderUnavailable = fmt.Errorf("billing: payment provider unavailable: %w", shared.ErrUnavailable)
	// ErrProviderRefused means Asaas understood the request and said no.
	// The error is a *RefusedError with Asaas's own reasons (422
	// provider_refused).
	ErrProviderRefused = errors.New("billing: payment provider refused the request")
	// ErrProviderNotFound means Asaas has no such object on the parent
	// account. It matches shared.ErrNotFound.
	ErrProviderNotFound = fmt.Errorf("billing: provider object not found: %w", shared.ErrNotFound)
	// ErrProviderUnsupported means Asaas cannot answer this, such as card
	// rates the parent's /myAccount/fees does not give: the caller falls
	// back to configuration.
	ErrProviderUnsupported = errors.New("billing: not supported by the payment provider")
)

// RefusedError is Asaas's refusal, with its reasons in pt-BR as Asaas wrote
// them; the adapter masks digit runs of 11 or more, so a document Asaas
// echoes back never reaches an error or a log. It matches
// ErrProviderRefused.
type RefusedError struct {
	Reasons []string
}

// Error describes the refusal in English, for logs.
func (e *RefusedError) Error() string {
	return "billing: payment provider refused the request: " + strings.Join(e.Reasons, "; ")
}

// Is makes errors.Is(err, ErrProviderRefused) true.
func (e *RefusedError) Is(target error) bool { return target == ErrProviderRefused }

// Message is what the Dono reads: "O Asaas recusou estes dados: {motivo}."
func (e *RefusedError) Message() string {
	return "O Asaas recusou estes dados: " + strings.Join(e.Reasons, " ") + "."
}

// invalid is a ValidationError on one field.
func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
