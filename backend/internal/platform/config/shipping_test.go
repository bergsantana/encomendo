package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

// shippingEnv is a local stack with Melhor Envio on, pointing at the dev fake.
func shippingEnv() map[string]string {
	e := minimalEnv()
	e["MELHOR_ENVIO_ENABLED"] = "true"
	e["MELHOR_ENVIO_BASE_URL"] = "http://fakemelhorenvio:8083"
	e["MELHOR_ENVIO_CLIENT_ID"] = "1234"
	e["MELHOR_ENVIO_CLIENT_SECRET"] = "me-client-secret-0001"
	e["MELHOR_ENVIO_REDIRECT_URL"] = "http://admin.localhost:8080" + MelhorEnvioCallbackPath
	e["MELHOR_ENVIO_CONTACT"] = "contato@encomendo.com.br"
	e["SHIPPING_TOKEN_KEYS"] = "k1:" + keyA
	return e
}

func withShipping(kv ...string) map[string]string {
	e := shippingEnv()
	for i := 0; i < len(kv); i += 2 {
		e[kv[i]] = kv[i+1]
	}
	return e
}

func TestLoad_ShippingOffNeedsNothing(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]map[string]string{
		"unset":    minimalEnv(),
		"false":    withEnvOn(minimalEnv(), "MELHOR_ENVIO_ENABLED", "false"),
		"junk off": withEnvOn(minimalEnv(), "MELHOR_ENVIO_BASE_URL", "nonsense", "MELHOR_ENVIO_CONTACT", "x y", "SHIPPING_TOKEN_KEYS", "!"),
	} {
		cfg, err := Load(env(e))
		if err != nil || cfg.Shipping.Enabled || cfg.Shipping.BaseURL != "" || cfg.Shipping.TokenKeys.CurrentID() != "" {
			t.Errorf("%s: Shipping = %+v, %v; want off and no error", name, cfg.Shipping, err)
		}
	}
}

func withEnvOn(e map[string]string, kv ...string) map[string]string {
	for i := 0; i < len(kv); i += 2 {
		e[kv[i]] = kv[i+1]
	}
	return e
}

func TestLoad_ShippingOn(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(shippingEnv()))
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Shipping
	if !s.Enabled || s.BaseURL != "http://fakemelhorenvio:8083" || s.ClientID != "1234" || s.ClientSecret.Value() != "me-client-secret-0001" ||
		s.RedirectURL != "http://admin.localhost:8080/api/v1/shipping/melhor-envio/callback" || s.Contact != "contato@encomendo.com.br" {
		t.Errorf("Shipping = %+v", s)
	}
	if s.TokenKeys.CurrentID() != "k1" || len(s.TokenKeys.Keys()["k1"]) != 32 {
		t.Errorf("keys = %v", s.TokenKeys)
	}
	w, err := LoadWorker(env(workerEnv(shippingEnv())))
	if err != nil || !w.Shipping.Enabled || w.Shipping.ClientID != s.ClientID || w.Shipping.TokenKeys.CurrentID() != "k1" {
		t.Errorf("worker Shipping = %+v, %v", w.Shipping, err)
	}
	// A trailing slash on the admin origin or the base URL is tolerated.
	e := withShipping("ADMIN_ORIGIN", "http://admin.localhost:8080/", "MELHOR_ENVIO_BASE_URL", "http://fakemelhorenvio:8083/")
	if cfg, err := Load(env(e)); err != nil || cfg.Shipping.BaseURL != "http://fakemelhorenvio:8083" {
		t.Errorf("trailing slashes: %+v, %v", cfg.Shipping, err)
	}
}

func TestLoad_ShippingOnRefuses(t *testing.T) {
	t.Parallel()
	prod := func(mutate func(map[string]string)) map[string]string {
		e := productionEnv()
		for k, v := range shippingEnv() {
			if strings.HasPrefix(k, "MELHOR_ENVIO") || strings.HasPrefix(k, "SHIPPING") {
				e[k] = v
			}
		}
		e["MELHOR_ENVIO_BASE_URL"] = "https://sandbox.melhorenvio.com.br"
		e["MELHOR_ENVIO_REDIRECT_URL"] = "https://admin.encomendo.com.br" + MelhorEnvioCallbackPath
		mutate(e)
		return e
	}
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"no base URL":         {withShipping("MELHOR_ENVIO_BASE_URL", ""), "MELHOR_ENVIO_BASE_URL is required"},
		"no client id":        {withShipping("MELHOR_ENVIO_CLIENT_ID", ""), "MELHOR_ENVIO_CLIENT_ID is required"},
		"no client secret":    {withShipping("MELHOR_ENVIO_CLIENT_SECRET", ""), "MELHOR_ENVIO_CLIENT_SECRET is required"},
		"no redirect URL":     {withShipping("MELHOR_ENVIO_REDIRECT_URL", ""), "MELHOR_ENVIO_REDIRECT_URL is required"},
		"no contact":          {withShipping("MELHOR_ENVIO_CONTACT", ""), "MELHOR_ENVIO_CONTACT is required"},
		"no keys":             {withShipping("SHIPPING_TOKEN_KEYS", ""), "SHIPPING_TOKEN_KEYS is required"},
		"not a URL":           {withShipping("MELHOR_ENVIO_BASE_URL", "melhorenvio.com.br"), "MELHOR_ENVIO_BASE_URL must be an http(s) URL"},
		"authorize not a URL": {withShipping("MELHOR_ENVIO_AUTHORIZE_BASE_URL", "localhost:8084"), "MELHOR_ENVIO_AUTHORIZE_BASE_URL must be an http(s) URL"},
		"production authorize over http": {
			prod(func(e map[string]string) { e["MELHOR_ENVIO_AUTHORIZE_BASE_URL"] = "http://melhorenvio.com.br" }), "MELHOR_ENVIO_AUTHORIZE_BASE_URL must be https",
		},
		"a short key":           {withShipping("SHIPPING_TOKEN_KEYS", "k1:c2hvcnQ="), `SHIPPING_TOKEN_KEYS entry "k1"`},
		"a repeated id":         {withShipping("SHIPPING_TOKEN_KEYS", "k1:"+keyA+",k1:"+keyB), "twice"},
		"two keys, no current":  {withShipping("SHIPPING_TOKEN_KEYS", "k1:"+keyA+",k2:"+keyB), "SHIPPING_TOKEN_KEY_ID"},
		"a current that is not": {withShipping("SHIPPING_TOKEN_KEY_ID", "k9"), `"k9"`},
		"the payment key var is not read": {
			withShipping("SHIPPING_TOKEN_KEYS", "", "PAYMENT_ACCOUNT_KEYS", "k1:"+keyA), "SHIPPING_TOKEN_KEYS is required",
		},
		"redirect on the API host":   {withShipping("MELHOR_ENVIO_REDIRECT_URL", "http://api.localhost:8080"+MelhorEnvioCallbackPath), "must be ADMIN_ORIGIN plus"},
		"redirect with another path": {withShipping("MELHOR_ENVIO_REDIRECT_URL", "http://admin.localhost:8080/callback"), "must be ADMIN_ORIGIN plus"},
		"a contact that is no email": {withShipping("MELHOR_ENVIO_CONTACT", "Encomendo"), "MELHOR_ENVIO_CONTACT must be an email"},
		"a contact with a name":      {withShipping("MELHOR_ENVIO_CONTACT", "Ana <ana@encomendo.com.br>"), "MELHOR_ENVIO_CONTACT must be an email"},
		"a contact with a header":    {withShipping("MELHOR_ENVIO_CONTACT", "ana@encomendo.com.br\r\nX-Evil: 1"), "MELHOR_ENVIO_CONTACT must be an email"},
		"production over http": {
			prod(func(e map[string]string) { e["MELHOR_ENVIO_BASE_URL"] = "http://melhorenvio.com.br" }), "must be https outside development",
		},
		"production redirect over http": {
			prod(func(e map[string]string) {
				e["MELHOR_ENVIO_REDIRECT_URL"] = "http://admin.encomendo.com.br" + MelhorEnvioCallbackPath
			}), "MELHOR_ENVIO_REDIRECT_URL must be https",
		},
		"production dev key": {prod(func(e map[string]string) { e["SHIPPING_TOKEN_KEYS"] = DevShippingTokenKey }), "development key"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := Load(env(tt.env))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Load error = %v, want one about %q", err, tt.want)
			}
			// The worker reads the same rules.
			if _, err := LoadWorker(env(workerEnv(tt.env))); err == nil {
				t.Error("LoadWorker accepted it")
			}
		})
	}
}

// The authorize root defaults to the API root, and may be set apart.
func TestLoad_ShippingAuthorizeBaseURL(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(shippingEnv()))
	if err != nil || cfg.Shipping.AuthorizeBaseURL != "http://fakemelhorenvio:8083" {
		t.Errorf("default = %q, %v, want the base URL", cfg.Shipping.AuthorizeBaseURL, err)
	}
	cfg, err = Load(env(withShipping("MELHOR_ENVIO_AUTHORIZE_BASE_URL", "http://localhost:8084/")))
	if err != nil || cfg.Shipping.AuthorizeBaseURL != "http://localhost:8084" || cfg.Shipping.BaseURL != "http://fakemelhorenvio:8083" {
		t.Errorf("set = %+v, %v", cfg.Shipping, err)
	}
}

func TestLoad_ShippingProductionAccepts(t *testing.T) {
	t.Parallel()
	e := productionEnv()
	e["MELHOR_ENVIO_ENABLED"] = "true"
	e["MELHOR_ENVIO_BASE_URL"] = "https://melhorenvio.com.br/"
	e["MELHOR_ENVIO_CLIENT_ID"] = "9876"
	e["MELHOR_ENVIO_CLIENT_SECRET"] = "prod-secret"
	e["MELHOR_ENVIO_REDIRECT_URL"] = "https://admin.encomendo.com.br/api/v1/shipping/melhor-envio/callback"
	e["MELHOR_ENVIO_CONTACT"] = "ti@encomendo.com.br"
	e["SHIPPING_TOKEN_KEYS"] = "2026-12:" + keyA + ",2026-06:" + keyB
	e["SHIPPING_TOKEN_KEY_ID"] = "2026-12"
	cfg, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	s := cfg.Shipping
	if s.BaseURL != "https://melhorenvio.com.br" || s.TokenKeys.CurrentID() != "2026-12" || len(s.TokenKeys.IDs()) != 2 {
		t.Errorf("Shipping = %+v", s)
	}
}

// The two rings never share a development key, and each ring refuses both
// outside development: a key published in the repository seals nothing in
// production.
func TestDevShippingTokenKey_IsOwnAndValid(t *testing.T) {
	t.Parallel()
	if DevShippingTokenKey == DevPaymentAccountKey {
		t.Fatal("the shipping development key is the payment one")
	}
	e := shippingEnv()
	e["SHIPPING_TOKEN_KEYS"] = DevShippingTokenKey
	cfg, err := Load(env(e))
	if err != nil || len(cfg.Shipping.TokenKeys.Keys()["dev"]) != 32 {
		t.Fatalf("the development key does not load: %v", err)
	}
	for _, key := range []string{DevShippingTokenKey, DevPaymentAccountKey} {
		e := productionEnv()
		for k, v := range shippingEnv() {
			if strings.HasPrefix(k, "MELHOR_ENVIO") {
				e[k] = v
			}
		}
		e["MELHOR_ENVIO_BASE_URL"] = "https://sandbox.melhorenvio.com.br"
		e["MELHOR_ENVIO_REDIRECT_URL"] = "https://admin.encomendo.com.br" + MelhorEnvioCallbackPath
		e["SHIPPING_TOKEN_KEYS"] = key
		if _, err := Load(env(e)); err == nil || !strings.Contains(err.Error(), "development key") {
			t.Errorf("production accepted %q: %v", key, err)
		}
	}
}

// No secret reaches a log or an error message, whatever prints the
// configuration.
func TestShipping_SecretsAreNeverPrinted(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(shippingEnv()))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "shipping", cfg.Shipping, "keys", cfg.Shipping.TokenKeys, "secret", cfg.Shipping.ClientSecret)
	slog.New(slog.NewTextHandler(&logs, nil)).Info("config", "shipping", cfg.Shipping)
	printed := fmt.Sprintf("%v %+v %#v %v %+v", cfg, cfg.Shipping, cfg.Shipping, cfg.Shipping.TokenKeys, cfg.Shipping.ClientSecret) + logs.String()
	for _, secret := range []string{"me-client-secret-0001", keyA} {
		if strings.Contains(printed, secret) {
			t.Fatalf("a secret was printed: %s", printed)
		}
	}
	if !strings.Contains(printed, "[redacted]") || !strings.Contains(printed, "k1") {
		t.Errorf("want the redaction mark and the key id in %s", printed)
	}
	bad := withShipping("SHIPPING_TOKEN_KEYS", "k1:"+keyA[:20])
	if _, err := Load(env(bad)); err == nil || strings.Contains(err.Error(), keyA[:20]) {
		t.Errorf("error %v shows the key", err)
	}
}
