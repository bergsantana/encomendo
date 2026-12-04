package shipping

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// OrderShipments lists the order's shipments with the carrier's page for
// each code, and where the Melhor Envio link stands. It needs order:read.
// The label's cost, and their total, are in the view only for a role that
// SeesCosts (the owner): costs are internal (rule 7). So are the
// "Remuneração por postagem" of the order's frete and the "Ganho no frete"
// (ADR 0040), read for the owner only.
func (s *Service) OrderShipments(ctx context.Context, order shared.OrderID) (OrderShipmentsView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return OrderShipmentsView{}, err
	}
	owner := identity.SeesCosts(by.Role())
	facts, err := s.orderShipmentFacts(ctx, order, owner)
	if err != nil {
		return OrderShipmentsView{}, err
	}
	view := OrderShipmentsView{Connection: s.summarize(facts.conn, facts.connected, s.d.Clock.Now())}
	for _, sh := range facts.list {
		view.Shipments = append(view.Shipments, shipmentView(sh, owner))
	}
	if !owner {
		return view, nil
	}
	total, labels := liveLabelCost(facts.list)
	view.LabelCostTotal = &total
	if facts.known {
		if view.PostingFee, view.FreightEarned, err = earnings(facts.freight, total, labels); err != nil {
			return OrderShipmentsView{}, fmt.Errorf("the frete of order %s: %w", order, err)
		}
	}
	return view, nil
}

// Tracking reads what the order's shipments say of its trip (ADR 0041), for
// the order's guards, its moves and Hoje. It needs order:read and runs in the
// caller's transaction. An order with no shipment reads the zero value.
func (s *Service) Tracking(ctx context.Context, order shared.OrderID) (shipping.OrderTracking, error) {
	if _, err := authz.Require(ctx, identity.PermOrderRead); err != nil {
		return shipping.OrderTracking{}, err
	}
	var out shipping.OrderTracking
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		list, err := s.d.Shipments.ByOrder(ctx, order)
		if err != nil {
			return fmt.Errorf("read shipments of order %s: %w", order, err)
		}
		out = shipping.TrackOrder(list)
		return nil
	})
	return out, err
}

// shipmentFacts is what OrderShipments reads in its one transaction.
type shipmentFacts struct {
	list      []*shipping.Shipment
	conn      *shipping.Connection
	connected bool
	freight   OrderFreight
	known     bool
}

// orderShipmentFacts reads the order's shipments, the connection and, for
// the owner only, the order's frete and posting fee.
func (s *Service) orderShipmentFacts(ctx context.Context, order shared.OrderID, owner bool) (shipmentFacts, error) {
	var f shipmentFacts
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if f.list, err = s.d.Shipments.ByOrder(ctx, order); err != nil {
			return fmt.Errorf("read shipments of order %s: %w", order, err)
		}
		if f.conn, f.connected, err = s.d.Connections.Get(ctx); err != nil {
			return err
		}
		if !owner {
			return nil
		}
		if f.freight, f.known, err = s.d.Freights.Freight(ctx, order); err != nil {
			return fmt.Errorf("read the frete of order %s: %w", order, err)
		}
		return nil
	})
	return f, err
}

// liveLabelCost sums the cost of the labels not cancelled, and says whether
// any of them reached Melhor Envio (has a cost).
func liveLabelCost(list []*shipping.Shipment) (shared.Money, bool) {
	var total int64
	var live bool
	for _, sh := range list {
		if c, ok := sh.LabelCost(); ok && sh.State() != shipping.StateCancelled {
			total += c.Cents()
			live = true
		}
	}
	sum, _ := shared.NewMoney(total, shipping.Currency) // Currency is a valid code
	return sum, live
}

// earnings are the owner's figures of ADR 0040: the posting fee of the
// order's Melhor Envio frete (nil when zero), and "Ganho no frete", the
// frete less the live labels, nil until a label exists. The backend computes
// it; the screens only show it. It returns shared.ErrCurrencyMismatch for a
// frete in another currency than the labels': no order with a Melhor Envio
// label has one, so it is a broken row, never a nil figure.
func earnings(f OrderFreight, labels shared.Money, anyLabel bool) (fee, earned *shared.Money, err error) {
	if f.PostingFee.Cents() > 0 {
		v := f.PostingFee
		fee = &v
	}
	if !anyLabel {
		return fee, nil, nil
	}
	e, err := f.Freight.Sub(labels)
	if err != nil {
		return nil, nil, fmt.Errorf("frete less the labels: %w", err)
	}
	return fee, &e, nil
}

// shipmentView builds the staff view of a shipment. Only the owner gets the
// label cost.
func shipmentView(sh *shipping.Shipment, owner bool) ShipmentView {
	rec := sh.Record()
	if !owner {
		rec.LabelCost = nil
	}
	v := ShipmentView{Record: rec, LabelCost: rec.LabelCost, Events: sh.Events()}
	v.Site, v.SiteWithCode = sh.Ref().Carrier().Site(sh.Ref().Code())
	return v
}

// shipmentOf reads a shipment of the order. A shipment of another order than
// the one named is ErrNotFound, as an unknown id is (L1).
func (s *Service) shipmentOf(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (*shipping.Shipment, error) {
	var sh *shipping.Shipment
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		sh, err = s.d.Shipments.ByID(ctx, id)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read shipment %s: %w", id, err)
	}
	if sh.Order() != order {
		return nil, fmt.Errorf("shipment %s is not of order %s: %w", id, order, shared.ErrNotFound)
	}
	return sh, nil
}

// Shipment reads one shipment of the order. It needs order:read and returns
// ErrNotFound for a shipment of another order. The record carries the label
// cost: app/order shows it only to the owner.
func (s *Service) Shipment(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error) {
	if _, err := authz.Require(ctx, identity.PermOrderRead); err != nil {
		return shipping.ShipmentRecord{}, err
	}
	sh, err := s.shipmentOf(ctx, order, id)
	if err != nil {
		return shipping.ShipmentRecord{}, err
	}
	return sh.Record(), nil
}

// RecordTyped stores a code staff typed for a delivery order, posted now. It
// needs order:write and runs in the caller's transaction when there is one,
// so a hand-over and its code commit together. Typed shipments get no
// events: no API follows them (ADR 0038).
func (s *Service) RecordTyped(ctx context.Context, in TypedInput) (shipping.ShipmentRecord, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return shipping.ShipmentRecord{}, err
	}
	var rec shipping.ShipmentRecord
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		sh, err := shipping.NewTyped(by.TenantID(), shared.ShipmentID(s.d.IDs.NewID()), in.Order, in.Ref, by.UserID(), s.d.Clock.Now())
		if err != nil {
			return err
		}
		if err := s.d.Shipments.Insert(ctx, sh); err != nil {
			return fmt.Errorf("save the tracking code of order %s: %w", in.Order, err)
		}
		rec = sh.Record()
		return nil
	})
	return rec, err
}

// RemoveTyped removes a typed code, a typo: a label is cancelled instead
// (shipping.ErrNotTyped). It needs order:write and returns ErrNotFound for a
// shipment of another order.
func (s *Service) RemoveTyped(ctx context.Context, order shared.OrderID, id shared.ShipmentID) error {
	if _, err := authz.Require(ctx, identity.PermOrderWrite); err != nil {
		return err
	}
	sh, err := s.shipmentOf(ctx, order, id)
	if err != nil {
		return err
	}
	if !sh.CanRemove() {
		return shipping.ErrNotTyped
	}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Shipments.Delete(ctx, id) })
	if err != nil {
		return fmt.Errorf("remove shipment %s: %w", id, err)
	}
	return nil
}

// ClientShipments reads the order's shipments as a client may see them, in
// a store page scope (by tracking token) or a client area scope. Only the
// events a client may see are kept, whatever the repository returned
// (ClientReads reads through client_order_shipments, which hides the rest).
func (s *Service) ClientShipments(ctx context.Context, order shared.OrderID) ([]ClientShipment, error) {
	if _, cerr := authz.RequireClient(ctx); cerr != nil {
		if _, serr := authz.RequireStore(ctx); serr != nil {
			return nil, errors.Join(cerr, serr)
		}
	}
	var list []ClientShipment
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		list, err = s.d.ClientReads.ByOrder(ctx, order)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the client shipments of order %s: %w", order, err)
	}
	for i := range list {
		list[i].Events = slices.DeleteFunc(slices.Clone(list[i].Events), func(e ClientEvent) bool { return !e.Kind.ForClient() })
	}
	return list, nil
}
