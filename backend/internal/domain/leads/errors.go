package leads

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	// ErrInvalidStatus means a string is not one of the four statuses.
	ErrInvalidStatus = fmt.Errorf("leads: unknown status: %w", shared.ErrInvalid)
	// ErrInvalidPhone means a phone is not a Brazilian WhatsApp number.
	ErrInvalidPhone = fmt.Errorf("leads: invalid WhatsApp phone: %w", shared.ErrInvalid)
	// ErrInvalidTransition means the lead's status does not allow the move.
	// It matches shared.ErrConflict.
	ErrInvalidTransition = fmt.Errorf("leads: invalid status transition: %w", shared.ErrConflict)
)

// fieldError returns a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
