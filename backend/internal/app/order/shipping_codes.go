package order

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// errNoShipping means a call that needs the shipping context ran with none
// wired (Deps.Shipping nil): a startup mistake, never a client's.
var errNoShipping = errors.New("order: the shipping context is not wired")

// msgShipmentDelivery is the design document's refusal of a code on a pickup
// (Informar código de rastreio).
const msgShipmentDelivery = "O código de rastreio é só para entrega."

// parseTracking checks a carrier and a code staff typed. Its field errors
// name "carrier", "carrierName" and "trackingCode" under prefix.
func parseTracking(in TrackingInput, prefix string) (shipping.TrackingRef, error) {
	ref, err := shipping.NewTrackingRef(in.Carrier, in.CarrierName, in.Code)
	if err != nil {
		return shipping.TrackingRef{}, prefixed(err, prefix)
	}
	return ref, nil
}

// prefixed names the fields of a validation error under prefix; any other
// error comes back unchanged.
func prefixed(err error, prefix string) error {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return err
	}
	fields := make([]shared.FieldError, len(ve.Fields))
	for i, f := range ve.Fields {
		fields[i] = shared.FieldError{Field: prefix + "." + f.Field, Message: f.Message}
	}
	return shared.NewValidationError(fields...)
}

// advanceShipment notes and records ref, the code typed with "Marcar como
// entregue" (ADR 0038), after o moved to its handed-over status. It runs in
// Advance's transaction, so the move, its history and the shipment commit
// together. Advance has already checked the code and refused one with no
// Entrega.
func (s *Service) advanceShipment(ctx context.Context, o *order.Order, ref shipping.TrackingRef, w writeCtx) error {
	if err := o.NoteTrackingCode(ref, w.by, w.now); err != nil {
		return err
	}
	if s.d.Shipping == nil {
		return nil
	}
	if _, err := s.d.Shipping.RecordTyped(ctx, o.ID(), ref); err != nil {
		return fmt.Errorf("record the tracking code of order %s: %w", o.ID(), err)
	}
	return nil
}

// AddTrackingCode is "Informar código de rastreio" (order:write): a code
// staff type for a delivery order, with or without a hand-over. It notes the
// code in the history, makes a typed shipment and answers the order, the
// shipment and the wa.me link that sends the code, in one transaction. The
// code never fills a date (ADR 0038); on a carrier order in phase ready it
// moves the order to its first shipped status as the caller (shipTyped; ADR
// 0041 answer 6), and no other order moves. It returns
// order.ErrNotDelivery for a pickup, order.ErrOrderClosed for a cancelled
// order, a *shared.ValidationError named under "tracking", and
// shared.ErrVersionConflict.
func (s *Service) AddTrackingCode(ctx context.Context, in TrackingCodeInput) (TrackingCodeView, error) {
	if s.d.Shipping == nil {
		return TrackingCodeView{}, errNoShipping
	}
	var shipment ShipmentView
	var link string
	v, err := s.write(ctx, write{
		perm: identity.PermOrderWrite, order: in.Order, version: in.Version,
		change: func(ctx context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
			ref, err := parseTracking(in.Tracking, "tracking")
			if err != nil {
				return nil, err
			}
			if err := o.NoteTrackingCode(ref, w.by, w.now); err != nil {
				return nil, err
			}
			rec, err := s.d.Shipping.RecordTyped(ctx, o.ID(), ref)
			if err != nil {
				return nil, fmt.Errorf("record the tracking code of order %s: %w", o.ID(), err)
			}
			shipment = shipmentViewFor(rec, w.by)
			if link, err = s.shippedMessage(ctx, o, ref, w); err != nil {
				return nil, err
			}
			return shipTyped(o, w)
		},
	})
	if err != nil {
		return TrackingCodeView{}, err
	}
	return TrackingCodeView{Order: v, Shipment: shipment, WhatsAppURL: link}, nil
}

// shippedMessage records the "shipped" wa.me message of ref for o's customer
// and returns its link. The text never carries the order's link, a cost or a
// supplier (docs/product/design-document.md, E-mails and WhatsApp).
func (s *Service) shippedMessage(ctx context.Context, o *order.Order, ref shipping.TrackingRef, w writeCtx) (string, error) {
	c, err := s.customerOf(ctx, o)
	if err != nil {
		return "", err
	}
	text := shippedText(messageFacts(w.facts, c, o), ref)
	return s.message(ctx, outgoing{order: o, to: c, kind: MessageShipped, text: text, by: w.by.UserID(), at: w.now})
}

// SendShipmentMessage is "Enviar código pelo WhatsApp" (order:write): the wa.me
// link that sends a shipment's carrier and code to the customer, recorded as
// a message of the order. It writes no order. It returns an error matching
// shared.ErrNotFound for an unknown shipment or another order's, and
// shipping.ErrShipmentState for a shipment with no code yet (a label not yet
// posted).
func (s *Service) SendShipmentMessage(ctx context.Context, id shared.OrderID, shipment shared.ShipmentID) (ShipmentLinkView, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return ShipmentLinkView{}, err
	}
	if s.d.Shipping == nil {
		return ShipmentLinkView{}, errNoShipping
	}
	var out ShipmentLinkView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		w, err := s.writeCtx(ctx, by)
		if err != nil {
			return err
		}
		o, err := s.load(ctx, by.TenantID(), id)
		if err != nil {
			return err
		}
		rec, err := s.d.Shipping.Shipment(ctx, o.ID(), shipment)
		if err != nil {
			return fmt.Errorf("read shipment %s: %w", shipment, err)
		}
		if rec.Ref.IsZero() || rec.Ref.Code() == "" || rec.State == shipping.StateCancelled {
			return fmt.Errorf("shipment %s has no tracking code to send: %w", shipment, shipping.ErrShipmentState)
		}
		out.WhatsAppURL, err = s.shippedMessage(ctx, o, rec.Ref, w)
		return err
	})
	return out, err
}
