package meta_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

const secretToken = "EAAsecret-token-0001"

// recorded is what a scripted Graph server saw.
type recorded struct {
	mu   sync.Mutex
	reqs []seen
}

type seen struct {
	method, path, rawQuery, auth, body string
}

func (r *recorded) all() []seen { r.mu.Lock(); defer r.mu.Unlock(); return append([]seen{}, r.reqs...) }

// scripted serves answer for every request and records it.
func scripted(t *testing.T, answer func(n int, r *http.Request) (int, string)) (*meta.Client, *recorded, *bytes.Buffer) {
	t.Helper()
	rec := &recorded{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		rec.mu.Lock()
		rec.reqs = append(rec.reqs, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(body)})
		n := len(rec.reqs)
		rec.mu.Unlock()
		status, out := answer(n, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, out)
	}))
	t.Cleanup(srv.Close)
	var logs bytes.Buffer
	c, err := meta.New(meta.Options{
		GraphBaseURL: srv.URL, DialogBaseURL: "https://www.facebook.com", APIVersion: "v27.0", AppID: "100",
		AppSecret: meta.StaticSecret("app-secret-xyz"), LoginConfigID: "200", RedirectURL: "https://admin.test/api/v1/ads/meta/callback",
		RetryDelay: func() time.Duration { return 0 },
		Log:        slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, rec, &logs
}

func TestNew_Refuses(t *testing.T) {
	t.Parallel()
	good := meta.Options{GraphBaseURL: "https://graph.facebook.com", DialogBaseURL: "https://www.facebook.com", APIVersion: "v27.0",
		AppID: "1", LoginConfigID: "2", RedirectURL: "https://a/cb"}
	if _, err := meta.New(good); err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*meta.Options){
		"graph":    func(o *meta.Options) { o.GraphBaseURL = "graph.facebook.com" },
		"dialog":   func(o *meta.Options) { o.DialogBaseURL = "ftp://x" },
		"version":  func(o *meta.Options) { o.APIVersion = "" },
		"app":      func(o *meta.Options) { o.AppID = "" },
		"config":   func(o *meta.Options) { o.LoginConfigID = "" },
		"redirect": func(o *meta.Options) { o.RedirectURL = "" },
	} {
		o := good
		edit(&o)
		if _, err := meta.New(o); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAuthorizeURL_IsFacebookLoginForBusiness(t *testing.T) {
	t.Parallel()
	c, _, _ := scripted(t, func(int, *http.Request) (int, string) { return 200, "{}" })
	u, err := url.Parse(c.AuthorizeURL("the-state"))
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Host != "www.facebook.com" || u.Path != "/v27.0/dialog/oauth" || q.Get("client_id") != "100" || q.Get("config_id") != "200" ||
		q.Get("state") != "the-state" || q.Get("response_type") != "code" || q.Get("override_default_response_type") != "true" ||
		q.Get("redirect_uri") != "https://admin.test/api/v1/ads/meta/callback" || q.Has("scope") || q.Has("client_secret") {
		t.Errorf("AuthorizeURL = %s", u)
	}
}

func TestExchangeCode_KeepsSecretsOutOfAddressesAndLogs(t *testing.T) {
	t.Parallel()
	c, rec, logs := scripted(t, func(n int, _ *http.Request) (int, string) {
		if n == 1 {
			return 200, `{"access_token":"` + secretToken + `","token_type":"bearer","expires_in":5184000}`
		}
		return 200, `{"id":"61","client_business_id":"4242"}`
	})
	l, err := c.ExchangeCode(t.Context(), "the-code")
	if err != nil || l.Access.Reveal() != secretToken || l.BusinessID != "4242" || l.ExpiresIn != 60*24*time.Hour {
		t.Fatalf("ExchangeCode = %+v, %v", l, err)
	}
	reqs := rec.all()
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v", reqs)
	}
	form, _ := url.ParseQuery(reqs[0].body)
	if reqs[0].method != http.MethodPost || reqs[0].path != "/v27.0/oauth/access_token" || form.Get("client_secret") != "app-secret-xyz" ||
		form.Get("code") != "the-code" || strings.Contains(reqs[0].rawQuery, "secret") || strings.Contains(reqs[0].rawQuery, "the-code") {
		t.Errorf("exchange = %+v", reqs[0])
	}
	q, _ := url.ParseQuery(reqs[1].rawQuery)
	if reqs[1].path != "/v27.0/me" || q.Get("fields") != "client_business_id" || reqs[1].auth != "Bearer "+secretToken ||
		q.Get("appsecret_proof") == "" || strings.Contains(reqs[1].rawQuery, secretToken) {
		t.Errorf("me = %+v", reqs[1])
	}
	for _, secret := range []string{secretToken, "app-secret-xyz", "the-code", "appsecret_proof"} {
		if strings.Contains(logs.String(), secret) {
			t.Errorf("the log holds %q:\n%s", secret, logs.String())
		}
	}
	if !strings.Contains(logs.String(), "/oauth/access_token") {
		t.Error("the call was not logged")
	}
}

func TestExchangeCode_Failures(t *testing.T) {
	t.Parallel()
	c, _, _ := scripted(t, func(int, *http.Request) (int, string) { return 200, `{"token_type":"bearer"}` })
	if _, err := c.ExchangeCode(t.Context(), "x"); !errors.Is(err, appads.ErrMetaUnavailable) {
		t.Errorf("no token = %v", err)
	}
	calls := 0
	c, _, _ = scripted(t, func(int, *http.Request) (int, string) {
		calls++
		return 503, ""
	})
	if _, err := c.ExchangeCode(t.Context(), "x"); !errors.Is(err, appads.ErrMetaUnavailable) || calls != 1 {
		t.Errorf("an outage = %v after %d calls; a code is never sent twice", err, calls)
	}
	c, _, _ = scripted(t, func(int, *http.Request) (int, string) {
		return 400, `{"error":{"message":"This authorization code has been used.","type":"OAuthException","code":100}}`
	})
	if _, err := c.ExchangeCode(t.Context(), "x"); func() bool { _, ok := appads.IsRefused(err); return !ok }() {
		t.Errorf("a used code = %v, want a refusal", err)
	}
}

func TestReads_RetryOnceAfterAnOutageOnly(t *testing.T) {
	t.Parallel()
	c, rec, _ := scripted(t, func(n int, _ *http.Request) (int, string) {
		if n == 1 {
			return 503, ""
		}
		return 200, `{"data":[{"id":"1","name":"P"}]}`
	})
	pages, err := c.ListPages(t.Context(), appads.NewSecret(secretToken))
	if err != nil || len(pages) != 1 || len(rec.all()) != 2 {
		t.Errorf("ListPages = %+v, %v after %d calls", pages, err, len(rec.all()))
	}
	c, rec, _ = scripted(t, func(int, *http.Request) (int, string) {
		return 400, `{"error":{"code":80004,"message":"too many calls"}}`
	})
	if _, err := c.ListPages(t.Context(), appads.NewSecret(secretToken)); !errors.Is(err, appads.ErrMetaBusy) || len(rec.all()) != 1 {
		t.Errorf("a rate limit = %v after %d calls; never retried at once", err, len(rec.all()))
	}
	c, rec, _ = scripted(t, func(int, *http.Request) (int, string) { return 503, "" })
	err = c.SubscribePage(t.Context(), appads.NewSecret("page"), "1")
	if !errors.Is(err, appads.ErrMetaUnavailable) || len(rec.all()) != 1 {
		t.Errorf("a write = %v after %d calls; never retried", err, len(rec.all()))
	}
}

func TestLists_FollowTheCursorAndKeepNamesShort(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("á", ads.MaxAssetName+20)
	c, rec, _ := scripted(t, func(n int, _ *http.Request) (int, string) {
		if n == 1 {
			return 200, `{"data":[{"id":"act_1","name":"` + long + `","currency":"brl"}],"paging":{"cursors":{"after":"c1"},"next":"https://graph/next"}}`
		}
		return 200, `{"data":[{"id":"act_2","name":"","currency":"USD"}],"paging":{"cursors":{"after":"c2"}}}`
	})
	got, err := c.ListAdAccounts(t.Context(), appads.NewSecret(secretToken))
	if err != nil || len(got) != 2 {
		t.Fatalf("ListAdAccounts = %+v, %v", got, err)
	}
	if len([]rune(got[0].Name)) != ads.MaxAssetName || got[0].Currency != "BRL" || got[1].Name != "act_2" {
		t.Errorf("accounts = %+v", got)
	}
	reqs := rec.all()
	q, _ := url.ParseQuery(reqs[1].rawQuery)
	if len(reqs) != 2 || reqs[0].path != "/v27.0/me/adaccounts" || q.Get("after") != "c1" || q.Get("fields") != "id,name,currency" {
		t.Errorf("requests = %+v", reqs)
	}
	c, rec, _ = scripted(t, func(int, *http.Request) (int, string) {
		return 200, `{"data":[{"id":"9","name":"D"}],"paging":{"cursors":{"after":"again"},"next":"https://graph/next"}}`
	})
	if got, err := c.ListDatasets(t.Context(), appads.NewSecret(secretToken), "act_1"); err != nil || len(got) != 10 || len(rec.all()) != 10 ||
		rec.all()[0].path != "/v27.0/act_1/adspixels" {
		t.Errorf("an endless list = %d datasets, %v, %d calls; want it cut at 10 pages", len(got), err, len(rec.all()))
	}
}

func TestPageAccessSubscribeAndRevoke(t *testing.T) {
	t.Parallel()
	c, rec, _ := scripted(t, func(n int, _ *http.Request) (int, string) {
		switch n {
		case 1:
			return 200, `{"id":"1","access_token":"EAApage"}`
		case 2, 3:
			return 200, `{"success":true}`
		default:
			return 200, `{"success":false}`
		}
	})
	page, err := c.PageAccess(t.Context(), appads.NewSecret(secretToken), "1")
	if err != nil || page.Reveal() != "EAApage" {
		t.Fatalf("PageAccess = %v", err)
	}
	if err := c.SubscribePage(t.Context(), page, "1"); err != nil {
		t.Fatal(err)
	}
	if err := c.Revoke(t.Context(), appads.NewSecret(secretToken)); err != nil {
		t.Fatal(err)
	}
	reqs := rec.all()
	form, _ := url.ParseQuery(reqs[1].body)
	if reqs[1].method != http.MethodPost || reqs[1].path != "/v27.0/1/subscribed_apps" || form.Get("subscribed_fields") != "leadgen" ||
		reqs[1].auth != "Bearer EAApage" || reqs[2].method != http.MethodDelete || reqs[2].path != "/v27.0/me/permissions" {
		t.Errorf("requests = %+v", reqs)
	}
	if err := c.SubscribePage(t.Context(), page, "1"); err == nil {
		t.Error("success false was accepted")
	}
	if err := c.Revoke(t.Context(), appads.NewSecret(secretToken)); err == nil {
		t.Error("a revoke Meta did not confirm was accepted")
	}
	c, _, _ = scripted(t, func(int, *http.Request) (int, string) { return 200, `{"id":"1"}` })
	if _, err := c.PageAccess(t.Context(), appads.NewSecret(secretToken), "1"); !errors.Is(err, appads.ErrMetaUnauthorized) {
		t.Errorf("a Page without a token = %v", err)
	}
}

func TestUnreadableAnswersAndAGoneServer(t *testing.T) {
	t.Parallel()
	c, _, _ := scripted(t, func(int, *http.Request) (int, string) { return 200, "<html>" })
	if _, err := c.ListPages(t.Context(), appads.NewSecret(secretToken)); !errors.Is(err, appads.ErrMetaUnavailable) {
		t.Errorf("an HTML 200 = %v", err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	gone := srv.URL
	srv.Close()
	c, err := meta.New(meta.Options{GraphBaseURL: gone, DialogBaseURL: gone, APIVersion: "v27.0", AppID: "1", LoginConfigID: "2",
		RedirectURL: "http://x/cb", Timeout: time.Second, RetryDelay: func() time.Duration { return 0 }})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.ListPages(t.Context(), appads.NewSecret(secretToken))
	if !errors.Is(err, appads.ErrMetaUnavailable) || strings.Contains(err.Error(), gone) || strings.Contains(err.Error(), "appsecret_proof") {
		t.Errorf("a gone server = %v; want unavailable, naming no address", err)
	}
}
