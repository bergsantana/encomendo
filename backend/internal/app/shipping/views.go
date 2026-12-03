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
	Rules        []shipping.Rule
	Version      int
	Connection   ConnectionSummary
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
// stands. LabelCostTotal is the owner's only.
type OrderShipmentsView struct {
	Shipments      []ShipmentView
	Connection     ConnectionSummary
	LabelCostTotal *shared.Money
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
