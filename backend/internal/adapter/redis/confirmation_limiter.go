package redis

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// ConfirmationRule is ADR 0033's store-confirmation-email rule: 3 order
// confirmation emails an hour to one recipient. A mistyped or hostile
// address would otherwise let the store page mail a stranger without end.
func ConfirmationRule() ratelimit.Rule {
	return ratelimit.Rule{Name: "store-confirmation-email", Kind: ratelimit.KindEmail, Limit: 3, Window: time.Hour}
}

// ConfirmationLimiter implements storefront.RecipientLimiter over the sliding
// windows of RateLimiter, keyed by the recipient's pseudonym so no address
// sits in Redis in clear (ADR 0021). Unlike the other limits it fails
// closed: when Redis cannot count it returns an error and the caller sends
// nothing, because the limit protects a stranger's inbox.
type ConfirmationLimiter struct {
	limiter *RateLimiter
	names   ratelimit.Pseudonyms
	rule    ratelimit.Rule
}

var _ storefront.RecipientLimiter = (*ConfirmationLimiter)(nil)

// NewConfirmationLimiter returns the limiter of ConfirmationRule on l, with
// names for the emails' pseudonyms. It returns an error for a nil limiter or
// the zero Pseudonyms, which would key every address alike.
func NewConfirmationLimiter(l *RateLimiter, names ratelimit.Pseudonyms) (*ConfirmationLimiter, error) {
	if l == nil || names.IsZero() {
		return nil, errors.New("redis: the confirmation limiter needs a rate limiter and pseudonyms")
	}
	return &ConfirmationLimiter{limiter: l, names: names, rule: ConfirmationRule()}, nil
}

// Allow counts one email to recipient, by the pseudonym of its lower-cased
// address, so every case of an address shares one count. It reports false,
// without counting, past the limit. It returns an error for a recipient that
// is not an ASCII email address (the error never names it) and when Redis
// cannot count.
func (c *ConfirmationLimiter) Allow(ctx context.Context, recipient string) (bool, error) {
	email, err := identity.ParseClientEmail(recipient)
	if err != nil {
		return false, errors.New("redis: the confirmation recipient is not an email address")
	}
	ok, _, err := c.limiter.AllowStrict(ctx, c.rule.Key(c.names.Email(email)), c.rule.Limit, c.rule.Window)
	if err != nil {
		return false, fmt.Errorf("count confirmation email: %w", err)
	}
	return ok, nil
}
