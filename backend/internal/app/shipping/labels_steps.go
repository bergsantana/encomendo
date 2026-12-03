package shipping

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The words Melhor Envio gives a label's status
// (docs/plans/m11-code-design.md, Provider). A label is paid once it is
// released; every later status implies it. The spelling of "canceled" is
// Melhor Envio's; "cancelled" is accepted too.
const (
	statusReleased    = "released"
	statusGenerated   = "generated"
	statusPosted      = "posted"
	statusDelivered   = "delivered"
	statusUndelivered = "undelivered"
	statusCanceled    = "canceled"
	statusCancelled   = "cancelled"
	statusExpired     = "expired"
)

// paidStatus reports a label Melhor Envio shows as paid.
func paidStatus(status string) bool {
	switch status {
	case statusReleased, statusGenerated, statusPosted, statusDelivered, statusUndelivered:
		return true
	}
	return false
}

// goneStatus reports a label that no longer exists at Melhor Envio.
func goneStatus(status string) bool {
	return status == statusCanceled || status == statusCancelled || status == statusExpired
}

// runPurchase takes every leased shipment through cart, checkout and
// generate, in that order, each step only for the shipments that are at it.
func (s *Service) runPurchase(ctx context.Context, p *purchase) error {
	if err := s.cartDrafts(ctx, p); err != nil {
		return err
	}
	if err := s.payCarts(ctx, p); err != nil {
		return err
	}
	return s.generatePaid(ctx, p)
}

// load reads the leased shipments afresh.
func (s *Service) load(ctx context.Context, ids []shared.ShipmentID) ([]*shipping.Shipment, error) {
	out := make([]*shipping.Shipment, 0, len(ids))
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, id := range ids {
			sh, err := s.d.Shipments.ByID(ctx, id)
			if err != nil {
				return fmt.Errorf("read shipment %s: %w", id, err)
			}
			out = append(out, sh)
		}
		return nil
	})
	return out, err
}

// mutate reads the shipment afresh, applies fn and saves it, in one short
// transaction: no Provider call is ever inside one.
func (s *Service) mutate(ctx context.Context, id shared.ShipmentID, fn func(*shipping.Shipment) error) error {
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		sh, err := s.d.Shipments.ByID(ctx, id)
		if err != nil {
			return fmt.Errorf("read shipment %s: %w", id, err)
		}
		if err := fn(sh); err != nil {
			return err
		}
		if err := s.d.Shipments.Update(ctx, sh); err != nil {
			return fmt.Errorf("save shipment %s: %w", id, err)
		}
		return nil
	})
}

// cartDrafts puts each draft label in the Melhor Envio cart, finding the item
// a lost answer already made by its tag before adding another.
func (s *Service) cartDrafts(ctx context.Context, p *purchase) error {
	list, err := s.load(ctx, p.ids)
	if err != nil {
		return err
	}
	for _, sh := range list {
		if sh.State() != shipping.StateDraft {
			continue
		}
		plan, ok := p.plans[sh.Volume()]
		if !ok {
			return fmt.Errorf("no plan for volume %d of shipment %s: %w", sh.Volume(), sh.ID(), ErrLabelState)
		}
		item, found, err := s.d.Provider.FindInCart(ctx, p.access, sh.ID().String())
		if err != nil {
			return s.providerErr(ctx, "look for the label in the cart", err)
		}
		if !found {
			item, err = s.d.Provider.AddToCart(ctx, p.access, CartInput{
				ServiceID: sh.Service(), From: p.origin, To: p.req.Recipient, Plan: plan, Declare: p.declare,
				InvoiceKey: p.req.InvoiceKey, Tag: sh.ID().String(), OrderNumber: p.req.OrderNumber,
			})
			if err != nil {
				return s.providerErr(ctx, "add the label to the cart", err)
			}
		}
		if err := s.mutate(ctx, sh.ID(), func(sh *shipping.Shipment) error { return sh.InCart(item.ID, item.Protocol, item.Price) }); err != nil {
			return err
		}
	}
	return nil
}

// payCarts pays the cart items from the balance in one checkout. A label
// Melhor Envio already shows paid (a lost answer of an earlier try) is marked
// paid without a second checkout: that is what keeps a retry from paying
// twice.
func (s *Service) payCarts(ctx context.Context, p *purchase) error {
	list, err := s.load(ctx, p.ids)
	if err != nil {
		return err
	}
	var (
		toPay    []string
		payIDs   []shared.ShipmentID
		markPaid = func(id shared.ShipmentID) error {
			p.paidNow[id] = true
			return s.mutate(ctx, id, func(sh *shipping.Shipment) error { return sh.Paid() })
		}
	)
	for _, sh := range list {
		if sh.State() != shipping.StateCart {
			continue
		}
		po, err := s.d.Provider.OrderStatus(ctx, p.access, sh.ProviderOrderID())
		if err != nil {
			return s.labelReadErr(ctx, "read the cart item back", err)
		}
		switch {
		case paidStatus(po.Status):
			if err := markPaid(sh.ID()); err != nil {
				return err
			}
		case goneStatus(po.Status):
			return fmt.Errorf("the label of shipment %s is %s at Melhor Envio: %w", sh.ID(), po.Status, ErrLabelState)
		default:
			toPay, payIDs = append(toPay, sh.ProviderOrderID()), append(payIDs, sh.ID())
		}
	}
	if len(toPay) == 0 {
		return nil
	}
	if err := s.d.Provider.Checkout(ctx, p.access, toPay); err != nil {
		if errors.Is(err, ErrInsufficientBalance) {
			return fmt.Errorf("checkout: %w", err)
		}
		return s.providerErr(ctx, "pay the labels", err)
	}
	for _, id := range payIDs {
		if err := markPaid(id); err != nil {
			return err
		}
	}
	return nil
}

// generatePaid makes the paid labels printable in one call. A label that was
// paid in an earlier try is read back first: one Melhor Envio already shows
// generated is marked so without generating again.
func (s *Service) generatePaid(ctx context.Context, p *purchase) error {
	list, err := s.load(ctx, p.ids)
	if err != nil {
		return err
	}
	var (
		toGen  []string
		genIDs []shared.ShipmentID
	)
	for _, sh := range list {
		if sh.State() != shipping.StatePaid {
			continue
		}
		done, err := s.alreadyGenerated(ctx, p, sh)
		if err != nil {
			return err
		}
		if !done {
			toGen, genIDs = append(toGen, sh.ProviderOrderID()), append(genIDs, sh.ID())
		}
	}
	if len(toGen) == 0 {
		return nil
	}
	if err := s.d.Provider.Generate(ctx, p.access, toGen); err != nil {
		return s.providerErr(ctx, "generate the labels", err)
	}
	for _, id := range genIDs {
		if err := s.mutate(ctx, id, func(sh *shipping.Shipment) error { return sh.Generated() }); err != nil {
			return err
		}
	}
	return nil
}

// alreadyGenerated marks a paid label generated when Melhor Envio already
// shows it so (a lost answer of an earlier try) and says whether it did. A
// label paid in this very purchase was not generated yet, and is not read.
func (s *Service) alreadyGenerated(ctx context.Context, p *purchase, sh *shipping.Shipment) (bool, error) {
	if p.paidNow[sh.ID()] {
		return false, nil
	}
	po, err := s.d.Provider.OrderStatus(ctx, p.access, sh.ProviderOrderID())
	if err != nil {
		return false, s.labelReadErr(ctx, "read the paid label back", err)
	}
	if po.GeneratedAt.IsZero() && po.Status != statusGenerated && po.Status != statusPosted {
		return false, nil
	}
	err = s.mutate(ctx, sh.ID(), func(sh *shipping.Shipment) error { return sh.Generated() })
	return err == nil, err
}

// labelReadErr maps the error of reading a label back: a label Melhor Envio
// does not know any more is a label that cannot go on (ErrLabelState).
func (s *Service) labelReadErr(ctx context.Context, doing string, err error) error {
	if errors.Is(err, ErrProviderNotFound) {
		return fmt.Errorf("%s: %w", doing, ErrLabelState)
	}
	return s.providerErr(ctx, doing, err)
}

// release clears the leases of a finished or failed purchase. It runs after
// the caller's context may be cancelled, so it uses one that is not: a lease
// left behind would only expire after LeaseTTL, but a prompt release lets the
// retry go on at once. A failure is dropped for that same reason.
func (s *Service) release(ctx context.Context, ids []shared.ShipmentID) {
	ctx = context.WithoutCancel(ctx)
	for _, id := range ids {
		_ = s.mutate(ctx, id, func(sh *shipping.Shipment) error { sh.Release(); return nil }) // best effort: the lease expires by itself
	}
}

// records reads the order's live labels as records.
func (s *Service) records(ctx context.Context, order shared.OrderID) ([]shipping.ShipmentRecord, error) {
	var out []shipping.ShipmentRecord
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		live, err := s.d.Shipments.LiveLabels(ctx, order)
		if err != nil {
			return fmt.Errorf("read the labels of order %s: %w", order, err)
		}
		for _, sh := range live {
			out = append(out, sh.Record())
		}
		return nil
	})
	return out, err
}
