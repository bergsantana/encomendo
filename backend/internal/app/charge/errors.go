package charge

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the charge use cases. The provider's own are in ports.go and
// the domain's in internal/domain/charge.
var (
	// ErrAccountNotFound means the store has no account with the provider
	// yet. It matches shared.ErrNotFound.
	ErrAccountNotFound = fmt.Errorf("charge: the store has no payment account: %w", shared.ErrNotFound)
	// ErrAccountExists means the store already has an account: one per
	// store (ADR 0039 section 1). It matches shared.ErrConflict.
	ErrAccountExists = fmt.Errorf("charge: the store already has a payment account: %w", shared.ErrConflict)
	// ErrChargeNotFound means the store has no Cobrança with that id, or
	// none that holds that provider payment. It matches shared.ErrNotFound.
	ErrChargeNotFound = fmt.Errorf("charge: charge not found: %w", shared.ErrNotFound)
	// ErrOrderNotFound means the order is not the store's, or the tracking
	// token names none. It matches shared.ErrNotFound.
	ErrOrderNotFound = fmt.Errorf("charge: order not found: %w", shared.ErrNotFound)
	// ErrIdempotencyKeyRequired means a creating call came without an
	// Idempotency-Key. It matches shared.ErrInvalid; the API answers
	// idempotency_key_required.
	ErrIdempotencyKeyRequired = fmt.Errorf("charge: idempotency key required: %w", shared.ErrInvalid)
	// ErrOnlinePaymentOff means the store page cannot take an online
	// payment for this order: the account is not approved, the order is
	// cancelled or it owes nothing. It matches shared.ErrConflict; the page
	// then keeps the manual flow.
	ErrOnlinePaymentOff = fmt.Errorf("charge: online payment is not available for this order: %w", shared.ErrConflict)
	// ErrAmountChanged means the amount the client was asked for is no
	// longer what the order owes (the order changed after a Cobrança was
	// opened). The worker cancels the stale one; the client tries again. It
	// matches shared.ErrConflict.
	ErrAmountChanged = fmt.Errorf("charge: the amount due changed: %w", shared.ErrConflict)
	// ErrPaymentMismatch means a payment read back from the provider is not
	// the one the attempt asked for (another amount, or another reference).
	// Nothing is recorded. It matches no sentinel: it is a bug or an attack
	// and becomes a logged 500.
	ErrPaymentMismatch = errors.New("charge: the provider's payment does not match the attempt")
	// ErrDocumentHasAccount means the provider refused to open an account
	// because the CPF or CNPJ already has one, such as the account the store
	// unlinked (ADR 0047). The error is a *RefusedError with DocumentTaken
	// set; the owner is pointed to support.
	ErrDocumentHasAccount = errors.New("charge: the CPF or CNPJ already has an account at the provider")
)

// AccountInUseError is the refusal of "Desvincular conta do Asaas" while
// something is still open (ADR 0047): what, and the orders behind it. It
// matches charge.ErrAccountInUse and shared.ErrConflict.
type AccountInUseError struct {
	InUse InUse
}

// Error implements error.
func (e *AccountInUseError) Error() string {
	return fmt.Sprintf("%v: %+v", charge.ErrAccountInUse, e.InUse.Items)
}

// Unwrap returns charge.ErrAccountInUse.
func (e *AccountInUseError) Unwrap() error { return charge.ErrAccountInUse }

// MessageError is an error with the pt-BR text the user reads, wrapping the
// cause the callers match with errors.Is.
type MessageError struct {
	Text string
	Err  error
}

// Error implements error with the cause, for logs.
func (e *MessageError) Error() string { return e.Err.Error() }

// Unwrap returns the cause.
func (e *MessageError) Unwrap() error { return e.Err }

// Message is what the user reads.
func (e *MessageError) Message() string { return e.Text }

// The pt-BR messages (docs/product/design-document.md, Milestone 10
// screens).
const (
	// MsgPaymentUnavailable is the store page's answer when Asaas could not
	// open a payment.
	MsgPaymentUnavailable = "Não foi possível abrir o pagamento agora. Tente de novo em instantes."
	// MsgAsaasUnavailable is the admin's answer when Asaas does not
	// answer.
	MsgAsaasUnavailable = "Não foi possível falar com o Asaas agora. Tente de novo em instantes."
	// MsgAmountChanged asks the client to check the new amount.
	MsgAmountChanged = "O valor do pedido mudou. Confira e tente de novo."
	// MsgCheckCPF is the field message for a document Asaas refused.
	MsgCheckCPF = "Confira o CPF."
	// MsgAnticipationOff is shown when the account does not answer for
	// anticipation.
	MsgAnticipationOff = "Antecipação automática: indisponível no momento." //nolint:misspell // pt-BR: "momento" is Portuguese, not a misspelling of "memento"
)

// messageFor wraps err with text, unless err already is a MessageError.
func messageFor(text string, err error) error {
	var m *MessageError
	if errors.As(err, &m) {
		return err
	}
	return &MessageError{Text: text, Err: err}
}

// refusal is a rule's sentinel that is also a ValidationError on one field,
// so callers match the rule with errors.Is and the API still answers 400
// with the field's pt-BR message.
type refusal struct {
	rule  error
	field *shared.ValidationError
}

func (e *refusal) Error() string   { return e.rule.Error() }
func (e *refusal) Unwrap() []error { return []error{e.rule, e.field} }

func refuse(rule error, field, message string) error {
	return &refusal{rule: rule, field: shared.NewValidationError(shared.FieldError{Field: field, Message: message})}
}

func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
