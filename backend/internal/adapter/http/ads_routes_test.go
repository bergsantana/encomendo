package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// adminAdsOperations are the admin routes of Configurações › Anúncios (ADR
// 0043).
var adminAdsOperations = []struct{ method, path string }{
	{"POST", "/api/v1/admin/ads/meta/connect"},
	{"GET", "/api/v1/admin/ads/meta/connection"},
	{"PUT", "/api/v1/admin/ads/meta/connection"},
	{"DELETE", "/api/v1/admin/ads/meta/connection"},
	{"GET", "/api/v1/admin/ads/meta/assets"},
	{"GET", "/api/v1/admin/ads/meta/minimum-budget"},
	{"GET", "/api/v1/admin/ads/meta/cities"},
	{"GET", "/api/v1/admin/ads"},
	{"POST", "/api/v1/admin/ads"},
	{"GET", "/api/v1/admin/ads/" + anAdID},
	{"POST", "/api/v1/admin/ads/" + anAdID + "/discard"},
	{"POST", "/api/v1/admin/ads/" + anAdID + "/submit"},
	{"POST", "/api/v1/admin/ads/" + anAdID + "/pause"},
	{"POST", "/api/v1/admin/ads/" + anAdID + "/resume"},
	{"POST", "/api/v1/admin/ads/" + anAdID + "/end"},
	{"PUT", "/api/v1/admin/ads/" + anAdID + "/budget"},
	{"GET", "/api/v1/admin/ads/settings"},
	{"PUT", "/api/v1/admin/ads/settings"},
}

// anAdID is an ad id for the routes that name one.
const anAdID = "0192f3a4-b5c6-7d8e-9fab-cdef01234567"

// noMetaCompleter is a Meta callback use case that expires every login.
type noMetaCompleter struct{}

func (noMetaCompleter) CompleteConnect(context.Context, appads.CallbackInput) (appads.CallbackOutcome, error) {
	return appads.OutcomeExpired, nil
}

// adsReached is an appads.UseCases that counts each call and refuses it.
type adsReached struct{ n *int }

func (u adsReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u adsReached) Settings(context.Context) (appads.SettingsView, error) {
	return appads.SettingsView{}, u.hit()
}

func (u adsReached) SaveSettings(context.Context, appads.SettingsInput) (appads.SettingsView, error) {
	return appads.SettingsView{}, u.hit()
}

func (u adsReached) Connection(context.Context) (appads.ConnectionView, error) {
	return appads.ConnectionView{}, u.hit()
}

func (u adsReached) StartConnect(context.Context) (appads.ConnectStart, error) {
	return appads.ConnectStart{}, u.hit()
}

func (u adsReached) CompleteConnect(context.Context, appads.CallbackInput) (appads.CallbackOutcome, error) {
	return "", u.hit()
}

func (u adsReached) Assets(context.Context) (appads.AssetsView, error) {
	return appads.AssetsView{}, u.hit()
}

func (u adsReached) Choose(context.Context, appads.ChooseInput) (appads.ConnectionView, error) {
	return appads.ConnectionView{}, u.hit()
}

func (u adsReached) Disconnect(context.Context) error { return u.hit() }

func (u adsReached) MinimumBudget(context.Context, appads.BudgetQuery) (appads.MinimumBudgetView, error) {
	return appads.MinimumBudgetView{}, u.hit()
}

func (u adsReached) Cities(context.Context, string) ([]appads.City, error) { return nil, u.hit() }

func (u adsReached) List(context.Context, appads.ListFilter, shared.PageRequest) (shared.Page[appads.AdSummary], error) {
	return shared.Page[appads.AdSummary]{}, u.hit()
}

func (u adsReached) Get(context.Context, shared.ID, appads.Period) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func (u adsReached) Create(context.Context, appads.NewAdInput) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func (u adsReached) Submit(context.Context, appads.ActionInput) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func (u adsReached) Discard(context.Context, appads.ActionInput) error { return u.hit() }

func (u adsReached) Pause(context.Context, appads.ActionInput) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func (u adsReached) Resume(context.Context, appads.ActionInput) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func (u adsReached) End(context.Context, appads.ActionInput) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func (u adsReached) ChangeBudget(context.Context, appads.BudgetInput) (appads.AdView, error) {
	return appads.AdView{}, u.hit()
}

func adsBody(method, path string) string {
	switch {
	case method == "PUT" && strings.HasSuffix(path, "/settings"):
		return `{"privacyUrl":null,"version":0}`
	case method == "PUT" && strings.HasSuffix(path, "/budget"):
		return `{"dailyBudget":{"cents":900,"currency":"BRL"},"version":1}`
	case method == "PUT":
		return `{"pageId":"1","adAccountId":"act_1","datasetId":"2"}`
	case method == "POST" && path == "/api/v1/admin/ads":
		return adBody
	case method == "POST" && strings.HasSuffix(path, "/connect"):
		return "{}"
	case method == "POST":
		return `{"version":1}`
	}
	return ""
}

// adBody is a whole "Novo anúncio".
const adBody = `{"name":"Kit","kind":"traffic","target":{"kind":"page"},"photo":{"source":"store_cover"},` +
	`"text":"Oi","dailyBudget":{"cents":900,"currency":"BRL"},` +
	`"area":{"cityKey":"1","cityName":"Campinas","radiusKm":10},"schedule":{"start":"2026-12-05"}}`

func adsRequest(method, path, token string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(adsBody(method, path)))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// With META_ENABLED off the ads routes answer 404, but only after authn and
// the suspended-store check, like every admin route (ADR 0022, ADR 0043).
func TestRouter_AdsRoutesOffStillAuthenticate(t *testing.T) {
	t.Parallel()
	for _, op := range adminAdsOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()
			checks := 0
			rec := httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, adsRequest(op.method, op.path, ""))
			if rec.Code != http.StatusUnauthorized || checks != 0 {
				t.Errorf("without a token: %d after %d checks, want 401", rec.Code, checks)
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, adsRequest(op.method, op.path, "staff"))
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"tenant_suspended"`) {
				t.Errorf("suspended store: %d %s", rec.Code, rec.Body.String())
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, activeStores{}).ServeHTTP(rec, adsRequest(op.method, op.path, "staff"))
			if rec.Code != http.StatusNotFound {
				t.Errorf("active store: %d, want 404", rec.Code)
			}
		})
	}
	rec := httptest.NewRecorder()
	adminRouter(t, &tenancyReached{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ads/meta/callback?state=s", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("the callback with Meta off = %d, want 404", rec.Code)
	}
}

// With META_ENABLED on every ads route reaches its use case behind authn,
// and the callback is public.
func TestRouter_AdsRoutesOnReachTheirUseCases(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	calls := 0
	a, err := handler.NewAds(handler.AdsDeps{UseCases: adsReached{n: &calls}, Cookie: handler.NewMetaOAuthCookie(false), Log: log})
	if err != nil {
		t.Fatal(err)
	}
	cb, err := handler.NewMetaCallback(handler.MetaCallbackDeps{
		UseCases: noMetaCompleter{}, Cookie: handler.NewMetaOAuthCookie(false), AdminOrigin: "https://admin.encomendo.com.br", Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), Ads: a, MetaCallback: cb},
		RouterOptions{Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), Stores: activeStores{}, RateLimits: routerLimits(&countingLimiter{}), Plans: everyPlan{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range adminAdsOperations {
		before := calls
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, adsRequest(op.method, op.path, "staff"))
		if rec.Code != http.StatusForbidden || calls != before+1 {
			t.Errorf("%s %s: %d after %d calls, want the use case's 403", op.method, op.path, rec.Code, calls-before)
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, adsRequest(op.method, op.path, ""))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", op.method, op.path, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/ads/meta/callback?state=s", nil))
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "meta=expirado") {
		t.Errorf("the callback = %d %s", rec.Code, rec.Header().Get("Location"))
	}
}

// Rule 7: ads, spend and results are staff data. Every ads route is an
// admin route, and no store page, tracking or client area route serves one.
func TestRouter_AdsRoutesAreAdminOnly(t *testing.T) {
	t.Parallel()
	for pattern := range adsRoutes(&handler.Ads{}) {
		if !strings.Contains(pattern, " /api/v1/admin/ads") {
			t.Errorf("an ads route outside the admin: %s", pattern)
		}
	}
	for _, rt := range storeRoutes(&handler.Store{}, storeExtras{payments: &handler.StorePayments{}, privacy: &handler.StorePrivacy{}}) {
		if strings.Contains(rt.pattern, "/ads") {
			t.Errorf("a store route serves ads: %s", rt.pattern)
		}
	}
}
