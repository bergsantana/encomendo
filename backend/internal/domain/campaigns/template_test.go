package campaigns

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func validTemplate() TemplateSpec {
	return TemplateSpec{
		TenantID: testTenant, ID: shared.ID{2}, Name: "  Novidades de Natal ", WABAID: testWABA, CreatedBy: testUser,
		Body:   "Oi, {{1}}! Chegaram os kits de Natal. Veja na loja.",
		Button: &Button{Label: " Ver na loja ", Target: ads.Target{Kind: ads.TargetPage}, URL: "https://loja.example/"},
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
		{"no button", func(s *TemplateSpec) { s.Button = nil }, ""},
		{"no variable", func(s *TemplateSpec) { s.Body = "Chegaram os kits de Natal." }, ""},
		{"a line break", func(s *TemplateSpec) { s.Body = "Oi {{1}},\nchegou." }, ""},
		{"kit button", func(s *TemplateSpec) {
			s.Button.Target = ads.Target{Kind: ads.TargetKit, ID: shared.ID{3}}
		}, ""},
		{"no tenant", func(s *TemplateSpec) { s.TenantID = shared.TenantID{} }, "id"},
		{"no author", func(s *TemplateSpec) { s.CreatedBy = shared.UserID{} }, "id"},
		{"bad account", func(s *TemplateSpec) { s.WABAID = "abc" }, "id"},
		{"empty name", func(s *TemplateSpec) { s.Name = " " }, "name"},
		{"control in name", func(s *TemplateSpec) { s.Name = "a\tb" }, "name"},
		{"name too long", func(s *TemplateSpec) { s.Name = strings.Repeat("a", MaxTemplateNameLength+1) }, "name"},
		{"empty body", func(s *TemplateSpec) { s.Body = " " }, "body"},
		{"control in body", func(s *TemplateSpec) { s.Body = "Oi \x00 {{1}} ok" }, "body"},
		{"body at the limit", func(s *TemplateSpec) { s.Body = strings.Repeat("a", MaxTemplateBodyLength) }, ""},
		{"body too long", func(s *TemplateSpec) { s.Body = strings.Repeat("a", MaxTemplateBodyLength+1) }, "body"},
		{"variable twice", func(s *TemplateSpec) { s.Body = "a {{1}} e {{1}} b" }, "body"},
		{"second variable", func(s *TemplateSpec) { s.Body = "Oi {{1}}, seu pedido {{2}} ok" }, "body"},
		{"brace left over", func(s *TemplateSpec) { s.Body = "Oi {{1}} }} ok" }, "body"},
		{"starts with the name", func(s *TemplateSpec) { s.Body = "{{1}}, chegou." }, "body"},
		{"ends with the name", func(s *TemplateSpec) { s.Body = "Chegou, {{1}}" }, "body"},
		{"empty button label", func(s *TemplateSpec) { s.Button.Label = " " }, "button.label"},
		{"long button label", func(s *TemplateSpec) { s.Button.Label = strings.Repeat("a", MaxButtonLabelLength+1) }, "button.label"},
		{"bad button target", func(s *TemplateSpec) { s.Button.Target = ads.Target{Kind: ads.TargetKit} }, "button.target"},
		{"button with no address", func(s *TemplateSpec) { s.Button.URL = "" }, "button.target"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validTemplate()
			b := *spec.Button
			spec.Button = &b
			tt.mod(&spec)
			tpl, err := NewTemplate(spec, testNow)
			if tt.field == "" {
				if err != nil || tpl.Status() != TemplatePending {
					t.Fatalf("error = %v", err)
				}
				return
			}
			if !errors.Is(err, shared.ErrInvalid) || !hasField(err, tt.field) {
				t.Errorf("error = %v (fields %v), want a ValidationError on %q", err, fieldsOf(err), tt.field)
			}
		})
	}
}

func TestTemplate_Accessors(t *testing.T) {
	t.Parallel()
	tpl, err := NewTemplate(validTemplate(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	if tpl.Name() != "Novidades de Natal" || tpl.TenantID() != testTenant || tpl.ID() != (shared.ID{2}) ||
		tpl.WABAID() != testWABA || tpl.CreatedBy() != testUser || tpl.CreatedAt() != testNow ||
		tpl.UpdatedAt() != testNow || !tpl.DeletedAt().IsZero() || tpl.MetaID() != "" || tpl.RejectionReason() != "" {
		t.Errorf("template = %+v", tpl.Record())
	}
	b := tpl.Button()
	if b == nil || b.Label != "Ver na loja" {
		t.Fatalf("button = %+v", b)
	}
	b.Label = "changed"
	if tpl.Button().Label != "Ver na loja" {
		t.Error("Button returned the template's own value")
	}
	if !tpl.UsesName() || tpl.Preview(SampleName) != "Oi, Maria! Chegaram os kits de Natal. Veja na loja." {
		t.Errorf("Preview = %q", tpl.Preview(SampleName))
	}
	spec := validTemplate()
	spec.Body, spec.Button = "Chegaram os kits.", nil
	plain, _ := NewTemplate(spec, testNow)
	if plain.UsesName() || plain.Button() != nil {
		t.Error("a body with no {{1}} uses the name, or a button appeared")
	}
}

func TestMetaNameOf(t *testing.T) {
	t.Parallel()
	id, _ := shared.ParseID("01938b4e-0000-7000-8000-00000abcdef1")
	tests := []struct{ name, want string }{
		{"Novidades de Natal", "novidades_de_natal_0abcdef1"},
		{"Promoção  — Verão!", "promocao_verao_0abcdef1"},
		{"!!!", "modelo_0abcdef1"},
		{"  2026 Black Friday ", "2026_black_friday_0abcdef1"},
		{strings.Repeat("abc ", 20), "abc_abc_abc_abc_abc_abc_abc_abc_abc_abc_0abcdef1"},
	}
	for _, tt := range tests {
		if got := MetaNameOf(tt.name, id); got != tt.want {
			t.Errorf("MetaNameOf(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}
	spec := validTemplate()
	spec.ID = id
	tpl, _ := NewTemplate(spec, testNow)
	if tpl.MetaName() != "novidades_de_natal_0abcdef1" {
		t.Errorf("MetaName = %q", tpl.MetaName())
	}
}

func TestTemplateStatus(t *testing.T) {
	t.Parallel()
	all := []TemplateStatus{TemplatePending, TemplateApproved, TemplateRejected, TemplatePaused, TemplateDisabled}
	allowed := map[TemplateStatus][]TemplateStatus{
		TemplatePending:  {TemplateApproved, TemplateRejected},
		TemplateApproved: {TemplatePaused, TemplateDisabled},
		TemplatePaused:   {TemplateApproved, TemplateDisabled},
	}
	for _, from := range all {
		for _, to := range all {
			if got := from.CanMoveTo(to); got != slices.Contains(allowed[from], to) {
				t.Errorf("%s -> %s = %v", from, to, got)
			}
		}
		if got, err := ParseTemplateStatus(from.String()); err != nil || got != from {
			t.Errorf("ParseTemplateStatus(%q) = %q, %v", from, got, err)
		}
	}
	if _, err := ParseTemplateStatus("deleted"); !errors.Is(err, ErrInvalidTemplateStatus) {
		t.Errorf("error = %v", err)
	}
}

func templateIn(t *testing.T, s TemplateStatus) *Template {
	t.Helper()
	tpl, err := NewTemplate(validTemplate(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	path := map[TemplateStatus][]TemplateStatus{
		TemplateApproved: {TemplateApproved},
		TemplateRejected: {TemplateRejected},
		TemplatePaused:   {TemplateApproved, TemplatePaused},
		TemplateDisabled: {TemplateApproved, TemplateDisabled},
	}
	for _, to := range path[s] {
		if err := tpl.ApplyStatus(to, "motivo", testNow); err != nil {
			t.Fatal(err)
		}
	}
	return tpl
}

func TestTemplate_ApplyStatus(t *testing.T) {
	t.Parallel()
	later := testNow.Add(time.Hour)
	all := []TemplateStatus{TemplatePending, TemplateApproved, TemplateRejected, TemplatePaused, TemplateDisabled}
	for _, from := range all {
		for _, to := range all {
			t.Run(from.String()+" to "+to.String(), func(t *testing.T) {
				t.Parallel()
				tpl := templateIn(t, from)
				err := tpl.ApplyStatus(to, "  Texto fora da política. ", later)
				if !from.CanMoveTo(to) {
					if !errors.Is(err, ErrInvalidTransition) || tpl.Status() != from {
						t.Fatalf("error = %v, status = %s; want a refused move", err, tpl.Status())
					}
					return
				}
				if err != nil || tpl.Status() != to || tpl.UpdatedAt() != later {
					t.Fatalf("status = %s, error = %v", tpl.Status(), err)
				}
				want := "Texto fora da política."
				if to == TemplateApproved {
					want = ""
				}
				if tpl.RejectionReason() != want {
					t.Errorf("reason = %q", tpl.RejectionReason())
				}
			})
		}
	}
	tpl := templateIn(t, TemplatePending)
	if err := tpl.ApplyStatus("deleted", "", later); !errors.Is(err, ErrInvalidTemplateStatus) {
		t.Errorf("unknown status: %v", err)
	}
	long := strings.Repeat("é", maxReasonLength+5)
	if err := tpl.ApplyStatus(TemplateRejected, long, later); err != nil || len([]rune(tpl.RejectionReason())) != maxReasonLength {
		t.Errorf("long reason kept %d letters, %v", len([]rune(tpl.RejectionReason())), err)
	}
}

func TestTemplate_LinkDeleteAndSendable(t *testing.T) {
	t.Parallel()
	tpl := templateIn(t, TemplatePending)
	if err := tpl.LinkMeta("abc"); !hasField(err, "metaId") {
		t.Errorf("bad Meta id: %v", err)
	}
	if err := tpl.LinkMeta("1070001"); err != nil || tpl.MetaID() != "1070001" {
		t.Fatalf("LinkMeta: %v", err)
	}
	later := testNow.Add(time.Hour)
	tpl.Delete(later)
	tpl.Delete(later.Add(time.Hour))
	if tpl.DeletedAt() != later {
		t.Errorf("deleted at %v", tpl.DeletedAt())
	}
	tests := []struct {
		status TemplateStatus
		waba   string
		title  string
	}{
		{TemplateApproved, testWABA, ""},
		{TemplateApproved, "999", "Este modelo é de outra conta do WhatsApp."},
		{TemplateApproved, "", "Este modelo é de outra conta do WhatsApp."},
		{TemplatePaused, testWABA, "Este modelo foi pausado pela Meta."},
		{TemplateDisabled, testWABA, "Este modelo foi desativado pela Meta."},
		{TemplatePending, testWABA, "Este modelo ainda não foi aprovado pela Meta."},
		{TemplateRejected, testWABA, "Este modelo ainda não foi aprovado pela Meta."},
	}
	for _, tt := range tests {
		err := templateIn(t, tt.status).Sendable(tt.waba)
		var r *TemplateRefusal
		switch {
		case tt.title == "" && err != nil:
			t.Errorf("%s: %v", tt.status, err)
		case tt.title != "" && (!errors.As(err, &r) || r.Title != tt.title || !errors.Is(err, shared.ErrConflict)):
			t.Errorf("%s on %q: %v", tt.status, tt.waba, err)
		case tt.title != "" && !strings.Contains(err.Error(), tt.title):
			t.Errorf("Error() = %q", err.Error())
		}
	}
}

func TestRestoreTemplate(t *testing.T) {
	t.Parallel()
	tpl := templateIn(t, TemplatePaused)
	_ = tpl.LinkMeta("1070001")
	tpl.Delete(testNow)
	r := tpl.Record()
	back, err := RestoreTemplate(r)
	if err != nil || back.Status() != TemplatePaused || back.MetaID() != "1070001" || back.DeletedAt() != testNow ||
		back.RejectionReason() != "motivo" || back.Button().URL != r.Button.URL {
		t.Fatalf("restored = %+v, %v", back, err)
	}
	gone := r
	gone.CreatedBy = shared.UserID{}
	if back, err := RestoreTemplate(gone); err != nil || !back.CreatedBy().IsZero() {
		t.Errorf("a template whose author is gone: %v", err)
	}
	for i, mod := range []func(*TemplateRecord){
		func(r *TemplateRecord) { r.Status = "deleted" },
		func(r *TemplateRecord) { r.MetaID = "x" },
		func(r *TemplateRecord) { r.Body = "" },
	} {
		bad := tpl.Record()
		mod(&bad)
		if _, err := RestoreTemplate(bad); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("bad record %d: %v", i, err)
		}
	}
}
