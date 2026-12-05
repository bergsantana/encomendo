package charge

import (
	"errors"
	"math"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewAnticipationTable(t *testing.T) {
	t.Parallel()

	r := tableRates(t)
	if r.OneBP() != 200 || r.InstallmentBP() != 249 || r.Source() != AnticipationFromTable || r.Suspect() {
		t.Errorf("table = %+v", r)
	}
	for n, want := range map[int]int{1: 200, 2: 249, 12: 249} {
		if got, ok := r.BasisPoints(n); !ok || got != want {
			t.Errorf("BasisPoints(%d) = %d %v, want %d", n, got, ok, want)
		}
	}
	for _, n := range []int{0, 13} {
		if _, ok := r.BasisPoints(n); ok {
			t.Errorf("BasisPoints(%d) ok", n)
		}
	}
	if _, ok := (AnticipationRates{}).BasisPoints(1); ok {
		t.Error("the zero rates gave a rate")
	}
	for _, bad := range [][2]int{{0, 249}, {200, 0}, {-1, 249}, {401, 249}, {200, 401}} {
		if _, err := NewAnticipationTable(bad[0], bad[1]); !errors.Is(err, ErrInvalidAnticipationRates) || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("NewAnticipationTable(%d, %d) = %v", bad[0], bad[1], err)
		}
	}
	if r, err := NewAnticipationTable(1, MaxAnticipationBasisPoints); err != nil || r.InstallmentBP() != 400 {
		t.Errorf("the bounds: %+v, %v", r, err)
	}
}

// ADR 0048 choice F: a reported rate missing, zero or above 4% ao mês is
// replaced by the table; above 4% also warns the owner. Anything the
// table priced reads "(estimado)".
func TestResolveAnticipation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		reported ReportedAnticipation
		one, n   int
		source   AnticipationSource
		suspect  bool
	}{
		{"both reported", ReportedAnticipation{180, 230}, 180, 230, AnticipationFromAsaas, false},
		{"exactly 4%", ReportedAnticipation{400, 400}, 400, 400, AnticipationFromAsaas, false},
		{"none reported", ReportedAnticipation{}, 200, 249, AnticipationFromTable, false},
		{"1x missing", ReportedAnticipation{0, 230}, 200, 230, AnticipationFromTable, false},
		{"parcelado missing", ReportedAnticipation{180, 0}, 180, 249, AnticipationFromTable, false},
		{"negative", ReportedAnticipation{-5, 230}, 200, 230, AnticipationFromTable, false},
		{"1x above 4%", ReportedAnticipation{401, 230}, 200, 230, AnticipationFromTable, true},
		{"parcelado above 4%", ReportedAnticipation{180, 1_000}, 180, 249, AnticipationFromTable, true},
		{"both above 4%", ReportedAnticipation{900, 900}, 200, 249, AnticipationFromTable, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ResolveAnticipation(tc.reported, tableRates(t))
			if got.OneBP() != tc.one || got.InstallmentBP() != tc.n || got.Source() != tc.source || got.Suspect() != tc.suspect {
				t.Errorf("ResolveAnticipation(%+v) = %+v", tc.reported, got)
			}
			if _, ok := got.BasisPoints(1); !ok {
				t.Error("the resolved rates are not usable")
			}
		})
	}
}

// ADR 0048 choice G: ⌈amount × r(n) × (n + 1) ÷ 20000⌉.
func TestAnticipationEstimate(t *testing.T) {
	t.Parallel()

	rates := tableRates(t)
	tests := []struct {
		name   string
		amount int64
		n      int
		want   int64
	}{
		{"R$ 1.000,00 in 1x at 2,00%", 100_000, 1, 2_000},
		{"R$ 1.000,00 in 3x at 2,49%", 100_000, 3, 4_980},
		// 100000 × 249 × 13 ÷ 20000 = 16185.
		{"R$ 1.000,00 in 12x at 2,49%", 100_000, 12, 16_185},
		// 1 × 200 × 2 ÷ 20000 = 0,02: rounded up to a cent.
		{"one cent", 1, 1, 1},
		{"zero", 0, 12, 0},
		// 31797 × 249 × 4 ÷ 20000 = 1583,49.
		{"rounds up", 31_797, 3, 1_584},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := AnticipationEstimate(brl(t, tc.amount), tc.n, rates)
			if err != nil || got.Cents() != tc.want || got.Currency() != "BRL" {
				t.Errorf("AnticipationEstimate = %v, %v; want %d", got, err, tc.want)
			}
		})
	}
}

func TestAnticipationEstimate_Bounds(t *testing.T) {
	t.Parallel()

	most, err := NewAnticipationTable(MaxAnticipationBasisPoints, MaxAnticipationBasisPoints)
	if err != nil {
		t.Fatal(err)
	}
	// The product is taken in 128 bits: ⌈MaxInt64 × 400 × 13 ÷ 20000⌉.
	if got, err := AnticipationEstimate(brl(t, math.MaxInt64), 12, most); err != nil || got.Cents() != 2_398_076_729_582_241_710 {
		t.Errorf("largest amount: %v, %v", got, err)
	}
	if _, err := AnticipationEstimate(brl(t, -1), 1, most); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("negative: %v", err)
	}
	for _, n := range []int{0, 13} {
		var ve *shared.ValidationError
		if _, err := AnticipationEstimate(brl(t, 100), n, most); !errors.As(err, &ve) {
			t.Errorf("%dx: %v", n, err)
		}
	}
	if _, err := AnticipationEstimate(brl(t, 100), 1, AnticipationRates{}); !errors.Is(err, ErrInvalidAnticipationRates) {
		t.Errorf("zero rates: %v", err)
	}
}

func TestAnticipationSettings_Valid(t *testing.T) {
	t.Parallel()

	for p, want := range map[AnticipationPayer]bool{"store": true, "client": true, "": false, "loja": false} {
		if p.Valid() != want {
			t.Errorf("AnticipationPayer(%q).Valid() = %v", p, !want)
		}
	}
	for s, want := range map[AnticipationSource]bool{"asaas": true, "table": true, "": false, "estimado": false} {
		if s.Valid() != want {
			t.Errorf("AnticipationSource(%q).Valid() = %v", s, !want)
		}
	}
}
