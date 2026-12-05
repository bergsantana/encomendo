package http

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// specPath is the contract, from this package's directory.
const specPath = "../../../../docs/api/openapi.yaml"

// exemptRoutes are the only routes with no rule: a logout must always work
// (ADR 0034).
var exemptRoutes = []string{"POST /auth/logout", "POST /auth/client/logout"}

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

// specOperations are the operations of the contract the server serves, as
// "METHOD /path" with every path parameter written {}. An operation marked
// x-unserved is written ahead of its handler and is not routed yet.
func specOperations(t *testing.T) []string {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile(specPath)
	if err != nil {
		t.Fatalf("load the contract: %v", err)
	}
	var ops []string
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if _, ahead := op.Extensions["x-unserved"]; ahead {
				continue
			}
			ops = append(ops, method+" "+pathParam.ReplaceAllString(path, "{}"))
		}
	}
	slices.Sort(ops)
	return ops
}

func passThrough(next http.Handler) http.Handler { return next }

// noWebhookInbox is a webhook inbox with no store: every reference is
// unknown, so a webhook that gets past its limits answers 401.
type noWebhookInbox struct{}

func (noWebhookInbox) TokenHash(context.Context, string) ([32]byte, bool, error) {
	return [32]byte{}, false, nil
}

func (noWebhookInbox) Store(context.Context, appcharge.WebhookDelivery) (appcharge.WebhookOutcome, error) {
	return appcharge.WebhookRefused, nil
}

// noBillingInbox stores nothing: no store has the customer.
type noBillingInbox struct{}

func (noBillingInbox) Store(context.Context, appbilling.WebhookDelivery) (appbilling.WebhookOutcome, error) {
	return appbilling.WebhookUnknown, nil
}

// noMelhorEnvioInbox stores nothing: no label is ours.
type noMelhorEnvioInbox struct{}

func (noMelhorEnvioInbox) Store(context.Context, shipping.WebhookEvent) (appshipping.WebhookOutcome, error) {
	return appshipping.WebhookUnknown, nil
}

// noCompleter ends every callback as an expired connection.
type noCompleter struct{}

func (noCompleter) CompleteConnect(context.Context, appshipping.CallbackInput) (appshipping.CallbackOutcome, error) {
	return appshipping.OutcomeExpired, nil
}

// everyRouter mounts every handler group the router has, with the real
// middleware over fakes and pass-through origin checks (the origin checks
// have their own tests), counting with lim. The handlers are empty: a
// request that reaches one fails, which is the point, since these tests
// only look at what the limits do in front of them.
func everyRouter(t *testing.T, lim *countingLimiter) (http.Handler, []route) {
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
	clientAuth, err := handler.NewClientAuth(handler.ClientAuthDeps{
		UseCases: &clientReached{}, Limiter: lim, Pseudonyms: p, Cookie: cookie, Google: true, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	hosts, err := middleware.NewStoreHosts("encomendo.com.br", true, tenancy.NewSlugPolicy("admin", "api"))
	if err != nil {
		t.Fatal(err)
	}
	storefront, err := middleware.NewStorefront(storeResolver{}, hosts, log)
	if err != nil {
		t.Fatal(err)
	}
	webhook, err := handler.NewAsaasWebhook(handler.AsaasWebhookDeps{
		Inbox: noWebhookInbox{}, Parse: func([]byte) (appcharge.WebhookEvent, error) { return appcharge.WebhookEvent{}, errors.New("no event") },
		Limiter: lim, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	meWebhook, err := handler.NewMelhorEnvioWebhook(handler.MelhorEnvioWebhookDeps{
		Inbox:  noMelhorEnvioInbox{},
		Verify: func([]byte, string) bool { return false },
		Parse: func([]byte) (shipping.WebhookEvent, error) {
			return shipping.WebhookEvent{}, errors.New("no event")
		},
		Ignored: func(error) bool { return false },
		Limiter: lim, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	meCallback, err := handler.NewMelhorEnvioCallback(handler.MelhorEnvioCallbackDeps{
		UseCases: noCompleter{}, Cookie: handler.NewOAuthCookie(false), AdminOrigin: "https://admin.encomendo.com.br", Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	metaCallback, err := handler.NewMetaCallback(handler.MetaCallbackDeps{
		UseCases: noMetaCompleter{}, Cookie: handler.NewMetaOAuthCookie(false), AdminOrigin: "https://admin.encomendo.com.br", Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	metaWebhook, err := handler.NewMetaWebhook(handler.MetaWebhookDeps{
		Inbox: noLeadInbox{}, Verify: func([]byte, string) bool { return false },
		Parse: func([]byte) ([]appleads.Change, error) { return nil, errors.New("no change") }, VerifyToken: "verify-token",
		Limiter: lim, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	billingWebhook, err := handler.NewBillingWebhook(handler.BillingWebhookDeps{
		Inbox: noBillingInbox{}, Token: strings.Repeat("t", handler.MinBillingWebhookToken),
		Parse: func([]byte) (appbilling.WebhookDelivery, error) {
			return appbilling.WebhookDelivery{}, errors.New("no event")
		},
		Limiter: lim, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := Handlers{
		Billing: &handler.Billing{}, BillingWebhook: billingWebhook,
		MetaCallback: metaCallback, Ads: &handler.Ads{}, Leads: &handler.Leads{}, MetaWebhook: metaWebhook, Campaigns: &handler.Campaigns{},
		StorePrivacy: &handler.StorePrivacy{},
		AsaasWebhook: webhook, MelhorEnvioWebhook: meWebhook, MelhorEnvioCallback: meCallback, Shipping: &handler.Shipping{},
		Health: handler.NewHealth(log, time.Second), Auth: &handler.Auth{}, ClientAuth: clientAuth, Me: &handler.Me{},
		ClientOrders: &handler.ClientOrders{}, Store: &handler.Store{},
		Tenancy: &handler.Tenancy{}, Catalog: &handler.Catalog{}, Suppliers: &handler.Suppliers{}, Workflows: &handler.Workflows{},
		Customers: &handler.Customers{}, Orders: &handler.Orders{}, Today: &handler.Today{}, Finance: &handler.Finance{},
		Purchasing: &handler.Purchasing{}, Inventory: &handler.Inventory{}, Production: &handler.Production{}, Portal: &handler.Portal{},
		Audit: &handler.Audit{}, Membership: &handler.Membership{}, Payments: &handler.Payments{}, StorePayments: &handler.StorePayments{},
	}
	router, table, err := buildRouter(log, h, RouterOptions{
		AuthGuard: passThrough, ClientGuard: passThrough, ContaGuard: passThrough,
		RateLimits: routerLimits(lim), Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log),
		Stores: activeStores{}, Storefront: storefront, Plans: everyPlan{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return router, table
}

// routeRequest is a request for pattern, with its path parameters filled.
func routeRequest(pattern, token string) *http.Request {
	method, path, _ := strings.Cut(pattern, " ")
	r := httptest.NewRequest(method, pathParam.ReplaceAllString(path, sampleID), nil)
	r.Host = storeHost
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

func isPrincipalRule(r ratelimit.Rule) bool {
	return r.Kind == ratelimit.KindUser || r.Kind == ratelimit.KindClient
}

// isPrincipalRoute reports whether pattern is an admin route or a /api/v1/me
// one (itself or under it), which sit behind authn. /api/v1/members, say, is
// neither.
func isPrincipalRoute(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	return strings.HasPrefix(path, "/api/v1/admin/") || path == "/api/v1/me" || strings.HasPrefix(path, "/api/v1/me/")
}

// The router registers exactly the operations of the contract it serves,
// every one with a per-IP rule (and every admin and /me one with a
// principal rule too) unless it is a logout, and each rule it lists really
// applies: a limiter that refuses it stops the route with 429 (ADR 0034).
func TestRouter_EveryRouteHasARule(t *testing.T) {
	t.Parallel()

	_, table := everyRouter(t, &countingLimiter{})

	var patterns []string
	for _, rt := range table {
		patterns = append(patterns, pathParam.ReplaceAllString(rt.pattern, "{}"))
	}
	slices.Sort(patterns)
	if want := specOperations(t); !slices.Equal(patterns, want) {
		t.Fatalf("the router registers\n%v\nthe contract serves\n%v\n"+
			"(an operation the contract marks x-unserved is left out until its step serves it and removes the mark)", patterns, want)
	}

	for _, rt := range table {
		hasIP, hasPrincipal := false, false
		for _, rule := range rt.rules {
			hasIP = hasIP || rule.Kind == ratelimit.KindIP
			hasPrincipal = hasPrincipal || isPrincipalRule(rule)
		}
		switch {
		case slices.Contains(exemptRoutes, rt.pattern):
			if len(rt.rules) != 0 {
				t.Errorf("%s is exempt but has %v", rt.pattern, rt.rules)
			}
		case !hasIP:
			t.Errorf("%s has no per-IP rule: %v", rt.pattern, rt.rules)
		case isPrincipalRoute(rt.pattern) && !hasPrincipal:
			t.Errorf("%s has no ceiling per user or client account: %v", rt.pattern, rt.rules)
		case !isPrincipalRoute(rt.pattern) && hasPrincipal:
			t.Errorf("%s counts a principal it has no authn for: %v", rt.pattern, rt.rules)
		}
	}
}

// Each rule a route lists really applies. The per-IP rule of an admin or
// /me route counts only a refused token, so its proof sends none; a
// principal rule needs the token of its audience.
func TestRouter_EveryRecordedRuleApplies(t *testing.T) {
	t.Parallel()

	_, table := everyRouter(t, &countingLimiter{})
	for _, rt := range table {
		for _, rule := range rt.rules {
			t.Run(rt.pattern+" "+rule.Name, func(t *testing.T) {
				t.Parallel()

				lim := &countingLimiter{refuseRule: map[string]bool{rule.Name: true}}
				router, _ := everyRouter(t, lim)
				token := ""
				switch rule.Kind {
				case ratelimit.KindUser:
					token = "staff"
				case ratelimit.KindClient:
					token = "client"
				}
				rec := httptest.NewRecorder()
				router.ServeHTTP(rec, routeRequest(rt.pattern, token))

				if len(lim.asked(rule)) == 0 {
					t.Fatalf("the limiter was never asked to count %s (asked %v)", rule.Name, lim.keys)
				}
				if rt.pattern == "GET /api/v1/store/head" {
					// The head fragment answers 200 with the default tags
					// whatever refuses it, because nginx drops any other status.
					if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>") {
						t.Errorf("the head fragment answered %d %s, want 200 with tags", rec.Code, rec.Body.String())
					}
					return
				}
				if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
					t.Errorf("answered %d (Retry-After %q), want 429 from %s", rec.Code, rec.Header().Get("Retry-After"), rule.Name)
				}
			})
		}
	}
}

// A logout never counts and is never limited, whatever refuses.
func TestRouter_LogoutsAreNeverLimited(t *testing.T) {
	t.Parallel()

	for _, pattern := range exemptRoutes {
		lim := &countingLimiter{refuseRule: map[string]bool{}}
		for _, rule := range ratelimit.Rules() {
			lim.refuseRule[rule.Name] = true
		}
		router, _ := everyRouter(t, lim)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, routeRequest(pattern, ""))
		if len(lim.keys) != 0 || rec.Code == http.StatusTooManyRequests {
			t.Errorf("%s counted %v and answered %d", pattern, lim.keys, rec.Code)
		}
	}
}

// /healthz and /readyz are limited per IP under the health rule, which is
// not the store page's.
func TestRouter_HealthRoutesCountTheirIPRule(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/healthz", "/readyz"} {
		lim := &countingLimiter{}
		router, _ := everyRouter(t, lim)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got := lim.asked(ratelimit.HealthByIP); len(lim.keys) != 1 || len(got) != 1 {
			t.Errorf("%s counted %v, want one health count", path, lim.keys)
		}
	}
}

// Past the health budget a probe is 429, and an ordinary request is not
// affected by it.
func TestRouter_HealthIsLimitedAfterItsBudget(t *testing.T) {
	t.Parallel()

	lim := &countingLimiter{enforce: true}
	router, _ := everyRouter(t, lim)
	for i := range ratelimit.HealthByIP.Limit + 1 {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		r.RemoteAddr = "203.0.113.7:51000"
		router.ServeHTTP(rec, r)
		want := http.StatusOK
		if i == ratelimit.HealthByIP.Limit {
			want = http.StatusTooManyRequests
		}
		if rec.Code != want {
			t.Fatalf("probe %d answered %d, want %d", i+1, rec.Code, want)
		}
	}
}

func adminGet(token string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	r.RemoteAddr = "203.0.113.7:51000"
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// api-ip counts only a refused token: a long burst of signed-in staff
// requests from one address is never limited by it, while a burst of bad
// tokens is, with the 401 turning into 429 once the budget is gone.
func TestRouter_APIIPCountsOnlyRefusedTokens(t *testing.T) {
	t.Parallel()

	lim := &countingLimiter{enforce: true}
	router := adminRouterLimited(t, &tenancyReached{}, activeStores{}, lim)
	// More signed-in requests than api-ip allows, but one under the user's
	// own read ceiling, which the last request of the test uses.
	for i := range ratelimit.AdminReadByUser.Limit - 1 {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, adminGet("staff"))
		if rec.Code != http.StatusForbidden { // the use case's own answer
			t.Fatalf("signed-in request %d answered %d, want the use case's 403", i+1, rec.Code)
		}
	}
	if got := lim.asked(ratelimit.APIByIP); len(got) != 0 {
		t.Fatalf("signed-in requests counted %d times against api-ip", len(got))
	}

	for i := range ratelimit.APIByIP.Limit {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, adminGet("forged"))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad token %d answered %d, want 401", i+1, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, adminGet("forged"))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("bad token past the budget answered %d, want 429 with Retry-After", rec.Code)
	}
	// The spent budget does not lock out a signed-in member of the same NAT.
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, adminGet("staff"))
	if rec.Code != http.StatusForbidden {
		t.Errorf("a valid token past the address's budget answered %d, want the use case's 403", rec.Code)
	}
}

// The same holds for the client area.
func TestRouter_MeCountsOnlyRefusedTokens(t *testing.T) {
	t.Parallel()

	lim := &countingLimiter{enforce: true}
	router := clientRouter(t, &clientReached{}, lim, false)
	send := func(token string) int {
		rec := httptest.NewRecorder()
		r := clientRequest(http.MethodGet, "/api/v1/me", storeHost, "", token)
		r.RemoteAddr = "203.0.113.7:51000"
		router.ServeHTTP(rec, r)
		return rec.Code
	}
	for i := range ratelimit.MeReadByClient.Limit - 1 {
		if code := send("client"); code != http.StatusOK {
			t.Fatalf("signed-in request %d answered %d", i+1, code)
		}
	}
	if got := lim.asked(ratelimit.APIByIP); len(got) != 0 {
		t.Fatalf("signed-in requests counted %d times against api-ip", len(got))
	}
	for range ratelimit.APIByIP.Limit {
		if code := send("staff"); code != http.StatusUnauthorized {
			t.Fatalf("a staff token on /me answered %d, want 401", code)
		}
	}
	if code := send("staff"); code != http.StatusTooManyRequests {
		t.Errorf("a refused token past the budget answered %d, want 429", code)
	}
}

// Each ceiling counts the kind and key ADR 0034 names, and reads and writes
// count apart.
func TestRouter_CeilingsCountTheirKindAndKey(t *testing.T) {
	t.Parallel()

	staff := shared.UserID(shared.ID{1}).String()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	account := p.Client(shared.ClientAccountID(shared.ID{4}))

	t.Run("admin", func(t *testing.T) {
		t.Parallel()

		lim := &countingLimiter{}
		router := adminRouterLimited(t, &tenancyReached{}, activeStores{}, lim)
		for _, req := range []*http.Request{adminRequest("GET", "/api/v1/admin/settings", "staff"), adminRequest("PUT", "/api/v1/admin/settings", "staff"),
			adminRequest("GET", "/api/v1/admin/members", "staff")} {
			router.ServeHTTP(httptest.NewRecorder(), req)
		}
		want := []string{"g:rl:admin-read:user:" + staff, "g:rl:admin-write:user:" + staff, "g:rl:admin-read:user:" + staff}
		if !slices.Equal(lim.keys, want) {
			t.Errorf("counted %v, want %v", lim.keys, want)
		}
	})
	t.Run("me", func(t *testing.T) {
		t.Parallel()

		lim := &countingLimiter{}
		router := clientRouter(t, &clientReached{}, lim, false)
		router.ServeHTTP(httptest.NewRecorder(), clientRequest(http.MethodGet, "/api/v1/me", storeHost, "", "client"))
		r := clientRequest(http.MethodPut, "/api/v1/me", storeHost, storeSelf, "client")
		router.ServeHTTP(httptest.NewRecorder(), r)
		want := []string{"g:rl:me-read:client:" + account, "g:rl:me-write:client:" + account}
		if !slices.Equal(lim.keys, want) {
			t.Errorf("counted %v, want %v", lim.keys, want)
		}
	})
}

// On a /me write the origin check runs before any limit: a page on another
// site can neither spend the client's budget nor learn that it is spent.
func TestRouter_MeWritesCheckTheOriginBeforeAnyLimit(t *testing.T) {
	t.Parallel()

	for name, origin := range map[string]string{"another store": otherStore, "the admin app": adminOrigin, "none": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			lim := &countingLimiter{refuseRule: map[string]bool{"api-ip": true, "me-write": true}}
			rec := httptest.NewRecorder()
			clientRouter(t, &clientReached{}, lim, false).ServeHTTP(rec, clientRequest(http.MethodPut, "/api/v1/me", storeHost, origin, "client"))
			if rec.Code != http.StatusForbidden || len(lim.keys) != 0 {
				t.Errorf("answered %d and counted %v, want 403 before any count", rec.Code, lim.keys)
			}
		})
	}
	// A read has no origin to check, and meets the limits at once.
	lim := &countingLimiter{refuseRule: map[string]bool{"me-read": true}}
	rec := httptest.NewRecorder()
	clientRouter(t, &clientReached{}, lim, false).ServeHTTP(rec, clientRequest(http.MethodGet, "/api/v1/me", storeHost, otherStore, "client"))
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("a read answered %d, want 429", rec.Code)
	}
}

// The user ceiling runs after authn and before the suspended-store check:
// an anonymous request never spends it, a refused one never reaches the
// store check, and the check still runs for a request within the ceiling.
func TestRouter_UserCeilingRunsAfterAuthnAndBeforeTheStoreCheck(t *testing.T) {
	t.Parallel()

	lim := &countingLimiter{}
	rec := httptest.NewRecorder()
	checks := 0
	adminRouterLimited(t, &tenancyReached{}, suspended{calls: &checks}, lim).ServeHTTP(rec, adminGet(""))
	if rec.Code != http.StatusUnauthorized || len(lim.asked(ratelimit.AdminReadByUser)) != 0 {
		t.Errorf("an anonymous request answered %d and counted %v; want 401 and no user count", rec.Code, lim.keys)
	}

	lim = &countingLimiter{refuseRule: map[string]bool{"admin-read": true}}
	rec = httptest.NewRecorder()
	checks = 0
	adminRouterLimited(t, &tenancyReached{}, suspended{calls: &checks}, lim).ServeHTTP(rec, adminGet("staff"))
	if rec.Code != http.StatusTooManyRequests || checks != 0 {
		t.Errorf("past the ceiling: %d after %d store checks, want 429 before the check", rec.Code, checks)
	}

	lim = &countingLimiter{}
	rec = httptest.NewRecorder()
	checks = 0
	adminRouterLimited(t, &tenancyReached{}, suspended{calls: &checks}, lim).ServeHTTP(rec, adminGet("staff"))
	if rec.Code != http.StatusForbidden || checks != 1 || len(lim.asked(ratelimit.AdminReadByUser)) != 1 {
		t.Errorf("within the ceiling: %d after %d store checks and %v; want one count, then the check", rec.Code, checks, lim.keys)
	}
}

// fixedClock is a clock that never moves.
type fixedClock struct{}

func (fixedClock) Now() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) }

// With Redis down every limit lets the request through (ADR 0021): a
// signed-in admin request reaches its use case, and a bad token is still a
// plain 401, never a 429 and never a 500.
func TestRouter_RedisDownLetsRequestsThrough(t *testing.T) {
	t.Parallel()

	c, err := redis.Open(config.Redis{URL: "redis://127.0.0.1:1/0"})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	limiter := redis.NewRateLimiter(c, fixedClock{}, log)
	uc := &tenancyReached{}
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	limits := middleware.NewRateLimits(limiter, ratelimit.NewClientIP(config.DefaultTrustedProxies()), p, log)
	h := Handlers{Health: handler.NewHealth(log, time.Second), Tenancy: mustTenancy(t, uc, p, log)}
	down, err := NewRouter(log, h, RouterOptions{
		RateLimits: limits, Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), Stores: activeStores{},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	down.ServeHTTP(rec, adminGet("staff"))
	if rec.Code != http.StatusForbidden || uc.calls != 1 {
		t.Errorf("a signed-in request answered %d with %d use-case calls, want the use case's 403", rec.Code, uc.calls)
	}
	rec = httptest.NewRecorder()
	down.ServeHTTP(rec, adminGet("forged"))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("a bad token answered %d, want 401", rec.Code)
	}
	rec = httptest.NewRecorder()
	down.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("/healthz answered %d, want 200", rec.Code)
	}
}

func mustTenancy(t *testing.T, uc *tenancyReached, p ratelimit.Pseudonyms, log *slog.Logger) *handler.Tenancy {
	t.Helper()
	ten, err := handler.NewTenancy(handler.TenancyDeps{UseCases: uc, Limiter: &countingLimiter{}, Pseudonyms: p, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	return ten
}

// With the address's api-ip budget spent, a genuine token that expired
// within the window still gets its 401 (so the web client refreshes), and one
// that expired longer ago is an ordinary refusal: counted, so 429. It runs
// the real verifier, authn and limiter together.
func TestRouter_ExpiredTokenExemptionEndsAfterTheWindow(t *testing.T) {
	t.Parallel()

	seed := base64.StdEncoding.EncodeToString([]byte("a seed of thirty-two varied byte"))
	key, err := auth.ParseKey(seed)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := auth.NewKeySet(key)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	clock := sharedfake.NewClock(now)
	issuer, err := auth.NewAccessTokens(keys, "https://api.test", clock)
	if err != nil {
		t.Fatal(err)
	}
	principal, err := shared.NewBackofficePrincipal(shared.UserID(shared.ID{1}), shared.TenantID(shared.ID{2}), shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	claims := appidentity.AccessClaims{
		Principal: principal, JTI: shared.ID{3}, IssuedAt: now, ExpiresAt: now.Add(identity.AccessTokenLifetime),
	}
	raw, err := issuer.Issue(context.Background(), claims)
	if err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.DiscardHandler)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	lim := &countingLimiter{enforce: true}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, time.Second), Tenancy: mustTenancy(t, &tenancyReached{}, p, log)},
		RouterOptions{RateLimits: routerLimits(lim), Authn: middleware.NewAuthn(issuer, openDenylist{}, log), Stores: activeStores{}})
	if err != nil {
		t.Fatal(err)
	}
	status := func(token string) int {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, adminGet(token))
		return rec.Code
	}

	for range ratelimit.APIByIP.Limit {
		if code := status("junk"); code != http.StatusUnauthorized {
			t.Fatalf("a junk token answered %d, want 401 while the budget lasts", code)
		}
	}
	if code := status("junk"); code != http.StatusTooManyRequests {
		t.Fatalf("a junk token past the budget answered %d, want 429", code)
	}

	clock.Set(claims.ExpiresAt.Add(time.Hour))
	if code := status(raw); code != http.StatusUnauthorized {
		t.Errorf("a token expired an hour ago answered %d, want 401", code)
	}
	clock.Set(claims.ExpiresAt.Add(auth.ExpiredTokenWindow + time.Second))
	if code := status(raw); code != http.StatusTooManyRequests {
		t.Errorf("a token expired past the window answered %d, want 429 like any refused token", code)
	}
}

// A flood of junk tokens that spends api-ip does not block switching
// stores: /auth/switch-tenant counts under a rule of its own.
func TestRouter_SwitchTenantDoesNotShareAPIIP(t *testing.T) {
	t.Parallel()

	lim := &countingLimiter{refuse: map[string]bool{"api-ip": true}}
	uc := &reached{}
	rec := httptest.NewRecorder()
	authRouter(t, uc, lim).ServeHTTP(rec, authRequest("/auth/switch-tenant", nil))
	if rec.Code == http.StatusTooManyRequests || uc.calls != 1 {
		t.Errorf("answered %d with %d use-case calls, want the use case reached", rec.Code, uc.calls)
	}
	if got := lim.asked(ratelimit.SwitchTenantByIP); len(got) != 1 || len(lim.asked(ratelimit.APIByIP)) != 0 {
		t.Errorf("counted %v, want only switch-tenant", lim.keys)
	}
}

// NewRouter refuses to mount any route without the rate limits.
func TestNewRouter_RefusesRoutesWithoutRateLimits(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	if _, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, time.Second)}, RouterOptions{}); err == nil {
		t.Error("the router was built without rate limits")
	}
}
