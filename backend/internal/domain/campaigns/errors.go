package campaigns

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	// ErrInvalidSource means a consent source or close source is unknown.
	ErrInvalidSource = fmt.Errorf("campaigns: unknown consent source: %w", shared.ErrInvalid)
	// ErrInvalidPhone means a consent's phone is not a Brazilian WhatsApp
	// number.
	ErrInvalidPhone = fmt.Errorf("campaigns: invalid WhatsApp phone: %w", shared.ErrInvalid)
	// ErrInvalidTemplateStatus means a string is not a template status.
	ErrInvalidTemplateStatus = fmt.Errorf("campaigns: unknown template status: %w", shared.ErrInvalid)
	// ErrInvalidAudience means an audience is unknown or lacks its
	// parameter.
	ErrInvalidAudience = fmt.Errorf("campaigns: invalid audience: %w", shared.ErrInvalid)
	// ErrConsentClosed means the consent already ended. It matches
	// shared.ErrConflict.
	ErrConsentClosed = fmt.Errorf("campaigns: the consent is already closed: %w", shared.ErrConflict)
	// ErrInvalidTransition means a template or campaign status does not
	// allow the move. It matches shared.ErrConflict.
	ErrInvalidTransition = fmt.Errorf("campaigns: invalid status transition: %w", shared.ErrConflict)
)

// fieldError returns a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
