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
// SeesCosts (the owner): costs are internal (rule 7).
func (s *Service) OrderShipments(ctx context.Context, order shared.OrderID) (OrderShipmentsView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return OrderShipmentsView{}, err
	}
	var (
		list  []*shipping.Shipment
		conn  *shipping.Connection
		found bool
	)
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if list, err = s.d.Shipments.ByOrder(ctx, order); err != nil {
			return fmt.Errorf("read shipments of order %s: %w", order, err)
		}
		conn, found, err = s.d.Connections.Get(ctx)
		return err
	})
	if err != nil {
		return OrderShipmentsView{}, err
	}
	view := OrderShipmentsView{Connection: s.summarize(conn, found, s.d.Clock.Now())}
	owner := identity.SeesCosts(by.Role())
	var total int64
	for _, sh := range list {
		v := shipmentView(sh, owner)
		view.Shipments = append(view.Shipments, v)
		if c, ok := sh.LabelCost(); owner && ok && sh.State() != shipping.StateCancelled {
			total += c.Cents()
		}
	}
	if owner {
		sum, _ := shared.NewMoney(total, shipping.Currency) // Currency is a valid code
		view.LabelCostTotal = &sum
	}
	return view, nil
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
