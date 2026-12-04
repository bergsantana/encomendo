package inproc

import (
	"context"
	"errors"
	"fmt"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// OrderShipping implements apporder.Shipping over app/shipping's ForOrders
// (ADR 0038). It translates and adds no power: every call runs in the
// caller's context and transaction with its principal, and the shipping side
// authorizes (order:write, shipping:buy, or a store page scope for a store
// request). app/order never imports app/shipping, and app/shipping never
// calls the order, so main.go builds the shipping service first.
type OrderShipping struct{ shipping appshipping.ForOrders }

var _ apporder.Shipping = (*OrderShipping)(nil)

// NewOrderShipping returns the order's shipping port.
func NewOrderShipping(s appshipping.ForOrders) *OrderShipping { return &OrderShipping{shipping: s} }

func quoteRequest(req apporder.ShippingRequest) appshipping.QuoteRequest {
	return appshipping.QuoteRequest{Cart: req.Cart, PostalCode: req.PostalCode, Store: req.Store}
}

// Quote merges the store's table and Melhor Envio for the cart.
func (o *OrderShipping) Quote(ctx context.Context, req apporder.ShippingRequest) (shipping.QuoteResult, error) {
	return o.shipping.Quote(ctx, quoteRequest(req))
}

// Option returns the option id of a quote of req. An option a fresh quote no
// longer has is apporder.ErrShippingOptionGone, which also keeps the shipping
// context's own error, so either matches.
func (o *OrderShipping) Option(ctx context.Context, req apporder.ShippingRequest, id shipping.OptionID) (shipping.Option, error) {
	opt, err := o.shipping.Option(ctx, quoteRequest(req), id)
	if errors.Is(err, appshipping.ErrOptionGone) {
		return shipping.Option{}, fmt.Errorf("%w: %w", apporder.ErrShippingOptionGone, err)
	}
	return opt, err
}

// RecordTyped stores a code staff typed for the order.
func (o *OrderShipping) RecordTyped(ctx context.Context, order shared.OrderID, ref shipping.TrackingRef) (shipping.ShipmentRecord, error) {
	return o.shipping.RecordTyped(ctx, appshipping.TypedInput{Order: order, Ref: ref})
}

// BuyLabel buys the order's labels (shipping:buy there).
func (o *OrderShipping) BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error) {
	return o.shipping.BuyLabel(ctx, req)
}

// Shipment reads one shipment of the order.
func (o *OrderShipping) Shipment(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error) {
	return o.shipping.Shipment(ctx, order, id)
}

// ClientShipments reads the client view of the order's shipments. The shipping
// context's read model has no field for a label cost or a provider id, and
// the copy keeps it that way.
func (o *OrderShipping) ClientShipments(ctx context.Context, order shared.OrderID) ([]apporder.ClientShipmentRecord, error) {
	list, err := o.shipping.ClientShipments(ctx, order)
	if err != nil {
		return nil, err
	}
	out := make([]apporder.ClientShipmentRecord, len(list))
	for i, s := range list {
		r := apporder.ClientShipmentRecord{
			Carrier: s.Carrier, CarrierName: s.CarrierName, Code: s.Code, ServiceName: s.ServiceName, State: s.State,
			PostedAt: s.PostedAt, DeliveredAt: s.DeliveredAt,
		}
		for _, e := range s.Events {
			r.Events = append(r.Events, apporder.ClientEventRecord{Kind: e.Kind, At: e.At})
		}
		out[i] = r
	}
	return out, nil
}

// Tracking reads what the order's shipments say of its trip (order:read
// there).
func (o *OrderShipping) Tracking(ctx context.Context, order shared.OrderID) (shipping.OrderTracking, error) {
	return o.shipping.Tracking(ctx, order)
}
