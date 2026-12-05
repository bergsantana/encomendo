package main

import (
	"log/slog"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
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
	svc, err := buildAds(config.Config{}, log, basePorts{}, wiring{}, adsContexts{})
	if err != nil || svc != nil {
		t.Errorf("off: %v, %v; want nothing", svc, err)
	}
	bad := config.Config{Meta: config.Meta{Enabled: true, GraphBaseURL: "nonsense"}}
	if _, err := buildAds(bad, log, basePorts{}, wiring{}, adsContexts{}); err == nil {
		t.Error("a bad Graph URL was accepted")
	}
	ads, cb, err := buildAdsHandlersIf(config.Config{}, log, nil)
	if err != nil || ads != nil || cb != nil {
		t.Errorf("handlers off: %v %v %v", ads, cb, err)
	}
	clock := sharedfake.NewClock(time.Now())
	meta := fake.NewConnector()
	on, err := appads.NewService(appads.Deps{
		Connector: meta, Publisher: meta, Reporter: meta, Locator: meta, Leads: meta,
		Plan: inproc.BillingOff{}, Vault: fake.Vault{}, Connections: fake.NewConnections(), Settings: fake.NewSettings(), OAuth: fake.NewOAuthStates(clock),
		Access: fake.NewAccess(), Ads: fake.NewAds(), Catalog: fake.NewCatalog(), Store: fake.NewStore(), Photos: fake.NewPhotos(),
		Names: fake.Names{}, Idempotency: sharedfake.NewIdempotency(clock), Cache: sharedfake.NewCache(clock),
		Secrets: sharedfake.NewSecrets(), IDs: sharedfake.NewIDs(clock), Tx: sharedfake.NewTxManager(), Clock: clock,
		StoreTemplate: "https://{slug}.encomendo.test",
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
