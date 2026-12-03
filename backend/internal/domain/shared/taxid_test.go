package shared

import (
	"strings"
	"testing"
)

func TestValidCPF(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"valid", "52998224725", true},
		{"valid ending in zero", "11144477735", true},
		{"second check digit wrong", "52998224724", false},
		{"first check digit wrong", "52998224735", false},
		{"repeated digits", "11111111111", false},
		{"all zeros", "00000000000", false},
		{"too short", "5299822472", false},
		{"too long", "529982247250", false},
		{"punctuation is not stripped", "529.982.247-25", false},
		{"letter", "5299822472A", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ValidCPF(tt.in); got != tt.want {
				t.Errorf("ValidCPF(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestValidCNPJ(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   string
		want bool
	}{
		{"valid", "11222333000181", true},
		// The Receita Federal's own example of an alphanumeric CNPJ (IN RFB 2229/2024).
		{"alphanumeric", "12ABC34501DE35", true},
		{"alphanumeric wrong check digit", "12ABC34501DE36", false},
		{"letter in a check digit", "12ABC34501DE3A", false},
		{"lower-case letters are not normalized", "12abc34501de35", false},
		{"second check digit wrong", "11222333000182", false},
		{"first check digit wrong", "11222333000191", false},
		{"repeated digits", "00000000000000", false},
		{"a cpf", "52998224725", false},
		{"too long", "112223330001810", false},
		{"punctuation is not stripped", "11.222.333/0001-81", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := ValidCNPJ(tt.in); got != tt.want {
				t.Errorf("ValidCNPJ(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestTaxIDChars(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, value string
		n           int
		letters     bool
		want        string
		ok          bool
	}{
		{"cpf with punctuation", "529.982.247-25", 11, false, "52998224725", true},
		{"cnpj alphanumeric, lower case", "12.abc.345/01de-35", 14, true, "12ABC34501DE35", true},
		{"letters refused without letters", "12ABC34501DE35", 14, false, "", false},
		{"letter in a check digit", "12ABC34501DE3A", 14, true, "", false},
		{"too short", "529.982.247-2", 11, false, "5299822472", false},
		{"other characters", "529,982,247-25", 11, false, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, ok := TaxIDChars(tt.value, tt.n, tt.letters)
			if ok != tt.ok || (ok && got != tt.want) {
				t.Errorf("TaxIDChars(%q) = %q, %v; want %q, %v", tt.value, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestDigits(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"529.982.247-25":     "52998224725",
		"(11) 91234-5678":    "11912345678",
		"01310-100":          "01310100",
		"abc":                "",
		"":                   "",
		"١٢٣ arabic digits":  "",
		"1\u00a02\u200b3 4a": "1234",
	} {
		if got := Digits(in); got != want {
			t.Errorf("Digits(%q) = %q, want %q", in, got, want)
		}
	}
}

// FuzzDigits checks that Digits keeps only ASCII digits, in order, and that
// ValidCPF and ValidCNPJ never panic on any input.
func FuzzDigits(f *testing.F) {
	for _, seed := range []string{"529.982.247-25", "", "12.ABC.345/01DE-35", "\xff\xfe", "١٢٣"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d := Digits(s)
		for i := range len(d) {
			if d[i] < '0' || d[i] > '9' {
				t.Fatalf("Digits(%q) = %q holds a non-digit", s, d)
			}
		}
		if Digits(d) != d {
			t.Fatalf("Digits is not idempotent on %q", s)
		}
		_ = ValidCPF(s)
		_ = ValidCNPJ(strings.ToUpper(s))
	})
}
