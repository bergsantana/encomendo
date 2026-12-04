package meta

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestStatusError_MapsGraphCodes(t *testing.T) {
	t.Parallel()
	body := func(code int) []byte {
		return []byte(`{"error":{"message":"m","type":"OAuthException","code":` + itoa(code) + `,"error_subcode":33}}`)
	}
	tests := []struct {
		name   string
		status int
		raw    []byte
		want   error
	}{
		{"invalid token", 400, body(190), appads.ErrMetaUnauthorized},
		{"session", 400, body(102), appads.ErrMetaUnauthorized},
		{"permission 10", 403, body(10), appads.ErrMetaUnauthorized},
		{"permission 2xx", 403, body(230), appads.ErrMetaUnauthorized},
		{"BUC 80000", 400, body(80000), appads.ErrMetaBusy},
		{"BUC 80003", 400, body(80003), appads.ErrMetaBusy},
		{"BUC 80004", 400, body(80004), appads.ErrMetaBusy},
		{"BUC 80014", 400, body(80014), appads.ErrMetaBusy},
		{"app limit 4", 400, body(4), appads.ErrMetaBusy},
		{"page limit 32", 400, body(32), appads.ErrMetaBusy},
		{"unknown 1", 500, body(1), appads.ErrMetaUnavailable},
		{"temporary 2", 503, body(2), appads.ErrMetaUnavailable},
		{"transient flag", 400, []byte(`{"error":{"code":99,"is_transient":true}}`), appads.ErrMetaUnavailable},
		{"5xx without a body", 502, []byte("bad gateway"), appads.ErrMetaUnavailable},
		{"429 without a body", 429, nil, appads.ErrMetaUnavailable},
		{"401 without a body", 401, nil, appads.ErrMetaUnauthorized},
		{"a field refused", 400, body(100), shared.ErrInvalid},
		{"400 without a body", 400, []byte("<html>"), shared.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := statusError(call{method: "GET", path: "/me"}, tt.status, nil, tt.raw)
			if !errors.Is(err, tt.want) {
				t.Errorf("statusError = %v, want %v", err, tt.want)
			}
		})
	}
	err := statusError(call{method: "GET", path: "/me"}, 400, nil, body(100))
	if r, ok := appads.IsRefused(err); !ok || r.Code != 100 || r.Subcode != 33 || r.Message != "m" {
		t.Errorf("refusal = %+v", r)
	}
	long := []byte(`{"error":{"code":100,"message":"` + strings.Repeat("x", 1000) + `"}}`)
	if r, _ := appads.IsRefused(statusError(call{}, 400, nil, long)); len([]rune(r.Message)) != maxMessage {
		t.Errorf("a long message keeps %d characters", len([]rune(r.Message)))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// A create carries its idempotency key; a call without one sends none.
func TestDo_SendsTheIdempotencyKey(t *testing.T) {
	t.Parallel()
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("X-Client-Idempotent-Key"))
		_, _ = w.Write([]byte(`{"id":"1"}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := New(Options{GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: "1", LoginConfigID: "2", RedirectURL: "http://x/cb"})
	if err != nil {
		t.Fatal(err)
	}
	key := appads.NewKey(shared.ID{1}, appads.StepCampaign)
	if err := cl.do(context.Background(), call{method: http.MethodPost, path: "/act_1/campaigns", idem: key}); err != nil {
		t.Fatal(err)
	}
	if err := cl.do(context.Background(), call{method: http.MethodGet, path: "/me", read: true}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != string(key) || got[1] != "" {
		t.Errorf("keys sent = %q", got)
	}
}

// A create with its idempotency key is retried once after an outage, as a
// read is; one without is sent once.
func TestDo_RetriesOnlyReadsAndKeyedCreates(t *testing.T) {
	t.Parallel()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		if calls%2 == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"id":"1"}`))
	}))
	t.Cleanup(srv.Close)
	cl, err := New(Options{GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: "1", LoginConfigID: "2",
		RedirectURL: "http://x/cb", RetryDelay: func() time.Duration { return 0 }})
	if err != nil {
		t.Fatal(err)
	}
	key := appads.NewKey(shared.ID{1}, appads.StepAd)
	if err := cl.do(context.Background(), call{method: http.MethodPost, path: "/act_1/ads", idem: key}); err != nil || calls != 2 {
		t.Errorf("a keyed create = %v after %d calls, want a success on the retry", err, calls)
	}
	calls = 0
	if err := cl.do(context.Background(), call{method: http.MethodPost, path: "/1/subscribed_apps"}); err == nil || calls != 1 {
		t.Errorf("an unkeyed write = %v after %d calls, want one try", err, calls)
	}
}

// A redirect is never followed: a POST's form would go with it.
func TestClient_FollowsNoRedirect(t *testing.T) {
	t.Parallel()
	followed := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	t.Cleanup(target.Close)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	cl, err := New(Options{GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: "1", LoginConfigID: "2", RedirectURL: "http://x/cb"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cl.ExchangeCode(context.Background(), "c"); err == nil || followed {
		t.Errorf("ExchangeCode = %v, followed %v", err, followed)
	}
}
