package production

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the production use cases. The domain's own are in
// internal/domain/production.
var (
	// ErrProductionDisabled means the store has Produção off. It matches
	// shared.ErrConflict; the API answers 409 production_disabled.
	ErrProductionDisabled = fmt.Errorf("production: Produção is off: %w", shared.ErrConflict)
	// ErrNotOnBoard means the order context does not list the item as an
	// in-house item of an open order whose purchases may start: it is not
	// in-house, its order was cancelled or is still a draft, or it was
	// removed. It matches shared.ErrNotFound.
	ErrNotOnBoard = fmt.Errorf("production: item is not on the board: %w", shared.ErrNotFound)
	// ErrJobNotFound is the repository's answer when it updates a job it
	// does not have. It matches shared.ErrNotFound.
	ErrJobNotFound = fmt.Errorf("production: job not found: %w", shared.ErrNotFound)
)

func invalid(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// The wording of docs/product/design-document.md, "Milestone 6 screens".
const msgCheck = "Escolha Tudo certo ou Com defeito."
