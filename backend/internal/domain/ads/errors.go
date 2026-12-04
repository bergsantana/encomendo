package ads

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Sentinel errors of the context. Each wraps one shared sentinel, so
// adapters map it with errors.Is without knowing the context.
var (
	// ErrInvalidKind means a string is not one of the three ad kinds.
	ErrInvalidKind = fmt.Errorf("ads: unknown ad kind: %w", shared.ErrInvalid)
	// ErrInvalidTarget means a target kind is unknown.
	ErrInvalidTarget = fmt.Errorf("ads: unknown ad target: %w", shared.ErrInvalid)
	// ErrInvalidResults means a day of results from Meta holds a negative
	// count or an amount that is not BRL.
	ErrInvalidResults = fmt.Errorf("ads: invalid results: %w", shared.ErrInvalid)
	// ErrInvalidMetaRefs means the ids Meta answered for the four created
	// objects are incomplete.
	ErrInvalidMetaRefs = fmt.Errorf("ads: invalid Meta references: %w", shared.ErrInvalid)
	// ErrInvalidTransition means the ad's status does not allow the move.
	// It matches shared.ErrConflict.
	ErrInvalidTransition = fmt.Errorf("ads: invalid status transition: %w", shared.ErrConflict)
	// ErrBudgetChangeLimit means the budget already changed four times in
	// the last hour, which is Meta's limit. It matches shared.ErrConflict.
	ErrBudgetChangeLimit = fmt.Errorf("ads: the budget changed too often in the last hour: %w", shared.ErrConflict)
	// ErrSubmitInProgress means another send of the draft to Meta holds it
	// (SubmitLease). It matches shared.ErrConflict; the caller tries again
	// in a moment.
	ErrSubmitInProgress = fmt.Errorf("ads: the draft is being sent to Meta: %w", shared.ErrConflict)
	// ErrInvalidIssue means an issue is not one of Issue's values.
	ErrInvalidIssue = fmt.Errorf("ads: unknown issue: %w", shared.ErrInvalid)
	// ErrInvalidAd means a stored ad does not hold together (Restore). It
	// matches shared.ErrInvalid.
	ErrInvalidAd = fmt.Errorf("ads: invalid stored ad: %w", shared.ErrInvalid)
	// ErrInvalidConnection means a Meta connection is not whole: no store,
	// author or time, an unsealed token, a business id that is not Meta's,
	// or a stored row whose state and picks disagree. It matches
	// shared.ErrInvalid.
	ErrInvalidConnection = fmt.Errorf("ads: invalid Meta connection: %w", shared.ErrInvalid)
	// ErrReconnectNeeded means Meta refused the connection's token or it
	// expired: only "Conectar a Meta" again helps. It matches
	// shared.ErrConflict.
	ErrReconnectNeeded = fmt.Errorf("ads: the Meta connection must be made again: %w", shared.ErrConflict)
)

// fieldError returns a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
