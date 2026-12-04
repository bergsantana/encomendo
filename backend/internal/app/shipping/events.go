package shipping

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ShipmentPosted is published when the carrier has every live label of an
// order: the one that completes it first shows as posted (amendment A18), or
// a post that was only noted is confirmed later (A19, published again with
// Confirmed true). The relay hands it to app/order's System.ShipByCarrier in
// the worker (ADR 0041, amending ADR 0038 answer 13), which is idempotent;
// app/shipping never calls the order.
//
// Confirmed is true when Melhor Envio said the same when asked
// (Provider.OrderStatus) or the event came from the poll, which reads Melhor
// Envio itself, for every live label. It is false when the store could not be
// asked (disconnected, needs_reconnect) for any of them: the order must then
// only note the post for Hoje
// ("postado, mas ainda em {status}") and never move (security review of the
// design, M4). The payload key order comes first, as the relay reads it.
type ShipmentPosted struct {
	Order       shared.OrderID    `json:"order"`
	Shipment    shared.ShipmentID `json:"shipment"`
	Carrier     shipping.Carrier  `json:"carrier"`
	CarrierName string            `json:"carrierName"`
	Code        string            `json:"code"`
	PostedAt    time.Time         `json:"postedAt"`
	Confirmed   bool              `json:"confirmed"`
}

// EventName implements appshared.Event.
func (ShipmentPosted) EventName() string { return "shipping.shipment_posted" }

// ShipmentDelivered is published when the carrier delivered every live label
// of an order, as Melhor Envio confirmed (ADR 0041): the label whose
// delivery completes the order publishes it. Only a confirmed delivery is
// applied to a label at all: a webhook Melhor Envio could not be asked about
// is dropped, and the poll reads the delivery from Melhor Envio itself once
// the store can be asked again, so this event never carries an unconfirmed
// word (security review of the design, M4). The relay hands it to app/order's
// System.DeliverByCarrier in the worker, which is idempotent. The payload key
// order comes first, as the relay reads it.
type ShipmentDelivered struct {
	Order       shared.OrderID    `json:"order"`
	Shipment    shared.ShipmentID `json:"shipment"`
	Carrier     shipping.Carrier  `json:"carrier"`
	CarrierName string            `json:"carrierName"`
	Code        string            `json:"code"`
	DeliveredAt time.Time         `json:"deliveredAt"`
}

// EventName implements appshared.Event.
func (ShipmentDelivered) EventName() string { return "shipping.shipment_delivered" }
