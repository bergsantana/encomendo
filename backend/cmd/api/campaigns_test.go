package main

import (
	"log/slog"
	"testing"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// With META_ENABLED off nothing of the campaigns context is built, and the
// other contexts get no port; with it on but no META_WHATSAPP_CONFIG_ID the
// routes stay off (ADR 0043, phase 5).
func TestBuildCampaigns_OnlyWithMetaOn(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	svc, err := buildCampaigns(config.Config{}, log, basePorts{}, wiring{}, campaignsContexts{})
	if err != nil || svc != nil {
		t.Errorf("off: %v, %v; want nothing", svc, err)
	}
	if leadsNews(nil) != nil || orderNews(nil) != nil || pageNews(nil) != nil {
		t.Error("a port to a campaigns context that is not built")
	}
	bad := config.Config{Meta: config.Meta{Enabled: true, GraphBaseURL: "nonsense"}}
	if _, err := buildCampaigns(bad, log, basePorts{}, wiring{}, campaignsContexts{}); err == nil {
		t.Error("a bad Graph URL was accepted")
	}
	on := &appcampaigns.Service{}
	if h, err := buildCampaignsHandlerIf(config.Config{Meta: config.Meta{Enabled: true}}, log, on); err != nil || h != nil {
		t.Errorf("no META_WHATSAPP_CONFIG_ID: %v, %v; want no handler", h, err)
	}
	served := config.Config{Meta: config.Meta{Enabled: true, WhatsAppConfigID: "3000000001"}}
	if h, err := buildCampaignsHandlerIf(served, log, on); err != nil || h == nil {
		t.Errorf("served: %v, %v", h, err)
	}
	if leadsNews(on) == nil || orderNews(on) == nil || pageNews(on) == nil {
		t.Error("a built campaigns context gave no port")
	}
	if _, err := campaignsConfig(config.Config{Meta: config.Meta{WhatsAppRateCents: 32}}); err != nil {
		t.Errorf("the rate: %v", err)
	}
}
