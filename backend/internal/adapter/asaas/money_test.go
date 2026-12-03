package asaas_test

import (
	"encoding/json"
	"fmt"
	"math/big"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
)

func TestParseCents(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want int64
		bad  bool
	}{
		{in: "189.9", want: 18990},
		{in: "189.90", want: 18990},
		{in: "100", want: 10000},
		{in: "0.29", want: 29},
		{in: "0.1", want: 10},
		{in: "0.07", want: 7},
		{in: "33.33", want: 3333},
		{in: "1.005", want: 101}, // half up: a float would say 100
		{in: "2.675", want: 268}, // 2.675 is 2.67499999… as a float
		{in: "1.004", want: 100},
		{in: "-5", want: -500},
		{in: "-0.005", want: -1}, // half away from zero
		{in: "1e2", want: 10000},
		{in: "1.5E1", want: 1500},
		{in: "0", want: 0},
		{in: "", want: 0}, // a null field
		{in: "123456789012.34", want: 12345678901234},
		{in: "abc", bad: true},
		{in: "1.", bad: true},
		{in: ".5", bad: true},
		{in: "1e99", bad: true},
		{in: "NaN", bad: true},
		{in: "1,5", bad: true},
		{in: "0x10", bad: true},
		{in: "99999999999999999999", bad: true}, // overflows int64 cents
		{in: "1" + string(make([]byte, 50)), bad: true},
	}
	for _, tt := range tests {
		got, err := asaas.ParseCents(json.Number(tt.in))
		if tt.bad {
			if err == nil {
				t.Errorf("ParseCents(%q) = %d, want an error", tt.in, got)
			}
			continue
		}
		if err != nil || got != tt.want {
			t.Errorf("ParseCents(%q) = %d, %v; want %d", tt.in, got, err, tt.want)
		}
	}
}

func TestParseBasisPoints(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]int{"2.99": 299, "3.49": 349, "3.99": 399, "0.99": 99, "4.29": 429, "2": 200, "2.999": 300} {
		got, err := asaas.ParseBasisPoints(json.Number(in))
		if err != nil || got != want {
			t.Errorf("ParseBasisPoints(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func TestFormatCents(t *testing.T) {
	t.Parallel()
	for cents, want := range map[int64]string{0: "0.00", 5: "0.05", 190: "1.90", 18990: "189.90", 100000: "1000.00", -250: "-2.50", -5: "-0.05"} {
		if got := asaas.FormatCents(cents); string(got) != want {
			t.Errorf("FormatCents(%d) = %s, want %s", cents, got, want)
		}
	}
}

// FuzzMoney checks the two directions against each other and against exact
// rational arithmetic: what is written parses back to the same cents, and
// any number that parses equals the rounded exact value.
func FuzzMoney(f *testing.F) {
	for _, s := range []string{"189.9", "0.29", "1.005", "-5", "1e2", "33.33", "100"} {
		f.Add(s, int64(18990))
	}
	f.Fuzz(func(t *testing.T, text string, cents int64) {
		if cents > 1<<53 || cents < -(1<<53) {
			cents %= 1 << 53
		}
		// Written cents read back as themselves.
		back, err := asaas.ParseCents(asaas.FormatCents(cents))
		if err != nil || back != cents {
			t.Fatalf("ParseCents(FormatCents(%d)) = %d, %v", cents, back, err)
		}
		// A parsed number is the exact value rounded half away from zero.
		got, err := asaas.ParseCents(json.Number(text))
		if err != nil {
			return
		}
		r, ok := new(big.Rat).SetString(text)
		if !ok {
			if text != "" {
				t.Fatalf("ParseCents accepted %q, which big.Rat rejects", text)
			}
			return
		}
		r.Mul(r, big.NewRat(100, 1))
		want := roundHalfAway(r)
		if want != got {
			t.Fatalf("ParseCents(%q) = %d, want %d", text, got, want)
		}
	})
}

func roundHalfAway(r *big.Rat) int64 {
	neg := r.Sign() < 0
	abs := new(big.Rat).Abs(r)
	abs.Add(abs, big.NewRat(1, 2))
	q := new(big.Int).Quo(abs.Num(), abs.Denom())
	n := q.Int64()
	if neg {
		return -n
	}
	return n
}

func ExampleParseCents() {
	cents, _ := asaas.ParseCents("189.9")
	fmt.Println(cents, asaas.FormatCents(cents))
	// Output: 18990 189.90
}
