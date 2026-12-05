package config

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

const (
	keyA = "PG9uZS0zMi1ieXRlcy1sb25nLWtleS1mb3ItdGVzdHM=" // 32 bytes
	keyB = "PHR3by0zMi1ieXRlcy1sb25nLWtleS1mb3ItdGVzdHM="
)

// paymentsEnv is a local stack with Asaas on, pointing at the dev fake.
func paymentsEnv() map[string]string {
	e := minimalEnv()
	e["ASAAS_ENABLED"] = "true"
	e["ASAAS_BASE_URL"] = "http://fakeasaas:8082/v3"
	e["ASAAS_API_KEY"] = "$aact_hmlg_parent-secret-0001"
	e["ASAAS_WALLET_ID"] = "7f1e1a62-8c3a-4a56-9c10-0a1b2c3d4e5f"
	e["ASAAS_WEBHOOK_BASE_URL"] = "http://api:8080"
	e["PAYMENT_ACCOUNT_KEYS"] = "k1:" + keyA
	return e
}

func TestLoad_PaymentsOffNeedsNothing(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]map[string]string{
		"unset": minimalEnv(),
		"false": func() map[string]string { e := minimalEnv(); e["ASAAS_ENABLED"] = "false"; return e }(),
		"junk off": func() map[string]string {
			e := minimalEnv()
			e["ASAAS_BASE_URL"] = "nonsense"
			e["ASAAS_CARD_RATES"] = "x"
			return e
		}(),
	} {
		cfg, err := Load(env(e))
		if err != nil || cfg.Payments.Enabled || cfg.Payments.BaseURL != "" {
			t.Errorf("%s: Payments = %+v, %v; want off and no error", name, cfg.Payments, err)
		}
	}
}

func TestLoad_PaymentsOn(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(paymentsEnv()))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Payments
	if !p.Enabled || p.BaseURL != "http://fakeasaas:8082/v3" || p.APIKey.Value() != "$aact_hmlg_parent-secret-0001" ||
		p.WalletID == "" || p.WebhookBaseURL != "http://api:8080" || p.CardRates != DefaultCardRates ||
		p.AnticipationRates != (AnticipationRates{OneBP: 200, InstallmentBP: 249}) {
		t.Errorf("Payments = %+v", p)
	}
	if p.AccountKeys.CurrentID() != "k1" || len(p.AccountKeys.Keys()["k1"]) != 32 {
		t.Errorf("keys = %v", p.AccountKeys)
	}
	w, err := LoadWorker(env(workerEnv(paymentsEnv())))
	if err != nil || !w.Payments.Enabled || w.Payments.WalletID != p.WalletID {
		t.Errorf("worker Payments = %+v, %v", w.Payments, err)
	}
}

func workerEnv(e map[string]string) map[string]string {
	e["PLATFORM_DATABASE_URL"] = "postgres://encomendo_platform@localhost:5432/encomendo"
	return e
}

func TestLoad_PaymentsOnRefuses(t *testing.T) {
	t.Parallel()
	prod := func(mutate func(map[string]string)) map[string]string {
		e := productionEnv()
		for k, v := range paymentsEnv() {
			if strings.HasPrefix(k, "ASAAS") || strings.HasPrefix(k, "PAYMENT") {
				e[k] = v
			}
		}
		e["ASAAS_BASE_URL"] = "https://api.asaas.com/v3"
		e["ASAAS_WEBHOOK_BASE_URL"] = "https://api.encomendo.com.br"
		mutate(e)
		return e
	}
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"no base URL":             {withEnv("ASAAS_BASE_URL", ""), "ASAAS_BASE_URL is required"},
		"no API key":              {withEnv("ASAAS_API_KEY", ""), "ASAAS_API_KEY is required"},
		"no wallet":               {withEnv("ASAAS_WALLET_ID", ""), "ASAAS_WALLET_ID is required"},
		"no webhook base":         {withEnv("ASAAS_WEBHOOK_BASE_URL", ""), "ASAAS_WEBHOOK_BASE_URL is required"},
		"no keys":                 {withEnv("PAYMENT_ACCOUNT_KEYS", ""), "PAYMENT_ACCOUNT_KEYS is required"},
		"a short key":             {withEnv("PAYMENT_ACCOUNT_KEYS", "k1:"+base64.StdEncoding.EncodeToString([]byte("short"))), `entry "k1"`},
		"no id":                   {withEnv("PAYMENT_ACCOUNT_KEYS", keyA), "id:base64"},
		"a bad id":                {withEnv("PAYMENT_ACCOUNT_KEYS", "k 1:"+keyA), "id:base64"},
		"a repeated id":           {withEnv("PAYMENT_ACCOUNT_KEYS", "k1:"+keyA+",k1:"+keyB), "twice"},
		"two keys, no current":    {withEnv("PAYMENT_ACCOUNT_KEYS", "k1:"+keyA+",k2:"+keyB), "PAYMENT_ACCOUNT_KEY_ID"},
		"a current that is not":   {withEnvs("PAYMENT_ACCOUNT_KEYS", "k1:"+keyA, "PAYMENT_ACCOUNT_KEY_ID", "k9"), `"k9"`},
		"not a URL":               {withEnv("ASAAS_BASE_URL", "api.asaas.com"), "ASAAS_BASE_URL must be an http(s) URL"},
		"a card table, partial":   {withEnv("ASAAS_CARD_RATES", "1=2.99"), "ASAAS_CARD_RATES"},
		"anticipation above 4%":   {withEnv("ASAAS_ANTICIPATION_RATES", "200,450"), "ASAAS_ANTICIPATION_RATES"},
		"anticipation in percent": {withEnv("ASAAS_ANTICIPATION_RATES", "2.00,2.49"), "ASAAS_ANTICIPATION_RATES"},
		"production over http":    {prod(func(e map[string]string) { e["ASAAS_BASE_URL"] = "http://api.asaas.com/v3" }), "must be https outside development"},
		"production webhook http": {prod(func(e map[string]string) { e["ASAAS_WEBHOOK_BASE_URL"] = "http://api.encomendo.com.br" }), "ASAAS_WEBHOOK_BASE_URL must be https"},
		"production dev key":      {prod(func(e map[string]string) { e["PAYMENT_ACCOUNT_KEYS"] = DevPaymentAccountKey }), "development key"},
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

func TestLoad_PaymentsProductionAccepts(t *testing.T) {
	t.Parallel()
	e := productionEnv()
	e["ASAAS_ENABLED"] = "true"
	e["ASAAS_BASE_URL"] = "https://api-sandbox.asaas.com/v3/"
	e["ASAAS_API_KEY"] = "$aact_prod_x"
	e["ASAAS_WALLET_ID"] = "wallet"
	e["ASAAS_WEBHOOK_BASE_URL"] = "https://api.encomendo.com.br/"
	e["PAYMENT_ACCOUNT_KEYS"] = "2026-12:" + keyA + ",2026-06:" + keyB
	e["PAYMENT_ACCOUNT_KEY_ID"] = "2026-12"
	e["ASAAS_CARD_RATES"] = "1=2.89,2-6=3.29,7-12=3.99,fixed=0.29"
	e["ASAAS_ANTICIPATION_RATES"] = " 180 , 230 "
	cfg, err := Load(env(e))
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Payments
	if p.BaseURL != "https://api-sandbox.asaas.com/v3" || p.WebhookBaseURL != "https://api.encomendo.com.br" ||
		p.AccountKeys.CurrentID() != "2026-12" || len(p.AccountKeys.IDs()) != 2 ||
		p.CardRates != (CardRates{FixedCents: 29, OneBP: 289, UpToSixBP: 329, UpToTwelveBP: 399}) ||
		p.AnticipationRates != (AnticipationRates{OneBP: 180, InstallmentBP: 230}) {
		t.Errorf("Payments = %+v", p)
	}
}

func TestParseAnticipationRates(t *testing.T) {
	t.Parallel()
	if got, err := ParseAnticipationRates("200,249"); err != nil || got != DefaultAnticipationRates {
		t.Errorf("ParseAnticipationRates(200,249) = %+v, %v", got, err)
	}
	if got, err := ParseAnticipationRates("1,400"); err != nil || got != (AnticipationRates{OneBP: 1, InstallmentBP: 400}) {
		t.Errorf("ParseAnticipationRates(1,400) = %+v, %v", got, err)
	}
	for _, spec := range []string{"", "200", "200,", ",249", "0,249", "200,401", "-1,249", "2.00,2.49", "200,249,300", "a,b"} {
		if got, err := ParseAnticipationRates(spec); err == nil {
			t.Errorf("ParseAnticipationRates(%q) = %+v, want an error", spec, got)
		}
	}
}

func withEnv(k, v string) map[string]string { e := paymentsEnv(); e[k] = v; return e }

func withEnvs(kv ...string) map[string]string {
	e := paymentsEnv()
	for i := 0; i < len(kv); i += 2 {
		e[kv[i]] = kv[i+1]
	}
	return e
}

func TestParseCardRates(t *testing.T) {
	t.Parallel()
	good := []struct {
		spec string
		want CardRates
	}{
		{"1=2.99,2-6=3.49,7-12=3.99,fixed=0.49", DefaultCardRates},
		{" 7-12=4 , 1=3 ,fixed=1,2-6=3.5", CardRates{FixedCents: 100, OneBP: 300, UpToSixBP: 350, UpToTwelveBP: 400}},
		{"1=2.99,2-6=2.99,7-12=2.99,fixed=0", CardRates{FixedCents: 0, OneBP: 299, UpToSixBP: 299, UpToTwelveBP: 299}},
	}
	for _, tt := range good {
		if got, err := ParseCardRates(tt.spec); err != nil || got != tt.want {
			t.Errorf("ParseCardRates(%q) = %+v, %v; want %+v", tt.spec, got, err, tt.want)
		}
	}
	for _, spec := range []string{
		"", "1=2.99", "1=2.99,2-6=3.49,7-12=3.99", "1=2.99,2-6=3.49,7-12=3.99,fixed=0.49,extra=1",
		"1=2,99,2-6=3.49,7-12=3.99,fixed=0.49", "1=2.999,2-6=3.49,7-12=3.99,fixed=0.49", "1=-1,2-6=3.49,7-12=3.99,fixed=0.49",
		"1=0,2-6=3.49,7-12=3.99,fixed=0.49", "1=100,2-6=3.49,7-12=3.99,fixed=0.49", "1=4,2-6=3,7-12=5,fixed=0.49",
		"1=2.99,1=2.99,2-6=3.49,fixed=0.49", "1=a,2-6=3.49,7-12=3.99,fixed=0.49", "1=2.99,2-6=3.49,7-12=3.99,fixed=",
	} {
		if got, err := ParseCardRates(spec); err == nil {
			t.Errorf("ParseCardRates(%q) = %+v, want an error", spec, got)
		}
	}
}

func FuzzParseCardRates(f *testing.F) {
	f.Add("1=2.99,2-6=3.49,7-12=3.99,fixed=0.49")
	f.Add("1=,=,")
	f.Fuzz(func(t *testing.T, spec string) {
		r, err := ParseCardRates(spec)
		if err == nil && (r.OneBP <= 0 || r.UpToSixBP < r.OneBP || r.UpToTwelveBP < r.UpToSixBP || r.FixedCents < 0) {
			t.Fatalf("ParseCardRates(%q) accepted %+v", spec, r)
		}
	})
}

// No secret reaches a log or an error message, whatever prints the
// configuration.
func TestPayments_SecretsAreNeverPrinted(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(paymentsEnv()))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "payments", cfg.Payments, "keys", cfg.Payments.AccountKeys, "api_key", cfg.Payments.APIKey)
	slog.New(slog.NewTextHandler(&logs, nil)).Info("config", "payments", cfg.Payments)
	printed := fmt.Sprintf("%v %+v %#v %v %+v %#v", cfg, cfg.Payments, cfg.Payments, cfg.Payments.AccountKeys, cfg.Payments.APIKey, cfg.Payments.APIKey) + logs.String()
	for _, secret := range []string{"parent-secret-0001", keyA} {
		if strings.Contains(printed, secret) {
			t.Fatalf("a secret was printed: %s", printed)
		}
	}
	if !strings.Contains(printed, "[redacted]") || !strings.Contains(printed, "k1") {
		t.Errorf("want the redaction mark and the key id in %s", printed)
	}
	// A bad key's error names its id and never the key.
	bad := withEnv("PAYMENT_ACCOUNT_KEYS", "k1:"+keyA[:20])
	if _, err := Load(env(bad)); err == nil || strings.Contains(err.Error(), keyA[:20]) {
		t.Errorf("error %v shows the key", err)
	}
}

func TestDevPaymentAccountKey_IsAValidKey(t *testing.T) {
	t.Parallel()
	e := paymentsEnv()
	e["PAYMENT_ACCOUNT_KEYS"] = DevPaymentAccountKey
	cfg, err := Load(env(e))
	if err != nil || len(cfg.Payments.AccountKeys.Keys()["dev"]) != 32 {
		t.Fatalf("the development key does not load: %v", err)
	}
}
