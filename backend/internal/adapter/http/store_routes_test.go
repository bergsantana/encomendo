package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

var (
	activeStore    = shared.TenantID{7}
	suspendedStore = shared.TenantID{8}
)

// storeResolver finds "altarpm" and the suspended "pausada"; any other
// slug is no store.
type storeResolver struct{}

func (storeResolver) Resolve(_ context.Context, slug tenancy.Slug) (middleware.StoreRef, error) {
	switch slug.String() {
	case "altarpm":
		return middleware.StoreRef{Tenant: activeStore}, nil
	case "pausada":
		return middleware.StoreRef{Tenant: suspendedStore, Suspended: true}, nil
	}
	return middleware.StoreRef{}, shared.ErrNotFound
}

// storeReached is a storefront.UseCases that records the scope and the
// caller of each call that got through, and refuses with ErrNotPublished,
// which every store route answers; Head answers a store's tags.
type storeReached struct {
	mu     sync.Mutex
	calls  int
	scope  appshared.Scope
	caller shared.Principal
}

var _ storefront.UseCases = (*storeReached)(nil)

func (u *storeReached) hit(ctx context.Context) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.scope = appshared.ScopeFrom(ctx)
	u.caller, _ = authz.PrincipalFrom(ctx)
	return storefront.ErrNotPublished
}

func (u *storeReached) Page(ctx context.Context) (storefront.PageView, error) {
	return storefront.PageView{}, u.hit(ctx)
}

func (u *storeReached) Catalog(ctx context.Context, _ shared.AttributeValueID) (appcatalog.StoreCatalog, error) {
	return appcatalog.StoreCatalog{}, u.hit(ctx)
}

func (u *storeReached) Kit(ctx context.Context, _ shared.KitID) (appcatalog.StoreKit, error) {
	return appcatalog.StoreKit{}, u.hit(ctx)
}

func (u *storeReached) Quote(ctx context.Context, _ apporder.StoreQuoteInput) (apporder.StoreQuoteView, error) {
	return apporder.StoreQuoteView{}, u.hit(ctx)
}

func (u *storeReached) ShippingQuote(ctx context.Context, _ apporder.StoreShippingInput) (apporder.StoreShippingView, error) {
	return apporder.StoreShippingView{}, u.hit(ctx)
}

func (u *storeReached) Place(ctx context.Context, _ apporder.StorePlaceInput) (storefront.PlacedView, error) {
	return storefront.PlacedView{}, u.hit(ctx)
}

func (u *storeReached) Track(ctx context.Context, _ shared.Secret) (storefront.TrackingView, error) {
	return storefront.TrackingView{}, u.hit(ctx)
}

func (u *storeReached) Claim(ctx context.Context, _ shared.Secret) (apporder.ClaimResult, error) {
	return apporder.ClaimResult{}, u.hit(ctx)
}

func (u *storeReached) Photo(ctx context.Context, _ shared.PhotoID) (string, error) {
	return "", u.hit(ctx)
}

func (u *storeReached) Head(ctx context.Context) (storefront.HeadView, error) {
	_ = u.hit(ctx) // the store's own tags follow
	return storefront.HeadView{Title: "Alta RPM", Description: "Peças.", URL: "https://altarpm.encomendo.com.br"}, nil
}

// storePaymentsReached is an appcharge.ForStorefront that counts its calls
// on the store page use case's recorder, and refuses with ErrNotPublished.
type storePaymentsReached struct{ uc *storeReached }

var _ appcharge.ForStorefront = (*storePaymentsReached)(nil)

func (u storePaymentsReached) PaymentOptions(ctx context.Context, _ shared.Secret) (appcharge.OptionsView, error) {
	return appcharge.OptionsView{}, u.uc.hit(ctx)
}

func (u storePaymentsReached) PayPix(ctx context.Context, _ appcharge.PixInput) (appcharge.PixView, error) {
	return appcharge.PixView{}, u.uc.hit(ctx)
}

func (u storePaymentsReached) PayCard(ctx context.Context, _ appcharge.CardInput) (appcharge.CardView, error) {
	return appcharge.CardView{}, u.uc.hit(ctx)
}

func (u storePaymentsReached) Check(ctx context.Context, _ shared.Secret) (appcharge.CheckView, error) {
	return appcharge.CheckView{}, u.uc.hit(ctx)
}

type noSigner struct{}

func (noSigner) SignGet(context.Context, string, time.Duration) (string, time.Time, error) {
	return "", time.Time{}, shared.ErrUnavailable
}

// meOrdersReached is a clientarea.UseCases that records the callers.
type meOrdersReached struct {
	mu     sync.Mutex
	calls  int
	scope  appshared.Scope
	caller shared.Principal
}

var _ clientarea.UseCases = (*meOrdersReached)(nil)

func (u *meOrdersReached) hit(ctx context.Context) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.scope = appshared.ScopeFrom(ctx)
	u.caller, _ = authz.PrincipalFrom(ctx)
	return shared.ErrNotFound
}

func (u *meOrdersReached) Orders(ctx context.Context, _ shared.PageRequest) (shared.Page[apporder.ClientOrderSummary], error) {
	return shared.Page[apporder.ClientOrderSummary]{}, u.hit(ctx)
}

func (u *meOrdersReached) Order(ctx context.Context, _ shared.OrderID) (apporder.ClientOrderView, error) {
	return apporder.ClientOrderView{}, u.hit(ctx)
}

type linksFake struct{}

func (linksFake) Link(string, string) (string, error) { return "", nil }

// storeRouter mounts the store page and Minhas encomendas with the real
// middleware over fakes.
func storeRouter(t *testing.T, uc *storeReached, orders *meOrdersReached, l *countingLimiter) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	store, err := handler.NewStore(handler.StoreDeps{UseCases: uc, Limiter: l, Pseudonyms: p, Photos: noSigner{}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	mine, err := handler.NewClientOrders(handler.ClientOrdersDeps{
		UseCases: orders, Links: linksFake{}, Origins: dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	me, err := handler.NewMe(handler.MeDeps{UseCases: &clientReached{}, Cookie: clientCookie(t), Log: log})
	if err != nil {
		t.Fatal(err)
	}
	payments, err := handler.NewStorePayments(handler.StorePaymentsDeps{UseCases: storePaymentsReached{uc: uc}, Log: log})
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
	ip := ratelimit.NewClientIP(config.DefaultTrustedProxies())
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, time.Second), Store: store, Me: me, ClientOrders: mine, StorePayments: payments}, RouterOptions{
		RateLimits:  middleware.NewRateLimits(l, ip, p, log),
		Authn:       middleware.NewAuthn(tokens{}, openDenylist{}, log),
		ClientGuard: middleware.CrossOriginSelf(hosts, log),
		Storefront:  storefront,
	})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// storeOperation is one /api/v1/store operation, with its per-IP rule and
// whether it reads a client bearer.
type storeOperation struct {
	method, path, body string
	rule               string
	bearer             bool
	// suspendedOK is whether a suspended store still serves it.
	suspendedOK bool
}

const sampleToken = "AQIDBAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

var storeOperations = []storeOperation{
	{"GET", "/api/v1/store/page", "", "store-page", true, false},
	{"GET", "/api/v1/store/catalog", "", "store-page", true, false},
	{"GET", "/api/v1/store/kits/" + sampleID, "", "store-page", true, false},
	{"POST", "/api/v1/store/quote", `{"lines":[{"itemId":"` + sampleID + `","quantity":1}],"handover":"pickup"}`, "store-quote", true, false},
	{"POST", "/api/v1/store/orders", `{"lines":[{"itemId":"` + sampleID + `","quantity":1}],"handover":"pickup","contact":{"name":"Maria","phone":"5592988887777","document":{"kind":"cpf","value":"52998224725"}},"expected":{"totalCents":1,"readyBy":"2026-12-28"}}`, "store-order", true, false},
	{"GET", "/api/v1/store/track/" + sampleToken, "", "store-tracking", true, true},
	{"POST", "/api/v1/store/track/" + sampleToken + "/claim", `{}`, "store-tracking", true, true},
	{"GET", "/api/v1/store/photos/" + sampleID, "", "store-photo", false, false},
	// The frete calculator (ADR 0038): a store quote of its own, so it has its
	// own per-IP rule.
	{"POST", "/api/v1/store/shipping/quote", `{"lines":[{"itemId":"` + sampleID + `","quantity":1}],"cep":"69057000"}`, "store-freight", true, false},
	// Online payments (ADR 0039): the payment block and the check work for a
	// suspended store, opening a Pix code or a card payment does not; no
	// route reads a bearer.
	{"GET", "/api/v1/store/track/" + sampleToken + "/payment", "", "store-payment-read", false, true},
	{"POST", "/api/v1/store/track/" + sampleToken + "/payment/pix", `{"name":"Maria","cpf":"24971563792"}`, "store-payment", false, false},
	{"POST", "/api/v1/store/track/" + sampleToken + "/payment/card", `{"name":"Maria","cpf":"24971563792","installments":3}`, "store-payment", false, false},
	{"POST", "/api/v1/store/track/" + sampleToken + "/payment/check", `{}`, "store-payment-read", false, true},
}

func storeRequest(op storeOperation, host, origin, token string) *http.Request {
	r := httptest.NewRequest(op.method, op.path, strings.NewReader(op.body))
	r.Host = host
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "k-1")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// claimOrigin is the origin the claim route is called from: the store's own.
func originFor(op storeOperation, host string) string {
	claims := op.path == "/api/v1/store/track/"+sampleToken+"/claim"
	pays := op.method == "POST" && strings.Contains(op.path, "/payment/")
	if !claims && !pays {
		return ""
	}
	return "https://" + host
}

// A store page route serves the Host's store in a store page scope, with no
// caller unless a client bearer came with it.
func TestRouter_StoreRoutesServeTheHostsStore(t *testing.T) {
	t.Parallel()

	for _, op := range storeOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()

			uc := &storeReached{}
			token := ""
			if op.bearer {
				token = "client"
			}
			rec := httptest.NewRecorder()
			storeRouter(t, uc, &meOrdersReached{}, &countingLimiter{}).ServeHTTP(rec, storeRequest(op, storeHost, originFor(op, storeHost), token))
			want := appshared.Scope{TenantID: activeStore, Store: true}
			if uc.calls != 1 || uc.scope != want {
				t.Fatalf("%d calls in scope %+v, want one in %+v (answer %d %s)", uc.calls, uc.scope, want, rec.Code, rec.Body.String())
			}
			if op.bearer && uc.caller.Audience() != shared.AudienceClient {
				t.Errorf("the client bearer was not attached: %+v", uc.caller)
			}
			if !op.bearer && !uc.caller.IsZero() {
				t.Errorf("a route that reads no bearer has the caller %+v", uc.caller)
			}
		})
	}
}

// An unknown, a reserved and a nested host name no store, and a suspended
// store is refused too, except for tracking and its claim: nothing runs.
func TestRouter_StoreRoutesRefuseHostsWithNoStore(t *testing.T) {
	t.Parallel()

	for _, op := range storeOperations {
		for host, serves := range map[string]bool{
			"nova.encomendo.com.br": false, "admin.encomendo.com.br": false, "a.altarpm.encomendo.com.br": false,
			"encomendo.com.br": false, "altarpm.example.com": false, "pausada.encomendo.com.br": op.suspendedOK,
		} {
			t.Run(op.method+" "+op.path+" on "+host, func(t *testing.T) {
				t.Parallel()

				uc := &storeReached{}
				rec := httptest.NewRecorder()
				token := ""
				if op.bearer {
					token = "client"
				}
				storeRouter(t, uc, &meOrdersReached{}, &countingLimiter{}).ServeHTTP(rec, storeRequest(op, host, originFor(op, host), token))
				if originFor(op, host) != "" && !serves {
					// The claim checks its origin first: a host that is no store host
					// is 403, one that names no store is 404, before anything runs.
					if (rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound) || uc.calls != 0 {
						t.Errorf("%d with %d calls, want 403 or 404 and none", rec.Code, uc.calls)
					}
					return
				}
				if serves {
					if uc.calls != 1 {
						t.Errorf("a suspended store's %s was refused (%d)", op.path, rec.Code)
					}
					return
				}
				if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":"store_not_found"`) || uc.calls != 0 {
					t.Errorf("%d %s with %d calls, want 404 store_not_found and none", rec.Code, rec.Body.String(), uc.calls)
				}
			})
		}
	}
}

// Store routes read a client bearer only: a staff token, a forged one and an
// expired one are 401 and reach nothing, and a store host never takes the
// bearer of a route that reads none.
func TestRouter_StoreRoutesRefuseStaffAndForgedTokens(t *testing.T) {
	t.Parallel()

	for _, op := range storeOperations {
		for _, token := range []string{"staff", "forged"} {
			t.Run(op.method+" "+op.path+" with "+token, func(t *testing.T) {
				t.Parallel()

				uc := &storeReached{}
				rec := httptest.NewRecorder()
				storeRouter(t, uc, &meOrdersReached{}, &countingLimiter{}).ServeHTTP(rec, storeRequest(op, storeHost, originFor(op, storeHost), token))
				if !op.bearer {
					if uc.calls != 1 {
						t.Errorf("a route that reads no bearer answered %d for %s", rec.Code, token)
					}
					return
				}
				if rec.Code != http.StatusUnauthorized || uc.calls != 0 || rec.Header().Get("WWW-Authenticate") != "Bearer" {
					t.Errorf("%d with %d calls, want 401 and none", rec.Code, uc.calls)
				}
			})
		}
	}
}

// Each route counts its own per-IP rule of ADR 0021 before anything else
// runs: the use case never sees a request over its budget.
func TestRouter_StoreRoutesCountTheirPerIPRule(t *testing.T) {
	t.Parallel()

	for _, op := range storeOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()

			uc, l := &storeReached{}, &countingLimiter{refuse: map[string]bool{op.rule: true}}
			rec := httptest.NewRecorder()
			storeRouter(t, uc, &meOrdersReached{}, l).ServeHTTP(rec, storeRequest(op, storeHost, originFor(op, storeHost), "client"))
			if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || uc.calls != 0 {
				t.Errorf("%d Retry-After=%q, %d calls; want 429 before the use case", rec.Code, rec.Header().Get("Retry-After"), uc.calls)
			}
			if len(l.keys) != 1 || !strings.HasPrefix(l.keys[0], "g:rl:"+op.rule+":ip:") {
				t.Errorf("counted %v, want only %s by ip", l.keys, op.rule)
			}
		})
	}
}

// The claim is a client write: it needs the store's own origin, and a call
// from elsewhere is refused before the budget or the use case.
func TestRouter_ClaimChecksItsOrigin(t *testing.T) {
	t.Parallel()

	claim := storeOperations[6]
	for name, origin := range map[string]string{"none": "", "another store": otherStore, "the admin app": adminOrigin, "conta": contaSelf} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			uc, l := &storeReached{}, &countingLimiter{}
			rec := httptest.NewRecorder()
			storeRouter(t, uc, &meOrdersReached{}, l).ServeHTTP(rec, storeRequest(claim, storeHost, origin, "client"))
			if rec.Code != http.StatusForbidden || uc.calls != 0 || len(l.keys) != 0 {
				t.Errorf("%d, %d calls, counted %v; want 403 before anything", rec.Code, uc.calls, l.keys)
			}
		})
	}
}

// The head fragment answers 200 with a fragment whatever happens before it
// reaches the use case, under the API's security headers: a browser that
// opens it directly gets no active HTML (ADR 0033, Meta tags).
func TestRouter_HeadIsNeverAnError(t *testing.T) {
	t.Parallel()

	head := storeOperation{"GET", "/api/v1/store/head", "", "store-page", false, false}
	for name, c := range map[string]struct {
		host    string
		limiter *countingLimiter
		want    string
		serves  bool
	}{
		"the store":     {storeHost, &countingLimiter{}, "<title>Alta RPM</title>", true},
		"unknown host":  {"nova.encomendo.com.br", &countingLimiter{}, "<title>Encomendo</title>", false},
		"suspended":     {"pausada.encomendo.com.br", &countingLimiter{}, "<title>Encomendo</title>", false},
		"reserved host": {"admin.encomendo.com.br", &countingLimiter{}, "<title>Encomendo</title>", false},
		"over its rate": {storeHost, &countingLimiter{refuse: map[string]bool{"store-page": true}}, "<title>Encomendo</title>", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			uc := &storeReached{}
			rec := httptest.NewRecorder()
			// A bad bearer is never read: the head is no place for a 401.
			storeRouter(t, uc, &meOrdersReached{}, c.limiter).ServeHTTP(rec, storeRequest(head, c.host, "", "forged"))
			h := rec.Header()
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), c.want) || (uc.calls == 1) != c.serves {
				t.Errorf("%d %q with %d calls", rec.Code, rec.Body.String(), uc.calls)
			}
			if !strings.HasPrefix(h.Get("Content-Type"), "text/html") || h.Get("X-Content-Type-Options") != "nosniff" ||
				!strings.Contains(h.Get("Content-Security-Policy"), "default-src 'none'") || h.Get("Retry-After") != "" {
				t.Errorf("headers = %v", h)
			}
		})
	}
}

// Minhas encomendas takes a client token only, and runs in the account's
// own scope, never a store's.
func TestRouter_MeOrdersTakeClientTokensOnly(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/api/v1/me/orders", "/api/v1/me/orders/" + sampleID} {
		for _, token := range []string{"staff", "forged", ""} {
			orders := &meOrdersReached{}
			rec := httptest.NewRecorder()
			storeRouter(t, &storeReached{}, orders, &countingLimiter{}).ServeHTTP(rec, clientRequest(http.MethodGet, path, contaHost, "", token))
			if rec.Code != http.StatusUnauthorized || orders.calls != 0 || rec.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%s with %q = %d, %d calls; want 401", path, token, rec.Code, orders.calls)
			}
		}
		orders := &meOrdersReached{}
		rec := httptest.NewRecorder()
		storeRouter(t, &storeReached{}, orders, &countingLimiter{}).ServeHTTP(rec, clientRequest(http.MethodGet, path, contaHost, "", "client"))
		wantScope := appshared.Scope{ClientAccountID: shared.ClientAccountID{4}}
		if orders.calls != 1 || orders.scope != wantScope || orders.caller.Audience() != shared.AudienceClient {
			t.Errorf("%s with a client token: %d calls in scope %+v", path, orders.calls, orders.scope)
		}
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"code":"not_found"`) {
			t.Errorf("%s = %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

// Minhas encomendas mounts with /api/v1/me; handing the router one without
// the other must not mount nothing in silence.
func TestNewRouter_RefusesMeOrdersWithoutMe(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	mine, err := handler.NewClientOrders(handler.ClientOrdersDeps{
		UseCases: &meOrdersReached{}, Links: linksFake{}, Origins: dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewRouter(log, Handlers{Health: handler.NewHealth(log, time.Second), ClientOrders: mine},
		RouterOptions{Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), RateLimits: routerLimits(&countingLimiter{})})
	if err == nil {
		t.Error("the /me/orders routes were accepted without /me")
	}
}

func TestNewRouter_RefusesStoreRoutesWithoutTheirGuards(t *testing.T) {
	t.Parallel()

	log := slog.New(slog.DiscardHandler)
	p, _ := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	store, err := handler.NewStore(handler.StoreDeps{UseCases: &storeReached{}, Limiter: &countingLimiter{}, Pseudonyms: p, Photos: noSigner{}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	hosts, _ := middleware.NewStoreHosts("encomendo.com.br", true, tenancy.NewSlugPolicy())
	mw, err := middleware.NewStorefront(storeResolver{}, hosts, log)
	if err != nil {
		t.Fatal(err)
	}
	guard := middleware.CrossOriginSelf(hosts, log)
	limits := middleware.NewRateLimits(&countingLimiter{}, ratelimit.NewClientIP(nil), p, log)
	authn := middleware.NewAuthn(tokens{}, openDenylist{}, log)
	h := Handlers{Health: handler.NewHealth(log, time.Second), Store: store}
	for name, opts := range map[string]RouterOptions{
		"no store host middleware": {RateLimits: limits, Authn: authn, ClientGuard: guard},
		"no rate limits":           {Storefront: mw, Authn: authn, ClientGuard: guard},
		"no authn":                 {Storefront: mw, RateLimits: limits, ClientGuard: guard},
		"no origin check":          {Storefront: mw, RateLimits: limits, Authn: authn},
	} {
		if _, err := NewRouter(log, h, opts); err == nil {
			t.Errorf("mounted the store routes with %s", name)
		}
	}
}
