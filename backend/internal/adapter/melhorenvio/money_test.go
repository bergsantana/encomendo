package melhorenvio_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
)

func TestParseCents(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		in   string
		want int64
	}{
		{"23.50", 2350}, {"23.5", 2350}, {"23", 2300}, {"0.05", 5}, {"0.5", 50}, {"0", 0}, {"0.00", 0},
		{"1234.05", 123405}, {"23.500", 2350}, {"23.5000", 2350}, {"007.10", 710}, {"-0.05", -5}, {" 9.99 ", 999},
		{"12.30", 1230}, {"0.29", 29}, {"1.15", 115}, {"4.35", 435}, {"19.99", 1999},
	} {
		got, err := melhorenvio.ParseCents(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("ParseCents(%q) = %d, %v; want %d", tc.in, got, err, tc.want)
		}
	}
}

func TestParseCents_RefusesWhatCouldBeRounded(t *testing.T) {
	t.Parallel()
	for _, in := range []string{
		"", " ", "abc", "1,50", "1.234", "0.001", "23.501", "1e2", "1E2", "--1", "+1", "1.", ".5", "1..2", "0x10",
		"99999999999999999999", "1.5.0", "R$ 10", strings.Repeat("9", 40),
	} {
		if got, err := melhorenvio.ParseCents(in); !errors.Is(err, melhorenvio.ErrBadNumber) {
			t.Errorf("ParseCents(%q) = %d, %v; want ErrBadNumber", in, got, err)
		}
	}
}

func TestFormatReais(t *testing.T) {
	t.Parallel()
	for cents, want := range map[int64]string{0: "0.00", 5: "0.05", 2350: "23.50", 123405: "1234.05", -5: "-0.05", -2350: "-23.50", 100: "1.00"} {
		if got := melhorenvio.FormatReais(cents); got != want {
			t.Errorf("FormatReais(%d) = %q, want %q", cents, got, want)
		}
	}
}

func TestGramsToKg(t *testing.T) {
	t.Parallel()
	for grams, want := range map[int]string{350: "0.350", 1: "0.001", 1000: "1.000", 1234: "1.234", 100000: "100.000", 0: "0.000"} {
		if got := melhorenvio.GramsToKg(grams); got != want {
			t.Errorf("GramsToKg(%d) = %q, want %q", grams, got, want)
		}
	}
}

func TestKgToGrams_RoundsAFractionOfAGramUp(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]int{"0.35": 350, "1": 1000, "0.3": 300, "0.7": 700, "0.0004": 1, "1.2345": 1235, "0.350": 350, "2.5": 2500} {
		got, err := melhorenvio.KgToGrams(in)
		if err != nil || got != want {
			t.Errorf("KgToGrams(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := melhorenvio.KgToGrams("x"); !errors.Is(err, melhorenvio.ErrBadNumber) {
		t.Errorf("KgToGrams(x) error = %v, want ErrBadNumber", err)
	}
}

func TestCmCeil(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]int{"11": 11, "30.2": 31, "30.0": 30, "0.1": 1, "7.99": 8} {
		got, err := melhorenvio.CmCeil(in)
		if err != nil || got != want {
			t.Errorf("CmCeil(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

// FuzzParseCents holds the contract of the money parser: it never panics, a
// number it accepts formats back to a text that parses to the same cents, and
// the cents never differ from the text's own digits (no float, no rounding).
func FuzzParseCents(f *testing.F) {
	for _, seed := range []string{"23.50", "0", "0.05", "-1.20", "1e2", "999999999999999", "1.234", "", ".", "00.10", "12345678901234567890"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		cents, err := melhorenvio.ParseCents(in)
		if err != nil {
			return
		}
		back := melhorenvio.FormatReais(cents)
		again, err := melhorenvio.ParseCents(back)
		if err != nil || again != cents {
			t.Fatalf("ParseCents(%q) = %d; formatted %q parses to %d, %v", in, cents, back, again, err)
		}
		// The text has no exponent, so a plain-decimal reading must agree.
		whole, frac, _ := strings.Cut(strings.TrimPrefix(strings.TrimSpace(in), "-"), ".")
		frac = (frac + "00")[:2]
		w, werr := strconv.ParseInt(whole, 10, 64)
		fr, ferr := strconv.ParseInt(frac, 10, 64)
		if werr != nil || ferr != nil {
			t.Fatalf("ParseCents(%q) accepted text whose digits do not parse: %v %v", in, werr, ferr)
		}
		want := w*100 + fr
		if strings.HasPrefix(strings.TrimSpace(in), "-") {
			want = -want
		}
		if cents != want {
			t.Fatalf("ParseCents(%q) = %d, digits say %d", in, cents, want)
		}
	})
}
