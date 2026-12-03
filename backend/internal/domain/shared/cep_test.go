package shared

import (
	"slices"
	"testing"
)

func TestNormalizeCEP(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in     string
		want   string
		wantOK bool
	}{
		{"01310100", "01310100", true},
		{"01310-100", "01310100", true},
		{" 01310-100 ", "01310100", true},
		{"0131010", "", false},
		{"013101000", "", false},
		{"", "", false},
		{"abcdefgh", "", false},
	}
	for _, tt := range tests {
		got, ok := NormalizeCEP(tt.in)
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("NormalizeCEP(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestValidUF(t *testing.T) {
	t.Parallel()

	for _, uf := range UFs() {
		if !ValidUF(uf) {
			t.Errorf("ValidUF(%q) = false", uf)
		}
	}
	for _, bad := range []string{"", "sp", "XX", "SPP", "S", "São Paulo"} {
		if ValidUF(bad) {
			t.Errorf("ValidUF(%q) = true", bad)
		}
	}
}

func TestUFs_TwentySevenSortedAndACopy(t *testing.T) {
	t.Parallel()

	got := UFs()
	if len(got) != 27 {
		t.Fatalf("%d UFs, want 27", len(got))
	}
	if !slices.IsSorted(got) {
		t.Errorf("UFs not sorted: %v", got)
	}
	got[0] = "ZZ"
	if UFs()[0] == "ZZ" {
		t.Error("UFs returns the package's own slice")
	}
}
