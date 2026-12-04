package meta_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// update rewrites the golden files: go test ./internal/adapter/meta -update.
var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

var testNow = time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)

// brt is Brasília time, fixed so the golden files do not depend on tzdata.
var brt = time.FixedZone("BRT", -3*60*60)

func mustMoney(t testing.TB, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func mustDate(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// newAd builds the ad of a kind that the golden files describe.
func newAd(t testing.TB, kind ads.Kind, centre *ads.Point, withEnd bool) *ads.Ad {
	t.Helper()
	budget, err := ads.NewBudget(mustMoney(t, 2500), mustMoney(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	area, err := ads.NewArea("2673660", "Campinas", 15, centre)
	if err != nil {
		t.Fatal(err)
	}
	var end shared.CivilDate
	if withEnd {
		end = mustDate(t, "2026-12-24")
	}
	sched, err := ads.NewSchedule(mustDate(t, "2026-12-10"), end)
	if err != nil {
		t.Fatal(err)
	}
	var creative ads.Creative
	switch kind {
	case ads.KindWhatsApp:
		creative.WelcomeMessage = "Olá! Como posso ajudar com o seu kit?"
	case ads.KindLeadForm:
		creative.LeadForm = &ads.LeadForm{}
	}
	a, err := ads.New(ads.Spec{
		TenantID: shared.TenantID{1}, ID: shared.ID{2}, Kind: kind, Name: "Kit Natal",
		Text:   "Monte o seu kit de Natal e receba em casa.",
		Target: ads.Target{Kind: ads.TargetPage}, Photo: ads.Photo{Source: ads.PhotoStoreCover}, Creative: creative,
		Budget: budget, Area: area, Schedule: sched, CreatedBy: shared.UserID{3},
	}, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func fullFacts() appads.Facts {
	return appads.Facts{
		PageID: "100200300", AdAccountID: "act_555", ImageHash: "abc123hash",
		LinkURL:  "https://moto.encomendo.com.br/kits/natal?utm_source=meta&utm_medium=paid&utm_campaign=kit-natal",
		Headline: "Kit Natal", WelcomeText: "Olá! Como posso ajudar com o seu kit?",
		LeadFormID: "777888", Location: brt,
	}
}

func input(a *ads.Ad, mod ...func(*appads.CreateInput)) appads.CreateInput {
	in := appads.CreateInput{
		Ad: a, Facts: fullFacts(),
		Parents: ads.MetaRefs{CampaignID: "c1", AdSetID: "s1", CreativeID: "cr1"},
		Key:     appads.NewKey(a.ID(), appads.StepCampaign),
	}
	for _, m := range mod {
		m(&in)
	}
	return in
}

// golden compares v, written as indented JSON, with testdata/name.
func golden(t *testing.T, name string, v any) {
	t.Helper()
	got, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file:\n got: %s\nwant: %s", name, got, want)
	}
}
