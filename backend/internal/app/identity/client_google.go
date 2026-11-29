package identity

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The lifetimes of the one-time tokens of Google sign-in (ADR 0033).
const (
	// GoogleNonceLifetime is how long a nonce from GoogleNonce works.
	GoogleNonceLifetime = 10 * time.Minute
	// GoogleLinkLifetime is how long a googleLink works: as long as the
	// code sent with it.
	GoogleLinkLifetime = identity.LoginCodeLifetime
)

// nonceValue is what a nonce is stored as: only its presence matters.
const nonceValue = "1"

// GoogleNonce returns a new nonce for one Google sign-in: random, single
// use, valid GoogleNonceLifetime, stored only as its hash. It returns an
// error when no nonce could be drawn or stored.
func (c *ClientService) GoogleNonce(ctx context.Context) (string, error) {
	secret, err := c.base.secrets.NewSecret(ctx)
	if err != nil {
		return "", fmt.Errorf("draw Google nonce: %w", err)
	}
	if err := c.oneTime.Put(ctx, PurposeGoogleNonce, secret.Hash(), nonceValue, GoogleNonceLifetime); err != nil {
		return "", fmt.Errorf("store Google nonce: %w", err)
	}
	return secret.Reveal(), nil
}

// googleOutcome is what a Google sign-in transaction decided: a session for
// read, or that the email needs a code first.
type googleOutcome struct {
	needsCode bool
	read      clientRead
}

// LoginWithGoogle ("Continuar com o Google") uses the nonce up, checks the
// ID token, and starts a client session for the account of its Google sub.
// With no account for that sub yet (ADR 0033):
//   - a trusted email (identity.GoogleClaims.EmailTrusted) links the Google
//     account to the email's account, or gets a new account with both
//     identities when the email has none;
//   - any other email links nothing and creates nothing, whether or not it
//     has an account: a code is sent there, and the answer is
//     GoogleNeedsEmailCodeError with a googleLink. Otherwise whoever holds a
//     Google account on an address they no longer control could sign up
//     first and own the real owner's future account; and the answer would
//     tell who has one (security review of 7.6).
//
// It returns identity.ErrGoogleTokenInvalid for an unknown, expired or used
// nonce, a token the verifier refuses, and a token with no sub or a
// non-ASCII email; identity.ErrGoogleEmailUnverified when Google has not
// verified the email; a CodeSendLimitedError instead of
// GoogleNeedsEmailCodeError when the email was sent its codes for the hour;
// and store failures as they are.
func (c *ClientService) LoginWithGoogle(ctx context.Context, in GoogleInput) (ClientSession, error) {
	claims, err := c.checkGoogle(ctx, in)
	if err != nil {
		return ClientSession{}, err
	}
	fresh, err := c.base.drawToken(ctx)
	if err != nil {
		return ClientSession{}, err
	}
	now := c.base.clock.Now()
	var out googleOutcome
	err = retryOnConflict(func() error {
		return c.base.tx.WithinTx(publicScope(ctx), func(ctx context.Context) error {
			var err error
			out, err = c.googleLocked(ctx, claims, fresh, now)
			return err
		})
	})
	if err != nil {
		return ClientSession{}, err
	}
	if out.needsCode {
		return ClientSession{}, c.askForCode(ctx, claims)
	}
	return c.issueClient(ctx, out.read, fresh, now)
}

// checkGoogle uses the nonce up first, so a nonce never serves twice
// whatever the token, then has the token checked against it.
func (c *ClientService) checkGoogle(ctx context.Context, in GoogleInput) (identity.GoogleClaims, error) {
	nonce, err := shared.ParseSecret(in.Nonce)
	if err != nil || in.IDToken == "" {
		return identity.GoogleClaims{}, fmt.Errorf("malformed Google sign-in: %w", identity.ErrGoogleTokenInvalid)
	}
	_, err = c.oneTime.Take(ctx, PurposeGoogleNonce, nonce.Hash())
	if errors.Is(err, shared.ErrNotFound) {
		return identity.GoogleClaims{}, fmt.Errorf("unknown, expired or used Google nonce: %w", identity.ErrGoogleTokenInvalid)
	}
	if err != nil {
		return identity.GoogleClaims{}, fmt.Errorf("use Google nonce: %w", err)
	}
	claims, err := c.google.Verify(ctx, in.IDToken, in.Nonce)
	if err != nil {
		return identity.GoogleClaims{}, fmt.Errorf("verify Google ID token: %w", err)
	}
	if !claims.EmailVerified {
		return identity.GoogleClaims{}, identity.ErrGoogleEmailUnverified
	}
	// Product rule: client emails are ASCII only, Google's too (ADR 0033,
	// "Client emails are ASCII only").
	email, err := identity.ParseClientEmail(claims.Email.String())
	if err != nil || claims.Sub == "" {
		return identity.GoogleClaims{}, fmt.Errorf("a Google token without a sub or a usable email: %w", identity.ErrGoogleTokenInvalid)
	}
	claims.Email = email
	return claims, nil
}

// googleLocked finds or makes the account of claims and signs in, or
// decides that the email needs a code, in which case it wrote nothing.
func (c *ClientService) googleLocked(ctx context.Context, claims identity.GoogleClaims, fresh freshToken, now time.Time) (googleOutcome, error) {
	acct, err := c.accounts.ByGoogleSub(ctx, claims.Sub)
	if errors.Is(err, shared.ErrNotFound) {
		acct, err = c.accountForGoogle(ctx, claims)
		if err == nil && acct == nil {
			return googleOutcome{needsCode: true}, nil
		}
	}
	if err != nil {
		return googleOutcome{}, fmt.Errorf("find client account by Google: %w", err)
	}
	if err := c.startClientLogin(ctx, acct.ID(), fresh, now); err != nil {
		return googleOutcome{}, err
	}
	r, err := c.read(ctx, acct)
	return googleOutcome{read: r}, err
}

// accountForGoogle returns the account a Google account with no identity
// yet signs in to, or nil when its email is not trusted and needs a code
// first. An untrusted email is never read, so the answer is the same with
// or without an account (security reviews of ADR 0033 and 7.6).
func (c *ClientService) accountForGoogle(ctx context.Context, claims identity.GoogleClaims) (*identity.ClientAccount, error) {
	if !claims.EmailTrusted() {
		return nil, nil
	}
	owner, err := c.accounts.ByEmail(ctx, claims.Email)
	if errors.Is(err, shared.ErrNotFound) {
		return c.createAccount(ctx, claims.Email, claims.Sub)
	}
	if err != nil {
		return nil, fmt.Errorf("find client account: %w", err)
	}
	if err := c.addGoogle(ctx, owner.ID(), claims.Sub); err != nil {
		return nil, err
	}
	return owner, nil
}

// askForCode stores a googleLink bound to the Google sub and the email,
// sends a code to the email, and returns GoogleNeedsEmailCodeError. Past
// the email's send limit it stores and sends nothing and returns the
// CodeSendLimitedError.
func (c *ClientService) askForCode(ctx context.Context, claims identity.GoogleClaims) error {
	if err := c.allowSend(ctx, claims.Email); err != nil {
		return err
	}
	link, err := c.base.secrets.NewSecret(ctx)
	if err != nil {
		return fmt.Errorf("draw googleLink: %w", err)
	}
	if err := c.oneTime.Put(ctx, PurposeGoogleLink, link.Hash(), c.linkValue(claims.Sub, claims.Email), GoogleLinkLifetime); err != nil {
		return fmt.Errorf("store googleLink: %w", err)
	}
	if err := c.sendCode(ctx, claims.Email); err != nil {
		return err
	}
	return GoogleNeedsEmailCodeError{Email: claims.Email, Link: link}
}

// linkSeparator joins a googleLink's sub and email tag. A Google sub is
// visible ASCII (identity.NewGoogleIdentity), so it never holds one.
const linkSeparator = "\x00"

// linkEmailLabel keeps the email tag of a googleLink apart from the code
// hashes made under the same key.
const linkEmailLabel = "google link email\x00"

// linkValue is what a googleLink holds: the Google account and a tag of the
// email it may link through, never sent to the client (security review of
// 7.1). The email is kept only as an HMAC under the login code key, so no
// address sits in Redis in clear (ADR 0021; security review of 7.10).
func (c *ClientService) linkValue(sub string, email identity.Email) string {
	return sub + linkSeparator + c.linkEmailTag(email)
}

func (c *ClientService) linkEmailTag(email identity.Email) string {
	m := hmac.New(sha256.New, c.codeKey)
	m.Write([]byte(linkEmailLabel))
	m.Write([]byte(email.Key()))
	return hex.EncodeToString(m.Sum(nil))
}

// pendingLink is a googleLink presented with a code. Its value is taken at
// most once per call, and kept, so a retried transaction does not find it
// gone.
type pendingLink struct {
	secret shared.Secret
	taken  bool
	value  string
}

// finishLink uses the googleLink up and adds its Google account to acct. It
// returns identity.ErrGoogleTokenInvalid, and links nothing, for a link that
// is unknown, expired or used, bound to another email, or whose Google
// account already signs in to another account.
func (c *ClientService) finishLink(ctx context.Context, acct *identity.ClientAccount, email identity.Email, link *pendingLink) error {
	if !link.taken {
		v, err := c.oneTime.Take(ctx, PurposeGoogleLink, link.secret.Hash())
		if errors.Is(err, shared.ErrNotFound) {
			return fmt.Errorf("unknown, expired or used googleLink: %w", identity.ErrGoogleTokenInvalid)
		}
		if err != nil {
			return fmt.Errorf("use googleLink: %w", err)
		}
		link.taken, link.value = true, v
	}
	sub, bound, ok := strings.Cut(link.value, linkSeparator)
	if !ok || !hmac.Equal([]byte(bound), []byte(c.linkEmailTag(email))) {
		return fmt.Errorf("googleLink of another email: %w", identity.ErrGoogleTokenInvalid)
	}
	owner, err := c.accounts.ByGoogleSub(ctx, sub)
	switch {
	case err == nil && owner.ID() == acct.ID():
		return nil
	case err == nil:
		return fmt.Errorf("googleLink of a Google account linked elsewhere: %w", identity.ErrGoogleTokenInvalid)
	case errors.Is(err, shared.ErrNotFound):
		return c.addGoogle(ctx, acct.ID(), sub)
	default:
		return fmt.Errorf("find client account by Google: %w", err)
	}
}
