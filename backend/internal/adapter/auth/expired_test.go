package auth_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// A genuine token past its expiry is a 401 that also says so, so the authn
// middleware keeps it out of the per-IP count (ADR 0034).
func TestAccessTokens_ExpiredGenuineTokenSaysSo(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	raw := f.issue(t, f.staff(t))
	f.clock.Set(start.Add(time.Hour))

	mustRefuse(t, f.tokens, raw, shared.AudienceBackoffice)
	_, err := f.tokens.Verify(context.Background(), raw, shared.AudienceBackoffice)
	if !errors.Is(err, appidentity.ErrAccessTokenExpired) {
		t.Errorf("Verify: %v; want ErrAccessTokenExpired", err)
	}
	if strings.Contains(err.Error(), raw) {
		t.Error("the error carries the token")
	}
}

// The exemption is bounded: a genuine token is said to be expired for
// ExpiredTokenWindow after its exp, and an older one is an ordinary refusal,
// so a free token cannot be a never-counted 401 for ever.
func TestAccessTokens_ExpiredTokenWindow(t *testing.T) {
	t.Parallel()

	exp := start.Add(identity.AccessTokenLifetime)
	for name, tc := range map[string]struct {
		at   time.Time
		want bool
	}{
		"just expired":             {exp.Add(time.Minute), true},
		"at the end of the window": {exp.Add(auth.ExpiredTokenWindow), true},
		"a second past it":         {exp.Add(auth.ExpiredTokenWindow + time.Second), false},
		"a week later":             {exp.Add(7 * 24 * time.Hour), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			raw := f.issue(t, f.staff(t))
			f.clock.Set(tc.at)

			mustRefuse(t, f.tokens, raw, shared.AudienceBackoffice)
			_, err := f.tokens.Verify(context.Background(), raw, shared.AudienceBackoffice)
			if got := errors.Is(err, appidentity.ErrAccessTokenExpired); got != tc.want {
				t.Errorf("Verify: %v; said expired = %v, want %v", err, got, tc.want)
			}
		})
	}
}

// Only expiry is read as "expired": a token that is also forged, for
// another audience or issuer, or of another kind never is, whatever its
// exp says. Otherwise junk with a past exp would skip the IP budget.
func TestAccessTokens_ExpiredButNotGenuineIsNotSaidToBeExpired(t *testing.T) {
	t.Parallel()

	tests := map[string]func(t *testing.T, f *fixture, c appidentity.AccessClaims) (raw string, aud shared.Audience){
		"another audience": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			return f.issue(t, c), shared.AudienceClient
		},
		"a forged signature": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			_, other := newKey(t)
			return sign(t, jwt.SigningMethodEdDSA, other, map[string]any{"kid": f.keys.KID()}, body(c)), shared.AudienceBackoffice
		},
		"another token's signature": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			parts := strings.Split(f.issue(t, c), ".")
			return parts[0] + "." + parts[1] + "." + strings.Split(f.issue(t, f.staff(t)), ".")[2], shared.AudienceBackoffice
		},
		"an unknown kid": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			return sign(t, jwt.SigningMethodEdDSA, f.key, map[string]any{"kid": "nope"}, body(c)), shared.AudienceBackoffice
		},
		"another issuer": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			raw, err := accessTokens(t, f.keys, "https://outra.example", f.clock).Issue(context.Background(), c)
			if err != nil {
				t.Fatal(err)
			}
			return raw, shared.AudienceBackoffice
		},
		"another typ": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			return sign(t, jwt.SigningMethodEdDSA, f.key, map[string]any{"kid": f.keys.KID(), "typ": "JWT"}, body(c)), shared.AudienceBackoffice
		},
		"claims that make no principal": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			m := body(c)
			m["role"] = "emperor"
			return sign(t, jwt.SigningMethodEdDSA, f.key, map[string]any{"kid": f.keys.KID()}, m), shared.AudienceBackoffice
		},
		"a lifetime no token has": func(t *testing.T, f *fixture, c appidentity.AccessClaims) (string, shared.Audience) {
			m := body(c)
			m["exp"] = c.IssuedAt.Add(24 * time.Hour).Unix()
			return sign(t, jwt.SigningMethodEdDSA, f.key, map[string]any{"kid": f.keys.KID()}, m), shared.AudienceBackoffice
		},
		"garbage": func(*testing.T, *fixture, appidentity.AccessClaims) (string, shared.Audience) {
			return "not.a.token", shared.AudienceBackoffice
		},
	}
	for name, forge := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)
			raw, aud := forge(t, f, f.staff(t))
			f.clock.Set(start.Add(24 * time.Hour)) // past every exp these tokens carry

			mustRefuse(t, f.tokens, raw, aud)
			if _, err := f.tokens.Verify(context.Background(), raw, aud); errors.Is(err, appidentity.ErrAccessTokenExpired) {
				t.Errorf("Verify: %v; a token that is not genuine was said to be expired", err)
			}
		})
	}
}

// A token refused for a reason other than expiry never says expired.
func TestAccessTokens_LiveRefusalsAreNotExpiry(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	raw := f.issue(t, f.staff(t))

	_, err := f.tokens.Verify(context.Background(), raw, shared.AudienceClient)
	if err == nil || errors.Is(err, appidentity.ErrAccessTokenExpired) {
		t.Errorf("Verify for another audience: %v; want a refusal that is not expiry", err)
	}
}
