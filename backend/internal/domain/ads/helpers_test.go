package ads

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	testNow    = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	testTenant = shared.TenantID{1}
	testAdID   = shared.ID{2}
)

func brl(t testing.TB, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, Currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func date(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func budget(t testing.TB, cents int64) Budget {
	t.Helper()
	b, err := NewBudget(brl(t, cents), brl(t, 600))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func validSpec(t testing.TB) Spec {
	t.Helper()
	area, err := NewArea("2673660", "Campinas", 15, nil)
	if err != nil {
		t.Fatal(err)
	}
	sched, err := NewSchedule(date(t, "2026-12-10"), date(t, "2026-12-24"))
	if err != nil {
		t.Fatal(err)
	}
	return Spec{
		TenantID: testTenant, ID: testAdID, Kind: KindTraffic, Name: "Kit Natal", Text: "Monte o seu kit para o Natal.",
		Target: Target{Kind: TargetPage}, Photo: Photo{Source: PhotoStoreCover}, Budget: budget(t, 2000), Area: area,
		Schedule: sched, CreatedBy: testUser,
	}
}

func newAd(t testing.TB, mod ...func(*Spec)) *Ad {
	t.Helper()
	spec := validSpec(t)
	for _, m := range mod {
		m(&spec)
	}
	a, err := New(spec, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

var (
	testRefs     = MetaRefs{CampaignID: "c1", AdSetID: "s1", CreativeID: "cr1", AdID: "a1"}
	testProgress = Progress{ImageHash: "h1", Refs: testRefs}
)

// adIn returns an ad moved to status through the real methods.
func adIn(t testing.TB, status Status) *Ad {
	t.Helper()
	a := newAd(t)
	steps := map[Status][]func(*Ad) error{
		StatusDraft:    {},
		StatusInReview: {func(a *Ad) error { return a.Submit(testProgress, testNow) }},
		StatusActive:   {func(a *Ad) error { return a.Submit(testProgress, testNow) }, func(a *Ad) error { return a.Approve(testNow) }},
		StatusPaused: {func(a *Ad) error { return a.Submit(testProgress, testNow) }, func(a *Ad) error { return a.Approve(testNow) },
			func(a *Ad) error { return a.Pause(testNow) }},
		StatusEnded: {func(a *Ad) error { return a.Submit(testProgress, testNow) }, func(a *Ad) error { return a.End(testNow) }},
		StatusRejected: {func(a *Ad) error { return a.Submit(testProgress, testNow) },
			func(a *Ad) error { return a.Reject("texto", testNow) }},
	}
	for _, f := range steps[status] {
		if err := f(a); err != nil {
			t.Fatal(err)
		}
	}
	if a.Status() != status {
		t.Fatalf("status = %s, want %s", a.Status(), status)
	}
	return a
}
