package http

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// clientRoutes are the /auth/client operations of the contract, and the
// per-IP rule in front of each ("" for none).
var clientRoutes = []struct{ path, rule string }{
	{"/auth/client/email-code", "client-email-code"},
	{"/auth/client/email-code/verify", "client-email-code-verify"},
	{"/auth/client/refresh", "client-refresh"},
	{"/auth/client/logout", ""},
	{"/auth/client/google/nonce", "client-google-nonce"},
	{"/auth/client/google", "client-google"},
}

// clientReached is a fake appidentity.ClientUseCases that records the
// calls that got through, the caller of the account calls and the deadline
// they ran under. Sign-in calls fail with ErrUnauthenticated, which every
// route answers without more input.
type clientReached struct {
	mu       sync.Mutex
	calls    int
	caller   shared.Principal
	deadline time.Time
}

func (u *clientReached) hit(ctx context.Context) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.deadline, _ = ctx.Deadline()
	u.caller, _ = authz.PrincipalFrom(ctx)
	return shared.ErrUnauthenticated
}

func (u *clientReached) RequestEmailCode(ctx context.Context, _ appidentity.EmailCodeInput) error {
	return u.hit(ctx)
}

func (u *clientReached) VerifyEmailCode(ctx context.Context, _ appidentity.VerifyCodeInput) (appidentity.ClientSession, error) {
	return appidentity.ClientSession{}, u.hit(ctx)
}

func (u *clientReached) GoogleNonce(ctx context.Context) (string, error) { return "", u.hit(ctx) }

func (u *clientReached) LoginWithGoogle(ctx context.Context, _ appidentity.GoogleInput) (appidentity.ClientSession, error) {
	return appidentity.ClientSession{}, u.hit(ctx)
}

func (u *clientReached) RefreshClient(ctx context.Context, _ appidentity.RefreshInput) (appidentity.ClientSession, error) {
	return appidentity.ClientSession{}, u.hit(ctx)
}

func (u *clientReached) LogoutClient(ctx context.Context, _ string) error { return u.hit(ctx) }

func (u *clientReached) ClientProfile(ctx context.Context) (appidentity.ClientProfileView, error) {
	_ = u.hit(ctx) // the account calls answer a profile, below
	p, _ := authz.PrincipalFrom(ctx)
	return appidentity.ClientProfileView{ID: p.ClientAccountID(), Emails: []string{}, Version: 1}, nil
}

func (u *clientReached) RenameClient(ctx context.Context, _ string, _ int) (appidentity.ClientProfileView, error) {
	return u.ClientProfile(ctx)
}

const (
	storeHost  = "altarpm.encomendo.com.br"
	storeSelf  = "https://" + storeHost
	contaHost  = "conta.encomendo.com.br"
	contaSelf  = "https://" + contaHost
	otherStore = "https://outra.encomendo.com.br"
)

// clientRouter mounts client sign-in (Google on or off) and /api/v1/me
// with the real middleware over fakes.
func clientRouter(t *testing.T, uc *clientReached, l *countingLimiter, google bool) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	cookie, err := handler.NewClientCookie("encomendo.com.br", true)
	if err != nil {
		t.Fatal(err)
	}
	ip := ratelimit.NewClientIP(config.DefaultTrustedProxies())
	ca, err := handler.NewClientAuth(handler.ClientAuthDeps{
		UseCases: uc, Limiter: l, Pseudonyms: p, ClientIP: ip, Cookie: cookie, Google: google, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	me, err := handler.NewMe(handler.MeDeps{UseCases: uc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	hosts, err := middleware.NewStoreHosts("encomendo.com.br", true, tenancy.NewSlugPolicy("admin", "api"))
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, time.Second), ClientAuth: ca, Me: me}, RouterOptions{
		RateLimits:  middleware.NewRateLimits(l, ip, p, log),
		Authn:       middleware.NewAuthn(tokens{}, openDenylist{}, log),
		ClientGuard: middleware.CrossOriginSelf(hosts, log),
		ContaGuard:  middleware.CrossOriginConta(hosts, log),
	})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func clientRequest(method, path, host, origin, token string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	r.Host = host
	r.Header.Set("Content-Type", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// hostFor is the host a client route is called on: conta for Google.
func hostFor(path string) (host, origin string) {
	if strings.HasPrefix(path, "/auth/client/google") {
		return contaHost, contaSelf
	}
	return storeHost, storeSelf
}

// Every /auth/client route refuses another origin, another store's page
// included, before anything runs: no use case and no rate-limit count.
func TestRouter_ClientAuthRefusesOtherOriginsFirst(t *testing.T) {
	t.Parallel()

	for _, rt := range clientRoutes {
		for name, origin := range map[string]string{"another store": otherStore, "the admin app": adminOrigin, "none": ""} {
			t.Run(rt.path+" from "+name, func(t *testing.T) {
				t.Parallel()

				uc, l := &clientReached{}, &countingLimiter{}
				host, _ := hostFor(rt.path)
				rec := httptest.NewRecorder()
				clientRouter(t, uc, l, true).ServeHTTP(rec, clientRequest(http.MethodPost, rt.path, host, origin, ""))
				if rec.Code != http.StatusForbidden || uc.calls != 0 || len(l.keys) != 0 {
					t.Errorf("%d, %d calls, counted %v; want 403 before anything", rec.Code, uc.calls, l.keys)
				}
			})
		}
	}
}

// Each route counts its own per-IP rule of ADR 0021, after the origin
// check and before the body; logout counts none.
func TestRouter_ClientAuthPerIPRules(t *testing.T) {
	t.Parallel()

	for _, rt := range clientRoutes {
		t.Run(rt.path, func(t *testing.T) {
			t.Parallel()

			uc := &clientReached{}
			l := &countingLimiter{refuse: map[string]bool{rt.rule: rt.rule != ""}}
			host, origin := hostFor(rt.path)
			rec := httptest.NewRecorder()
			clientRouter(t, uc, l, true).ServeHTTP(rec, clientRequest(http.MethodPost, rt.path, host, origin, ""))
			if rt.rule == "" {
				if len(l.keys) != 0 || rec.Code != http.StatusNoContent {
					t.Errorf("logout: %d, counted %v; want 204 and no limit", rec.Code, l.keys)
				}
				return
			}
			if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || uc.calls != 0 {
				t.Errorf("%d Retry-After=%q, %d calls; want 429 before the use case", rec.Code, rec.Header().Get("Retry-After"), uc.calls)
			}
			if len(l.keys) != 1 || !strings.HasPrefix(l.keys[0], "g:rl:"+rt.rule+":ip:") {
				t.Errorf("counted %v, want only %s by ip", l.keys, rt.rule)
			}
		})
	}
}

// A client sign-in call runs under the /auth deadline, as staff ones do.
func TestRouter_ClientAuthRunsUnderTheDeadline(t *testing.T) {
	t.Parallel()

	uc := &clientReached{}
	rec := httptest.NewRecorder()
	clientRouter(t, uc, &countingLimiter{}, true).ServeHTTP(rec, clientRequest(http.MethodPost, "/auth/client/refresh", storeHost, storeSelf, ""))
	if uc.calls != 1 || uc.deadline.IsZero() || time.Until(uc.deadline) > middleware.AuthDeadline {
		t.Errorf("%d calls, deadline %v", uc.calls, uc.deadline)
	}
}

// The Google routes are served on conta only, and not at all without a
// configured client id.
func TestRouter_GoogleRoutes(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/auth/client/google/nonce", "/auth/client/google"} {
		uc := &clientReached{}
		rec := httptest.NewRecorder()
		clientRouter(t, uc, &countingLimiter{}, true).ServeHTTP(rec, clientRequest(http.MethodPost, path, storeHost, storeSelf, ""))
		if rec.Code != http.StatusForbidden || uc.calls != 0 {
			t.Errorf("%s on a store host = %d, %d calls; want 403", path, rec.Code, uc.calls)
		}
		rec = httptest.NewRecorder()
		clientRouter(t, uc, &countingLimiter{}, false).ServeHTTP(rec, clientRequest(http.MethodPost, path, contaHost, contaSelf, ""))
		if rec.Code != http.StatusNotFound || uc.calls != 0 {
			t.Errorf("%s with Google off = %d; want 404", path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	clientRouter(t, &clientReached{}, &countingLimiter{}, false).ServeHTTP(rec, clientRequest(http.MethodPost, "/auth/client/email-code", storeHost, storeSelf, ""))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("email code with Google off = %d, want it served", rec.Code)
	}
}

// /api/v1/me takes a client token only: a staff token, a forged one and
// none are 401 and reach nothing; the write checks its origin first.
func TestRouter_MeRefusesStaffTokens(t *testing.T) {
	t.Parallel()

	for _, method := range []string{http.MethodGet, http.MethodPut} {
		for _, token := range []string{"staff", "forged", ""} {
			uc := &clientReached{}
			rec := httptest.NewRecorder()
			clientRouter(t, uc, &countingLimiter{}, true).ServeHTTP(rec, clientRequest(method, "/api/v1/me", storeHost, storeSelf, token))
			if rec.Code != http.StatusUnauthorized || uc.calls != 0 || rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s with token %q = %d, %d calls; want 401", method, token, rec.Code, uc.calls)
			}
		}
	}
	uc := &clientReached{}
	rec := httptest.NewRecorder()
	clientRouter(t, uc, &countingLimiter{}, true).ServeHTTP(rec, clientRequest(http.MethodGet, "/api/v1/me", storeHost, "", "client"))
	if rec.Code != http.StatusOK || uc.caller.Audience() != shared.AudienceClient {
		t.Errorf("GET with a client token = %d, caller %+v", rec.Code, uc.caller)
	}
	rec = httptest.NewRecorder()
	clientRouter(t, uc, &countingLimiter{}, true).ServeHTTP(rec, clientRequest(http.MethodPut, "/api/v1/me", storeHost, otherStore, "client"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("PUT from another store = %d, want 403", rec.Code)
	}
	r := clientRequest(http.MethodPut, "/api/v1/me", contaHost, contaSelf, "client")
	r.Body = io.NopCloser(strings.NewReader(`{"name":"Bia","version":1}`))
	rec = httptest.NewRecorder()
	clientRouter(t, uc, &countingLimiter{}, true).ServeHTTP(rec, r)
	if rec.Code != http.StatusOK {
		t.Errorf("PUT from conta = %d %s", rec.Code, rec.Body.String())
	}
}

// Minhas encomendas is step 7.13's: until then it is not served.
func TestRouter_MeOrdersNotServedYet(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/api/v1/me/orders", "/api/v1/me/orders/01936d1e-8b5a-7c2e-9f3a-000000000001"} {
		rec := httptest.NewRecorder()
		clientRouter(t, &clientReached{}, &countingLimiter{}, true).ServeHTTP(rec, clientRequest(http.MethodGet, path, storeHost, "", "client"))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404 until 7.13", path, rec.Code)
		}
	}
}

func TestNewRouter_RefusesClientRoutesWithoutTheirGuards(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	p, _ := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	cookie, _ := handler.NewClientCookie("encomendo.com.br", true)
	uc := &clientReached{}
	withGoogle, err := handler.NewClientAuth(handler.ClientAuthDeps{UseCases: uc, Limiter: &countingLimiter{}, Pseudonyms: p, Cookie: cookie, Google: true, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	me, err := handler.NewMe(handler.MeDeps{UseCases: uc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	hosts, _ := middleware.NewStoreHosts("encomendo.com.br", true, tenancy.NewSlugPolicy())
	guard := middleware.CrossOriginSelf(hosts, log)
	limits := middleware.NewRateLimits(&countingLimiter{}, ratelimit.NewClientIP(nil), p, log)
	authn := middleware.NewAuthn(tokens{}, openDenylist{}, log)
	health := handler.NewHealth(log, time.Second)
	for name, c := range map[string]struct {
		h    Handlers
		opts RouterOptions
	}{
		"client auth without its origin check": {Handlers{Health: health, ClientAuth: withGoogle}, RouterOptions{RateLimits: limits, ContaGuard: guard}},
		"client auth without rate limits":      {Handlers{Health: health, ClientAuth: withGoogle}, RouterOptions{ClientGuard: guard, ContaGuard: guard}},
		"Google without the conta check":       {Handlers{Health: health, ClientAuth: withGoogle}, RouterOptions{ClientGuard: guard, RateLimits: limits}},
		"me without authn":                     {Handlers{Health: health, Me: me}, RouterOptions{ClientGuard: guard}},
		"me without its origin check":          {Handlers{Health: health, Me: me}, RouterOptions{Authn: authn}},
	} {
		if _, err := NewRouter(log, c.h, c.opts); err == nil {
			t.Errorf("mounted %s", name)
		}
	}
}
