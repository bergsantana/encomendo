package charge

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ExpireCharges implements ForSystem: it closes, as expired, the store's
// open Cobranças past their expiry (a staff Cobrança's 3 days; the user's
// answer 18), at most limit (0 for all), and returns how many it closed.
// The views already show such a Cobrança as expired; this writes it, so
// Hoje, the reports and the store page agree with the order screen.
//
// Each one goes as a cancel by the system does: its pending attempts are
// cancelled at Asaas first, outside any transaction, so a client can no
// longer pay a code of a closed Cobrança; one Asaas says was paid in the
// meantime is left open for ApplyPayment, which records it. An outage
// stops the run and returns its error, and the next run tries again:
// nothing is closed locally while its attempts may still be paid.
func (s *Service) ExpireCharges(ctx context.Context, tenant shared.TenantID, limit int) (int, error) {
	if err := s.requireSystem(ctx, tenant); err != nil {
		return 0, err
	}
	var due []*charge.Charge
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		due, err = s.d.Charges.Expiring(ctx, tenant, s.d.Clock.Now(), limit)
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("read the charges past their expiry: %w", err)
	}
	done := 0
	for _, c := range due {
		ok, err := s.expireOne(ctx, tenant, c.ID())
		if err != nil {
			return done, err
		}
		if ok {
			done++
		}
	}
	return done, nil
}

// expireOne cancels the charge's pending attempts at Asaas, then expires it
// in its own transaction, and reports whether it did.
func (s *Service) expireOne(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) (bool, error) {
	err := s.cancelAtProvider(ctx, tenant, id)
	if errors.Is(err, charge.ErrAlreadyPaid) || errors.Is(err, charge.ErrChargeNotOpen) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	expired := false
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Charges.ByID(ctx, tenant, id)
		if err != nil {
			return err
		}
		if !c.Expire(s.d.Clock.Now()) {
			return nil // paid, cancelled or extended in the meantime
		}
		if err := s.d.Charges.Save(ctx, c); err != nil {
			return fmt.Errorf("save the charge: %w", err)
		}
		expired = true
		return nil
	})
	return expired, err
}
