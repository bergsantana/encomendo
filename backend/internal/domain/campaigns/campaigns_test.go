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

var (
	testNow    = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	testTenant = shared.TenantID{1}
)

const testPhone = "5519999998888"

func fieldOf(err error) string {
	var ve *shared.ValidationError
	if errors.As(err, &ve) {
		return ve.Fields[0].Field
	}
	return ""
}

func TestNewConsent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		tenant  shared.TenantID
		phone   string
		source  ConsentSource
		at      time.Time
		wantErr error
	}{
		{"finalizar", testTenant, testPhone, ConsentFinalizar, testNow, nil},
		{"staff", testTenant, testPhone, ConsentStaff, testNow, nil},
		{"lead form", testTenant, testPhone, ConsentLeadForm, testNow, nil},
		{"unknown source", testTenant, testPhone, "import", testNow, ErrInvalidSource},
		{"typed phone", testTenant, "(19) 99999-8888", ConsentStaff, testNow, ErrInvalidPhone},
		{"no tenant", shared.TenantID{}, testPhone, ConsentStaff, testNow, shared.ErrInvalid},
		{"no time", testTenant, testPhone, ConsentStaff, time.Time{}, shared.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := NewConsent(tt.tenant, tt.phone, tt.source, tt.at)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (!c.IsOpen() || c.Phone() != testPhone || c.Source() != tt.source || c.CloseSource() != "") {
				t.Errorf("consent = %+v", c)
			}
		})
	}
}

func TestConsent_Close(t *testing.T) {
	t.Parallel()
	closeAt := testNow.Add(48 * time.Hour)
	tests := []struct {
		name    string
		source  CloseSource
		at      time.Time
		wantErr error
	}{
		{"reply stop", CloseReplyStop, closeAt, nil},
		{"staff", CloseStaff, closeAt, nil},
		{"the same instant it was given", CloseStaff, testNow, nil},
		{"unknown source", "email", closeAt, ErrInvalidSource},
		{"before it was given", CloseStaff, testNow.Add(-time.Second), shared.ErrInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, _ := NewConsent(testTenant, testPhone, ConsentFinalizar, testNow)
			err := c.Close(tt.source, tt.at)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr != nil {
				if !c.IsOpen() {
					t.Error("a refused Close ended the consent")
				}
				return
			}
			if c.IsOpen() || c.ClosedAt() != tt.at || c.CloseSource() != tt.source {
				t.Errorf("closed = %v at %v by %q", !c.IsOpen(), c.ClosedAt(), c.CloseSource())
			}
		})
	}
}

func TestConsent_StaysClosed(t *testing.T) {
	t.Parallel()
	c, _ := NewConsent(testTenant, testPhone, ConsentFinalizar, testNow)
	first := testNow.Add(time.Hour)
	if err := c.Close(CloseReplyStop, first); err != nil {
		t.Fatal(err)
	}
	err := c.Close(CloseStaff, first.Add(time.Hour))
	if !errors.Is(err, ErrConsentClosed) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("second Close error = %v, want ErrConsentClosed", err)
	}
	if c.ClosedAt() != first || c.CloseSource() != CloseReplyStop {
		t.Errorf("the second Close rewrote the end: %v by %q", c.ClosedAt(), c.CloseSource())
	}
}

func TestConsent_OpenAt(t *testing.T) {
	t.Parallel()
	c, _ := NewConsent(testTenant, testPhone, ConsentFinalizar, testNow)
	end := testNow.Add(time.Hour)
	if err := c.Close(CloseReplyStop, end); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		at   time.Time
		want bool
	}{
		{"before it was given", testNow.Add(-time.Second), false},
		{"when it was given", testNow, true},
		{"while open", testNow.Add(30 * time.Minute), true},
		{"the instant it closed", end, false},
		{"after it closed", end.Add(time.Hour), false},
	}
	for _, tt := range tests {
		if got := c.OpenAt(tt.at); got != tt.want {
			t.Errorf("%s: OpenAt = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestTemplateStatus_CanMoveTo(t *testing.T) {
	t.Parallel()
	all := []TemplateStatus{TemplatePending, TemplateApproved, TemplateRejected, TemplatePaused}
	allowed := map[TemplateStatus][]TemplateStatus{
		TemplatePending:  {TemplateApproved, TemplateRejected},
		TemplateApproved: {TemplatePaused},
		TemplatePaused:   {TemplateApproved},
		TemplateRejected: {},
	}
	for _, from := range all {
		for _, to := range all {
			if got := from.CanMoveTo(to); got != slices.Contains(allowed[from], to) {
				t.Errorf("%s -> %s = %v", from, to, got)
			}
		}
	}
	for _, s := range []string{"pending", "approved", "rejected", "paused"} {
		if got, err := ParseTemplateStatus(s); err != nil || got.String() != s {
			t.Errorf("ParseTemplateStatus(%q) = %q, %v", s, got, err)
		}
	}
	if _, err := ParseTemplateStatus("disabled"); !errors.Is(err, ErrInvalidTemplateStatus) {
		t.Errorf("error = %v, want ErrInvalidTemplateStatus", err)
	}
}

func validTemplate() TemplateSpec {
	return TemplateSpec{
		TenantID: testTenant, ID: shared.ID{2}, Name: "novidades_natal_2026",
		Body: "Oi, {{1}}! Chegaram os kits de Natal. Veja na loja.", ButtonLabel: "Ver a loja",
	}
}

func TestNewTemplate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		mod   func(*TemplateSpec)
		field string
	}{
		{"valid", func(*TemplateSpec) {}, ""},
		{"no button", func(s *TemplateSpec) { s.ButtonLabel = "" }, ""},
		{"no variable", func(s *TemplateSpec) { s.Body = "Chegaram os kits de Natal." }, ""},
		{"no tenant", func(s *TemplateSpec) { s.TenantID = shared.TenantID{} }, "id"},
		{"empty name", func(s *TemplateSpec) { s.Name = "" }, "name"},
		{"upper-case name", func(s *TemplateSpec) { s.Name = "Novidades" }, "name"},
		{"name with a space", func(s *TemplateSpec) { s.Name = "novidades natal" }, "name"},
		{"name with an accent", func(s *TemplateSpec) { s.Name = "promoção" }, "name"},
		{"name too long", func(s *TemplateSpec) { s.Name = strings.Repeat("a", MaxTemplateNameLength+1) }, "name"},
		{"empty body", func(s *TemplateSpec) { s.Body = " " }, "body"},
		{"body at the limit", func(s *TemplateSpec) { s.Body = strings.Repeat("a", MaxTemplateBodyLength) }, ""},
		{"body too long", func(s *TemplateSpec) { s.Body = strings.Repeat("a", MaxTemplateBodyLength+1) }, "body"},
		{"variable twice", func(s *TemplateSpec) { s.Body = "{{1}} e {{1}}" }, "body"},
		{"second variable", func(s *TemplateSpec) { s.Body = "Oi {{1}}, seu pedido {{2}}" }, "body"},
		{"named variable", func(s *TemplateSpec) { s.Body = "Oi {{nome}}" }, "body"},
		{"open brace left over", func(s *TemplateSpec) { s.Body = "Oi {{1}} }}" }, "body"},
		{"long button label", func(s *TemplateSpec) { s.ButtonLabel = strings.Repeat("a", MaxButtonLabelLength+1) }, "buttonLabel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validTemplate()
			tt.mod(&spec)
			tpl, err := NewTemplate(spec, testNow)
			if tt.field == "" {
				if err != nil || tpl.Status() != TemplatePending {
					t.Fatalf("error = %v", err)
				}
				return
			}
			if !errors.Is(err, shared.ErrInvalid) || fieldOf(err) != tt.field {
				t.Errorf("error = %v, want a ValidationError on %q", err, tt.field)
			}
		})
	}
}

func TestTemplate_PreviewAndName(t *testing.T) {
	t.Parallel()
	tpl, _ := NewTemplate(validTemplate(), testNow)
	if !tpl.UsesName() || tpl.Preview("Maria") != "Oi, Maria! Chegaram os kits de Natal. Veja na loja." {
		t.Errorf("Preview = %q", tpl.Preview("Maria"))
	}
	spec := validTemplate()
	spec.Body = "Chegaram os kits."
	plain, _ := NewTemplate(spec, testNow)
	if plain.UsesName() {
		t.Error("UsesName() = true for a body with no {{1}}")
	}
}

func TestTemplate_ApplyStatus(t *testing.T) {
	t.Parallel()
	all := []TemplateStatus{TemplatePending, TemplateApproved, TemplateRejected, TemplatePaused}
	later := testNow.Add(time.Hour)
	for _, from := range all {
		for _, to := range all {
			t.Run(from.String()+" to "+to.String(), func(t *testing.T) {
				t.Parallel()
				tpl := templateIn(t, from)
				err := tpl.ApplyStatus(to, "Texto fora da política.", later)
				if from.CanMoveTo(to) {
					if err != nil || tpl.Status() != to || tpl.UpdatedAt() != later {
						t.Fatalf("status = %s, error = %v", tpl.Status(), err)
					}
					if (to == TemplateRejected) != (tpl.RejectionReason() != "") {
						t.Errorf("reason = %q after moving to %s", tpl.RejectionReason(), to)
					}
					return
				}
				if !errors.Is(err, ErrInvalidTransition) || tpl.Status() != from {
					t.Fatalf("error = %v, status = %s; want a refused move", err, tpl.Status())
				}
			})
		}
	}
	t.Run("a rejection needs Meta's reason", func(t *testing.T) {
		t.Parallel()
		tpl := templateIn(t, TemplatePending)
		if err := tpl.ApplyStatus(TemplateRejected, " ", later); fieldOf(err) != "reason" || tpl.Status() != TemplatePending {
			t.Errorf("error = %v, status = %s", err, tpl.Status())
		}
	})
	t.Run("an unknown status", func(t *testing.T) {
		t.Parallel()
		tpl := templateIn(t, TemplatePending)
		if err := tpl.ApplyStatus("disabled", "", later); !errors.Is(err, ErrInvalidTemplateStatus) {
			t.Errorf("error = %v", err)
		}
	})
}

func templateIn(t *testing.T, status TemplateStatus) *Template {
	t.Helper()
	tpl, err := NewTemplate(validTemplate(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	path := map[TemplateStatus][]TemplateStatus{
		TemplatePending: nil, TemplateApproved: {TemplateApproved},
		TemplateRejected: {TemplateRejected}, TemplatePaused: {TemplateApproved, TemplatePaused},
	}
	for _, s := range path[status] {
		if err := tpl.ApplyStatus(s, "motivo", testNow); err != nil {
			t.Fatal(err)
		}
	}
	return tpl
}

func TestTemplate_LinkMeta(t *testing.T) {
	t.Parallel()
	tpl, _ := NewTemplate(validTemplate(), testNow)
	if err := tpl.LinkMeta(""); fieldOf(err) != "metaId" {
		t.Errorf("empty id error = %v", err)
	}
	if err := tpl.LinkMeta("1234"); err != nil || tpl.MetaID() != "1234" {
		t.Errorf("MetaID() = %q, error = %v", tpl.MetaID(), err)
	}
}

func TestAudience_Validate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		a    Audience
		ok   bool
	}{
		{"all consented", Audience{Kind: AudienceAllConsented}, true},
		{"recent customers", Audience{Kind: AudienceRecentCustomers, Days: 90}, true},
		{"a year", Audience{Kind: AudienceRecentCustomers, Days: 365}, true},
		{"leads in talking", Audience{Kind: AudienceLeads, LeadStatus: leads.StatusTalking}, true},
		{"unknown kind", Audience{Kind: "everyone"}, false},
		{"recent without days", Audience{Kind: AudienceRecentCustomers}, false},
		{"more than a year", Audience{Kind: AudienceRecentCustomers, Days: 366}, false},
		{"leads without status", Audience{Kind: AudienceLeads}, false},
		{"leads with a bad status", Audience{Kind: AudienceLeads, LeadStatus: "won"}, false},
		{"all with a stray parameter", Audience{Kind: AudienceAllConsented, Days: 3}, false},
		{"leads with days", Audience{Kind: AudienceLeads, LeadStatus: leads.StatusNew, Days: 3}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if err := tt.a.Validate(); (err == nil) != tt.ok || (err != nil && !errors.Is(err, ErrInvalidAudience)) {
				t.Errorf("Validate() = %v, want ok=%v", err, tt.ok)
			}
		})
	}
}

func validCampaign() CampaignSpec {
	return CampaignSpec{
		TenantID: testTenant, ID: shared.ID{3}, Name: "Natal", TemplateID: shared.ID{2},
		Audience: Audience{Kind: AudienceAllConsented},
	}
}

func TestNewCampaign(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mod     func(*CampaignSpec)
		wantErr error
	}{
		{"valid", func(*CampaignSpec) {}, nil},
		{"no template", func(s *CampaignSpec) { s.TemplateID = shared.ID{} }, shared.ErrInvalid},
		{"no name", func(s *CampaignSpec) { s.Name = "" }, shared.ErrInvalid},
		{"long name", func(s *CampaignSpec) { s.Name = strings.Repeat("a", 101) }, shared.ErrInvalid},
		{"bad audience", func(s *CampaignSpec) { s.Audience = Audience{} }, ErrInvalidAudience},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validCampaign()
			tt.mod(&spec)
			c, err := NewCampaign(spec, testNow)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.wantErr == nil && (c.Status() != CampaignDraft || c.Recipients() != 0 || c.CreatedAt() != testNow) {
				t.Errorf("campaign = %s", c.Status())
			}
		})
	}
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
		{"Start", func(c *Campaign) error { return c.Start(120, later) }, CampaignSending, []CampaignStatus{CampaignDraft}},
		{"Complete", func(c *Campaign) error { return c.Complete(later) }, CampaignSent, []CampaignStatus{CampaignSending}},
		{"Cancel", func(c *Campaign) error { return c.Cancel(later) }, CampaignCancelled, []CampaignStatus{CampaignDraft, CampaignSending}},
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
	t.Run("Start records the recipients and the time", func(t *testing.T) {
		t.Parallel()
		c := campaignIn(t, CampaignDraft)
		if err := c.Start(120, later); err != nil || c.Recipients() != 120 || c.StartedAt() != later {
			t.Errorf("recipients = %d, started %v, error = %v", c.Recipients(), c.StartedAt(), err)
		}
	})
	t.Run("Start with nobody is refused", func(t *testing.T) {
		t.Parallel()
		c := campaignIn(t, CampaignDraft)
		if err := c.Start(0, later); fieldOf(err) != "recipients" || c.Status() != CampaignDraft {
			t.Errorf("error = %v, status = %s", err, c.Status())
		}
	})
	t.Run("finishing records the time", func(t *testing.T) {
		t.Parallel()
		c := campaignIn(t, CampaignSending)
		if err := c.Complete(later); err != nil || c.FinishedAt() != later {
			t.Errorf("finished %v, error = %v", c.FinishedAt(), err)
		}
	})
}

func campaignIn(t *testing.T, status CampaignStatus) *Campaign {
	t.Helper()
	c, err := NewCampaign(validCampaign(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	steps := map[CampaignStatus][]func() error{
		CampaignDraft:     nil,
		CampaignSending:   {func() error { return c.Start(10, testNow) }},
		CampaignSent:      {func() error { return c.Start(10, testNow) }, func() error { return c.Complete(testNow) }},
		CampaignCancelled: {func() error { return c.Cancel(testNow) }},
	}
	for _, f := range steps[status] {
		if err := f(); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestAccessors_ReturnWhatWasGiven(t *testing.T) {
	t.Parallel()
	cs := validCampaign()
	c, err := NewCampaign(cs, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if c.TenantID() != testTenant || c.ID() != cs.ID || c.Name() != "Natal" || c.TemplateID() != cs.TemplateID || c.Audience() != cs.Audience {
		t.Errorf("campaign accessors = %v %v %q %v %v", c.TenantID(), c.ID(), c.Name(), c.TemplateID(), c.Audience())
	}
	ts := validTemplate()
	tpl, err := NewTemplate(ts, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.TenantID() != testTenant || tpl.ID() != ts.ID || tpl.Name() != ts.Name || tpl.Body() != ts.Body ||
		tpl.ButtonLabel() != "Ver a loja" || tpl.CreatedAt() != testNow {
		t.Errorf("template accessors = %v %v %q", tpl.TenantID(), tpl.ID(), tpl.Name())
	}
	con, err := NewConsent(testTenant, testPhone, ConsentStaff, testNow)
	if err != nil {
		t.Fatal(err)
	}
	if con.TenantID() != testTenant || con.GivenAt() != testNow {
		t.Errorf("consent accessors = %v %v", con.TenantID(), con.GivenAt())
	}
}
