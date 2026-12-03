package redis

import (
	"context"
	"errors"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// strictCounter is the part of RateLimiter the charge check limiter uses.
type strictCounter interface {
	AllowStrict(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration, error)
}

// ChargeCheckLimiter implements appcharge.CheckLimiter: the store page's
// read-back of one payment attempt at Asaas is counted per attempt, under
// ratelimit.StoreChargeCheck (ADR 0039, step 10.7). The attempt's id is
// not a secret and names no one, so it is the key as it is.
//
// It fails closed, unlike the other limits: a count that cannot be made
// means "asked too often", so an outage of Redis can never turn the store
// page's polling into a flood of reads at Asaas, whose rate limits belong
// to the store's account. The page then keeps waiting for the webhook.
type ChargeCheckLimiter struct {
	limiter strictCounter
	rule    ratelimit.Rule
}

var _ appcharge.CheckLimiter = (*ChargeCheckLimiter)(nil)

// NewChargeCheckLimiter returns the limiter on l. It returns an error for a
// nil limiter.
func NewChargeCheckLimiter(l *RateLimiter) (*ChargeCheckLimiter, error) {
	if l == nil {
		return nil, errors.New("redis: the charge check limiter needs a rate limiter")
	}
	return &ChargeCheckLimiter{limiter: l, rule: ratelimit.StoreChargeCheck}, nil
}

// Allow implements appcharge.CheckLimiter. It counts one read of the
// attempt, and reports false, with no error, past the limit and when Redis
// cannot count (RateLimiter has logged that).
func (c *ChargeCheckLimiter) Allow(ctx context.Context, _ shared.TenantID, attempt shared.ChargeAttemptID) (bool, error) {
	ok, _, err := c.limiter.AllowStrict(ctx, c.rule.Key(attempt.String()), c.rule.Limit, c.rule.Window)
	if err != nil {
		return false, nil
	}
	return ok, nil
}
