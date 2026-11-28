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
