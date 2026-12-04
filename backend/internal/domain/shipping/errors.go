package shipping

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Sentinel errors of the context. Each wraps one shared sentinel, so
// adapters map it with errors.Is without knowing the context.
var (
	// ErrInvalidPackage means a stored package breaks the limits. Input from
	// a form comes back as a *shared.ValidationError instead.
	ErrInvalidPackage = fmt.Errorf("shipping: invalid package: %w", shared.ErrInvalid)
	// ErrUnknownCarrier means a string is not one of the carriers.
	ErrUnknownCarrier = fmt.Errorf("shipping: unknown carrier: %w", shared.ErrInvalid)
	// ErrUnknownOption means an option id is not "me-{number}" or
	// "rule-{uuid}".
	ErrUnknownOption = fmt.Errorf("shipping: unknown shipping option: %w", shared.ErrInvalid)
	// ErrInvalidChoice means the snapshot of a chosen option is incomplete
	// or out of range.
	ErrInvalidChoice = fmt.Errorf("shipping: invalid shipping choice: %w", shared.ErrInvalid)
	// ErrInvalidSettings means stored shipping settings are incomplete.
	ErrInvalidSettings = fmt.Errorf("shipping: invalid settings: %w", shared.ErrInvalid)
	// ErrInvalidConnection means a Melhor Envio connection lacks a field.
	ErrInvalidConnection = fmt.Errorf("shipping: invalid connection: %w", shared.ErrInvalid)
	// ErrInvalidShipment means a shipment, a label plan or a tracking event
	// lacks a field or holds a value out of range.
	ErrInvalidShipment = fmt.Errorf("shipping: invalid shipment: %w", shared.ErrInvalid)
	// ErrShipmentState means the shipment is not in a state for this step,
	// so a retry repeats only the step that did not land. It matches
	// shared.ErrConflict.
	ErrShipmentState = fmt.Errorf("shipping: the shipment is not in a state for this step: %w", shared.ErrConflict)
	// ErrShipmentBusy means another purchase or cancel step holds the
	// shipment's lease. It matches shared.ErrConflict.
	ErrShipmentBusy = fmt.Errorf("shipping: the shipment is being worked on: %w", shared.ErrConflict)
	// ErrNotLabel means a step of a Melhor Envio label was asked of a typed
	// shipment, which has no label to buy, cancel or track. It matches
	// shared.ErrInvalid.
	ErrNotLabel = fmt.Errorf("shipping: the shipment is not a label: %w", shared.ErrInvalid)
	// ErrNotTyped means the shipment was bought as a label, so it cannot be
	// removed like a typo. It matches shared.ErrInvalid.
	ErrNotTyped = fmt.Errorf("shipping: the shipment is not a typed code: %w", shared.ErrInvalid)
	// ErrNothingPacked means a Melhor Envio option carries no packed volume,
	// so no label can be planned for it. It matches shared.ErrInvalid.
	ErrNothingPacked = fmt.Errorf("shipping: the option has no packed volume: %w", shared.ErrInvalid)
	// ErrInvalidDocument means a recipient's document from an order is not a
	// valid CPF or CNPJ of its kind: a bug, the order's copy was checked.
	ErrInvalidDocument = errors.New("shipping: the recipient's document is not a valid CPF or CNPJ")
)

// fieldError returns a ValidationError on one field.
func fieldError(field, message string) error {
	return shared.NewValidationError(shared.FieldError{Field: field, Message: message})
}
