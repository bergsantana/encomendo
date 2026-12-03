package shipping

import (
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestCEPStates_TableCoversEveryUF(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}
	for _, r := range CEPStates() {
		if !shared.ValidUF(r.UF) {
			t.Errorf("range of unknown UF %q", r.UF)
		}
		seen[r.UF] = true
	}
	for _, uf := range shared.UFs() {
		if !seen[uf] {
			t.Errorf("no CEP range for %s", uf)
		}
	}
}

func TestCEPStates_SortedDisjointAndWellFormed(t *testing.T) {
	t.Parallel()

	rs := CEPStates()
	for i, r := range rs {
		if n, ok := shared.NormalizeCEP(r.From); !ok || n != r.From {
			t.Errorf("%s from %q is not 8 digits", r.UF, r.From)
		}
		if n, ok := shared.NormalizeCEP(r.To); !ok || n != r.To {
			t.Errorf("%s to %q is not 8 digits", r.UF, r.To)
		}
		if r.From > r.To {
			t.Errorf("%s: from %s is after to %s", r.UF, r.From, r.To)
		}
		if i > 0 && rs[i-1].To >= r.From {
			t.Errorf("%s %s-%s overlaps or is out of order after %s %s-%s", r.UF, r.From, r.To, rs[i-1].UF, rs[i-1].From, rs[i-1].To)
		}
	}
	if !slices.IsSortedFunc(rs, func(a, b CEPStateRange) int {
		if a.From < b.From {
			return -1
		}
		if a.From > b.From {
			return 1
		}
		return 0
	}) {
		t.Error("table is not sorted by From")
	}
	rs[0].UF = "ZZ"
	if CEPStates()[0].UF == "ZZ" {
		t.Error("CEPStates returns the package's own slice")
	}
}

func TestStateOfCEP(t *testing.T) {
	t.Parallel()

	tests := []struct{ cep, want string }{
		{"01310-100", "SP"}, {"01000000", "SP"}, {"19999999", "SP"}, {"20000000", "RJ"}, {"20040-020", "RJ"},
		{"29000000", "ES"}, {"30140-071", "MG"}, {"40010-000", "BA"}, {"49000000", "SE"}, {"50030-230", "PE"},
		{"57000000", "AL"}, {"58000000", "PB"}, {"59000000", "RN"}, {"60175-047", "CE"}, {"64000000", "PI"},
		{"65000000", "MA"}, {"66010-000", "PA"}, {"68900000", "AP"}, {"69005-010", "AM"}, {"69301-000", "RR"},
		{"69400000", "AM"}, {"69900-000", "AC"}, {"70040-010", "DF"}, {"72800000", "GO"}, {"73000000", "DF"},
		{"74000-000", "GO"}, {"76800000", "RO"}, {"77001-000", "TO"}, {"78005-000", "MT"}, {"78900000", "RO"},
		{"79002-000", "MS"}, {"80010-000", "PR"}, {"88010-000", "SC"}, {"90010-000", "RS"}, {"99999999", "RS"},
		{"00999999", ""}, {"00000000", ""}, {"77996000", ""}, {"12", ""}, {"", ""}, {"abcdefgh", ""},
	}
	for _, tt := range tests {
		if got := StateOfCEP(tt.cep); got != tt.want {
			t.Errorf("StateOfCEP(%q) = %q, want %q", tt.cep, got, tt.want)
		}
	}
}

func TestCheckStateMatchesCEP(t *testing.T) {
	t.Parallel()

	if err := CheckStateMatchesCEP("01310-100", "SP", "address.state"); err != nil {
		t.Errorf("a matching state = %v", err)
	}
	assertField(t, CheckStateMatchesCEP("01310100", "RJ", "address.state"), "address.state", "O estado não confere com o CEP.")
	assertField(t, CheckStateMatchesCEP("01310100", "", "address.state"), "address.state", "O estado não confere com o CEP.")
	if err := CheckStateMatchesCEP("00500000", "SP", "address.state"); err != nil {
		t.Errorf("a CEP no state owns cannot be checked: %v", err)
	}
}
