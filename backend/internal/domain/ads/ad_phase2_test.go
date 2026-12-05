package ads

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// fieldsOf returns "field: message" for each issue of a ValidationError.
func fieldsOf(err error) []string {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	out := make([]string, 0, len(ve.Fields))
	for _, f := range ve.Fields {
		out = append(out, f.Field+": "+f.Message)
	}
	return out
}

func TestNew_KindFieldsAndPhoto(t *testing.T) {
	t.Parallel()
	item := Target{Kind: TargetItem, ID: shared.ID{7}}
	tests := []struct {
		name string
		mod  func(*Spec)
		want string // "" for valid, else "field: message"
	}{
		{"traffic headline", func(s *Spec) { s.Creative.Headline = " Kit Natal " }, ""},
		{"headline too long", func(s *Spec) { s.Creative.Headline = strings.Repeat("a", 41) },
			"headline: Use um título de até 40 caracteres."},
		{"headline with a line break", func(s *Spec) { s.Creative.Headline = "a\nb" }, "headline: Use um título de até 40 caracteres."},
		{"headline on whatsapp", func(s *Spec) { s.Kind, s.Creative = KindWhatsApp, Creative{Headline: "x", WelcomeMessage: "Oi"} },
			"headline: O título é só para anúncios de visita."},
		{"whatsapp welcome", func(s *Spec) { s.Kind, s.Creative.WelcomeMessage = KindWhatsApp, "Olá!\nComo ajudar?" }, ""},
		{"whatsapp without welcome", func(s *Spec) { s.Kind = KindWhatsApp }, "welcomeMessage: Escreva a mensagem de boas-vindas."},
		{"whatsapp welcome too long", func(s *Spec) { s.Kind, s.Creative.WelcomeMessage = KindWhatsApp, strings.Repeat("a", 301) },
			"welcomeMessage: A mensagem de boas-vindas é longa demais."},
		{"welcome on traffic", func(s *Spec) { s.Creative.WelcomeMessage = "Oi" },
			"welcomeMessage: A mensagem de boas-vindas é só para anúncios de WhatsApp."},
		{"lead form", func(s *Spec) { s.Kind, s.Creative.LeadForm = KindLeadForm, &LeadForm{AsksEmail: true} }, ""},
		{"lead form without its form", func(s *Spec) { s.Kind = KindLeadForm }, ""},
		{"form on traffic", func(s *Spec) { s.Creative.LeadForm = &LeadForm{} },
			"leadForm: O formulário é só para anúncios de formulário."},
		{"catalog photo of an item", func(s *Spec) { s.Target, s.Photo = item, Photo{Source: PhotoCatalog, ID: shared.PhotoID{8}} }, ""},
		{"catalog photo without id", func(s *Spec) { s.Target, s.Photo = item, Photo{Source: PhotoCatalog} }, "photo: Escolha uma foto."},
		{"catalog photo on the page", func(s *Spec) { s.Photo = Photo{Source: PhotoCatalog, ID: shared.PhotoID{8}} }, "photo: Escolha uma foto."},
		{"cover with an id", func(s *Spec) { s.Photo = Photo{Source: PhotoStoreCover, ID: shared.PhotoID{8}} }, "photo: Escolha uma foto."},
		{"no photo", func(s *Spec) { s.Photo = Photo{} }, "photo: Escolha uma foto."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validSpec(t)
			tt.mod(&spec)
			a, err := New(spec, testNow)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("error = %v", err)
				}
				if spec.Kind == KindLeadForm && a.Creative().LeadForm == nil {
					t.Error("a lead form ad has no form")
				}
				return
			}
			if got := fieldsOf(err); len(got) != 1 || got[0] != tt.want {
				t.Errorf("fields = %v, want [%s]", got, tt.want)
			}
		})
	}
}

func TestAd_Creative_IsACopy(t *testing.T) {
	t.Parallel()
	a := newAd(t, func(s *Spec) { s.Kind, s.Creative.LeadForm = KindLeadForm, &LeadForm{AsksOptIn: true} })
	c := a.Creative()
	c.LeadForm.AsksOptIn = false
	if !a.Creative().LeadForm.AsksOptIn {
		t.Error("changing the copy changed the ad")
	}
}

func TestArea_WithRegion(t *testing.T) {
	t.Parallel()
	a, err := NewArea("2673660", "Campinas", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	got, err := a.WithRegion("  São Paulo ")
	if err != nil || got.Region() != "São Paulo" || a.Region() != "" {
		t.Errorf("region = %q (%v), original %q", got.Region(), err, a.Region())
	}
	for _, bad := range []string{strings.Repeat("a", 81), "S\nP", "S\x00P"} {
		if _, err := a.WithRegion(bad); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("WithRegion(%q) error = %v", bad, err)
		}
	}
	if got, err := a.WithRegion(""); err != nil || got.Region() != "" {
		t.Errorf("empty region = %q, %v", got.Region(), err)
	}
}

func TestSchedule_Over(t *testing.T) {
	t.Parallel()
	ended, _ := NewSchedule(date(t, "2026-12-10"), date(t, "2026-12-20"))
	open, _ := NewSchedule(date(t, "2026-12-10"), shared.CivilDate{})
	cases := []struct {
		s     Schedule
		today string
		want  bool
	}{
		{ended, "2026-12-20", false}, {ended, "2026-12-21", true}, {open, "2027-12-21", false},
	}
	for _, c := range cases {
		if got := c.s.Over(date(t, c.today)); got != c.want {
			t.Errorf("Over(%s) = %v, want %v", c.today, got, c.want)
		}
	}
}

func TestTotals(t *testing.T) {
	t.Parallel()
	days := []Results{
		{Day: date(t, "2026-12-10"), Spend: brl(t, 1050), Reach: 90, Impressions: 100, Clicks: 5, Conversations: 1, Leads: 2},
		{Day: date(t, "2026-12-11"), Spend: brl(t, 950), Reach: 80, Impressions: 90, Clicks: 3, Conversations: 2, Leads: 0},
	}
	sum, err := SumDays(days)
	if err != nil {
		t.Fatal(err)
	}
	if sum.Spend != brl(t, 2000) || sum.Impressions != 190 || sum.Clicks != 8 || sum.Conversations != 3 || sum.Leads != 2 ||
		sum.HasReach || sum.Reach != 0 {
		t.Errorf("sum = %+v; reach must not be summed", sum)
	}
	usd, _ := shared.NewMoney(1, "USD")
	if _, err := SumDays([]Results{{Day: date(t, "2026-12-10"), Spend: usd}}); !errors.Is(err, ErrInvalidResults) {
		t.Errorf("USD day: %v", err)
	}
	for k, want := range map[Kind]KeyMetric{KindTraffic: MetricClicks, KindWhatsApp: MetricConversations, KindLeadForm: MetricLeads} {
		metric, n := sum.KeyResult(k)
		wantN := map[KeyMetric]int64{MetricClicks: 8, MetricConversations: 3, MetricLeads: 2}[want]
		if metric != want || n != wantN {
			t.Errorf("KeyResult(%s) = %s %d", k, metric, n)
		}
	}
	for _, bad := range []Totals{{Spend: usd}, {Spend: brl(t, -1)}, {Spend: brl(t, 0), Clicks: -1}} {
		if _, err := NewTotals(bad); !errors.Is(err, ErrInvalidResults) {
			t.Errorf("NewTotals(%+v) = %v", bad, err)
		}
	}
}

func TestAd_SubmitLease(t *testing.T) {
	t.Parallel()
	a := newAd(t)
	if err := a.BeginSubmit(testNow); err != nil || !a.Submitting(testNow.Add(time.Minute)) {
		t.Fatalf("BeginSubmit: %v", err)
	}
	if err := a.BeginSubmit(testNow.Add(time.Minute)); !errors.Is(err, ErrSubmitInProgress) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a second send: %v", err)
	}
	if err := a.CheckDiscard(testNow.Add(time.Minute)); !errors.Is(err, ErrSubmitInProgress) {
		t.Errorf("discard while sending: %v", err)
	}
	// A send that died: its lease runs out.
	if err := a.BeginSubmit(testNow.Add(SubmitLease)); err != nil {
		t.Errorf("after the lease: %v", err)
	}
	partial := Progress{ImageHash: "h", Refs: MetaRefs{CampaignID: "c1"}}
	if err := a.KeepProgress(partial, testNow.Add(SubmitLease)); err != nil || a.Submitting(testNow.Add(SubmitLease)) {
		t.Fatalf("KeepProgress: %v", err)
	}
	if a.Progress() != partial || a.Meta().CampaignID != "c1" || a.Status() != StatusDraft {
		t.Errorf("progress = %+v", a.Progress())
	}
	if err := a.CheckDiscard(testNow); err != nil {
		t.Errorf("discard of a free draft: %v", err)
	}
	if err := a.Submit(testProgress, testNow); err != nil || a.Progress() != testProgress {
		t.Fatalf("Submit: %v", err)
	}
	for name, err := range map[string]error{
		"BeginSubmit": a.BeginSubmit(testNow), "KeepProgress": a.KeepProgress(partial, testNow), "CheckDiscard": a.CheckDiscard(testNow),
	} {
		if !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("%s past draft: %v", name, err)
		}
	}
}

func TestAd_Reject_CleansMetasReason(t *testing.T) {
	t.Parallel()
	a := adIn(t, StatusActive)
	long := strings.Repeat("é", 1200)
	if err := a.Reject(" Texto\ncom\x07quebra. "+long, testNow); err != nil {
		t.Fatal(err)
	}
	got := a.RejectionReason()
	if !strings.HasPrefix(got, "Texto com quebra. ") || len([]rune(got)) != maxReasonLength {
		t.Errorf("reason = %q… (%d runes)", got[:20], len([]rune(got)))
	}
}

func TestAd_Resume_RefusedPastTheEnd(t *testing.T) {
	t.Parallel()
	a := adIn(t, StatusPaused)
	if err := a.Resume(date(t, "2026-12-25"), testNow); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("resume after the end: %v", err)
	}
	if err := a.Resume(date(t, "2026-12-24"), testNow); err != nil || a.Status() != StatusActive {
		t.Errorf("resume on the last day: %v", err)
	}
}

func TestAd_End_KeepsWhen(t *testing.T) {
	t.Parallel()
	a := adIn(t, StatusActive)
	if _, err := a.SetIssue(IssueBilling, testNow); err != nil {
		t.Fatal(err)
	}
	at := testNow.Add(time.Hour)
	if err := a.End(at); err != nil || a.EndedAt() != at || a.Issue() != IssueNone {
		t.Errorf("End: %v, ended %v, issue %q", err, a.EndedAt(), a.Issue())
	}
}

func TestAd_SetIssue(t *testing.T) {
	t.Parallel()
	a := adIn(t, StatusActive)
	if changed, err := a.SetIssue(IssueAccountDisabled, testNow); !changed || err != nil || a.Issue() != IssueAccountDisabled {
		t.Errorf("set: %v %v", changed, err)
	}
	if changed, _ := a.SetIssue(IssueAccountDisabled, testNow); changed {
		t.Error("the same issue changed the ad")
	}
	if changed, _ := a.SetIssue(IssueNone, testNow); !changed || a.Issue() != IssueNone {
		t.Error("the issue was not cleared")
	}
	if _, err := a.SetIssue("strange", testNow); !errors.Is(err, ErrInvalidIssue) {
		t.Errorf("unknown issue: %v", err)
	}
	for _, s := range []Status{StatusDraft, StatusEnded, StatusRejected} {
		if changed, err := adIn(t, s).SetIssue(IssueBilling, testNow); changed || err != nil {
			t.Errorf("%s: %v %v", s, changed, err)
		}
	}
}

func TestAd_RecordResults(t *testing.T) {
	t.Parallel()
	if err := newAd(t).RecordResults(ZeroTotals(), testNow); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("a draft: %v", err)
	}
	a := adIn(t, StatusActive)
	if err := a.RecordResults(Totals{Spend: brl(t, -5)}, testNow); !errors.Is(err, ErrInvalidResults) {
		t.Errorf("bad totals: %v", err)
	}
	tot := Totals{Spend: brl(t, 500), Reach: 40, HasReach: true, Clicks: 3}
	if err := a.RecordResults(tot, testNow); err != nil || a.Totals() != tot || a.ResultsFetchedAt() != testNow {
		t.Errorf("recorded %+v at %v: %v", a.Totals(), a.ResultsFetchedAt(), err)
	}
}

func TestAd_NextBudgetChangeAt(t *testing.T) {
	t.Parallel()
	a := adIn(t, StatusActive)
	if _, ok := a.NextBudgetChangeAt(testNow); ok {
		t.Error("with changes left there is no wait")
	}
	for i := range MaxBudgetChangesPerHour {
		if err := a.ChangeBudget(budget(t, int64(3000+i)), testNow.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	at, ok := a.NextBudgetChangeAt(testNow.Add(10 * time.Minute))
	if !ok || !at.Equal(testNow.Add(time.Hour)) {
		t.Errorf("next change at %v, %v", at, ok)
	}
}

func TestRestore_RoundTrip(t *testing.T) {
	t.Parallel()
	a := adIn(t, StatusRejected)
	rec := a.Record()
	rec.Version = 3
	b, err := Restore(rec)
	if err != nil {
		t.Fatal(err)
	}
	if b.Status() != StatusRejected || b.RejectionReason() != "texto" || b.Version() != 3 || b.Meta() != testRefs ||
		b.Name() != a.Name() || b.CreatedBy() != testUser || b.Photo() != a.Photo() {
		t.Errorf("restored %+v", b.Record())
	}
}

func TestRestore_RefusesWhatDoesNotHoldTogether(t *testing.T) {
	t.Parallel()
	good := func() Record { r := adIn(t, StatusActive).Record(); r.Version = 1; return r }
	tests := map[string]func(*Record){
		"unknown status":         func(r *Record) { r.Status = "lost" },
		"active without ids":     func(r *Record) { r.Progress = Progress{} },
		"reason on active":       func(r *Record) { r.Reason = "x" },
		"rejected without one":   func(r *Record) { r.Status = StatusRejected },
		"end time on active":     func(r *Record) { r.EndedAt = testNow },
		"ended without its time": func(r *Record) { r.Status = StatusEnded },
		"active being sent":      func(r *Record) { r.Submitting = testNow },
		"unknown issue":          func(r *Record) { r.Issue = "x" },
		"unknown pause cause":    func(r *Record) { r.PausedFor = "x" },
		"paused for on a draft":  func(r *Record) { r.Status, r.Progress, r.PausedFor = StatusDraft, Progress{}, PausePlan },
		"version zero":           func(r *Record) { r.Version = 0 },
		"bad spec":               func(r *Record) { r.Spec.Name = "" },
		"bad totals":             func(r *Record) { r.Totals.Clicks = -1 },
	}
	for name, mod := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := good()
			mod(&r)
			if _, err := Restore(r); !errors.Is(err, ErrInvalidAd) {
				t.Errorf("error = %v, want ErrInvalidAd", err)
			}
		})
	}
	if _, err := Restore(good()); err != nil {
		t.Errorf("the good record: %v", err)
	}
}

func TestRestoreBudget(t *testing.T) {
	t.Parallel()
	if b, err := RestoreBudget(brl(t, 100)); err != nil || b.Daily() != brl(t, 100) {
		t.Errorf("below today's minimum is kept: %v", err)
	}
	usd, _ := shared.NewMoney(100, "USD")
	for _, bad := range []shared.Money{brl(t, 0), usd} {
		if _, err := RestoreBudget(bad); !errors.Is(err, ErrInvalidAd) {
			t.Errorf("RestoreBudget(%v) = %v", bad, err)
		}
	}
}

// A draft whose failed send already made the ad set holds its budget at
// Meta: its changes count against Meta's limit like a sent ad's.
func TestAd_DraftBudgetAtMetaCounts(t *testing.T) {
	t.Parallel()
	a := newAd(t)
	if a.BudgetAtMeta() {
		t.Fatal("a new draft holds a budget at Meta")
	}
	if err := a.NoteProgress(Progress{Refs: MetaRefs{CampaignID: "c", AdSetID: "s"}}, testNow); err != nil {
		t.Fatal(err)
	}
	if err := a.ChangeBudget(budget(t, 3000), testNow); err != nil || a.BudgetChangesLeft(testNow) != MaxBudgetChangesPerHour-1 {
		t.Errorf("change: %v, left %d", err, a.BudgetChangesLeft(testNow))
	}
	if err := adIn(t, StatusActive).NoteProgress(testProgress, testNow); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("NoteProgress past draft: %v", err)
	}
}
