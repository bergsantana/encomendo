package config

import (
	"strings"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
)

// billingEnv is a local stack with billing on against the dev fake, with
// online payments off: billing needs Asaas's URL and key on its own.
func billingEnv() map[string]string {
	e := minimalEnv()
	e["BILLING_ENABLED"] = "true"
	e["ASAAS_BASE_URL"] = "http://fakeasaas:8084/v3/"
	e["ASAAS_API_KEY"] = "parent-key"
	e["ASAAS_WEBHOOK_BASE_URL"] = "http://api:8080"
	e["ASAAS_BILLING_WEBHOOK_EMAIL"] = "ops@encomendo.test"
	e["BILLING_LIVE_SINCE"] = "2027-02-01"
	return e
}

// billingProd is a production environment with billing on and every value
// valid.
func billingProd(mutate func(map[string]string)) map[string]string {
	e := productionEnv()
	for k, v := range billingEnv() {
		if k == "BILLING_ENABLED" || strings.HasPrefix(k, "ASAAS_") || strings.HasPrefix(k, "BILLING_") {
			e[k] = v
		}
	}
	e["ASAAS_BASE_URL"], e["ASAAS_WEBHOOK_BASE_URL"] = "https://api.asaas.com/v3", "https://api.encomendo.com.br"
	e["ASAAS_BILLING_WEBHOOK_TOKEN"] = strings.Repeat("p", appbilling.MinWebhookToken)
	mutate(e)
	return e
}

func TestLoad_BillingOffNeedsNothing(t *testing.T) {
	t.Parallel()
	for name, e := range map[string]map[string]string{
		"unset":    minimalEnv(),
		"false":    withEnvOn(minimalEnv(), "BILLING_ENABLED", "false"),
		"junk off": withEnvOn(minimalEnv(), "BILLING_LIVE_SINCE", "soon", "ASAAS_BILLING_WEBHOOK_TOKEN", "x"),
	} {
		cfg, err := Load(env(e))
		if err != nil || cfg.Billing.Enabled || cfg.Billing.APIKey.Value() != "" {
			t.Errorf("%s: Billing = %+v, %v; want off and no error", name, cfg.Billing, err)
		}
	}
}

// On, billing reads Asaas's URL and key even with ASAAS_ENABLED off, the
// webhook's token (the development one when unset locally), its e-mail and
// URL, the day it went live and the card rates.
func TestLoad_BillingOn(t *testing.T) {
	t.Parallel()
	cfg, err := Load(env(billingEnv()))
	if err != nil {
		t.Fatal(err)
	}
	b := cfg.Billing
	if !b.Enabled || cfg.Payments.Enabled || b.BaseURL != "http://fakeasaas:8084/v3" || b.APIKey.Value() != "parent-key" ||
		b.WebhookToken.Value() != DevBillingWebhookToken || b.WebhookEmail != "ops@encomendo.test" ||
		b.WebhookURL() != "http://api:8080/api/v1/webhooks/asaas-billing" ||
		!b.LiveSince.Equal(time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)) || b.CardRates != DefaultCardRates {
		t.Errorf("billing = %+v", b)
	}
	if strings.Contains(b.APIKey.String(), "parent-key") || strings.Contains(b.WebhookToken.String(), "dev") {
		t.Error("a secret prints itself")
	}
	cfg, err = Load(env(withEnvOn(billingEnv(), "ASAAS_CARD_RATES", "1=2.50,2-6=3.00,7-12=3.50,fixed=0.40")))
	if err != nil || cfg.Billing.CardRates.OneBP != 250 {
		t.Errorf("card rates = %+v, %v", cfg.Billing.CardRates, err)
	}
	if _, err := Load(env(billingProd(func(map[string]string) {}))); err != nil {
		t.Errorf("a valid production setup: %v", err)
	}
	w, err := LoadWorker(env(workerEnv(withEnvOn(billingEnv(), "ADMIN_ORIGIN", "http://admin.localhost:8080"))))
	if err != nil || !w.Billing.Enabled || w.Billing.WebhookToken.Value() != DevBillingWebhookToken {
		t.Errorf("worker billing = %+v, %v", w.Billing, err)
	}
}

func TestLoad_BillingRefusals(t *testing.T) {
	t.Parallel()
	without := func(key string) map[string]string {
		e := billingEnv()
		delete(e, key)
		return e
	}
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"no base URL":       {without("ASAAS_BASE_URL"), "ASAAS_BASE_URL"},
		"no key":            {without("ASAAS_API_KEY"), "ASAAS_API_KEY"},
		"no webhook base":   {without("ASAAS_WEBHOOK_BASE_URL"), "ASAAS_WEBHOOK_BASE_URL"},
		"no live date":      {without("BILLING_LIVE_SINCE"), "BILLING_LIVE_SINCE"},
		"a bad live date":   {withEnvOn(billingEnv(), "BILLING_LIVE_SINCE", "01/02/2027"), "YYYY-MM-DD"},
		"no webhook e-mail": {without("ASAAS_BILLING_WEBHOOK_EMAIL"), "ASAAS_BILLING_WEBHOOK_EMAIL"},
		"a bad e-mail":      {withEnvOn(billingEnv(), "ASAAS_BILLING_WEBHOOK_EMAIL", "ops"), "an e-mail address"},
		"a short token":     {withEnvOn(billingEnv(), "ASAAS_BILLING_WEBHOOK_TOKEN", "short"), "at least 32 characters"},
		"bad card rates":    {withEnvOn(billingEnv(), "ASAAS_CARD_RATES", "1=3"), "ASAAS_CARD_RATES"},
		"production without a token": {
			billingProd(func(e map[string]string) { delete(e, "ASAAS_BILLING_WEBHOOK_TOKEN") }), "ASAAS_BILLING_WEBHOOK_TOKEN must be set",
		},
		"production with the dev token": {
			billingProd(func(e map[string]string) { e["ASAAS_BILLING_WEBHOOK_TOKEN"] = DevBillingWebhookToken }), "development value",
		},
		"production over http": {
			billingProd(func(e map[string]string) { e["ASAAS_BASE_URL"] = "http://api.asaas.com/v3" }), "must be https outside development",
		},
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
