package inventory

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Errors of the inventory use cases. The domain's own are in
// internal/domain/inventory.
var (
	// ErrStockDisabled means the store turned "Usar Estoque" off. It
	// matches shared.ErrConflict; the API answers 409 stock_disabled.
	ErrStockDisabled = fmt.Errorf("inventory: Estoque is off: %w", shared.ErrConflict)
	// ErrStockMoved means a Contagem was read before some stock item
	// changed; nothing was saved. Use errors.As with *StockMoved for the
	// ids. It matches shared.ErrConflict; the API answers 409 stock_moved.
	ErrStockMoved = fmt.Errorf("inventory: stock moved since the count was read: %w", shared.ErrConflict)
	// ErrIdempotencyKeyRequired means a creating call came without an
	// Idempotency-Key. It matches shared.ErrInvalid; the API answers
	// idempotency_key_required.
	ErrIdempotencyKeyRequired = fmt.Errorf("inventory: idempotency key required: %w", shared.ErrInvalid)
	// ErrReservationTaken is the repository's answer when an order item
	// would hold a second active reservation. It matches shared.ErrConflict.
	ErrReservationTaken = fmt.Errorf("inventory: the order item already holds stock: %w", shared.ErrConflict)
	// ErrStockItemTaken is the repository's answer when the catalog item
	// and choice key already have a stock item, or the id is taken. It
	// matches shared.ErrConflict.
	ErrStockItemTaken = fmt.Errorf("inventory: the stock item already exists: %w", shared.ErrConflict)
)

// StockMoved is the error of a Contagem refused because the stock items in
// IDs changed after the caller read them. It matches ErrStockMoved, and so
// shared.ErrConflict.
type StockMoved struct {
	IDs []shared.StockItemID
}

// Error implements error.
func (e *StockMoved) Error() string {
	return fmt.Sprintf("inventory: %d stock item(s) moved since the count was read", len(e.IDs))
}

// Unwrap lets errors.Is find ErrStockMoved.
func (e *StockMoved) Unwrap() error { return ErrStockMoved }
