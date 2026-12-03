package shipping

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// labelGround is what a purchase reads before it calls Melhor Envio.
type labelGround struct {
	access  shipping.Sealed
	origin  shipping.Origin
	declare bool
	live    []*shipping.Shipment
}

// purchase is one BuyLabel in progress: the access token, the request and the
// shipments it holds a lease on, by id (each step reloads, so the version
// lock never meets a stale copy).
type purchase struct {
	access  Secret
	origin  shipping.Origin
	declare bool
	req     shipping.LabelRequest
	ids     []shared.ShipmentID
	plans   map[int]shipping.LabelPlan
	paidNow map[shared.ShipmentID]bool
}

// BuyLabel buys the order's label at Melhor Envio: cart, checkout from the
// store's balance, generate. It needs shipping:buy and returns one shipment
// per cart item (a carrier that takes one volume per label makes several).
//
// Every step is idempotent, so a retry after any failure never pays twice:
//   - a shipment is planned and stored first, with a lease, so a second
//     request meanwhile is shipping.ErrShipmentBusy and a concurrent
//     purchase meets the one-live-label index;
//   - a cart item whose answer was lost is found again by its tag (the
//     shipment id) before another is added;
//   - a checkout is made only for a label Melhor Envio does not show paid,
//     read back with OrderStatus, so a lost answer is not paid again;
//   - ErrInsufficientBalance stops the purchase with the shipments left in
//     the cart, and the next try resumes them.
//
// It returns ErrMelhorEnvioOff, ErrNotConnected, ErrReconnect, ErrNoOrigin,
// ErrLabelState (not a Melhor Envio option) and ErrOptionGone. The
// recipient's CPF, when the carrier needs it, only passes through.
func (s *Service) BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error) {
	by, err := authz.Require(ctx, identity.PermShippingBuy)
	if err != nil {
		return nil, err
	}
	if s.d.Provider == nil {
		return nil, ErrMelhorEnvioOff
	}
	if err := checkLabelRequest(req); err != nil {
		return nil, err
	}
	g, err := s.labelGround(ctx, req.Order)
	if err != nil {
		return nil, err
	}
	p := &purchase{origin: g.origin, declare: g.declare, req: req, paidNow: map[shared.ShipmentID]bool{}}
	if p.access, err = s.openToken(by.TenantID(), g.access, SlotAccess); err != nil {
		return nil, err
	}
	if p.plans, err = s.plansFor(ctx, p, g.live); err != nil {
		return nil, err
	}
	if p.ids, err = s.claimLabels(ctx, by, p); err != nil {
		return nil, err
	}
	runErr := s.runPurchase(ctx, p)
	s.release(ctx, p.ids) // before the records are read, which then show no lease
	if runErr != nil {
		return nil, runErr
	}
	return s.records(ctx, req.Order)
}

// checkLabelRequest refuses a request that cannot make a label: not a Melhor
// Envio option, no products, a carrier that needs the recipient's CPF
// without one, a bad CEP or a bad invoice key.
func checkLabelRequest(req shipping.LabelRequest) error {
	opt := req.Choice.Option
	if req.Order.IsZero() || len(req.Parcels) == 0 || opt.Source != shipping.SourceMelhorEnvio {
		return ErrLabelState
	}
	if opt.Carrier.NeedsRecipientDocument() && req.Recipient.Document.IsZero() {
		return invalid("recipientDocument", MsgRecipientDocument)
	}
	if _, ok := shared.NormalizeCEP(req.Recipient.Address.PostalCode); !ok {
		return invalid("address.postalCode", MsgCEP)
	}
	if req.InvoiceKey != "" {
		if _, err := shipping.ParseInvoiceKey(req.InvoiceKey); err != nil {
			return err
		}
	}
	return nil
}

// labelGround reads the origin, the connection and the order's live labels.
func (s *Service) labelGround(ctx context.Context, order shared.OrderID) (labelGround, error) {
	var g labelGround
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil {
			return fmt.Errorf("read the connection: %w", err)
		}
		switch {
		case !found:
			return ErrNotConnected
		case !c.Usable(s.d.Clock.Now()):
			return ErrReconnect
		}
		st, err := s.d.Settings.Get(ctx)
		if err != nil {
			return fmt.Errorf("read shipping settings: %w", err)
		}
		o, ok := st.Origin()
		if !ok {
			return ErrNoOrigin
		}
		if g.live, err = s.d.Shipments.LiveLabels(ctx, order); err != nil {
			return fmt.Errorf("read the labels of order %s: %w", order, err)
		}
		g.access, g.origin, g.declare = c.Access(), o, st.DeclareValue()
		return nil
	})
	return g, err
}

// plansFor quotes the chosen service again for the packing the label needs,
// when there is a label to plan: none yet, or one still a draft (a cart item
// not made). It returns the plans by volume; nil when nothing needs them.
func (s *Service) plansFor(ctx context.Context, p *purchase, live []*shipping.Shipment) (map[int]shipping.LabelPlan, error) {
	needs := len(live) == 0
	for _, sh := range live {
		needs = needs || sh.State() == shipping.StateDraft
	}
	if !needs {
		return nil, nil
	}
	opt := p.req.Choice.Option
	to, _ := shared.NormalizeCEP(p.req.Recipient.Address.PostalCode) // checked by checkLabelRequest
	callCtx, cancel := context.WithTimeout(ctx, s.quoteTimeout())
	defer cancel()
	options, err := s.d.Provider.Calculate(callCtx, p.access, CalcInput{
		From: p.origin.PostalCode, To: to, Parcels: p.req.Parcels, Declare: p.declare, ServiceID: opt.Service,
	})
	if err != nil {
		return nil, s.providerErr(ctx, "quote the label's packing", err)
	}
	for _, o := range options {
		if o.ID != opt.ID {
			continue
		}
		plans, err := shipping.PlanLabels(o, p.req.Parcels)
		if err != nil {
			return nil, err
		}
		byVolume := make(map[int]shipping.LabelPlan, len(plans))
		for _, pl := range plans {
			byVolume[pl.Volume] = pl
		}
		return byVolume, nil
	}
	return nil, ErrOptionGone
}

// claimLabels stores the order's label shipments, when there are none, and
// leases them all, in one transaction. A shipment under another lease is
// shipping.ErrShipmentBusy and nothing is leased.
func (s *Service) claimLabels(ctx context.Context, by shared.Principal, p *purchase) ([]shared.ShipmentID, error) {
	var ids []shared.ShipmentID
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		now := s.d.Clock.Now()
		live, err := s.d.Shipments.LiveLabels(ctx, p.req.Order)
		if err != nil {
			return fmt.Errorf("read the labels of order %s: %w", p.req.Order, err)
		}
		fresh := len(live) == 0
		if fresh {
			if live, err = s.newLabels(by, p, now); err != nil {
				return err
			}
		}
		for _, sh := range live {
			if err := s.leaseAndSave(ctx, sh, now, fresh); err != nil {
				return err
			}
			ids = append(ids, sh.ID())
		}
		return nil
	})
	return ids, err
}

// leaseAndSave leases the shipment and saves it: a new one is inserted, which
// meets the one-live-label index when another purchase got there first.
func (s *Service) leaseAndSave(ctx context.Context, sh *shipping.Shipment, now time.Time, fresh bool) error {
	if err := sh.Lease(now, LeaseTTL); err != nil {
		return err
	}
	if fresh {
		if err := s.d.Shipments.Insert(ctx, sh); err != nil {
			return fmt.Errorf("store a label of order %s: %w", sh.Order(), err)
		}
		return nil
	}
	if err := s.d.Shipments.Update(ctx, sh); err != nil {
		return fmt.Errorf("lease shipment %s: %w", sh.ID(), err)
	}
	return nil
}

// newLabels makes the draft shipments of the plans. With no plans (the order
// had labels when they were read and none now) the caller meets a purchase
// that changed under it: ErrShipmentBusy asks it to try again.
func (s *Service) newLabels(by shared.Principal, p *purchase, now time.Time) ([]*shipping.Shipment, error) {
	if len(p.plans) == 0 {
		return nil, shipping.ErrShipmentBusy
	}
	var out []*shipping.Shipment
	for vol := 1; vol <= len(p.plans); vol++ {
		sh, err := shipping.NewLabel(by.TenantID(), shared.ShipmentID(s.d.IDs.NewID()), p.req.Order, p.req.Choice.Option, p.plans[vol], by.UserID(), now)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, nil
}
