package middleware_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// lapsedVerifier answers like adapter/auth.AccessTokens for three tokens:
// "live" verifies, "expired" is a genuine token past its expiry, and
// anything else is junk.
type lapsedVerifier struct{}

func (lapsedVerifier) Verify(_ context.Context, raw string, _ shared.Audience) (appidentity.AccessClaims, error) {
	switch raw {
	case "live":
		return appidentity.AccessClaims{Principal: staffPrincipal(), JTI: shared.ID{9}}, nil
	case "expired":
		return appidentity.AccessClaims{}, fmt.Errorf("invalid access token: %w", appidentity.ErrAccessTokenExpired)
	}
	return appidentity.AccessClaims{}, fmt.Errorf("invalid access token: %w", shared.ErrUnauthenticated)
}

type noDenials struct{}

func (noDenials) Denied(context.Context, shared.ID) (bool, error) { return false, nil }

// onRealAuthn wraps the real authn in ByIPOnRefusal over a handler that
// answers with next's status.
func onRealAuthn(t *testing.T, l *limiter, next int) http.Handler {
	t.Helper()
	limits := middleware.NewRateLimits(l, ratelimit.NewClientIP(config.DefaultTrustedProxies()), pseudonyms(t), discard())
	authn := middleware.NewAuthn(lapsedVerifier{}, noDenials{}, discard()).Require(shared.AudienceBackoffice)
	return limits.ByIPOnRefusal(ratelimit.APIByIP, authn)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(next)
	}))
}

func sendToken(h http.Handler, token string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/today", nil)
	r.RemoteAddr = "203.0.113.7:51000"
	r.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// With the address's budget spent, an expired but genuine token still gets
// its 401, which makes the web client refresh; a junk token gets 429. The
// expired one is not counted either.
func TestRateLimits_ByIPOnRefusal_ExpiredGenuineTokenIsNeverCountedNorLimited(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 0, seen: map[string]int{}}
	h := onRealAuthn(t, l, http.StatusTeapot)

	rec := sendToken(h, "expired")
	if rec.Code != http.StatusUnauthorized || problem(t, rec).Code != respond.CodeUnauthenticated || rec.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("an expired token answered %d %s, want authn's own 401", rec.Code, rec.Body.String())
	}
	if len(l.seen) != 0 {
		t.Errorf("an expired token was counted: %v", l.seen)
	}
	if rec = sendToken(h, "junk"); rec.Code != http.StatusTooManyRequests {
		t.Errorf("a junk token past the budget answered %d, want 429", rec.Code)
	}
	if rec = sendToken(h, "live"); rec.Code != http.StatusTeapot {
		t.Errorf("a live token past the budget answered %d, want the handler's", rec.Code)
	}
	if len(l.seen) != 1 {
		t.Errorf("counted %v, want only the junk token", l.seen)
	}
}

// A 401 the next handler makes is the handler's answer, not a refused
// token: it comes back as it is and is never counted.
func TestRateLimits_ByIPOnRefusal_AHandlerOwn401IsNotARefusal(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 0, seen: map[string]int{}}
	rec := sendToken(onRealAuthn(t, l, http.StatusUnauthorized), "live")
	if rec.Code != http.StatusUnauthorized || len(l.seen) != 0 {
		t.Errorf("answered %d and counted %v, want the handler's 401 and no count", rec.Code, l.seen)
	}
}
