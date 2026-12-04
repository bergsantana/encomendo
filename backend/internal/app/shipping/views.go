package shipping

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ConnectionSummary says where the store's Melhor Envio link stands, for
// every role that sees the Envio screen or an order's shipments: no account
// detail.
type ConnectionSummary struct {
	// State is "none", "connected" or "needs_reconnect". A connection whose
	// access token expired reads as needs_reconnect.
	State string
	// Enabled is false when MELHOR_ENVIO_ENABLED is off.
	Enabled bool
}

// The values of ConnectionSummary.State.
const (
	StateNone           = "none"
	StateConnected      = "connected"
	StateNeedsReconnect = "needs_reconnect"
)

// SettingsView is Configurações › Envio.
type SettingsView struct {
	Origin       *shipping.Origin
	DeclareValue bool
	PostingFee   shipping.PostingFee
	Rules        []shipping.Rule
	Version      int
	Connection   ConnectionSummary
}

// PostingFeeView is the "Remuneração por postagem" form (ADR 0040), with the
// settings' version. It is all a role with shipping:fee and not
// settings:write reads of the settings: never the sender's document.
type PostingFeeView struct {
	PostingFee shipping.PostingFee
	Version    int
}

// ConnectionView is the owner's view of the Melhor Envio account. Balance is
// nil when Melhor Envio could not say. Only the owner reads it: the account
// and its balance are internal (rule 7).
type ConnectionView struct {
	Summary       ConnectionSummary
	AccountName   string
	AccountEmail  string
	ConnectedBy   shared.UserID
	ConnectedAt   time.Time
	AccessExpires time.Time
	Balance       *shared.Money
}

// ShipmentView is a shipment as staff read it. LabelCost is the owner's
// only; Site is the carrier's tracking page.
type ShipmentView struct {
	Record       shipping.ShipmentRecord
	LabelCost    *shared.Money
	Site         string
	SiteWithCode bool
	Events       []shipping.TrackingEvent
}

// OrderShipmentsView is the order's shipments and where the connection
// stands. LabelCostTotal, PostingFee and FreightEarned are the owner's only
// (rule 7, ADR 0040).
type OrderShipmentsView struct {
	Shipments      []ShipmentView
	Connection     ConnectionSummary
	LabelCostTotal *shared.Money
	// PostingFee is the "Remuneração por postagem" inside the order's Melhor
	// Envio frete, as quoted; nil when the order has none or it was zero.
	PostingFee *shared.Money
	// FreightEarned is "Ganho no frete": the order's frete less the cost of
	// its live labels, nil until a label reached Melhor Envio. Negative when
	// the labels cost more than the frete.
	FreightEarned *shared.Money
}

// ClientShipment is what a client sees of a package: the carrier, the code,
// the service, the state and the events a client may see. There is no field
// for a label cost, a Melhor Envio id or a supplier code (rule 7).
type ClientShipment struct {
	Carrier     shipping.Carrier
	CarrierName string
	Code        string
	ServiceName string
	State       shipping.ShipmentState
	PostedAt    time.Time
	DeliveredAt time.Time
	Events      []ClientEvent
}

// ClientEvent is one thing a carrier reported that a client may see: the
// kind ("Postado", "Saiu para entrega", "Entregue", "Não entregue") and when.
// It has no source and no code of its own.
type ClientEvent struct {
	Kind shipping.EventKind
	At   time.Time
}
