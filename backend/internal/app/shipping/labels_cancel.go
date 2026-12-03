package shipping

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// CancelLabel cancels a label that is not posted yet: it leaves the cart, or
// is cancelled at Melhor Envio, which returns the money to the balance. It
// needs shipping:buy and returns ErrNotFound for a shipment of another order
// (L1), shipping.ErrShipmentState (409 shipment_state) once it is posted,
// shipping.ErrNotLabel for a typed code and shipping.ErrShipmentBusy while
// another step holds the shipment. A typed code is removed, not cancelled.
func (s *Service) CancelLabel(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (ShipmentView, error) {
	by, err := authz.Require(ctx, identity.PermShippingBuy)
	if err != nil {
		return ShipmentView{}, err
	}
	if s.d.Provider == nil {
		return ShipmentView{}, ErrMelhorEnvioOff
	}
	sh, err := s.shipmentOf(ctx, order, id)
	if err != nil {
		return ShipmentView{}, err
	}
	if err := cancelable(sh, s.d.Clock.Now()); err != nil {
		return ShipmentView{}, err
	}
	access, err := s.accessToken(ctx, by.TenantID())
	if err != nil {
		return ShipmentView{}, err
	}
	now := s.d.Clock.Now()
	if err := s.mutate(ctx, id, func(sh *shipping.Shipment) error { return sh.Lease(now, LeaseTTL) }); err != nil {
		return ShipmentView{}, err
	}
	if err := s.cancelAtProvider(ctx, access, sh); err != nil {
		s.release(ctx, []shared.ShipmentID{id})
		return ShipmentView{}, err
	}
	err = s.mutate(ctx, id, func(sh *shipping.Shipment) error {
		sh.Release()
		return sh.Cancel(now)
	})
	if err != nil {
		return ShipmentView{}, err
	}
	done, err := s.shipmentOf(ctx, order, id)
	if err != nil {
		return ShipmentView{}, err
	}
	return shipmentView(done, identity.SeesCosts(by.Role())), nil
}

// cancelable returns the error Cancel would, without changing sh: a dry run
// on a copy, so the provider is never asked to undo a label the domain
// would refuse to cancel.
func cancelable(sh *shipping.Shipment, now time.Time) error {
	probe, err := shipping.RestoreShipment(sh.Record())
	if err != nil {
		return err
	}
	return probe.Cancel(now)
}

// cancelAtProvider undoes the label where it stands at Melhor Envio: a draft
// may have a cart item whose answer was lost; a cart item is removed unless
// it was paid in a lost checkout, which is cancelled like a paid label. A
// label Melhor Envio no longer knows is already gone.
func (s *Service) cancelAtProvider(ctx context.Context, access Secret, sh *shipping.Shipment) error {
	var err error
	switch sh.State() {
	case shipping.StateDraft:
		err = s.cancelDraft(ctx, access, sh)
	case shipping.StateCart:
		err = s.cancelCart(ctx, access, sh)
	default:
		err = s.d.Provider.Cancel(ctx, access, sh.ProviderOrderID(), cancelReason)
	}
	if err != nil && !errors.Is(err, ErrProviderNotFound) {
		return s.providerErr(ctx, "cancel the label at Melhor Envio", err)
	}
	return nil
}

func (s *Service) cancelDraft(ctx context.Context, access Secret, sh *shipping.Shipment) error {
	item, found, err := s.d.Provider.FindInCart(ctx, access, sh.ID().String())
	if err != nil || !found {
		return err
	}
	return s.d.Provider.RemoveFromCart(ctx, access, item.ID)
}

func (s *Service) cancelCart(ctx context.Context, access Secret, sh *shipping.Shipment) error {
	po, err := s.d.Provider.OrderStatus(ctx, access, sh.ProviderOrderID())
	if err != nil {
		return err
	}
	if paidStatus(po.Status) {
		return s.d.Provider.Cancel(ctx, access, sh.ProviderOrderID(), cancelReason)
	}
	return s.d.Provider.RemoveFromCart(ctx, access, sh.ProviderOrderID())
}

// PrintLabel returns the address of the label's PDF. It needs order:write and
// returns ErrNotFound for a shipment of another order and ErrLabelState for
// anything that is not a generated, posted or delivered label. The address is
// Melhor Envio's, never stored.
func (s *Service) PrintLabel(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (string, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return "", err
	}
	if s.d.Provider == nil {
		return "", ErrMelhorEnvioOff
	}
	sh, err := s.shipmentOf(ctx, order, id)
	if err != nil {
		return "", err
	}
	switch {
	case sh.Kind() != shipping.ShipmentLabel:
		return "", shipping.ErrNotLabel
	case sh.State() != shipping.StateGenerated && sh.State() != shipping.StatePosted &&
		sh.State() != shipping.StateDelivered && sh.State() != shipping.StateUndelivered:
		return "", fmt.Errorf("a label in state %s cannot be printed: %w", sh.State(), ErrLabelState)
	}
	access, err := s.accessToken(ctx, by.TenantID())
	if err != nil {
		return "", err
	}
	url, err := s.d.Provider.Print(ctx, access, []string{sh.ProviderOrderID()})
	if err != nil {
		return "", s.providerErr(ctx, "print the label", err)
	}
	return url, nil
}
