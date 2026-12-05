package campaigns

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestAudience_Validate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		a     Audience
		field string
	}{
		{"all consented", Audience{Kind: AudienceAllConsented}, ""},
		{"recent customers", Audience{Kind: AudienceRecentCustomers, Days: 30}, ""},
		{"recent customers, a year", Audience{Kind: AudienceRecentCustomers, Days: MaxRecentDays}, ""},
		{"leads", Audience{Kind: AudienceLeads, LeadStatus: leads.StatusTalking}, ""},
		{"no kind", Audience{}, "audience"},
		{"all with days", Audience{Kind: AudienceAllConsented, Days: 3}, "audience"},
		{"all with a status", Audience{Kind: AudienceAllConsented, LeadStatus: leads.StatusNew}, "audience"},
		{"recent with no days", Audience{Kind: AudienceRecentCustomers}, "audience.days"},
		{"recent past a year", Audience{Kind: AudienceRecentCustomers, Days: MaxRecentDays + 1}, "audience.days"},
		{"recent with a status", Audience{Kind: AudienceRecentCustomers, Days: 3, LeadStatus: leads.StatusNew}, "audience"},
		{"leads without status", Audience{Kind: AudienceLeads}, "audience.leadStatus"},
		{"leads with unknown status", Audience{Kind: AudienceLeads, LeadStatus: "x"}, "audience.leadStatus"},
		{"leads with days", Audience{Kind: AudienceLeads, Days: 3, LeadStatus: leads.StatusNew}, "audience"},
	}
	for _, tt := range tests {
		err := tt.a.Validate()
		if tt.field == "" {
			if err != nil {
				t.Errorf("%s: %v", tt.name, err)
			}
			continue
		}
		if !errors.Is(err, ErrInvalidAudience) || !errors.Is(err, shared.ErrInvalid) || !hasField(err, tt.field) || err.Error() == "" {
			t.Errorf("%s: error = %v, fields %v; want %q", tt.name, err, fieldsOf(err), tt.field)
		}
	}
}

func validCampaign() CampaignSpec {
	return CampaignSpec{
		TenantID: testTenant, ID: shared.ID{3}, Name: " Natal ", TemplateID: shared.ID{2},
		Audience: Audience{Kind: AudienceAllConsented}, CreatedBy: testUser,
	}
}

func testRate() shared.Money {
	m, _ := shared.NewMoney(32, "BRL")
	return m
}

func TestNewCampaign(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		mod   func(*CampaignSpec)
		field string
	}{
		{"valid", func(*CampaignSpec) {}, ""},
		{"no tenant", func(s *CampaignSpec) { s.TenantID = shared.TenantID{} }, "id"},
		{"no author", func(s *CampaignSpec) { s.CreatedBy = shared.UserID{} }, "id"},
		{"no template", func(s *CampaignSpec) { s.TemplateID = shared.ID{} }, "templateId"},
		{"no name", func(s *CampaignSpec) { s.Name = "" }, "name"},
		{"long name", func(s *CampaignSpec) { s.Name = strings.Repeat("a", 101) }, "name"},
		{"control in name", func(s *CampaignSpec) { s.Name = "a\nb" }, "name"},
		{"bad audience", func(s *CampaignSpec) { s.Audience = Audience{} }, "audience"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validCampaign()
			tt.mod(&spec)
			c, err := NewCampaign(spec, testNow)
			if tt.field != "" {
				if !hasField(err, tt.field) {
					t.Fatalf("error = %v, want a field %q", err, tt.field)
				}
				return
			}
			if err != nil || c.Status() != CampaignDraft || c.Name() != "Natal" || c.Recipients() != 0 ||
				c.CreatedAt() != testNow || c.CreatedBy() != testUser || c.Version() != 0 || c.TenantID() != testTenant ||
				c.ID() != spec.ID || c.TemplateID() != spec.TemplateID || c.Audience() != spec.Audience {
				t.Errorf("campaign = %+v, %v", c, err)
			}
		})
	}
}

func campaignIn(t *testing.T, status CampaignStatus) *Campaign {
	t.Helper()
	c, err := NewCampaign(validCampaign(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	start := func() error {
		return c.Start(StartSpec{Count: Count{InAudience: 10}, Rate: testRate(), By: testUser}, testNow)
	}
	steps := map[CampaignStatus][]func() error{
		CampaignSending:   {start},
		CampaignSent:      {start, func() error { return c.Complete(testNow) }},
		CampaignCancelled: {start, func() error { return c.Cancel(CancelStaff, testUser, testNow) }},
	}
	for _, f := range steps[status] {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestCampaign_Moves(t *testing.T) {
	t.Parallel()
	later := testNow.Add(time.Hour)
	moves := []struct {
		name string
		do   func(*Campaign) error
		to   CampaignStatus
		from []CampaignStatus
	}{
		{"Start", func(c *Campaign) error {
			return c.Start(StartSpec{Count: Count{InAudience: 5, SkippedRecent: 1}, Rate: testRate(), By: testUser}, later)
		}, CampaignSending, []CampaignStatus{CampaignDraft}},
		{"Complete", func(c *Campaign) error { return c.Complete(later) }, CampaignSent, []CampaignStatus{CampaignSending}},
		{"Cancel", func(c *Campaign) error { return c.Cancel(CancelStaff, testUser, later) }, CampaignCancelled, []CampaignStatus{CampaignSending}},
	}
	all := []CampaignStatus{CampaignDraft, CampaignSending, CampaignSent, CampaignCancelled}
	for _, m := range moves {
		for _, from := range all {
			t.Run(m.name+" from "+from.String(), func(t *testing.T) {
				t.Parallel()
				c := campaignIn(t, from)
				err := m.do(c)
				if slices.Contains(m.from, from) {
					if err != nil || c.Status() != m.to {
						t.Fatalf("status = %s, error = %v", c.Status(), err)
					}
					return
				}
				if !errors.Is(err, ErrInvalidTransition) || c.Status() != from {
					t.Fatalf("error = %v, status = %s; want a refused move", err, c.Status())
				}
			})
		}
	}
	for _, s := range all {
		if got, err := ParseCampaignStatus(s.String()); err != nil || got != s {
			t.Errorf("ParseCampaignStatus(%q) = %q, %v", s, got, err)
		}
	}
	if _, err := ParseCampaignStatus("x"); !errors.Is(err, ErrInvalidRecord) {
		t.Errorf("unknown status: %v", err)
	}
}

func TestCampaign_Start(t *testing.T) {
	t.Parallel()
	later := testNow.Add(time.Hour)
	count := Count{InAudience: 10, SkippedRecent: 2, SkippedNoName: 1}
	c := campaignIn(t, CampaignDraft)
	if err := c.Start(StartSpec{Count: count, Rate: testRate(), By: testUser}, later); err != nil {
		t.Fatal(err)
	}
	if c.Count() != count || c.Recipients() != 7 || c.Rate() != testRate() || c.StartedBy() != testUser || c.StartedAt() != later {
		t.Errorf("started = %+v", c.Record())
	}
	bad := []StartSpec{
		{Count: Count{InAudience: 2, SkippedRecent: 2}, Rate: testRate(), By: testUser},
		{Count: Count{InAudience: 2}, Rate: testRate()},
		{Count: Count{InAudience: 2}, By: testUser},
	}
	want := []string{"audience", "id", "id"}
	for i, spec := range bad {
		c := campaignIn(t, CampaignDraft)
		if err := c.Start(spec, later); !hasField(err, want[i]) || c.Status() != CampaignDraft {
			t.Errorf("bad start %d: %v", i, err)
		}
	}
}

func TestCampaign_Update(t *testing.T) {
	t.Parallel()
	c := campaignIn(t, CampaignDraft)
	a := Audience{Kind: AudienceRecentCustomers, Days: 7}
	if err := c.Update(" Páscoa ", shared.ID{4}, a); err != nil || c.Name() != "Páscoa" || c.TemplateID() != (shared.ID{4}) || c.Audience() != a {
		t.Fatalf("updated = %+v, %v", c.Record(), err)
	}
	if err := c.Update("", shared.ID{}, Audience{}); !hasField(err, "name") || !hasField(err, "templateId") || !hasField(err, "audience") {
		t.Errorf("bad update: %v", fieldsOf(err))
	}
	if c.Name() != "Páscoa" {
		t.Error("a refused update changed the draft")
	}
	if err := campaignIn(t, CampaignSending).Update("x", shared.ID{4}, a); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("update of a sending campaign: %v", err)
	}
}

func TestCampaign_Cancel(t *testing.T) {
	t.Parallel()
	later := testNow.Add(time.Hour)
	tests := []struct {
		reason CancelReason
		by     shared.UserID
		ok     bool
	}{
		{CancelStaff, testUser, true},
		{CancelStaff, shared.UserID{}, false},
		{CancelWhatsAppDisconnected, shared.UserID{}, true},
		{CancelTemplateDisabled, shared.UserID{}, true},
		{CancelTemplateDisabled, testUser, false},
		{CancelStalled, shared.UserID{}, true},
		{CancelStalled, testUser, false},
		{CancelPlan, shared.UserID{}, true},
		{CancelPlan, testUser, false},
		{CancelStoreSuspended, shared.UserID{}, true},
		{CancelStoreSuspended, testUser, false},
		{"whim", testUser, false},
	}
	for _, tt := range tests {
		c := campaignIn(t, CampaignSending)
		c.Hold(IssueBilling)
		c.WaitUntil(later, WaitWindow)
		err := c.Cancel(tt.reason, tt.by, later)
		if tt.ok != (err == nil) {
			t.Errorf("%s by %v: %v", tt.reason, tt.by, err)
			continue
		}
		if tt.ok && (c.Status() != CampaignCancelled || c.CancelReason() != tt.reason || c.CancelledBy() != tt.by ||
			c.FinishedAt() != later || c.Issue() != IssueNone || !c.NextSendAt().IsZero() || c.WaitReason() != WaitNone) {
			t.Errorf("cancelled = %+v", c.Record())
		}
	}
}

func TestCampaign_HoldAndWait(t *testing.T) {
	t.Parallel()
	draft := campaignIn(t, CampaignDraft)
	if draft.Hold(IssueBilling) || draft.WaitUntil(testNow, WaitWindow) {
		t.Error("a draft held or waited")
	}
	c := campaignIn(t, CampaignSending)
	if !c.Hold(IssueTemplatePaused) || c.Hold(IssueTemplatePaused) || c.Issue() != IssueTemplatePaused {
		t.Errorf("Hold: %s", c.Issue())
	}
	if !c.Hold(IssueNone) || c.Issue() != IssueNone {
		t.Error("the issue did not clear")
	}
	next := testNow.Add(time.Hour)
	if !c.WaitUntil(next, WaitDailyLimit) || c.WaitUntil(next, WaitDailyLimit) || c.NextSendAt() != next || c.WaitReason() != WaitDailyLimit {
		t.Errorf("WaitUntil: %v %s", c.NextSendAt(), c.WaitReason())
	}
	if !c.WaitUntil(next, WaitWindow) || c.WaitReason() != WaitWindow {
		t.Error("a new reason did not change the wait")
	}
	if !c.WaitUntil(time.Time{}, WaitWindow) || !c.NextSendAt().IsZero() || c.WaitReason() != WaitNone {
		t.Errorf("clearing kept %v %s", c.NextSendAt(), c.WaitReason())
	}
	c.Hold(IssueBilling)
	c.WaitUntil(next, WaitWindow)
	if err := c.Complete(next); err != nil || c.Issue() != IssueNone || !c.NextSendAt().IsZero() || c.FinishedAt() != next {
		t.Errorf("complete kept %+v", c.Record())
	}
}

func TestRestoreCampaign(t *testing.T) {
	t.Parallel()
	c := campaignIn(t, CampaignSending)
	c.Hold(IssueBilling)
	c.WaitUntil(testNow.Add(time.Hour), WaitDailyLimit)
	r := c.Record()
	r.Version = 3
	back, err := RestoreCampaign(r)
	if err != nil || back.Record() != r {
		t.Fatalf("restored = %+v, %v", back.Record(), err)
	}
	for i, mod := range []func(*CampaignRecord){
		func(r *CampaignRecord) { r.Version = 0 },
		func(r *CampaignRecord) { r.TenantID = shared.TenantID{} },
		func(r *CampaignRecord) { r.Name = "" },
		func(r *CampaignRecord) { r.Status = "x" },
		func(r *CampaignRecord) { r.StartedAt = time.Time{} },
	} {
		bad := r
		mod(&bad)
		if _, err := RestoreCampaign(bad); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("bad record %d: %v", i, err)
		}
	}
}

func TestCampaign_Stalled(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	started := testNow.Add(-40 * day)
	tests := []struct {
		name     string
		status   CampaignStatus
		started  time.Time
		lastSent time.Time
		want     bool
	}{
		{"29 days since the start, nobody sent", CampaignSending, testNow.Add(-29 * day), time.Time{}, false},
		{"exactly 30 days since the start", CampaignSending, testNow.Add(-30 * day), time.Time{}, false},
		{"31 days since the start, nobody sent", CampaignSending, testNow.Add(-31 * day), time.Time{}, true},
		{"old start, sent 29 days ago", CampaignSending, started, testNow.Add(-29 * day), false},
		{"old start, sent 31 days ago", CampaignSending, started, testNow.Add(-31 * day), true},
		{"progress resets the clock", CampaignSending, started, testNow.Add(-day), false},
		{"a send before the start does not count", CampaignSending, testNow.Add(-31 * day), testNow.Add(-45 * day), true},
		{"a sent campaign never stalls", CampaignSent, started, time.Time{}, false},
		{"a cancelled campaign never stalls", CampaignCancelled, started, time.Time{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c := campaignIn(t, CampaignSending)
			c.startedAt = tt.started
			c.status = tt.status
			c.Hold(IssueBilling)
			if got := c.Stalled(tt.lastSent, testNow); got != tt.want {
				t.Errorf("Stalled = %v, want %v", got, tt.want)
			}
		})
	}
}
