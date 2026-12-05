package campaigns

import (
	"slices"
	"strings"
	"testing"
)

func TestFirstName(t *testing.T) {
	t.Parallel()
	tests := []struct{ in, want string }{
		{"maria da silva", "Maria"},
		{"  João   Pedro ", "João"},
		{"\"Ana\", a vizinha", "Ana"},
		{"D'Ávila Souza", "D'Ávila"},
		{"Ana-Clara", "Ana-Clara"},
		{"", ""},
		{"   ", ""},
		{"123 Maria", ""},
		{"Ma2ria", ""},
		{"!!!", ""},
		{strings.Repeat("a", MaxFirstNameLength+1), ""},
		{strings.Repeat("a", MaxFirstNameLength), "A" + strings.Repeat("a", MaxFirstNameLength-1)},
	}
	for _, tt := range tests {
		if got := FirstName(tt.in); got != tt.want {
			t.Errorf("FirstName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if (Person{LeadName: "bia"}).FirstName() != "Bia" || (Person{CustomerName: "Ana", LeadName: "Bia"}).FirstName() != "Ana" {
		t.Error("Person.FirstName prefers the customer, then the Interessado")
	}
}

func TestIsStopWord(t *testing.T) {
	t.Parallel()
	stops := []string{"parar", "Parar", "PARAR", " parar ", "Parar.", "PARE!", "sair", "Stop", "cancelar", "Descadastrar", "pàrár", "  “Parar”  "}
	for _, s := range stops {
		if !IsStopWord(s) {
			t.Errorf("IsStopWord(%q) = false", s)
		}
	}
	others := []string{"", "não quero parar", "parar de enviar", "obrigado", "par ar", strings.Repeat(" ", 70) + "parar"}
	for _, s := range others {
		if IsStopWord(s) {
			t.Errorf("IsStopWord(%q) = true", s)
		}
	}
}

func TestPhoneVariants(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want []string
	}{
		{"551999998888", []string{"551999998888", "5519999998888"}},
		{"5519999998888", []string{"5519999998888", "551999998888"}},
		{"551933334444", []string{"551933334444"}},
		{"5519933334444", []string{"5519933334444"}},
		{"551950001111", []string{"551950001111"}},
		{"12345", nil},
		{"", nil},
	}
	for _, tt := range tests {
		if got := PhoneVariants(tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("PhoneVariants(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
	if !PhoneMatches("5519999998888", "551999998888") || !PhoneMatches("551999998888", "5519999998888") ||
		!PhoneMatches(testPhone, testPhone) || PhoneMatches(testPhone, "5519999998887") || PhoneMatches(testPhone, "x") {
		t.Error("PhoneMatches")
	}
}

func TestCanonicalPhone(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"551999998888":  "5519999998888", // a mobile without its ninth digit
		"5519999998888": "5519999998888",
		"551933334444":  "551933334444", // a landline stays
		"123":           "123",
	} {
		if got := CanonicalPhone(in); got != want {
			t.Errorf("CanonicalPhone(%q) = %q, want %q", in, got, want)
		}
	}
}

// One person with two aceites, one per form of the number, receives once;
// a recent message to either form rests both (ADR 0043, phase 5).
func TestSelect_NinthDigitTwinsCountOnce(t *testing.T) {
	t.Parallel()
	c, picks := Select([]Person{
		{Phone: "5519999998888", CustomerName: "Maria"},
		{Phone: "551999998888", LeadName: "Maria"},
	}, true)
	if c.InAudience != 1 || len(picks) != 1 || picks[0].Phone != "5519999998888" {
		t.Errorf("count = %+v, picks = %+v", c, picks)
	}
	c, picks = Select([]Person{
		{Phone: "5519999998888", CustomerName: "Maria"},
		{Phone: "551999998888", LeadName: "Maria", Recent: true},
	}, true)
	if c.SkippedRecent != 1 || len(picks) != 0 {
		t.Errorf("rest by the twin: count = %+v, picks = %+v", c, picks)
	}
}
