package meta_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestRequests_Golden writes the four bodies of each kind and compares them
// with the files in testdata/, which are the ADR's table made concrete.
func TestRequests_Golden(t *testing.T) {
	t.Parallel()
	kinds := []ads.Kind{ads.KindTraffic, ads.KindWhatsApp, ads.KindLeadForm}
	for _, kind := range kinds {
		t.Run(kind.String(), func(t *testing.T) {
			t.Parallel()
			a := newAd(t, kind, nil, true)
			in := input(a)
			campaign, err := meta.NewCampaignRequest(in)
			if err != nil {
				t.Fatal(err)
			}
			adSet, err := meta.NewAdSetRequest(in)
			if err != nil {
				t.Fatal(err)
			}
			creative, err := meta.NewCreativeRequest(in)
			if err != nil {
				t.Fatal(err)
			}
			ad, err := meta.NewAdRequest(in)
			if err != nil {
				t.Fatal(err)
			}
			golden(t, kind.String()+"_campaign.json", campaign)
			golden(t, kind.String()+"_adset.json", adSet)
			golden(t, kind.String()+"_creative.json", creative)
			golden(t, kind.String()+"_ad.json", ad)
		})
	}
}

func TestAdSetRequest_CircleAndOpenEnd(t *testing.T) {
	t.Parallel()
	a := newAd(t, ads.KindTraffic, &ads.Point{Lat: -22.9056, Lng: -47.0608}, false)
	req, err := meta.NewAdSetRequest(input(a))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "traffic_adset_circle_open_end.json", req)
}

// TestRequests_EveryKindIsSafe checks what ADR 0043 asks of every create,
// whatever the kind: PAUSED, no special ad categories, the automatic
// expansions off.
func TestRequests_EveryKindIsSafe(t *testing.T) {
	t.Parallel()
	for _, kind := range []ads.Kind{ads.KindTraffic, ads.KindWhatsApp, ads.KindLeadForm} {
		t.Run(kind.String(), func(t *testing.T) {
			t.Parallel()
			in := input(newAd(t, kind, nil, true))
			campaign, _ := meta.NewCampaignRequest(in)
			adSet, _ := meta.NewAdSetRequest(in)
			creative, _ := meta.NewCreativeRequest(in)
			ad, _ := meta.NewAdRequest(in)
			if campaign.Status != "PAUSED" || adSet.Status != "PAUSED" || ad.Status != "PAUSED" {
				t.Errorf("statuses = %s, %s, %s; want PAUSED", campaign.Status, adSet.Status, ad.Status)
			}
			raw, err := json.Marshal(campaign)
			if err != nil || !strings.Contains(string(raw), `"special_ad_categories":[]`) {
				t.Errorf("campaign = %s, %v; want special_ad_categories as an empty list", raw, err)
			}
			if adSet.Targeting.TargetingAutomation.IndividualSetting.Device != 0 {
				t.Error("device automation is on")
			}
			rawSet, _ := json.Marshal(adSet)
			if !strings.Contains(string(rawSet), `"device":0`) {
				t.Errorf("ad set = %s; device:0 must be written, not omitted", rawSet)
			}
			if got := creative.DegreesOfFreedomSpec.CreativeFeaturesSpec.ProductExtensions.EnrollStatus; got != "OPT_OUT" {
				t.Errorf("product extensions = %q, want OPT_OUT", got)
			}
			if adSet.DailyBudget != 2500 {
				t.Errorf("daily_budget = %d, want 2500 centavos", adSet.DailyBudget)
			}
		})
	}
}

func TestRequests_MissingFacts(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		kind  ads.Kind
		mod   func(*appads.CreateInput)
		build func(appads.CreateInput) error
		fact  string
	}{
		{"ad set without a campaign", ads.KindTraffic, func(in *appads.CreateInput) { in.Parents.CampaignID = "" }, adSet, "campaign id"},
		{"ad set without a time zone", ads.KindTraffic, func(in *appads.CreateInput) { in.Facts.Location = nil }, adSet, "time zone"},
		{"whatsapp ad set without a page", ads.KindWhatsApp, func(in *appads.CreateInput) { in.Facts.PageID = "" }, adSet, "page id"},
		{"lead form ad set without a page", ads.KindLeadForm, func(in *appads.CreateInput) { in.Facts.PageID = "" }, adSet, "page id"},
		{"creative without a page", ads.KindTraffic, func(in *appads.CreateInput) { in.Facts.PageID = "" }, creative, "page id"},
		{"creative without a photo", ads.KindTraffic, func(in *appads.CreateInput) { in.Facts.ImageHash = "" }, creative, "image hash"},
		{"traffic creative without a link", ads.KindTraffic, func(in *appads.CreateInput) { in.Facts.LinkURL = "" }, creative, "link url"},
		{"whatsapp creative without a welcome", ads.KindWhatsApp, func(in *appads.CreateInput) { in.Facts.WelcomeText = "" }, creative, "welcome text"},
		{"lead creative without a form", ads.KindLeadForm, func(in *appads.CreateInput) { in.Facts.LeadFormID = "" }, creative, "lead form id"},
		{"ad without an ad set", ads.KindTraffic, func(in *appads.CreateInput) { in.Parents.AdSetID = "" }, adBody, "ad set id"},
		{"ad without a creative", ads.KindTraffic, func(in *appads.CreateInput) { in.Parents.CreativeID = "" }, adBody, "creative id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.build(input(newAd(t, tt.kind, nil, true), tt.mod))
			if !errors.Is(err, meta.ErrMissingFact) || !errors.Is(err, shared.ErrInvalid) || !strings.Contains(err.Error(), tt.fact) {
				t.Errorf("error = %v, want ErrMissingFact naming %q", err, tt.fact)
			}
		})
	}
}

func adSet(in appads.CreateInput) error    { _, err := meta.NewAdSetRequest(in); return err }
func creative(in appads.CreateInput) error { _, err := meta.NewCreativeRequest(in); return err }
func adBody(in appads.CreateInput) error   { _, err := meta.NewAdRequest(in); return err }

func TestCreativeRequest_LeadFormAndTrafficDoNotNeedEachOthersFacts(t *testing.T) {
	t.Parallel()
	// A traffic ad needs no welcome text or lead form, and a WhatsApp ad no link.
	if err := creative(input(newAd(t, ads.KindTraffic, nil, true), func(in *appads.CreateInput) {
		in.Facts.WelcomeText, in.Facts.LeadFormID = "", ""
	})); err != nil {
		t.Errorf("traffic: %v", err)
	}
	if err := creative(input(newAd(t, ads.KindWhatsApp, nil, true), func(in *appads.CreateInput) {
		in.Facts.LinkURL, in.Facts.LeadFormID = "", ""
	})); err != nil {
		t.Errorf("whatsapp: %v", err)
	}
}
