package order

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ClientShipmentView is one package on its way as its client sees it
// ("Envio" on Acompanhar pedido and Minhas encomendas). State is one of
// ClientShipmentState; Code is empty until the carrier gives one. It has no
// field for a label's cost, a Melhor Envio id, a supplier's code or the
// store's document (rule 7).
type ClientShipmentView struct {
	Carrier      shipping.Carrier
	CarrierName  string
	ServiceName  string
	Code         string
	Site         string // the carrier's public tracking page, "" for Outra
	SiteWithCode bool   // the page takes the code in its address
	State        ClientShipmentState
	PostedAt     *time.Time
	DeliveredAt  *time.Time
	Events       []ClientEventView
}

// ClientEventView is one thing a carrier reported: "Postado", "Saiu para
// entrega", "Entregue" or "Não entregue", with its time.
type ClientEventView struct {
	Kind shipping.EventKind
	At   time.Time
}

// ClientShipmentState is where a package stands for its client. The values
// are part of the contract.
type ClientShipmentState string

// The client's shipment states. A label bought and not yet posted is
// Prepared: "A loja já preparou o envio. O código de rastreio aparece aqui
// quando o pacote for postado."
const (
	ShipmentPrepared    ClientShipmentState = "prepared"
	ShipmentPosted      ClientShipmentState = "posted"
	ShipmentDelivered   ClientShipmentState = "delivered"
	ShipmentUndelivered ClientShipmentState = "undelivered"
)

// clientShipments maps the shipping context's client read model. Only the
// events a client may see are kept, whatever came back (defense in depth: the
// read already hides the rest), and a shipment a client cannot see at all (a
// cancelled label or one not yet paid) is left out.
func clientShipments(list []ClientShipmentRecord) []ClientShipmentView {
	var out []ClientShipmentView
	for _, r := range list {
		state, ok := clientShipmentState(r.State)
		if !ok {
			continue
		}
		v := ClientShipmentView{
			Carrier: r.Carrier, CarrierName: r.CarrierName, ServiceName: r.ServiceName, Code: r.Code, State: state,
			PostedAt: timePtr(r.PostedAt), DeliveredAt: timePtr(r.DeliveredAt),
		}
		if r.Code != "" {
			v.Site, v.SiteWithCode = r.Carrier.Site(r.Code)
		}
		for _, e := range r.Events {
			if e.Kind.ForClient() {
				v.Events = append(v.Events, ClientEventView(e))
			}
		}
		out = append(out, v)
	}
	return out
}

// clientShipmentState maps a shipment's state to the client's four words,
// false for one the client never sees.
func clientShipmentState(s shipping.ShipmentState) (ClientShipmentState, bool) {
	switch s {
	case shipping.StateGenerated:
		return ShipmentPrepared, true
	case shipping.StatePosted:
		return ShipmentPosted, true
	case shipping.StateDelivered:
		return ShipmentDelivered, true
	case shipping.StateUndelivered:
		return ShipmentUndelivered, true
	}
	return "", false
}

func timePtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
