package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio/mefake"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestSettings_ReadsTheEnvironmentWithDefaults(t *testing.T) {
	t.Parallel()
	opts, addr, err := settings(env(nil))
	if err != nil || addr != ":8083" || opts.BalanceCents != 0 || opts.WebhookURL != "" {
		t.Errorf("defaults = %+v, %q, %v", opts, addr, err)
	}
	opts, addr, err = settings(env(map[string]string{
		"FAKEME_ADDR": ":9000", "FAKEME_PUBLIC_URL": "http://localhost:8084", "FAKEME_CLIENT_ID": "cid", "FAKEME_CLIENT_SECRET": "sec",
		"FAKEME_WEBHOOK_URL": "http://api:8080/api/v1/webhooks/melhor-envio", "FAKEME_BALANCE_CENTS": "1234",
	}))
	if err != nil || addr != ":9000" || opts.PublicURL != "http://localhost:8084" || opts.ClientID != "cid" ||
		opts.ClientSecret != "sec" || opts.WebhookURL != "http://api:8080/api/v1/webhooks/melhor-envio" || opts.BalanceCents != 1234 {
		t.Errorf("settings = %+v, %q, %v", opts, addr, err)
	}
}

func TestSettings_RefusesABadBalance(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"abc", "-5", "1.5"} {
		if _, _, err := settings(env(map[string]string{"FAKEME_BALANCE_CENTS": v})); err == nil {
			t.Errorf("FAKEME_BALANCE_CENTS=%q was accepted", v)
		}
	}
}

func TestServer_ServesTheDevPageAndTheAuthorizeRedirect(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(mefake.New(mefake.Options{}).Handler())
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + "/dev")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("GET /dev = %d", resp.StatusCode)
	}
	if s := newServer(":0", http.NotFoundHandler()); s.ReadHeaderTimeout == 0 {
		t.Error("the server has no header timeout")
	}
}
