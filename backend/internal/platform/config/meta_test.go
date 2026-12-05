package config

import (
	"strings"
	"testing"
)

// metaEnv is a local stack with Meta on, pointing at the dev fake.
func metaEnv() map[string]string {
	e := minimalEnv()
	e["META_ENABLED"] = "true"
	e["META_APP_ID"] = "100200300"
	e["META_APP_SECRET"] = "meta-app-secret-0001"
	e["META_LOGIN_CONFIG_ID"] = "400500600"
	e["META_GRAPH_BASE_URL"] = "http://fakemeta:8085"
	e["META_DIALOG_BASE_URL"] = "http://localhost:8086"
	e["META_REDIRECT_URL"] = "http://admin.localhost:8080" + MetaCallbackPath
	e["META_TOKEN_KEYS"] = "k1:" + keyA
	return e
}

func withMeta(kv ...string) map[string]string { return withEnvOn(metaEnv(), kv...) }

// metaProd is a production environment with Meta on and every value valid.
func metaProd(mutate func(map[string]string)) map[string]string {
	e := productionEnv()
	for k, v := range metaEnv() {
		if strings.HasPrefix(k, "META_") {
			e[k] = v
		}
	}
	e["META_GRAPH_BASE_URL"], e["META_DIALOG_BASE_URL"] = "", ""
	e["META_REDIRECT_URL"] = "https://admin.encomendo.com.br" + MetaCallbackPath
	e["META_WEBHOOK_VERIFY_TOKEN"] = "a-production-verify-token"
	mutate(e)
	return e
}

func TestLoad_MetaOffNeedsNothing(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]map[string]string{
		"unset":    minimalEnv(),
		"false":    withEnvOn(minimalEnv(), "META_ENABLED", "false"),
		"junk off": withEnvOn(minimalEnv(), "META_GRAPH_BASE_URL", "nonsense", "META_API_VERSION", "27", "META_TOKEN_KEYS", "!"),
	} {
		cfg, err := Load(env(e))
		if err != nil || cfg.Meta.Enabled || cfg.Meta.AppID != "" || cfg.Meta.TokenKeys.CurrentID() != "" {
			t.Errorf("%s: Meta = %+v, %v; want off and no error", name, cfg.Meta, err)
		}
	}
}

func TestLoad_MetaOn(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(metaEnv()))
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.Meta
	if !m.Enabled || m.AppID != "100200300" || m.AppSecret.Value() != "meta-app-secret-0001" || m.LoginConfigID != "400500600" ||
		m.APIVersion != DefaultMetaAPIVersion || m.GraphBaseURL != "http://fakemeta:8085" || m.DialogBaseURL != "http://localhost:8086" ||
		m.RedirectURL != "http://admin.localhost:8080/api/v1/ads/meta/callback" {
		t.Errorf("Meta = %+v", m)
	}
	if m.TokenKeys.CurrentID() != "k1" || len(m.TokenKeys.Keys()["k1"]) != 32 {
		t.Errorf("keys = %v", m.TokenKeys)
	}
}

func TestLoad_MetaWebhookVerifyToken(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(metaEnv()))
	if err != nil || cfg.Meta.WebhookVerifyToken.Value() != DevMetaWebhookVerifyToken {
		t.Errorf("local default = %q, %v", cfg.Meta.WebhookVerifyToken.Value(), err)
	}
	cfg, err = Load(env(metaProd(func(map[string]string) {})))
	if err != nil || cfg.Meta.WebhookVerifyToken.Value() != "a-production-verify-token" {
		t.Errorf("production = %q, %v", cfg.Meta.WebhookVerifyToken.Value(), err)
	}
}

func TestLoad_MetaDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(metaProd(func(map[string]string) {})))
	if err != nil {
		t.Fatal(err)
	}
	m := cfg.Meta
	if m.APIVersion != "v27.0" || m.GraphBaseURL != "https://graph.facebook.com" || m.DialogBaseURL != "https://www.facebook.com" {
		t.Errorf("defaults = %q %q %q", m.APIVersion, m.GraphBaseURL, m.DialogBaseURL)
	}
	cfg, err = Load(env(withMeta("META_API_VERSION", "v28.0", "META_GRAPH_BASE_URL", "http://fakemeta:8085/")))
	if err != nil || cfg.Meta.APIVersion != "v28.0" || cfg.Meta.GraphBaseURL != "http://fakemeta:8085" {
		t.Errorf("set = %+v, %v", cfg.Meta, err)
	}
}

func TestLoad_MetaOnRefuses(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"no app id":              {withMeta("META_APP_ID", ""), "META_APP_ID is required"},
		"a named app id":         {withMeta("META_APP_ID", "encomendo"), "META_APP_ID must be"},
		"no app secret":          {withMeta("META_APP_SECRET", ""), "META_APP_SECRET is required"},
		"no login config":        {withMeta("META_LOGIN_CONFIG_ID", ""), "META_LOGIN_CONFIG_ID is required"},
		"a login config of text": {withMeta("META_LOGIN_CONFIG_ID", "ads"), "META_LOGIN_CONFIG_ID must be"},
		"no redirect":            {withMeta("META_REDIRECT_URL", ""), "META_REDIRECT_URL is required"},
		"no keys":                {withMeta("META_TOKEN_KEYS", ""), "META_TOKEN_KEYS is required"},
		"a bad version":          {withMeta("META_API_VERSION", "27"), "META_API_VERSION must look like"},
		"graph not a URL":        {withMeta("META_GRAPH_BASE_URL", "graph.facebook.com"), "META_GRAPH_BASE_URL must be an http(s) URL"},
		"dialog not a URL":       {withMeta("META_DIALOG_BASE_URL", "localhost:8086"), "META_DIALOG_BASE_URL must be an http(s) URL"},
		"a short key":            {withMeta("META_TOKEN_KEYS", "k1:c2hvcnQ="), `META_TOKEN_KEYS entry "k1"`},
		"two keys, no current":   {withMeta("META_TOKEN_KEYS", "k1:"+keyA+",k2:"+keyB), "META_TOKEN_KEY_ID"},
		"the shipping var is not read": {
			withMeta("META_TOKEN_KEYS", "", "SHIPPING_TOKEN_KEYS", "k1:"+keyA), "META_TOKEN_KEYS is required",
		},
		"redirect on the API host": {withMeta("META_REDIRECT_URL", "http://api.localhost:8080"+MetaCallbackPath), "must be ADMIN_ORIGIN plus"},
		"redirect elsewhere":       {withMeta("META_REDIRECT_URL", "http://admin.localhost:8080/callback"), "must be ADMIN_ORIGIN plus"},
		"production graph over http": {
			metaProd(func(e map[string]string) { e["META_GRAPH_BASE_URL"] = "http://graph.facebook.com" }), "must be https outside development",
		},
		"production dialog over http": {
			metaProd(func(e map[string]string) { e["META_DIALOG_BASE_URL"] = "http://www.facebook.com" }), "META_DIALOG_BASE_URL must be https",
		},
		"production meta dev key": {metaProd(func(e map[string]string) { e["META_TOKEN_KEYS"] = DevMetaTokenKey }), "development key"},
		"production shipping dev key": {
			metaProd(func(e map[string]string) { e["META_TOKEN_KEYS"] = DevShippingTokenKey }), "development key",
		},
		"production no verify token": {
			metaProd(func(e map[string]string) { delete(e, "META_WEBHOOK_VERIFY_TOKEN") }), "META_WEBHOOK_VERIFY_TOKEN must be set",
		},
		"production short verify token": {
			metaProd(func(e map[string]string) { e["META_WEBHOOK_VERIFY_TOKEN"] = "short" }), "at least 16 characters",
		},
		"production dev verify token": {
			metaProd(func(e map[string]string) { e["META_WEBHOOK_VERIFY_TOKEN"] = DevMetaWebhookVerifyToken }), "development value",
		},
		"production test event code": {
			metaProd(func(e map[string]string) { e["META_TEST_EVENT_CODE"] = "TEST123" }), "META_TEST_EVENT_CODE is for development only",
		},
		"test event code not a code": {withMeta("META_TEST_EVENT_CODE", "TEST 1"), "letters and digits"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := Load(env(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Load error = %v, want one about %q", err, tt.want)
			}
		})
	}
}

// The development key loads locally, is its own, and never leaks into an
// error.
func TestDevMetaTokenKey_IsOwnAndValid(t *testing.T) {
	t.Parallel()
	for _, other := range []string{DevPaymentAccountKey, DevShippingTokenKey, DevPersonalDataKey} {
		if DevMetaTokenKey == other {
			t.Fatal("the Meta development key is another ring's")
		}
	}
	cfg, err := Load(env(withMeta("META_TOKEN_KEYS", DevMetaTokenKey)))
	if err != nil || len(cfg.Meta.TokenKeys.Keys()["dev"]) != 32 {
		t.Fatalf("the development key does not load: %v", err)
	}
	_, err = Load(env(metaProd(func(e map[string]string) { e["META_TOKEN_KEYS"] = DevMetaTokenKey })))
	_, key, _ := strings.Cut(DevMetaTokenKey, ":")
	if err == nil || strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "meta-app-secret-0001") {
		t.Errorf("error = %v; want a refusal that names neither the key nor the secret", err)
	}
}

// The worker reads the same Meta settings as the API: it polls the stores'
// ads with the app's id and secret and opens their tokens with the same
// key ring (ADR 0043, phase 2).
func TestLoadWorker_Meta(t *testing.T) {
	t.Parallel()
	w, err := LoadWorker(env(workerEnv(metaEnv())))
	if err != nil || !w.Meta.Enabled || w.Meta.AppID == "" || len(w.Meta.TokenKeys.Keys()) == 0 {
		t.Fatalf("LoadWorker = %+v, %v", w.Meta, err)
	}
	off, err := LoadWorker(env(workerEnv(minimalEnv())))
	if err != nil || off.Meta.Enabled {
		t.Errorf("off: %+v, %v", off.Meta, err)
	}
}

// META_TEST_EVENT_CODE loads in development (ADR 0043, phase 4).
func TestLoad_MetaTestEventCode(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(withMeta("META_TEST_EVENT_CODE", "TEST123")))
	if err != nil || cfg.Meta.TestEventCode != "TEST123" {
		t.Fatalf("Load = %q, %v; want the code kept", cfg.Meta.TestEventCode, err)
	}
}

// Campanhas de WhatsApp are served only with META_WHATSAPP_CONFIG_ID set,
// coexistence is off and the rate 32 centavos unless set (ADR 0043, phase
// 5).
func TestLoad_MetaWhatsApp(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(withMeta()))
	if err != nil {
		t.Fatal(err)
	}
	if m := cfg.Meta; m.CampaignsServed() || m.WhatsAppCoexistence || m.WhatsAppRateCents != DefaultWhatsAppRateCents {
		t.Errorf("defaults = %+v", m)
	}
	cfg, err = Load(env(withMeta("META_WHATSAPP_CONFIG_ID", "3000000001", "META_WHATSAPP_COEXISTENCE", "true",
		"WHATSAPP_MARKETING_RATE_CENTS", "35")))
	if m := cfg.Meta; err != nil || !m.CampaignsServed() || !m.WhatsAppCoexistence || m.WhatsAppRateCents != 35 {
		t.Errorf("set = %+v, %v", m, err)
	}
	for name, kv := range map[string][]string{
		"a config of text": {"META_WHATSAPP_CONFIG_ID", "campanhas"},
		"a zero rate":      {"WHATSAPP_MARKETING_RATE_CENTS", "0"},
		"a negative rate":  {"WHATSAPP_MARKETING_RATE_CENTS", "-1"},
	} {
		if _, err := Load(env(withMeta(kv...))); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if (Meta{WhatsAppConfigID: "3000000001"}).CampaignsServed() {
		t.Error("campaigns served with META_ENABLED off")
	}
}
