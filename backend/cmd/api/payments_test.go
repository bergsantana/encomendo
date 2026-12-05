package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// TestBuildWebhookIf_OnlyWithAsaasOn: with ASAAS_ENABLED off no webhook is
// built, so its route is not registered; on, it is.
func TestBuildWebhookIf_OnlyWithAsaasOn(t *testing.T) {
	t.Parallel()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	svc := services{limiter: nopLimiter{}, pseudonyms: p}
	log := slog.New(slog.DiscardHandler)
	h, err := buildWebhookIf(config.Config{}, log, &postgres.DB{}, svc)
	if err != nil || h != nil {
		t.Errorf("off: %v, %v; want no handler", h, err)
	}
	h, err = buildWebhookIf(config.Config{Payments: config.Payments{Enabled: true}}, log, &postgres.DB{}, svc)
	if err != nil || h == nil {
		t.Errorf("on: %v, %v; want the handler", h, err)
	}
}

// nopLimiter allows every count.
type nopLimiter struct{}

func (nopLimiter) Allow(context.Context, string, int, time.Duration) (bool, time.Duration) {
	return true, 0
}

// TestAnticipationRates_TheConfiguredTable: ASAAS_ANTICIPATION_RATES
// becomes the domain's table, and one the domain refuses stops the API at
// start.
func TestAnticipationRates_TheConfiguredTable(t *testing.T) {
	t.Parallel()
	r, err := anticipationRates(config.DefaultAnticipationRates)
	if err != nil || r.OneBP() != 200 || r.InstallmentBP() != 249 || r.Source() != charge.AnticipationFromTable {
		t.Fatalf("rates = %+v, %v", r, err)
	}
	if _, err := anticipationRates(config.AnticipationRates{OneBP: 200, InstallmentBP: 401}); err == nil {
		t.Error("a rate above 4%% ao mês was accepted")
	}
}
