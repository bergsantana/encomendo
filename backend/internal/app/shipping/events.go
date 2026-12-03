package shipping

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ShipmentPosted is published when the carrier has every live label of an
// order: the one that completes it first shows as posted (amendment A18), or
// a post that was only noted is confirmed later (A19, published again with
// Confirmed true). The relay hands it to app/order's System.HandOverByCarrier
// in the worker (ADR 0038 answer 13), which is idempotent; app/shipping never
// calls the order.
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
