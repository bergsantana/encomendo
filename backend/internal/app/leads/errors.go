package leads

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The words of the refusals the app adds, from the contract.
const (
	// MsgPhoneTaken refuses "Novo interessado" for a WhatsApp another
	// Interessado of the store has (phone_taken).
	MsgPhoneTaken = "Já existe um interessado com este WhatsApp."
	// MsgLeadNotFound and MsgLeadErased are "Criar pedido"'s refusals on
	// leadId.
	MsgLeadNotFound = "Este interessado não foi encontrado."
	MsgLeadErased   = "Os dados deste interessado foram apagados."
)

var (
	// ErrLeadNotFound means the store has no lead with the id. It matches
	// shared.ErrNotFound.
	ErrLeadNotFound = fmt.Errorf("leads: no such Interessado: %w", shared.ErrNotFound)
	// ErrPhoneTaken is the repository's refusal of a second lead with a
	// WhatsApp. It matches shared.ErrConflict.
	ErrPhoneTaken = fmt.Errorf("leads: the WhatsApp is another Interessado's: %w", shared.ErrConflict)
	// ErrLeadgenTaken means the form is already stored: the event was
	// applied before.
	ErrLeadgenTaken = fmt.Errorf("leads: the form is already stored: %w", shared.ErrConflict)
	// ErrNotConnected means the store's Meta connection cannot read leads
	// now; the event waits (Meta keeps a lead about 90 days).
	ErrNotConnected = errors.New("leads: the store's Meta connection cannot read leads now")
	// ErrFormsUnavailable means Meta did not answer or asked to wait.
	ErrFormsUnavailable = errors.New("leads: Meta did not answer")
	// ErrFormGone means Meta no longer has the lead, or refuses to give it.
	ErrFormGone = errors.New("leads: Meta no longer has the lead")
)

// PhoneTakenError is "Novo interessado" refused because another
// Interessado has the WhatsApp: Lead names it, so the screen can open it. It
// matches ErrPhoneTaken.
type PhoneTakenError struct{ Lead Ref }

// Error says which Interessado has the WhatsApp, by id only.
func (e *PhoneTakenError) Error() string {
	return "leads: the WhatsApp is taken by " + e.Lead.ID.String()
}

// Unwrap makes the error match ErrPhoneTaken.
func (e *PhoneTakenError) Unwrap() error { return ErrPhoneTaken }

func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
