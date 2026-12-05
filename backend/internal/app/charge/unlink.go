package charge

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const (
	// refundWindow is how far back a refund asked through Encomendo still
	// keeps the account in use while Asaas has not finished it: a card
	// refund takes up to 10 business days, and a refund Asaas denied must
	// not refuse the unlink forever (ADR 0047, section 1).
	refundWindow = 30 * 24 * time.Hour
	// inUseOrders is how many orders a refusal names.
	inUseOrders = 20
)

// UnlinkAccount makes Encomendo forget the store's Asaas account
// ("Desvincular conta do Asaas", ADR 0047), for the owner. The account keeps
// existing at Asaas with its balance, and Asaas is not called. In one
// transaction it holds the store's account lock exclusively, so no Cobrança
// is made meanwhile, counts what is still open and, when nothing is,
// deletes the account with its sealed key, webhook reference and token
// hash; the audit trigger records it. Cobranças, attempts and payments
// stay. After the commit the store's cached card fees are dropped.
//
// It returns ErrAccountNotFound when the store has no account, an
// *AccountInUseError (charge.ErrAccountInUse) naming what is open, and
// shared.ErrVersionConflict when the account changed meanwhile.
func (s *Service) UnlinkAccount(ctx context.Context) error {
	by, err := authz.Require(ctx, identity.PermPaymentAccount)
	if err != nil {
		return err
	}
	tenant := by.TenantID()
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.d.Accounts.LockExclusive(ctx, tenant); err != nil {
			return fmt.Errorf("lock the payment account: %w", err)
		}
		a, _, err := s.d.Accounts.ByTenant(ctx, tenant)
		if err != nil {
			return err
		}
		inUse, err := s.d.Accounts.InUse(ctx, tenant, s.d.Clock.Now().Add(-refundWindow), inUseOrders)
		if err != nil {
			return fmt.Errorf("count what is open: %w", err)
		}
		if err := a.Unlink(inUse.Items); errors.Is(err, charge.ErrAccountInUse) {
			return &AccountInUseError{InUse: inUse}
		} else if err != nil {
			return err
		}
		return s.d.Accounts.Delete(ctx, a)
	})
	if err != nil {
		return err
	}
	s.dropFees(ctx, tenant)
	return nil
}

// feesKey is the cache key of the store's own card fees.
func feesKey(tenant shared.TenantID) (appshared.Key, error) {
	return appshared.TenantKey(tenant, "charge", "fees")
}

// dropFees deletes the store's cached card fees, which belonged to the
// account just forgotten.
func (s *Service) dropFees(ctx context.Context, tenant shared.TenantID) {
	if s.d.Cache == nil {
		return
	}
	if k, err := feesKey(tenant); err == nil {
		_ = s.d.Cache.Delete(ctx, k) // a cache that is down keeps the entry for feesTTL at most, and no new account reads it before Asaas approves one
	}
}
