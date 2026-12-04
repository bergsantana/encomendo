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
	testStaff  = shared.UserID{9}
	yes        = true
)

func validForm() Form {
	return Form{
		LeadgenID: "444", FormID: "f1", MetaAdID: "a1", AdID: shared.ID{7}, At: testNow.Add(-time.Minute),
		Name: " Maria Souza ", Phone: "+55 19 99999-8888", Email: "Maria@Example.com ",
		Answers: []Answer{{"full_name", "Maria Souza"}, {"city", "Campinas"}}, OptIn: &yes,
	}
}

func formLead(t *testing.T) *Lead {
	t.Helper()
	l, err := FromForm(testTenant, shared.ID{2}, validForm(), testNow)
	if err != nil {
		t.Fatal(err)
	}
	return l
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
		})
	}
}

func TestFromForm(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		mod     func(*Form)
		wantErr error
	}{
		{"valid", func(*Form) {}, nil},
		{"no email", func(f *Form) { f.Email = "" }, nil},
		{"a bad email is dropped", func(f *Form) { f.Email = "maria@" }, nil},
		{"a long name is cut", func(f *Form) { f.Name = strings.Repeat("a", 300) }, nil},
		{"no leadgen id", func(f *Form) { f.LeadgenID = "" }, shared.ErrInvalid},
		{"no name", func(f *Form) { f.Name = " \x01 " }, ErrNoName},
		{"a foreign phone", func(f *Form) { f.Phone = "+1 415 555 0100" }, ErrInvalidPhone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := validForm()
			tt.mod(&f)
			l, err := FromForm(testTenant, shared.ID{2}, f, testNow)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			if l.Status() != StatusNew || l.Source() != SourceMetaForm || l.Phone() != "5519999998888" || l.SourceAd() != f.AdID {
				t.Errorf("lead = %+v", l.Record())
			}
			if len([]rune(l.Name())) > maxNameLength || (f.Email == "maria@" && l.Email() != "") {
				t.Errorf("name %q email %q", l.Name(), l.Email())
			}
			e := l.NewEntries()
			if len(e) != 1 || e[0].Kind != EntryForm || e[0].LeadgenID != "444" || !e[0].At.Equal(f.At) || e[0].OptIn == nil {
				t.Errorf("entries = %+v", e)
			}
		})
	}
}

func TestFromForm_CleansTheAnswers(t *testing.T) {
	t.Parallel()
	f := validForm()
	f.Answers = []Answer{{"", "x"}, {"k\x00", strings.Repeat("é", 600) + "\x07"}, {"multi", "a\nb"}}
	for range 30 {
		f.Answers = append(f.Answers, Answer{"more", "v"})
	}
	l, err := FromForm(testTenant, shared.ID{2}, f, testNow)
	if err != nil {
		t.Fatal(err)
	}
	got := l.NewEntries()[0].Answers
	if len(got) != maxAnswers || got[0].Key != "k" || len([]rune(got[0].Value)) != maxAnswerLength || got[1].Value != "a\nb" {
		t.Errorf("answers = %d, first %q (%d runes), second %q", len(got), got[0].Key, len([]rune(got[0].Value)), got[1].Value)
	}
}

func TestJoinForm(t *testing.T) {
	t.Parallel()
	for _, from := range []Status{StatusNew, StatusTalking, StatusConverted, StatusLost} {
		t.Run(from.String(), func(t *testing.T) {
			t.Parallel()
			l := leadIn(t, from)
			f := validForm()
			f.LeadgenID, f.Name, f.Email = "555", "Maria S.", ""
			later := testNow.Add(time.Hour)
			back, err := l.JoinForm(f, later)
			if err != nil {
				t.Fatal(err)
			}
			want := from
			if from == StatusLost {
				want = StatusNew
			}
			if back != (from == StatusLost) || l.Status() != want || l.Name() != "Maria S." || l.Email() != "maria@example.com" || !l.LastActivity().Equal(later) {
				t.Errorf("back %v status %s name %q email %q", back, l.Status(), l.Name(), l.Email())
			}
			kinds := entryKinds(l)
			if back && !slices.Equal(kinds[len(kinds)-2:], []EntryKind{EntryForm, EntryStatus}) {
				t.Errorf("entries = %v", kinds)
			}
		})
	}
}

func TestNewByStaff(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		spec   StaffSpec
		fields []string
	}{
		{"valid", StaffSpec{Name: "Ana", Phone: "(92) 99123-4567", Email: "a@b.com", Note: "Direct do Instagram"}, nil},
		{"all wrong", StaffSpec{Name: strings.Repeat("a", 121), Phone: "123", Email: "x@", Note: strings.Repeat("n", 1001)},
			[]string{"name", "phone", "email", "note"}},
		{"empty", StaffSpec{}, []string{"name", "phone"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l, err := NewByStaff(testTenant, shared.ID{3}, testStaff, tt.spec, testNow)
			if tt.fields == nil {
				if err != nil || l.Phone() != "5592991234567" || l.Source() != SourceStaff || l.CreatedBy() != testStaff {
					t.Fatalf("lead %+v, err %v", l, err)
				}
				if !slices.Equal(entryKinds(l), []EntryKind{EntryCreated, EntryNote}) {
					t.Errorf("entries = %v", entryKinds(l))
				}
				return
			}
			var ve *shared.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("error = %v, want a ValidationError", err)
			}
			var got []string
			for _, f := range ve.Fields {
				got = append(got, f.Field)
			}
			if !slices.Equal(got, tt.fields) {
				t.Errorf("fields = %v, want %v", got, tt.fields)
			}
		})
	}
	if _, err := NewByStaff(testTenant, shared.ID{3}, shared.UserID{}, StaffSpec{Name: "A", Phone: "92991234567"}, testNow); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no author: %v", err)
	}
}

func TestLead_Move(t *testing.T) {
	t.Parallel()
	all := []Status{StatusTalking, StatusConverted, StatusLost}
	allowed := map[Status][]Status{
		StatusNew: {StatusTalking, StatusConverted, StatusLost}, StatusTalking: {StatusConverted, StatusLost},
		StatusConverted: {}, StatusLost: {StatusTalking},
	}
	later := testNow.Add(time.Hour)
	for from := range allowed {
		for _, to := range all {
			t.Run(from.String()+" to "+to.String(), func(t *testing.T) {
				t.Parallel()
				l := leadIn(t, from)
				changed, err := l.Move(to, testStaff, later)
				switch {
				case to == from:
					if err != nil || changed {
						t.Fatalf("same status: changed %v err %v", changed, err)
					}
				case slices.Contains(allowed[from], to):
					if err != nil || !changed || l.Status() != to || !l.LastActivity().Equal(later) {
						t.Fatalf("status %s, err %v", l.Status(), err)
					}
				default:
					var te *TransitionError
					if !errors.As(err, &te) || !errors.Is(err, ErrInvalidTransition) || !errors.Is(err, shared.ErrConflict) {
						t.Fatalf("error = %v, want a TransitionError", err)
					}
					want := map[bool]string{true: MsgConverted, false: MsgLostToTalking}[from == StatusConverted]
					if te.Title != want || l.Status() != from {
						t.Errorf("title %q status %s", te.Title, l.Status())
					}
				}
			})
		}
	}
	l := leadIn(t, StatusTalking)
	if _, err := l.Move(StatusNew, testStaff, later); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a move to new: %v", err)
	}
}

func TestLead_Convert(t *testing.T) {
	t.Parallel()
	for _, from := range []Status{StatusNew, StatusTalking, StatusLost} {
		l := leadIn(t, from)
		changed, err := l.Convert(shared.OrderID{5}, 231, testStaff, testNow)
		order, n := l.Order()
		if err != nil || !changed || l.Status() != StatusConverted || order != (shared.OrderID{5}) || n != 231 {
			t.Errorf("from %s: changed %v err %v order %v", from, changed, err, order)
		}
	}
	l := leadIn(t, StatusConverted)
	if changed, err := l.Convert(shared.OrderID{6}, 232, testStaff, testNow); err != nil || changed {
		t.Errorf("a converted lead: changed %v err %v", changed, err)
	}
	if order, _ := l.Order(); !order.IsZero() {
		t.Errorf("a lead converted by hand took the order %v", order)
	}
}

func TestLead_CorrectAndNote(t *testing.T) {
	t.Parallel()
	l := formLead(t)
	if err := l.Correct("Maria", "", testStaff, testNow); err != nil || l.Email() != "" || l.Name() != "Maria" {
		t.Fatalf("correct: %v, %q %q", err, l.Name(), l.Email())
	}
	if err := l.Correct("", "x@", testStaff, testNow); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a bad correction: %v", err)
	}
	if err := l.AddNote("  ", testStaff, testNow); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an empty note: %v", err)
	}
	if err := l.AddNote("Ligou", testStaff, testNow.Add(time.Hour)); err != nil || !l.LastActivity().Equal(testNow.Add(time.Hour)) {
		t.Errorf("a note: %v", err)
	}
	if !slices.Equal(entryKinds(l), []EntryKind{EntryForm, EntryEdited, EntryNote}) {
		t.Errorf("entries = %v", entryKinds(l))
	}
}

func TestLead_Anonymize(t *testing.T) {
	t.Parallel()
	l := formLead(t)
	if err := l.AddNote("Ligou", testStaff, testNow); err != nil {
		t.Fatal(err)
	}
	if !l.Anonymize(testStaff, testNow) || l.Name() != "" || l.Phone() != "" || l.Email() != "" || !l.Anonymized() || !l.ErasesEntries() {
		t.Fatalf("anonymized lead = %+v", l.Record())
	}
	for _, e := range l.NewEntries() {
		if e.Answers != nil || e.OptIn != nil || e.Text != "" {
			t.Errorf("entry %s kept data: %+v", e.Kind, e)
		}
	}
	if l.Anonymize(testStaff, testNow) {
		t.Error("an erased lead was erased again")
	}
	_, joinErr := l.JoinForm(validForm(), testNow)
	_, moveErr := l.Move(StatusLost, testStaff, testNow)
	_, convErr := l.Convert(shared.OrderID{5}, 1, testStaff, testNow)
	for _, err := range []error{joinErr, moveErr, convErr, l.Correct("A", "", testStaff, testNow), l.AddNote("x", testStaff, testNow)} {
		if !errors.Is(err, ErrAnonymized) || !errors.Is(err, shared.ErrConflict) {
			t.Errorf("a change of an erased lead: %v", err)
		}
	}
}

func TestLead_DueForErasure(t *testing.T) {
	t.Parallel()
	year := testNow.AddDate(0, RetentionMonths, 0)
	for _, tt := range []struct {
		status Status
		at     time.Time
		want   bool
	}{
		{StatusNew, year.Add(-time.Second), false}, {StatusNew, year, true}, {StatusLost, year, true},
		{StatusTalking, year.AddDate(1, 0, 0), true}, {StatusConverted, year.AddDate(5, 0, 0), false},
	} {
		if got := leadIn(t, tt.status).DueForErasure(tt.at); got != tt.want {
			t.Errorf("%s at %v: due %v, want %v", tt.status, tt.at, got, tt.want)
		}
	}
	l := formLead(t)
	l.Anonymize(shared.UserID{}, testNow)
	if l.DueForErasure(year) {
		t.Error("an erased lead is due again")
	}
}

func TestRestore(t *testing.T) {
	t.Parallel()
	r := formLead(t).Record()
	r.Version = 3
	l, err := Restore(r)
	if err != nil || l.Version() != 3 || len(l.NewEntries()) != 0 {
		t.Fatalf("restore: %v", err)
	}
	for name, mod := range map[string]func(*Record){
		"no version":              func(r *Record) { r.Version = 0 },
		"bad status":              func(r *Record) { r.Status = "won" },
		"no phone, not erased":    func(r *Record) { r.Phone = "" },
		"an order, not converted": func(r *Record) { r.Order = shared.OrderID{1} },
		"bad source":              func(r *Record) { r.Source = "x" },
	} {
		bad := r
		mod(&bad)
		if _, err := Restore(bad); !errors.Is(err, ErrInvalidRecord) {
			t.Errorf("%s: %v", name, err)
		}
	}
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

// leadIn returns a form lead moved to status through the allowed moves; a
// converted one is converted by hand, with no order.
func leadIn(t *testing.T, status Status) *Lead {
	t.Helper()
	l := formLead(t)
	if status != StatusNew {
		if _, err := l.Move(status, testStaff, testNow); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

func entryKinds(l *Lead) []EntryKind {
	var out []EntryKind
	for _, e := range l.NewEntries() {
		out = append(out, e.Kind)
	}
	return out
}
