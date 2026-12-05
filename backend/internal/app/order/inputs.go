package order

import (
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// LineRequest is one requested line: a kit (with swaps and options of its
// items) or a loose item with a quantity.
type LineRequest struct {
	Kit      shared.KitID
	Item     shared.ItemID
	Quantity int
	Swaps    []catalog.Swap
	Options  []OptionChoice
}

// OptionChoice is the choice for one option of one catalog item.
type OptionChoice struct {
	Item   shared.ItemID
	Option shared.OptionID
	Choice shared.ChoiceID
}

// TermsInput is how the order is handed over and paid. Handover is always
// sent. The pointer fields, when nil, take the default (store, kit, no
// freight) on a new order and keep the order's current value on a change;
// a pickup always has no freight. A discount,
// deposit percent or days different from that baseline need order:manage
// (ADR 0030, Amendments).
//
// A delivery names its address with Address or NewAddress, never both.
// NewAddress ("Novo endereço") is added to the customer in the same
// transaction (order:write is enough) and used as the delivery address; a
// quote uses it without saving it. Its ID is ignored.
type TermsInput struct {
	Handover         order.Handover
	Address          shared.AddressID // one of the customer's; delivery needs this or NewAddress
	NewAddress       *order.DeliveryAddress
	FreightCents     *int64
	DiscountCents    *int64
	DepositPercent   *int
	AssemblyDays     *int
	SafetyMarginDays *int

	// ShippingOption takes a freshly quoted option for the frete (ADR 0038):
	// the server reads it from the quote cache, or quotes again, and the
	// price is the server's, never the client's. ShippingPriceCents is the
	// price the staff member saw and is required with an option: a moved
	// price is *ShippingQuoteChangedError and nothing is saved. With an
	// option, FreightCents (when sent) is the adjusted frete, else the
	// option's price. RemoveShipping drops the order's choice and keeps the
	// frete as sent or as it was. Both set is a validation error on
	// terms.shippingOptionId. With neither, a change keeps the order's
	// choice and a new order has none. A pickup never has one.
	ShippingOption     shipping.OptionID
	ShippingPriceCents *int64
	RemoveShipping     bool
}

// NewCustomer is a customer made inside "Novo pedido": the store's customer
// with that WhatsApp number is used instead, when there is one.
type NewCustomer struct {
	Name, Phone string
	Document    DocumentInput // required (ADR 0042)
}

// DocumentInput is a CPF or CNPJ as typed: the kind the person chose and
// the value (ADR 0042). The zero value is "not sent".
type DocumentInput struct{ Kind, Value string }

// QuoteInput asks what an order would be, without saving it. With Order
// set it quotes a change to that order.
type QuoteInput struct {
	Lines []LineRequest
	Terms TermsInput
	Order shared.OrderID
}

// CreateInput makes an order. Exactly one of Customer and New is set.
type CreateInput struct {
	Customer shared.CustomerID
	// Document is the CPF or CNPJ for an existing customer who has none
	// (ADR 0042): required then, refused when the customer has one or with
	// New, which carries its own.
	Document       *DocumentInput
	New            *NewCustomer
	Lines          []LineRequest
	Terms          TermsInput
	SendToCustomer bool // "Salvar e enviar ao cliente"
	Idempotency    appshared.IdempotencyKey
	// Lead is the Interessado of "Criar pedido" (ADR 0043), zero for none:
	// the order marks it "Virou pedido" in the same transaction.
	Lead shared.ID
}

// ChangeInput replaces an order's lines and terms.
type ChangeInput struct {
	Order            shared.OrderID
	Lines            []LineRequest
	Terms            TermsInput
	CustomerApproved bool
	Version          int
}

// ShippingQuoteInput is the frete calculator: the lines as the order would be
// saved, and the delivery address's CEP. With Order set it prices a change to
// that order, so lines sent back unchanged keep their price and the quote
// matches what Change would save.
type ShippingQuoteInput struct {
	Lines      []LineRequest
	PostalCode string
	Order      shared.OrderID
}

// TrackingInput is a carrier and a code staff typed. Field errors name
// "carrier", "carrierName" and "trackingCode" under the prefix of the
// request that carried it ("shipment", "tracking").
type TrackingInput struct {
	Carrier, CarrierName, Code string
}

// TrackingCodeInput is "Informar código de rastreio" on a delivery order.
type TrackingCodeInput struct {
	Order    shared.OrderID
	Tracking TrackingInput
	Version  int
}

// LabelInput is "Comprar etiqueta". RecipientDocument is the CPF the
// carrier needs, typed in the dialog: it goes to Melhor Envio and is never
// stored or logged. InvoiceKey is "Chave da nota fiscal", 44 digits; without
// it the label carries a declaração de conteúdo. Idempotency is required: a
// replay resumes the purchase and answers the same shipments.
type LabelInput struct {
	Order             shared.OrderID
	RecipientDocument string
	InvoiceKey        string
	Idempotency       appshared.IdempotencyKey
}

// PaymentInput records a payment received by hand.
type PaymentInput struct {
	Order       shared.OrderID
	Kind        order.PaymentKind
	AmountCents int64
	Method      order.PaymentMethod
	Version     int
	Idempotency appshared.IdempotencyKey
}

// VoidPaymentInput voids a wrong payment.
type VoidPaymentInput struct {
	Order   shared.OrderID
	Payment shared.PaymentID
	Reason  string
	Version int
}

// VersionInput names an order at the version the caller read.
type VersionInput struct {
	Order   shared.OrderID
	Version int
}

// AdvanceInput moves an order to another status of its workflow.
//
// Shipment is the optional carrier and code of "Como o pedido foi entregue?"
// (ADR 0038): with Entrega it makes a typed shipment in the same
// transaction; with a pickup, or with no handover, it is a validation error
// on "shipment".
type AdvanceInput struct {
	Order    shared.OrderID
	To       workflow.StatusKey
	Handover *order.Handover
	Shipment *TrackingInput
	Version  int
}

// MoveItemInput moves one item along its lifecycle.
type MoveItemInput struct {
	Order   shared.OrderID
	Item    shared.OrderItemID
	To      order.ItemStatus
	Check   *order.Check
	Version int
}

// ItemVersionInput names one item of an order at the order's version.
type ItemVersionInput struct {
	Order   shared.OrderID
	Item    shared.OrderItemID
	Version int
}

// DateInput changes the date promised to the client.
type DateInput struct {
	Order   shared.OrderID
	Date    shared.CivilDate
	Reason  string
	Version int
}

// CancelInput cancels an order.
type CancelInput struct {
	Order   shared.OrderID
	Reason  string
	Version int
}

// ListScope says which orders List returns by how far along they are.
type ListScope string

// The scopes of the order list. An unset scope means ScopeActive.
const (
	// ScopeActive is orders neither handed over nor cancelled, nor awaiting
	// their payment at checkout (ADR 0046 answer 8).
	ScopeActive ListScope = "active"
	// ScopeAwaitingPayment is the store page orders still awaiting their
	// payment at checkout: "Aguardando pagamento" (ADR 0046).
	ScopeAwaitingPayment ListScope = "awaiting_payment"
	// ScopeHandedOver is orders in the handed over phase.
	ScopeHandedOver ListScope = "handed_over"
	// ScopeCancelled is cancelled orders.
	ScopeCancelled ListScope = "cancelled"
	// ScopeAll is every order.
	ScopeAll ListScope = "all"
)

// ListFilter narrows List. Every set field must hold for an order to
// appear. The repository reads the same filter List validated, so an
// adapter never sees an unknown scope or phase.
type ListFilter struct {
	// Status keeps orders whose current status has this key. A cancelled
	// order's status is the workflow's "cancelled" one.
	Status workflow.StatusKey
	// Phase keeps orders whose current status is in this phase.
	Phase workflow.Phase
	// Scope defaults to ScopeActive.
	Scope ListScope
	// Customer keeps one customer's orders.
	Customer shared.CustomerID
	// Query is an order number ("231", "P-0231", see NumberQuery) or the
	// start of the customer's name, ignoring case and surrounding spaces.
	Query string
	// Alert keeps active orders with an alert today. Alerts are computed
	// from each item's dates, so List applies it after the repository
	// reads a page: a page may come back shorter than asked, or empty,
	// with a next cursor.
	Alert bool
	// Origin keeps orders made in the admin (order.OriginAdmin) or on the
	// store page (order.OriginStore, "Da loja"); empty keeps both.
	Origin order.Origin
}

// ItemNoteInput is "Com defeito" on an order item, with its note ("O que
// houve?") and the order's version.
type ItemNoteInput struct {
	Order   shared.OrderID
	Item    shared.OrderItemID
	Note    string
	Version int
}
