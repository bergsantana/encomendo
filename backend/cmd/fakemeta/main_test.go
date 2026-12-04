package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// fields are the settings an Options holds, without its clock, which a
// struct holding a func cannot compare.
type fields struct {
	AppID, AppSecret, LoginConfigID string
	TokenLife                       int64
	HasClock                        bool
	WebhookURL                      string
}

func fieldsOf(o metafake.Options) fields {
	return fields{AppID: o.AppID, AppSecret: o.AppSecret, LoginConfigID: o.LoginConfigID, TokenLife: o.TokenLife, HasClock: o.Now != nil,
		WebhookURL: o.WebhookURL}
}

func TestSettings_ReadsTheEnvironmentWithDefaults(t *testing.T) {
	t.Parallel()
	opts, addr, err := settings(env(nil))
	if err != nil || addr != ":8085" || fieldsOf(opts) != (fields{}) {
		t.Errorf("defaults = %+v, %q, %v", opts, addr, err)
	}
	opts, addr, err = settings(env(map[string]string{
		"FAKEMETA_ADDR": ":9000", "FAKEMETA_APP_ID": "1", "FAKEMETA_APP_SECRET": "s", "FAKEMETA_LOGIN_CONFIG_ID": "2",
		"FAKEMETA_TOKEN_LIFE": "3600", "FAKEMETA_WEBHOOK_URL": "http://api:8081/api/v1/webhooks/meta",
	}))
	want := fields{AppID: "1", AppSecret: "s", LoginConfigID: "2", TokenLife: 3600, WebhookURL: "http://api:8081/api/v1/webhooks/meta"}
	if err != nil || addr != ":9000" || fieldsOf(opts) != want {
		t.Errorf("settings = %+v, %q, %v", opts, addr, err)
	}
	if _, _, err := settings(env(map[string]string{"FAKEMETA_WEBHOOK_URL": "api:8081"})); err == nil {
		t.Error("a webhook URL without a scheme was accepted")
	}
	for _, v := range []string{"abc", "-5", "1.5"} {
		if _, _, err := settings(env(map[string]string{"FAKEMETA_TOKEN_LIFE": v})); err == nil {
			t.Errorf("FAKEMETA_TOKEN_LIFE=%q was accepted", v)
		}
	}
}

func TestServer_ServesTheDevPage(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(metafake.New(metafake.Options{}).Handler())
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
