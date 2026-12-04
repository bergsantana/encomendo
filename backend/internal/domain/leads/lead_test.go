package leads

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	testNow    = time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	testTenant = shared.TenantID{1}
)

func validSpec() Spec {
	return Spec{
		TenantID: testTenant, ID: shared.ID{2}, Name: "Maria Souza", Phone: "(19) 99999-8888",
		Email:   "Maria@Example.com ",
		Answers: []Answer{{"city", "Campinas"}, {"model", "Harley"}},
		Source:  Source{LeadgenID: "444", FormID: "f1", MetaAdID: "a1"},
	}
}

func TestNormalizePhone(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		want    string
		wantErr error
	}{
		{"5519999998888", "5519999998888", nil},
		{"+55 19 99999-8888", "5519999998888", nil},
		{"(19) 99999-8888", "5519999998888", nil},
		{"19 3333-4444", "551933334444", nil},
		{"019999998888", "", ErrInvalidPhone},
		{"", "", ErrInvalidPhone},
		{"123", "", ErrInvalidPhone},
		{"+1 415 555 0100", "", ErrInvalidPhone},
		{"5509999998888", "", ErrInvalidPhone},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizePhone(tt.in)
			if got != tt.want || !errors.Is(err, tt.wantErr) {
				t.Errorf("NormalizePhone(%q) = %q, %v; want %q, %v", tt.in, got, err, tt.want, tt.wantErr)
			}
			if tt.wantErr != nil && !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("error does not match shared.ErrInvalid")
			}
		})
	}
}

func TestNew(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mod     func(*Spec)
		wantErr error
		field   string
	}{
		{"valid", func(*Spec) {}, nil, ""},
		{"no email", func(s *Spec) { s.Email = "" }, nil, ""},
		{"no answers", func(s *Spec) { s.Answers = nil }, nil, ""},
		{"no tenant", func(s *Spec) { s.TenantID = shared.TenantID{} }, shared.ErrInvalid, "source"},
		{"no leadgen id", func(s *Spec) { s.Source.LeadgenID = "" }, shared.ErrInvalid, "source"},
		{"empty name", func(s *Spec) { s.Name = " " }, shared.ErrInvalid, "name"},
		{"long name", func(s *Spec) { s.Name = strings.Repeat("a", 121) }, shared.ErrInvalid, "name"},
		{"bad email", func(s *Spec) { s.Email = "maria@" }, shared.ErrInvalid, "email"},
		{"too many answers", func(s *Spec) { s.Answers = make([]Answer, 21) }, shared.ErrInvalid, "answers"},
		{"answer without key", func(s *Spec) { s.Answers = []Answer{{"", "x"}} }, shared.ErrInvalid, "answers"},
		{"answer too long", func(s *Spec) { s.Answers = []Answer{{"k", strings.Repeat("a", 501)}} }, shared.ErrInvalid, "answers"},
		{"bad phone", func(s *Spec) { s.Phone = "12" }, ErrInvalidPhone, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			spec := validSpec()
			tt.mod(&spec)
			l, err := New(spec, testNow)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.field != "" {
				var ve *shared.ValidationError
				if !errors.As(err, &ve) || ve.Fields[0].Field != tt.field {
					t.Errorf("error = %v, want a ValidationError on %q", err, tt.field)
				}
			}
			if tt.wantErr == nil && (l.Status() != StatusNew || l.Phone() != "5519999998888" || l.Name() != strings.TrimSpace(spec.Name)) {
				t.Errorf("lead = %s %s %s", l.Status(), l.Phone(), l.Name())
			}
		})
	}
}

func TestNew_KeepsAnswerOrderAndNormalisesEmail(t *testing.T) {
	t.Parallel()
	l, err := New(validSpec(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	if l.Email() != "maria@example.com" {
		t.Errorf("Email() = %q", l.Email())
	}
	want := []Answer{{"city", "Campinas"}, {"model", "Harley"}}
	if !slices.Equal(l.Answers(), want) {
		t.Errorf("Answers() = %v, want %v", l.Answers(), want)
	}
	l.Answers()[0].Value = "changed"
	if l.Answers()[0].Value != "Campinas" {
		t.Error("Answers() returned the lead's own slice")
	}
}

func TestLead_Move(t *testing.T) {
	t.Parallel()
	all := []Status{StatusNew, StatusTalking, StatusConverted, StatusLost}
	allowed := map[Status][]Status{
		StatusNew:       {StatusTalking, StatusConverted, StatusLost},
		StatusTalking:   {StatusConverted, StatusLost},
		StatusConverted: {},
		StatusLost:      {StatusTalking},
	}
	later := testNow.Add(time.Hour)
	for _, from := range all {
		for _, to := range all {
			t.Run(from.String()+" to "+to.String(), func(t *testing.T) {
				t.Parallel()
				l := leadIn(t, from)
				err := l.Move(to, later)
				if slices.Contains(allowed[from], to) {
					if err != nil || l.Status() != to || l.UpdatedAt() != later {
						t.Fatalf("status = %s, error = %v", l.Status(), err)
					}
					return
				}
				if !errors.Is(err, ErrInvalidTransition) || !errors.Is(err, shared.ErrConflict) {
					t.Fatalf("error = %v, want ErrInvalidTransition", err)
				}
				if l.Status() != from || l.UpdatedAt() != testNow {
					t.Errorf("a refused move changed the lead to %s", l.Status())
				}
			})
		}
	}
}

// leadIn returns a lead moved to status through the allowed moves.
func leadIn(t *testing.T, status Status) *Lead {
	t.Helper()
	l, err := New(validSpec(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	path := map[Status][]Status{
		StatusNew: nil, StatusTalking: {StatusTalking},
		StatusConverted: {StatusConverted}, StatusLost: {StatusLost},
	}
	for _, s := range path[status] {
		if err := l.Move(s, testNow); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func TestParseStatus(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"new", "talking", "converted", "lost"} {
		if got, err := ParseStatus(s); err != nil || got.String() != s {
			t.Errorf("ParseStatus(%q) = %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "New", "won", " lost"} {
		if _, err := ParseStatus(s); !errors.Is(err, ErrInvalidStatus) {
			t.Errorf("ParseStatus(%q) error = %v, want ErrInvalidStatus", s, err)
		}
	}
}
