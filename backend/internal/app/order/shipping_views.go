package order

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// ShippingChoiceView is the frete option an order took, as it was quoted
// ("Frete: {opção}, R$ {valor}"). The order's Freight may differ from Price:
// staff adjust it. Stale is "Os itens mudaram. Recalcular frete?": the
// lines or the address changed since the quote; the frete stays until
// someone recalculates. It is staff data, never in a client view.
type ShippingChoiceView struct {
	Source                 shipping.Source
	Carrier                shipping.Carrier // empty for a table option
	CarrierName            string
	ServiceName            string
	Price                  shared.Money
	Days                   int
	PostalCode             string
	QuotedAt               time.Time
	Stale                  bool
	NeedsRecipientDocument bool
}

// shippingChoiceView maps the order's choice, nil without one.
func shippingChoiceView(o *order.Order) *ShippingChoiceView {
	c := o.Terms().Shipping
	if c == nil {
		return nil
	}
	op := c.Option
	return &ShippingChoiceView{
		Source: op.Source, Carrier: op.Carrier, CarrierName: op.CarrierName, ServiceName: op.ServiceName,
		Price: op.Price, Days: op.Days, PostalCode: c.PostalCode, QuotedAt: c.QuotedAt, Stale: o.ShippingStale(),
		NeedsRecipientDocument: op.Carrier != "" && op.Carrier.NeedsRecipientDocument(),
	}
}

// ShipmentView is one shipment of an order as staff see it, with the
// carrier's page for its code. The label's cost is in the record only for
// the owner (identity.SeesCosts); shipmentViewFor takes it out for every
// other role, whatever the shipping context returned.
type ShipmentView struct {
	Record       shipping.ShipmentRecord
	Site         string
	SiteWithCode bool
}

// shipmentViewFor builds the staff view of rec for by.
func shipmentViewFor(rec shipping.ShipmentRecord, by shared.Principal) ShipmentView {
	if !identity.SeesCosts(by.Role()) {
		rec.LabelCost = nil
	}
	v := ShipmentView{Record: rec}
	if !rec.Ref.IsZero() {
		v.Site, v.SiteWithCode = rec.Ref.Carrier().Site(rec.Ref.Code())
	}
	return v
}

// TrackingCodeView is a code just typed: the order as it is now, the
// shipment made, and the wa.me link that sends the code to the customer.
type TrackingCodeView struct {
	Order       View
	Shipment    ShipmentView
	WhatsAppURL string
}

// LabelView is a label purchase: one shipment per cart item at Melhor Envio
// (one per volume for Correios, J&T and Loggi). LabelCostTotal is the
// owner's only: the cost of the labels is internal (rule 7).
type LabelView struct {
	Shipments      []ShipmentView
	LabelCostTotal *shared.Money
}

// ShipmentLinkView is the wa.me link that sends a shipment's code.
type ShipmentLinkView struct {
	WhatsAppURL string
}
