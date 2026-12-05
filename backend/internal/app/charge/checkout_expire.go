package charge

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ExpireCheckouts implements ForSystem (ADR 0046 section 4, choice G): for
// each of the store's orders still awaiting their checkout payment past the
// deadline, at most limit, the open Cobranças are cancelled at Asaas first,
// outside any transaction, so the client's Pix code or card stops working;
// then the order is cancelled as the system. A Cobrança Asaas says was paid
// holds the order for ApplyPayment, which records it and releases the
// order, and one whose cancel Asaas refuses (a card still in analysis)
// holds it for the next round. Asaas unavailable stops the run with its
// error. It returns how many orders it cancelled.
func (s *Service) ExpireCheckouts(ctx context.Context, tenant shared.TenantID, limit int) (int, error) {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return 0, err
	}
	ids, err := s.d.Orders.ExpiredCheckouts(ctx, tenant, limit)
	if err != nil {
		return 0, fmt.Errorf("read the unpaid checkouts: %w", err)
	}
	done := 0
	for _, id := range ids {
		held, err := s.closeCheckoutCharges(ctx, tenant, id)
		if err != nil {
			return done, err
		}
		if held {
			continue
		}
		err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.d.Orders.ExpireCheckout(ctx, tenant, id) })
		if err != nil {
			return done, fmt.Errorf("expire order %s: %w", id, err)
		}
		done++
	}
	return done, nil
}

// closeCheckoutCharges cancels the order's open Cobranças at Asaas and in
// the store, and reports whether a payment in flight holds the order.
func (s *Service) closeCheckoutCharges(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (bool, error) {
	var open []*charge.Charge
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		open, err = s.d.Charges.OpenByOrder(ctx, tenant, id)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("read the open charges: %w", err)
	}
	for _, c := range open {
		err := s.cancelAtProvider(ctx, tenant, c.ID())
		switch {
		case errors.Is(err, charge.ErrChargeNotOpen):
			continue
		case errors.Is(err, charge.ErrAlreadyPaid), errors.Is(err, ErrProviderRefused):
			return true, nil
		case err != nil:
			return false, err
		}
		if _, err := s.closeBySystem(ctx, tenant, c.ID()); err != nil {
			return false, err
		}
	}
	return false, nil
}

// GiveUpLateRefund implements ForSystem: when the inbox gives up on a
// payment event (its tenth failed try), a late payment of an expired
// checkout order that the system was still refunding becomes "A devolver"
// for the owner (ADR 0046 section 4), so its refund never vanishes. Any
// other payment is left as it is. Safe to repeat.
func (s *Service) GiveUpLateRefund(ctx context.Context, tenant shared.TenantID, ev WebhookEvent) error {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return err
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.chargeOfEvent(ctx, tenant, ev)
		if errors.Is(err, ErrChargeNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		due, err := s.d.Orders.DueFor(ctx, tenant, c.Order())
		if err != nil {
			return fmt.Errorf("read the order: %w", err)
		}
		if !due.expired() || due.Checkout.Late != order.LateRefunding || !hasToRefund(c) {
			return nil
		}
		return s.noteLate(ctx, c, order.LateToRefund)
	})
}

// chargeOfEvent finds the charge of a payment event's payment or
// installment.
func (s *Service) chargeOfEvent(ctx context.Context, tenant shared.TenantID, ev WebhookEvent) (*charge.Charge, error) {
	if ev.InstallmentID != "" {
		return s.d.Charges.ByProviderInstallment(ctx, tenant, ev.InstallmentID)
	}
	return s.d.Charges.ByProviderPayment(ctx, tenant, ev.PaymentID)
}

// hasToRefund reports whether an attempt of c waits for its refund.
func hasToRefund(c *charge.Charge) bool {
	for _, a := range c.Attempts() {
		if a.State() == charge.AttemptToRefund {
			return true
		}
	}
	return false
}
