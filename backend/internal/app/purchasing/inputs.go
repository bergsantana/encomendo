package purchasing

import (
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PickInput is the items picked for one supplier (SupplierOrderRequest):
// order items in "A comprar" and pending restock lines.
type PickInput struct {
	Supplier     shared.SupplierID
	OrderItems   []shared.OrderItemID
	RestockLines []shared.PurchaseLineID
}

// RestockInput is a restock line to add (RestockLineRequest) with its
// Idempotency-Key. A Quantity of 0 asks for the stock's suggestion.
type RestockInput struct {
	StockItem   shared.StockItemID
	Quantity    int
	Idempotency appshared.IdempotencyKey
}

// SendInput is a pick to send, with its Idempotency-Key.
type SendInput struct {
	PickInput
	Idempotency appshared.IdempotencyKey
}

// VersionInput names a supplier order at the version the caller read.
type VersionInput struct {
	ID      shared.SupplierOrderID
	Version int
}

// TrackingInput is the carrier and code a supplier gave ("Transportadora",
// "Código de rastreio"). Field errors name "carrier", "carrierName" and
// "trackingCode" under "tracking". A supplier's code is shown to staff only
// and never fills a date (ADR 0038).
type TrackingInput struct {
	Carrier, CarrierName, Code string
}

// InTransitInput is "Marcar como em trânsito" at the version read, with the
// supplier's optional carrier and code.
type InTransitInput struct {
	ID       shared.SupplierOrderID
	Version  int
	Tracking *TrackingInput
}

// SetTrackingInput is "Informar código" or "Alterar código" on an open
// pedido de compra. A nil Tracking is "Remover código".
type SetTrackingInput struct {
	ID       shared.SupplierOrderID
	Version  int
	Tracking *TrackingInput
}

// LineDate is a promised date for one line.
type LineDate struct {
	Line shared.PurchaseLineID
	Date shared.CivilDate
}

// PromisedDateInput records the supplier's promised date of a supplier
// order, with a different date for some lines (PromisedDateRequest).
type PromisedDateInput struct {
	ID      shared.SupplierOrderID
	Version int
	Date    shared.CivilDate
	Lines   []LineDate
}

// LinePrice is the unit price paid for one line, in cents of the store's
// currency.
type LinePrice struct {
	Line  shared.PurchaseLineID
	Cents int64
}

// PaidPricesInput records the unit prices paid (PaidPricesRequest).
type PaidPricesInput struct {
	ID      shared.SupplierOrderID
	Version int
	Prices  []LinePrice
}

// ReceiptEntryInput is the check of one line. Exactly one of Line (an open
// line of a pedido de compra, or a pending restock line bought at the
// counter) and OrderItem (an item still in "A comprar", bought at the
// counter) is set.
type ReceiptEntryInput struct {
	Line      shared.PurchaseLineID
	OrderItem shared.OrderItemID
	Check     purchasing.Check
	Note      string
	PhotoKeys []string
	// KeepInStock is "Guardar no estoque": the units of a line flagged
	// "Avisar o fornecedor" go into the stock, not to the order. Only for
	// Line with Check ok; else ErrCannotKeepInStock.
	KeepInStock bool
}

// ReceiptInput is one save on Receber itens (ReceiptRequest) with its
// Idempotency-Key.
type ReceiptInput struct {
	Entries          []ReceiptEntryInput
	InvoicePhotoKeys []string
	Idempotency      appshared.IdempotencyKey
}
