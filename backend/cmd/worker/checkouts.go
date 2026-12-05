package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CheckoutBatch bounds one store's expiry run: the rest wait for the next.
const CheckoutBatch = 50

// checkoutStoreList is the platform role's list of the stores with unpaid
// checkouts past their deadline (adapter/postgres.PlatformStores).
type checkoutStoreList interface {
	WithExpiredCheckouts(ctx context.Context, now time.Time) ([]postgres.CheckoutStore, error)
}

// checkoutExpirer cancels a store's unpaid checkouts past their deadline as
// the system, with no Asaas call (apporder's System.ExpireCheckouts).
type checkoutExpirer interface {
	ExpireCheckouts(ctx context.Context, tenant shared.TenantID, limit int) (int, error)
}

// checkoutJobs is the stores' loop's side of "Pagar ao fazer o pedido" (ADR
// 0046 section 4): every relay round, the unpaid orders past their 24 hours
// of a store whose payments can't be checked with Asaas (online payments
// off, an account no longer approved, or a suspended store) are cancelled
// at once, since nothing can be paid there. A store active or unpaid with an
// approved account is left to the Asaas jobs (paymentJobs, ADR 0049 C27),
// which cancel its payments at Asaas first; asaas says they run. A suspended store whose
// account is still approved is expired here, but through charges, which
// cancel its payments at Asaas first too: its open Pix codes must not stay
// payable for an order already cancelled.
type checkoutJobs struct {
	stores  checkoutStoreList
	orders  checkoutExpirer
	charges checkoutExpirer // appcharge's ExpireCheckouts; nil while ASAAS_ENABLED is off
	clock   interface{ Now() time.Time }
	log     *slog.Logger
}

// round expires every listed store's unpaid checkouts left to it. One store
// failing or panicking stops no other.
func (c *checkoutJobs) round(ctx context.Context) {
	stores, err := c.stores.WithExpiredCheckouts(ctx, c.clock.Now())
	if err != nil {
		c.log.Error("list the stores with unpaid checkouts", "err", err)
		return
	}
	for _, s := range stores {
		if ctx.Err() != nil {
			return
		}
		switch {
		case c.charges != nil && s.ByAsaas:
			continue
		case c.charges != nil && s.Approved:
			c.expire(ctx, s.Tenant, c.charges)
		default:
			c.expire(ctx, s.Tenant, c.orders)
		}
	}
}

// expire runs one store's expiry with by, in the store's system scope.
func (c *checkoutJobs) expire(ctx context.Context, tenant shared.TenantID, by checkoutExpirer) {
	defer func() {
		if r := recover(); r != nil {
			c.log.Error("expire checkouts panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, c.log, tenant)
	if !ok {
		return
	}
	n, err := by.ExpireCheckouts(sctx, tenant, CheckoutBatch)
	switch {
	case err != nil && !errors.Is(err, context.Canceled):
		c.log.Error("expire checkouts", "tenant", tenant.String(), "err", err)
	case n > 0:
		c.log.Info("expire checkouts", "tenant", tenant.String(), "expired", n)
	}
}
