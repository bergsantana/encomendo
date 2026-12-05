package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// With BILLING_ENABLED off nothing of billing is built: the routes answer
// 404 and every context asks inproc.BillingOff, which includes every
// feature (ADR 0049 C16). On, the contexts ask app/billing and the store
// page store_plan(), and the Dono's handlers and the webhook are built.
func TestBuildBilling(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	svc, plan, err := buildBilling(config.Billing{}, log, basePorts{})
	if err != nil || svc != nil {
		t.Fatalf("off: %v, %v; want nothing", svc, err)
	}
	if _, off := plan.(inproc.BillingOff); !off {
		t.Errorf("off: plan = %T, want inproc.BillingOff", plan)
	}
	if h, err := buildBillingHandlerIf(log, nil); h != nil || err != nil {
		t.Errorf("handlers off: %v, %v", h, err)
	}
	if h, err := buildBillingWebhookIf(config.Config{}, log, nil, services{}); h != nil || err != nil {
		t.Errorf("webhook off: %v, %v", h, err)
	}

	clock := sharedfake.NewClock(time.Now())
	base := basePorts{tx: sharedfake.NewTxManager(), clock: clock, ids: sharedfake.NewIDs(clock)}
	on := config.Billing{
		Enabled: true, BaseURL: "http://fakeasaas:8084/v3", WebhookBaseURL: "http://api:8080", WebhookEmail: "ops@encomendo.test",
		LiveSince: time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC), CardRates: config.DefaultCardRates,
	}
	if _, _, err := buildBilling(on, log, base); err == nil {
		t.Error("billing without the parent key was built")
	}
	on.APIKey = configSecret(t, "ASAAS_API_KEY", "parent-key")
	svc, plan, err = buildBilling(on, log, base)
	if err != nil || svc == nil {
		t.Fatalf("on: %v, %v", svc, err)
	}
	if _, wired := plan.(billingPlans); !wired {
		t.Errorf("on: plan = %T, want app/billing and store_plan()", plan)
	}
	if h, err := buildBillingHandlerIf(log, svc); h == nil || err != nil {
		t.Errorf("handlers on: %v, %v", h, err)
	}
	bad := on
	bad.LiveSince = time.Date(1999, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, _, err := buildBilling(bad, log, base); err == nil {
		t.Error("a live date the domain refuses was accepted")
	}
}

// configSecret reads a secret the way the configuration does.
func configSecret(t *testing.T, key, value string) config.Secret {
	t.Helper()
	env := map[string]string{
		"DATABASE_URL": "postgres://x@localhost/x", "REDIS_URL": "redis://localhost:6379/0", "BILLING_ENABLED": "true",
		"ASAAS_BASE_URL": "http://fakeasaas:8084/v3", key: value, "ASAAS_WEBHOOK_BASE_URL": "http://api:8080",
		"ASAAS_BILLING_WEBHOOK_EMAIL": "ops@encomendo.test", "BILLING_LIVE_SINCE": "2027-02-01",
	}
	cfg, _ := config.Load(func(k string) string { return env[k] }) // other settings this test leaves out fail; the billing ones are read
	return cfg.Billing.APIKey
}
