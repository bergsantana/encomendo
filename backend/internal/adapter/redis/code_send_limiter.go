package redis

import (
	"context"
	"errors"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// CodeSendRule is the per-email half of ADR 0033's client-email-code rule:
// 5 sign-in codes an hour per email. It is counted here, in the use case's
// CodeSendLimiter, for both send paths ("Receber código" and a Google
// sign-in that needs a code), so a handler must not count it again under
// the same key; the per-IP half stays in the handler. It is
// ratelimit.ClientEmailCodeByEmail, which a test pins to ADR 0021.
func CodeSendRule() ratelimit.Rule { return ratelimit.ClientEmailCodeByEmail }

// CodeSendLimiter implements appidentity.CodeSendLimiter over the sliding
// windows of RateLimiter, keyed by the email's pseudonym, so no address sits
// in Redis in clear (ADR 0021). Like every limit it fails open: when Redis
// can't count, the code is sent and the failure logged by RateLimiter.
type CodeSendLimiter struct {
	limiter *RateLimiter
	names   ratelimit.Pseudonyms
	rule    ratelimit.Rule
}

var _ appidentity.CodeSendLimiter = (*CodeSendLimiter)(nil)

// NewCodeSendLimiter returns the limiter of CodeSendRule on l, with names
// for the emails' pseudonyms. It returns an error for a nil limiter or the
// zero Pseudonyms, which would key every email alike.
func NewCodeSendLimiter(l *RateLimiter, names ratelimit.Pseudonyms) (*CodeSendLimiter, error) {
	if l == nil || names.IsZero() {
		return nil, errors.New("redis: the code send limiter needs a rate limiter and pseudonyms")
	}
	return &CodeSendLimiter{limiter: l, names: names, rule: CodeSendRule()}, nil
}

// Allow counts one code for email, by the pseudonym of its key, so every
// case of an address shares one count. Past the limit it returns an
// appidentity.CodeSendLimitedError with the wait, and does not count.
func (c *CodeSendLimiter) Allow(ctx context.Context, email identity.Email) error {
	ok, wait := c.limiter.Allow(ctx, c.rule.Key(c.names.Email(email)), c.rule.Limit, c.rule.Window)
	if !ok {
		return appidentity.CodeSendLimitedError{Wait: wait}
	}
	return nil
}
