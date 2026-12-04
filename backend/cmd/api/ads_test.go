package main

import (
	"log/slog"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// With META_ENABLED off nothing of the ads context is built, so every ads
// route answers 404; a bad Meta setting fails the start.
func TestBuildAds_OnlyWithMetaOn(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	svc, err := buildAds(config.Meta{}, log, basePorts{}, wiring{}, nil)
	if err != nil || svc != nil {
		t.Errorf("off: %v, %v; want nothing", svc, err)
	}
	if _, err := buildAds(config.Meta{Enabled: true, GraphBaseURL: "nonsense"}, log, basePorts{}, wiring{}, nil); err == nil {
		t.Error("a bad Graph URL was accepted")
	}
	ads, cb, err := buildAdsHandlersIf(config.Config{}, log, nil)
	if err != nil || ads != nil || cb != nil {
		t.Errorf("handlers off: %v %v %v", ads, cb, err)
	}
	clock := sharedfake.NewClock(time.Now())
	on, err := appads.NewService(appads.Deps{
		Connector: fake.NewConnector(), Vault: fake.Vault{}, Connections: fake.NewConnections(), OAuth: fake.NewOAuthStates(clock),
		Access: fake.NewAccess(), Secrets: sharedfake.NewSecrets(), Tx: sharedfake.NewTxManager(), Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Origins: config.Origins{Admin: "http://admin.localhost:8080"}}
	ads, cb, err = buildAdsHandlersIf(cfg, log, on)
	if err != nil || ads == nil || cb == nil {
		t.Errorf("handlers on: %v %v %v", ads, cb, err)
	}
}
