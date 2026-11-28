package inventory

import (
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StockFilter narrows the stock list.
type StockFilter struct {
	// Query keeps the stock items whose item name contains it, ignoring
	// case; empty keeps all.
	Query string
	// LowOnly keeps the stock items below their minimum.
	LowOnly bool
}

// EntryInput is an "Entrada": units counted into the stock of a catalog
// item and the choices that split its stock.
type EntryInput struct {
	Item shared.ItemID
	// Choices are the choices of the item's options that split the stock,
	// one each; choices of other options are ignored.
	Choices  []shared.ChoiceID
	Quantity int
	Note     string
	// Idempotency is the request's Idempotency-Key.
	Idempotency appshared.IdempotencyKey
}

// AdjustInput sets what is on hand, at the version the caller read.
type AdjustInput struct {
	ID        shared.StockItemID
	NewOnHand int
	Reason    inventory.AdjustReason
	Note      string
	Version   int
}

// CountLineInput is one counted row of a Contagem (a "line" in the API), at the version the caller
// read.
type CountLineInput struct {
	StockItem shared.StockItemID
	Counted   int
	Version   int
}

// CountInput is a Contagem to save, with its Idempotency-Key.
type CountInput struct {
	Lines       []CountLineInput
	Idempotency appshared.IdempotencyKey
}

// MinimumInput sets the "Estoque mínimo", nil for no warning, at the
// version the caller read.
type MinimumInput struct {
	ID      shared.StockItemID
	Minimum *int
	Version int
}

// ReceiveInput is a restock line or a leftover received into the stock.
type ReceiveInput struct {
	CatalogItem shared.ItemID
	// Choices are all the choices of the received line; only those of
	// options that split the stock decide the stock item.
	Choices  []shared.ChoiceID
	Quantity int
	// Ref is the pedido de compra, "C-0012".
	Ref string
}
