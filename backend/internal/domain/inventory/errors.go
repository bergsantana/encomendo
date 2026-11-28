package inventory

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the inventory context. The HTTP adapter maps each to its
// problem code (docs/plans/m6-code-design.md section 5).
var (
	// ErrNotEnoughStock means an exit (a consumption, a write-off or a
	// reservation) asks for more than the stock item holds. It matches
	// shared.ErrConflict.
	ErrNotEnoughStock = fmt.Errorf("inventory: not enough stock: %w", shared.ErrConflict)
	// ErrReservationClosed means the reservation was already consumed or
	// released, so it cannot be closed again. It matches shared.ErrConflict.
	ErrReservationClosed = fmt.Errorf("inventory: reservation closed: %w", shared.ErrConflict)
	// ErrStockItemNotFound means the store has no stock item with that id.
	// It matches shared.ErrNotFound.
	ErrStockItemNotFound = fmt.Errorf("inventory: stock item not found: %w", shared.ErrNotFound)
	// ErrNotStockItem means the catalog item is not of origin Estoque, or
	// is archived. It matches shared.ErrInvalid.
	ErrNotStockItem = fmt.Errorf("inventory: not an item of Estoque: %w", shared.ErrInvalid)
	// ErrChoicesMismatch means the choices are not one for each option
	// that splits the stock. It is also a *shared.ValidationError on
	// "choices".
	ErrChoicesMismatch = fmt.Errorf("inventory: choices do not match the options that split the stock: %w", shared.ErrInvalid)
	// ErrInvalidRecord means a stored inventory row cannot be restored: a
	// bug or a broken row, never bad input, so it does not match
	// shared.ErrInvalid and never becomes a 400.
	ErrInvalidRecord = errors.New("inventory: invalid stored record")
	// errArgument is a required argument left out or out of its bounds: a
	// bug in the caller, never bad input from a person, so it matches no
	// sentinel and becomes a logged 500.
	errArgument = errors.New("inventory: a required argument is missing or out of bounds")
)

// fieldRefusal is a sentinel error that is also a ValidationError on one
// field, so callers match the rule with errors.Is and the HTTP adapter
// still answers invalid with the field's pt-BR message.
type fieldRefusal struct {
	rule  error
	field *shared.ValidationError
}

func (e *fieldRefusal) Error() string   { return e.rule.Error() }
func (e *fieldRefusal) Unwrap() []error { return []error{e.rule, e.field} }

func refuse(rule error, field, message string) error {
	return &fieldRefusal{rule: rule, field: shared.NewValidationError(shared.FieldError{Field: field, Message: message})}
}

// fieldError is a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}

// pt-BR field messages, from docs/product/design-document.md (Milestone 6
// screens, Estoque and Contagem). The messages the screens do not word
// (msgEntryMax, msgOnHandRange, msgMinimum, msgNote, msgReserveRange,
// msgCountTwice, msgUnknownChoice) follow the style of the Milestone 5 ones.
const (
	msgQuantity      = "Informe uma quantidade maior que zero."
	msgEntryMax      = "Use uma quantidade de até 9.999."
	msgReason        = "Escolha o motivo."
	msgSameQuantity  = "A quantidade é a mesma de agora."
	msgOnHandRange   = "Use uma quantidade de 0 a 1.000.000."
	msgMinimum       = "Use um mínimo de 0 a 1.000.000."
	msgNote          = "Use até 500 caracteres."
	msgReserveRange  = "Use uma quantidade de 1 a 99."
	msgCountTwice    = "Este item já está na contagem."
	msgUnknownChoice = "Esta escolha não existe neste item."
)

// msgBelowReserved is "A quantidade não pode ficar abaixo do reservado ({n}).".
func msgBelowReserved(reserved int) string {
	return fmt.Sprintf("A quantidade não pode ficar abaixo do reservado (%d).", reserved)
}

// msgCountBelowReserved is "{item} tem {n} reservado para pedidos. Confira a contagem.".
func msgCountBelowReserved(item string, reserved int) string {
	return fmt.Sprintf("%s tem %d reservado para pedidos. Confira a contagem.", item, reserved)
}

// msgChoose is "Escolha {opção}.".
func msgChoose(option string) string { return "Escolha " + option + "." }
