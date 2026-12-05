package order

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the order use cases.
var (
	// ErrNotFound means the store has no order with that id. It matches
	// shared.ErrNotFound.
	ErrNotFound = fmt.Errorf("order not found: %w", shared.ErrNotFound)
	// ErrIdempotencyKeyRequired means a creating call came without an
	// Idempotency-Key. It matches shared.ErrInvalid; the API answers
	// idempotency_key_required.
	ErrIdempotencyKeyRequired = fmt.Errorf("idempotency key required: %w", shared.ErrInvalid)
	// ErrTrackingNotFound means no order of the store has that tracking
	// token: an unknown, replaced or malformed one, or another store's, all
	// alike (ADR 0033). It matches shared.ErrNotFound; the API answers 404
	// tracking_not_found.
	ErrTrackingNotFound = fmt.Errorf("order: tracking link not found: %w", shared.ErrNotFound)
	// ErrQuoteChanged means the total or the ready-by date the client saw
	// is no longer what the store page would place. It matches
	// shared.ErrConflict; Place returns it inside a *QuoteChangedError
	// carrying the new quote, and the API answers 409 store_quote_changed.
	ErrQuoteChanged = fmt.Errorf("order: the store page quote changed: %w", shared.ErrConflict)
	// ErrStoreNotTakingOrders means the store page can't take an order now:
	// online payments are off on the server, or the store's Asaas account is
	// missing or not approved (ADR 0048 answer 4, choice I). Place returns it
	// before building anything, so nothing is saved. It matches
	// shared.ErrConflict; the API answers 409 store_not_taking_orders ("Esta
	// loja ainda não recebe pedidos pelo site.").
	ErrStoreNotTakingOrders = fmt.Errorf("order: the store does not take orders through its page: %w", shared.ErrConflict)
)

// QuoteChangedError is Place's refusal when the client's expected total or
// ready-by date is stale: nothing was saved, and Quote is what the store
// page would place now.
type QuoteChangedError struct {
	Quote StoreQuoteView
}

// Error implements error.
func (e *QuoteChangedError) Error() string { return ErrQuoteChanged.Error() }

// Unwrap makes the error match ErrQuoteChanged and shared.ErrConflict.
func (e *QuoteChangedError) Unwrap() error { return ErrQuoteChanged }

// Errors of the shipping side of an order (ADR 0038).
var (
	// ErrShippingOptionGone means the freight option the caller chose is no
	// longer offered by a fresh quote. It matches shared.ErrConflict; the API
	// answers 409 shipping_option_gone. adapter/inproc turns the shipping
	// context's own error into this one, so the order never imports it.
	ErrShippingOptionGone = fmt.Errorf("order: the chosen freight option is no longer offered: %w", shared.ErrConflict)
	// ErrShippingQuoteChanged means the price of the option the staff member
	// chose moved since the quote they saw. It matches shared.ErrConflict;
	// Create, Change and Quote return it inside a *ShippingQuoteChangedError
	// with the new options, and the API answers 409 shipping_quote_changed.
	ErrShippingQuoteChanged = fmt.Errorf("order: the freight quote changed: %w", shared.ErrConflict)
	// ErrLabelNotAllowed means the order cannot have a label now: it is not a
	// delivery order, is not ready, is cancelled, or has no Melhor Envio
	// option. It matches shared.ErrConflict; the API answers 409 label_state,
	// "Este pedido não pode ter etiqueta agora.".
	ErrLabelNotAllowed = fmt.Errorf("order: the order cannot have a label now: %w", shared.ErrConflict)
)

// ShippingQuoteChangedError is the refusal of a save whose chosen freight
// option now costs something else: nothing was saved, and Quote holds the
// options as they are now.
type ShippingQuoteChangedError struct {
	Quote ShippingQuoteView
}

// Error implements error.
func (e *ShippingQuoteChangedError) Error() string { return ErrShippingQuoteChanged.Error() }

// Unwrap makes the error match ErrShippingQuoteChanged and shared.ErrConflict.
func (e *ShippingQuoteChangedError) Unwrap() error { return ErrShippingQuoteChanged }
