package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// With BILLING_ENABLED off every gated context asks inproc.BillingOff (ADR
// 0049 C16) and the System, with no Asaas, only makes the new stores'
// subscription rows (C26); the loop does not run. On, the plan is
// app/billing's and the store page's store_plan(), and the System the
// billing loop runs is built; a setting the domain refuses stops the start.
func TestBuildBilling(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	off := workerPorts{tx: &postgres.TxManager{}, clock: system.NewClock(), ids: system.NewIDs()}
	side, err := buildBilling(config.Billing{}, off, log)
	if err != nil || side.system == nil || side.enabled {
		t.Fatalf("off: %+v, %v; want a System for the new stores, billing off", side, err)
	}
	if _, off := side.plan.(inproc.BillingOff); !off {
		t.Errorf("off: plan = %T, want inproc.BillingOff", side.plan)
	}

	env := map[string]string{
		"DATABASE_URL": "postgres://encomendo_app@localhost/encomendo", "PLATFORM_DATABASE_URL": "postgres://encomendo_platform@localhost/encomendo",
		"REDIS_URL": "redis://localhost:6379/0", "ADMIN_ORIGIN": "http://admin.localhost:8080", "SMTP_FROM": "noreply@encomendo.test", "SMTP_ADDR": "mailpit:1025",
		"PERSONAL_DATA_KEYS": config.DevPersonalDataKey,
		"BILLING_ENABLED":    "true", "ASAAS_BASE_URL": "http://fakeasaas:8084/v3", "ASAAS_API_KEY": "parent-key",
		"ASAAS_WEBHOOK_BASE_URL": "http://api:8080", "ASAAS_BILLING_WEBHOOK_EMAIL": "ops@encomendo.test", "BILLING_LIVE_SINCE": "2027-02-01",
	}
	cfg, err := config.LoadWorker(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	// No connection is opened while wiring.
	ports := workerPorts{tx: &postgres.TxManager{}, clock: system.NewClock(), ids: system.NewIDs()}
	side, err = buildBilling(cfg.Billing, ports, log)
	if err != nil || side.system == nil || !side.enabled {
		t.Fatalf("on: %+v, %v", side, err)
	}
	if _, wired := side.plan.(billingPlans); !wired {
		t.Errorf("on: plan = %T, want app/billing and store_plan()", side.plan)
	}
	bad := cfg.Billing
	bad.LiveSince = time.Date(1999, 12, 31, 0, 0, 0, 0, time.UTC)
	if _, err := buildBilling(bad, ports, log); err == nil {
		t.Error("a live date the domain refuses was accepted")
	}
}
