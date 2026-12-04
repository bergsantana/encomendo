package handler_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// adsUseCases is a fake appads.UseCases: each call answers view, assets and
// err, and records the choice it got.
type adsUseCases struct {
	view    appads.ConnectionView
	assets  appads.AssetsView
	err     error
	chosen  appads.ChooseInput
	outcome appads.CallbackOutcome
	got     appads.CallbackInput
	calls   int

	// The settings' answer and what Save was asked.
	settings appads.SettingsView
	saved    appads.SettingsInput

	// The ad use cases' answers and what they were asked.
	ad        appads.AdView
	page      shared.Page[appads.AdSummary]
	cities    []appads.City
	minimum   appads.MinimumBudgetView
	gotNew    appads.NewAdInput
	gotAction appads.ActionInput
	gotBudget appads.BudgetInput
	gotQuery  appads.BudgetQuery
	gotPeriod appads.Period
	gotFilter appads.ListFilter
	gotQ      string
}

func (u *adsUseCases) Connection(context.Context) (appads.ConnectionView, error) {
	u.calls++
	return u.view, u.err
}

func (u *adsUseCases) StartConnect(context.Context) (appads.ConnectStart, error) {
	u.calls++
	return appads.ConnectStart{AuthorizeURL: "https://www.facebook.com/v27.0/dialog/oauth?state=s", Binding: binding}, u.err
}

func (u *adsUseCases) CompleteConnect(_ context.Context, in appads.CallbackInput) (appads.CallbackOutcome, error) {
	u.calls++
	u.got = in
	return u.outcome, u.err
}

func (u *adsUseCases) Assets(context.Context) (appads.AssetsView, error) {
	u.calls++
	return u.assets, u.err
}

func (u *adsUseCases) Choose(_ context.Context, in appads.ChooseInput) (appads.ConnectionView, error) {
	u.calls++
	u.chosen = in
	return u.view, u.err
}

func (u *adsUseCases) Disconnect(context.Context) error { u.calls++; return u.err }

func (u *adsUseCases) Settings(context.Context) (appads.SettingsView, error) {
	u.calls++
	return u.settings, u.err
}

func (u *adsUseCases) SaveSettings(_ context.Context, in appads.SettingsInput) (appads.SettingsView, error) {
	u.calls++
	u.saved = in
	return u.settings, u.err
}

func newAds(t *testing.T, uc *adsUseCases, plain bool) *handler.Ads {
	t.Helper()
	h, err := handler.NewAds(handler.AdsDeps{UseCases: uc, Cookie: handler.NewMetaOAuthCookie(plain), Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

var connectedView = appads.ConnectionView{
	State: ads.ConnectionConnected, ConnectedAt: time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC),
	Choice: ads.Choice{
		Page: ads.Asset{ID: "100", Name: "Alta RPM"}, AdAccount: ads.AdAccount{ID: "act_5", Name: "Conta", Currency: "BRL"},
		Dataset: ads.Asset{ID: "900", Name: "Conjunto"},
	},
}

func adsCall(t *testing.T, h *handler.Ads, method, path, body string) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	var serve http.HandlerFunc
	switch method + " " + path {
	case "GET /api/v1/admin/ads/meta/connection":
		serve = h.GetConnection
	case "PUT /api/v1/admin/ads/meta/connection":
		serve = h.ChooseAssets
	case "DELETE /api/v1/admin/ads/meta/connection":
		serve = h.Disconnect
	case "POST /api/v1/admin/ads/meta/connect":
		serve = h.StartConnection
	case "GET /api/v1/admin/ads/meta/assets":
		serve = h.ListAssets
	default:
		t.Fatalf("no handler for %s %s", method, path)
	}
	serve(rec, req)
	return req, rec
}

const choiceBody = `{"pageId":"100","adAccountId":"act_5","datasetId":"900"}`

func TestAds_ServeEveryOperation(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		method, path, body string
		status             int
	}{
		{"GET", "/api/v1/admin/ads/meta/connection", "", 200},
		{"PUT", "/api/v1/admin/ads/meta/connection", choiceBody, 200},
		{"DELETE", "/api/v1/admin/ads/meta/connection", "", 204},
		{"POST", "/api/v1/admin/ads/meta/connect", "{}", 200},
		{"GET", "/api/v1/admin/ads/meta/assets", "", 200},
	} {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			t.Parallel()
			uc := &adsUseCases{view: connectedView, assets: appads.AssetsView{
				Pages: []ads.Asset{{ID: "100", Name: "P"}}, AdAccounts: []ads.AdAccount{{ID: "act_5", Name: "C", Currency: "USD"}},
			}}
			req, rec := adsCall(t, newAds(t, uc, false), tt.method, tt.path, tt.body)
			if rec.Code != tt.status || uc.calls != 1 {
				t.Fatalf("answered %d after %d calls: %s", rec.Code, uc.calls, rec.Body.String())
			}
			checkContract(t, req, rec)
		})
	}
}

func TestAds_ChooseReadsTheThreeIds(t *testing.T) {
	t.Parallel()
	uc := &adsUseCases{view: connectedView}
	adsCall(t, newAds(t, uc, false), "PUT", "/api/v1/admin/ads/meta/connection", choiceBody)
	if uc.chosen != (appads.ChooseInput{PageID: "100", AdAccountID: "act_5", DatasetID: "900"}) {
		t.Errorf("chosen = %+v", uc.chosen)
	}
	for name, body := range map[string]string{
		"no page":         `{"adAccountId":"act_5","datasetId":"900"}`,
		"an empty id":     `{"pageId":"","adAccountId":"act_5","datasetId":"900"}`,
		"a long id":       `{"pageId":"` + strings.Repeat("1", 41) + `","adAccountId":"act_5","datasetId":"900"}`,
		"an unknown key":  `{"pageId":"1","adAccountId":"act_5","datasetId":"900","token":"x"}`,
		"not json at all": `nope`,
	} {
		uc := &adsUseCases{}
		req, rec := adsCall(t, newAds(t, uc, false), "PUT", "/api/v1/admin/ads/meta/connection", body)
		if rec.Code != 400 || uc.calls != 0 {
			t.Errorf("%s: %d after %d calls", name, rec.Code, uc.calls)
		}
		checkContract(t, req, rec)
	}
}

func TestAds_Refusals(t *testing.T) {
	t.Parallel()
	notBRL := shared.NewValidationError(shared.FieldError{Field: "adAccountId", Message: ads.MsgAdAccountNotBRL})
	for _, tt := range []struct {
		name, method, path, body string
		err                      error
		status                   int
		code, text               string
	}{
		{"off", "GET", "/api/v1/admin/ads/meta/connection", "", appads.ErrMetaOff, 404, "not_found", ""},
		{"not the owner", "POST", "/api/v1/admin/ads/meta/connect", "{}", shared.ErrForbidden, 403, "forbidden", ""},
		{"no token", "GET", "/api/v1/admin/ads/meta/assets", "", appads.ErrNotConnected, 409, "meta_not_connected", ""},
		{"a refused token", "PUT", "/api/v1/admin/ads/meta/connection", choiceBody, ads.ErrReconnectNeeded, 409, "meta_not_connected", ""},
		{"Meta down", "GET", "/api/v1/admin/ads/meta/assets", "", fmt.Errorf("x: %w", appads.ErrMetaUnavailable), 503, "provider_unavailable", appads.MsgMetaUnavailable},
		{"Meta busy", "PUT", "/api/v1/admin/ads/meta/connection", choiceBody, appads.ErrMetaBusy, 503, "provider_unavailable", appads.MsgMetaUnavailable},
		{"dollars", "PUT", "/api/v1/admin/ads/meta/connection", choiceBody, notBRL, 400, "invalid", ads.MsgAdAccountNotBRL},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			req, rec := adsCall(t, newAds(t, &adsUseCases{err: tt.err}, false), tt.method, tt.path, tt.body)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), `"code":"`+tt.code+`"`) ||
				(tt.text != "" && !strings.Contains(rec.Body.String(), tt.text)) {
				t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
			}
			if tt.status == 503 && rec.Header().Get("Retry-After") == "" {
				t.Error("a 503 without Retry-After")
			}
			checkContract(t, req, rec)
		})
	}
}

func TestAds_ConnectionWithNoneAndWhileChoosing(t *testing.T) {
	t.Parallel()
	_, rec := adsCall(t, newAds(t, &adsUseCases{view: appads.ConnectionView{State: appads.StateNone}}, false),
		"GET", "/api/v1/admin/ads/meta/connection", "")
	if got := strings.TrimSpace(rec.Body.String()); got != `{"state":"none"}` {
		t.Errorf("none = %s", got)
	}
	choosing := appads.ConnectionView{State: ads.ConnectionChoosing, ConnectedAt: connectedView.ConnectedAt}
	req, rec := adsCall(t, newAds(t, &adsUseCases{view: choosing}, false), "GET", "/api/v1/admin/ads/meta/connection", "")
	if strings.Contains(rec.Body.String(), "page") || !strings.Contains(rec.Body.String(), "connectedAt") {
		t.Errorf("choosing = %s", rec.Body.String())
	}
	checkContract(t, req, rec)
}

func TestAds_StartSetsTheMetaBindingCookie(t *testing.T) {
	t.Parallel()
	for plain, want := range map[bool]string{false: handler.HostMetaOAuthCookie, true: handler.PlainMetaOAuthCookie} {
		_, rec := adsCall(t, newAds(t, &adsUseCases{}, plain), "POST", "/api/v1/admin/ads/meta/connect", "{}")
		cookies := rec.Result().Cookies()
		if len(cookies) != 1 {
			t.Fatalf("cookies = %v", cookies)
		}
		c := cookies[0]
		if c.Name != want || c.Value != binding.Reveal() || !c.HttpOnly || c.Secure == plain || c.SameSite != http.SameSiteLaxMode ||
			c.Path != "/" || c.Domain != "" || c.MaxAge != 600 {
			t.Errorf("plain %v: cookie = %+v", plain, c)
		}
		if rec.Header().Get("Cache-Control") != "no-store" || !strings.Contains(rec.Body.String(), `"url":"https://www.facebook.com/`) {
			t.Errorf("answer = %v %s", rec.Header(), rec.Body.String())
		}
	}
	_, rec := adsCall(t, newAds(t, &adsUseCases{err: shared.ErrForbidden}, false), "POST", "/api/v1/admin/ads/meta/connect", "{}")
	if len(rec.Result().Cookies()) != 0 {
		t.Error("a refused start set the cookie")
	}
}

func TestNewAds_NeedsItsDeps(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	for name, d := range map[string]handler.AdsDeps{
		"no use cases": {Cookie: handler.NewMetaOAuthCookie(false), Log: log},
		"no cookie":    {UseCases: &adsUseCases{}, Log: log},
		"no log":       {UseCases: &adsUseCases{}, Cookie: handler.NewMetaOAuthCookie(false)},
	} {
		if _, err := handler.NewAds(d); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for name, d := range map[string]handler.MetaCallbackDeps{
		"no use cases": {Cookie: handler.NewMetaOAuthCookie(false), AdminOrigin: "https://a", Log: log},
		"no origin":    {UseCases: &adsUseCases{}, Cookie: handler.NewMetaOAuthCookie(false), Log: log},
	} {
		if _, err := handler.NewMetaCallback(d); err == nil {
			t.Errorf("callback %s: accepted", name)
		}
	}
}

func newMetaCallback(t *testing.T, uc *adsUseCases, logs *bytes.Buffer) *handler.MetaCallback {
	t.Helper()
	h, err := handler.NewMetaCallback(handler.MetaCallbackDeps{
		UseCases: uc, Cookie: handler.NewMetaOAuthCookie(false), AdminOrigin: adminOriginForTests + "/",
		Log: slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func metaCallbackRequest(query, cookieName string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/ads/meta/callback?"+query, nil)
	if cookieName != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: binding.Reveal()})
	}
	return r
}

// Every outcome is a 303 to Configurações › Anúncios with the word the admin
// reads, the cookie cleared and no referrer or cache to carry the code on.
func TestMetaCallback_EveryOutcomeRedirects(t *testing.T) {
	t.Parallel()
	for outcome, word := range map[appads.CallbackOutcome]string{
		appads.OutcomeConnected: "conectado", appads.OutcomeDenied: "recusado", appads.OutcomeExpired: "expirado",
		appads.OutcomeForbidden: "sem-permissao", appads.OutcomeFailed: "falhou",
	} {
		uc := &adsUseCases{outcome: outcome}
		req := metaCallbackRequest("state=s&code=secret-code", handler.HostMetaOAuthCookie)
		rec := httptest.NewRecorder()
		newMetaCallback(t, uc, &bytes.Buffer{}).ServeHTTP(rec, req)
		want := adminOriginForTests + "/configuracoes?meta=" + word + "#anuncios"
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want || rec.Body.Len() != 0 ||
			rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v", word, rec.Code, rec.Header())
		}
		if c := rec.Result().Cookies(); len(c) != 1 || c[0].Name != handler.HostMetaOAuthCookie || c[0].MaxAge >= 0 {
			t.Errorf("%s: cookie not cleared: %v", word, c)
		}
		if uc.got.Binding != binding || uc.got.Code != "secret-code" || uc.got.State != "s" {
			t.Errorf("%s: input = %+v", word, uc.got)
		}
		checkContract(t, req, rec)
	}
}

func TestMetaCallback_TrustsOnlyItsOwnCookieAndLogsNoQuery(t *testing.T) {
	t.Parallel()
	uc := &adsUseCases{outcome: appads.OutcomeExpired}
	rec := httptest.NewRecorder()
	newMetaCallback(t, uc, &bytes.Buffer{}).ServeHTTP(rec, metaCallbackRequest("state=s&code=c", handler.HostOAuthCookie))
	if uc.got.Binding != (shared.Secret{}) {
		t.Error("the Melhor Envio cookie was read as the Meta binding")
	}
	var logs bytes.Buffer
	uc = &adsUseCases{err: shared.ErrUnavailable}
	rec = httptest.NewRecorder()
	newMetaCallback(t, uc, &logs).ServeHTTP(rec, metaCallbackRequest("state=the-state&code=the-code", handler.HostMetaOAuthCookie))
	if !strings.Contains(rec.Header().Get("Location"), "meta=falhou") || strings.Contains(logs.String(), "the-code") ||
		strings.Contains(logs.String(), "the-state") || !strings.Contains(logs.String(), "meta callback failed") {
		t.Errorf("an infrastructure failure: %s, logs %q", rec.Header().Get("Location"), logs.String())
	}
	uc = &adsUseCases{err: appads.ErrMetaOff}
	rec = httptest.NewRecorder()
	newMetaCallback(t, uc, &bytes.Buffer{}).ServeHTTP(rec, metaCallbackRequest("state=s", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("Meta off = %d", rec.Code)
	}
	uc = &adsUseCases{}
	rec = httptest.NewRecorder()
	newMetaCallback(t, uc, &bytes.Buffer{}).ServeHTTP(rec, metaCallbackRequest("state="+strings.Repeat("s", 129), ""))
	if uc.calls != 0 || !strings.Contains(rec.Header().Get("Location"), "meta=expirado") {
		t.Errorf("a long state: %d calls, %s", uc.calls, rec.Header().Get("Location"))
	}
	rec = httptest.NewRecorder()
	newMetaCallback(t, uc, &bytes.Buffer{}).ServeHTTP(rec, metaCallbackRequest("state=s&code="+strings.Repeat("c", 2049), ""))
	if uc.calls != 0 || !strings.Contains(rec.Header().Get("Location"), "meta=falhou") {
		t.Errorf("a long code: %d calls, %s", uc.calls, rec.Header().Get("Location"))
	}
}
