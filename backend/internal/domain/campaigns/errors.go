package campaigns

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the campaigns domain. Each matches one shared sentinel, so the
// API maps it without knowing the context.
var (
	// ErrInvalidSource is a consent source or end that is not one of the
	// known ones.
	ErrInvalidSource = fmt.Errorf("campaigns: unknown consent source: %w", shared.ErrInvalid)
	// ErrInvalidPhone is a phone that is not 55 + DDD + number.
	ErrInvalidPhone = fmt.Errorf("campaigns: invalid WhatsApp phone: %w", shared.ErrInvalid)
	// ErrInvalidTemplateStatus is a template status that is not one of the
	// five.
	ErrInvalidTemplateStatus = fmt.Errorf("campaigns: unknown template status: %w", shared.ErrInvalid)
	// ErrInvalidAudience is an audience whose kind and parameters do not
	// match.
	ErrInvalidAudience = fmt.Errorf("campaigns: invalid audience: %w", shared.ErrInvalid)
	// ErrInvalidRecord is a stored row the domain cannot rebuild: a bug or a
	// row changed by hand.
	ErrInvalidRecord = fmt.Errorf("campaigns: invalid stored record: %w", shared.ErrInvalid)
	// ErrConsentClosed is a Close of a consent that already ended.
	ErrConsentClosed = fmt.Errorf("campaigns: the consent is already closed: %w", shared.ErrConflict)
	// ErrInvalidTransition is a move the status does not allow.
	ErrInvalidTransition = fmt.Errorf("campaigns: invalid status transition: %w", shared.ErrConflict)
)

func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
