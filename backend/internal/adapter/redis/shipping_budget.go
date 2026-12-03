package redis

import (
	"context"
	"errors"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// providerQuoteRule is the budget of Melhor Envio quotes the store page may
// spend per store: 600 in any 10 minutes (ADR 0038, amendment A7). The
// number is a guess to revisit once Melhor Envio's own limits are read. The
// key is g:rl:melhor-envio-quote:store:{tenant}: global like every rate
// key, with the store as its value.
var providerQuoteRule = ratelimit.Rule{Name: "melhor-envio-quote", Kind: ratelimit.KindStore, Limit: 600, Window: 10 * time.Minute}

// counter is the part of RateLimiter the budget uses.
type counter interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration)
}

// ProviderBudget implements appshipping.ProviderBudget over the rate
// limiter. It fails open, as every limit but the ones that protect someone
// else does (ADR 0021): when Redis cannot count, the quote goes ahead and
// RateLimiter has logged the failure. Past the budget the store page gets
// the table only, with ProviderBusy.
type ProviderBudget struct{ limiter counter }

var _ appshipping.ProviderBudget = (*ProviderBudget)(nil)

// NewProviderBudget returns the budget on l. It returns an error for a nil
// limiter.
func NewProviderBudget(l *RateLimiter) (*ProviderBudget, error) {
	if l == nil {
		return nil, errors.New("redis: the provider budget needs a rate limiter")
	}
	return &ProviderBudget{limiter: l}, nil
}

// Allow implements appshipping.ProviderBudget. It counts one quote of the
// store and reports whether it is within the budget.
func (b *ProviderBudget) Allow(ctx context.Context, tenant shared.TenantID) bool {
	ok, _ := b.limiter.Allow(ctx, providerQuoteRule.Key(tenant.String()), providerQuoteRule.Limit, providerQuoteRule.Window)
	return ok
}
