package metafake_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
)

func serve(t *testing.T, opts metafake.Options) (*metafake.Server, *httptest.Server, *http.Client) {
	t.Helper()
	f := metafake.New(opts)
	srv := httptest.NewServer(f.Handler())
	t.Cleanup(srv.Close)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return f, srv, noFollow
}

// answer is what get read: the status, the headers and the body.
type answer struct {
	StatusCode int
	Header     http.Header
}

func get(t *testing.T, c *http.Client, u string) (answer, string) {
	t.Helper()
	resp, err := c.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return answer{StatusCode: resp.StatusCode, Header: resp.Header}, string(b)
}

func TestDialog_ApprovesOrDenies(t *testing.T) {
	t.Parallel()
	_, srv, c := serve(t, metafake.Options{AppID: "1", LoginConfigID: "2"})
	q := url.Values{"client_id": {"1"}, "config_id": {"2"}, "response_type": {"code"}, "state": {"st"},
		"redirect_uri": {"http://admin.test/api/v1/ads/meta/callback?x=1"}}
	resp, page := get(t, c, srv.URL+"/v27.0/dialog/oauth?"+q.Encode())
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "FAKE META") || !strings.Contains(page, "Autorizar") {
		t.Fatalf("dialog = %d %s", resp.StatusCode, page)
	}
	for approve, want := range map[string]string{"1": "code", "0": "error"} {
		d := url.Values{"approve": {approve}, "redirect_uri": {q.Get("redirect_uri")}, "state": {"st"}}
		resp, _ := get(t, c, srv.URL+"/dev/oauth/decide?"+d.Encode())
		back, _ := url.Parse(resp.Header.Get("Location"))
		if resp.StatusCode != http.StatusFound || back.Query().Get("state") != "st" || back.Query().Get(want) == "" || back.Query().Get("x") != "1" {
			t.Errorf("approve=%s: %d %s", approve, resp.StatusCode, back)
		}
	}
	for name, edit := range map[string]func(url.Values){
		"another app":      func(v url.Values) { v.Set("client_id", "9") },
		"another config":   func(v url.Values) { v.Set("config_id", "9") },
		"a token response": func(v url.Values) { v.Set("response_type", "token") },
		"no redirect":      func(v url.Values) { v.Del("redirect_uri") },
	} {
		v := url.Values{}
		for k, vs := range q {
			v[k] = append([]string{}, vs...)
		}
		edit(v)
		if resp, _ := get(t, c, srv.URL+"/v27.0/dialog/oauth?"+v.Encode()); resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: %d", name, resp.StatusCode)
		}
	}
	if resp, _ := get(t, c, srv.URL+"/dev/oauth/decide?redirect_uri=nope"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("decide without a redirect: %d", resp.StatusCode)
	}
}

func TestExchange_ChecksTheApp(t *testing.T) {
	t.Parallel()
	f, srv, c := serve(t, metafake.Options{AppID: "1", AppSecret: "s", TokenLife: 3600})
	post := func(form url.Values) (int, string) {
		resp, err := c.PostForm(srv.URL+"/v27.0/oauth/access_token", form)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if status, body := post(url.Values{"client_id": {"1"}, "client_secret": {"wrong"}, "code": {f.IssueCode()}}); status != 400 || !strings.Contains(body, "101") {
		t.Errorf("a wrong secret = %d %s", status, body)
	}
	if status, body := post(url.Values{"client_id": {"1"}, "client_secret": {"s"}, "code": {f.IssueCode()}}); status != 200 ||
		!strings.Contains(body, `"expires_in":3600`) {
		t.Errorf("a good exchange = %d %s", status, body)
	}
}

func TestGraph_LeversAndTokenChecks(t *testing.T) {
	t.Parallel()
	f, srv, c := serve(t, metafake.Options{})
	if resp, body := get(t, c, srv.URL+"/v27.0/me"); resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "190") {
		t.Errorf("no token = %d %s", resp.StatusCode, body)
	}
	f.Busy(true)
	if resp, body := get(t, c, srv.URL+"/v27.0/me"); !strings.Contains(body, "80004") {
		t.Errorf("busy = %d %s", resp.StatusCode, body)
	}
	f.Busy(false)
	f.Break(true)
	if resp, _ := get(t, c, srv.URL+"/v27.0/me"); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("broken = %d", resp.StatusCode)
	}
	f.Break(false)
	if len(f.Subscribed("1")) != 0 {
		t.Error("a Page is subscribed from the start")
	}
}

func TestDevPage_Levers(t *testing.T) {
	t.Parallel()
	_, srv, c := serve(t, metafake.Options{})
	for _, path := range []string{"/dev/break", "/dev/busy", "/dev/revoke"} {
		resp, err := c.PostForm(srv.URL+path, url.Values{"on": {"1"}})
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Errorf("POST %s = %d", path, resp.StatusCode)
		}
	}
	resp, page := get(t, c, srv.URL+"/dev")
	if resp.StatusCode != http.StatusOK || !strings.Contains(page, "Voltar ao ar") || !strings.Contains(page, "Liberar") {
		t.Errorf("dev page = %d %s", resp.StatusCode, page)
	}
}
