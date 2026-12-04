package leads

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The words of the refusals, as docs/product/design-document.md
// ("Interessados (phase 3)") and the contract write them.
const (
	MsgNameRequired  = "Informe o nome."
	MsgNameTooLong   = "O nome é longo demais."
	MsgPhoneRequired = "Informe o WhatsApp."
	MsgPhoneInvalid  = "Confira o número: use DDD e 8 ou 9 dígitos."
	MsgEmailInvalid  = "Confira o e-mail."
	MsgNoteTooLong   = "Use uma observação de até 1000 caracteres."
	MsgNoteRequired  = "Escreva a observação."
	MsgStatusInvalid = "Escolha Em conversa, Virou pedido ou Perdido."
	// MsgConverted refuses any move of a lead that became an order.
	MsgConverted = "Este interessado já virou pedido e não muda mais de status."
	// MsgLostToTalking refuses a move of a lost lead to anything but
	// "Em conversa".
	MsgLostToTalking = "Um interessado perdido volta primeiro para Em conversa."
)

var (
	// ErrInvalidStatus means a string is not one of the four statuses.
	ErrInvalidStatus = fmt.Errorf("leads: unknown status: %w", shared.ErrInvalid)
	// ErrInvalidPhone means a phone is not a Brazilian WhatsApp number.
	ErrInvalidPhone = fmt.Errorf("leads: invalid WhatsApp phone: %w", shared.ErrInvalid)
	// ErrNoName means a form brought no name at all.
	ErrNoName = fmt.Errorf("leads: the form has no name: %w", shared.ErrInvalid)
	// ErrInvalidTransition means the lead's status does not allow the move.
	// It matches shared.ErrConflict; a *TransitionError says why.
	ErrInvalidTransition = fmt.Errorf("leads: invalid status transition: %w", shared.ErrConflict)
	// ErrAnonymized means the lead's data were erased: nothing more can
	// change it (lead_anonymized). It matches shared.ErrConflict.
	ErrAnonymized = fmt.Errorf("leads: the data were erased: %w", shared.ErrConflict)
	// ErrInvalidRecord means a stored lead breaks a rule a lead always keeps.
	ErrInvalidRecord = errors.New("leads: invalid stored lead")
)

// TransitionError is a refused move, with the words the screen shows. It
// matches ErrInvalidTransition.
type TransitionError struct{ Title string }

// Error is the refusal's title.
func (e *TransitionError) Error() string { return "leads: " + e.Title }

// Unwrap makes the error match ErrInvalidTransition.
func (e *TransitionError) Unwrap() error { return ErrInvalidTransition }

// fieldError returns a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
