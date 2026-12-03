package shipping

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// tableOf builds rules through Settings so the tests use the real validation.
func tableOf(t *testing.T, in ...RuleInput) []Rule {
	t.Helper()
	s := NewSettings(testTenant)
	if err := s.ReplaceRules(in, sequentialIDs()); err != nil {
		t.Fatal(err)
	}
	return s.Rules()
}

func TestRule_Matches(t *testing.T) {
	t.Parallel()

	rules := tableOf(t,
		RuleInput{Label: "Brasil", Region: RegionAll},
		RuleInput{Label: "SP e RJ", Region: RegionStates, States: []string{"SP", "RJ"}},
		RuleInput{Label: "Centro", Region: RegionCEPRanges, CEPRanges: []CEPRange{{"01000-000", "01399-999"}, {"20000000", "20000000"}}},
	)
	tests := []struct {
		name string
		cep  string
		want [3]bool // all, states, ranges
	}{
		{"centro de SP", "01310-100", [3]bool{true, true, true}},
		{"first of the range", "01000000", [3]bool{true, true, true}},
		{"last of the range", "01399999", [3]bool{true, true, true}},
		{"one past the range", "01400000", [3]bool{true, true, false}},
		{"one before the range", "00999999", [3]bool{true, false, false}},
		{"single CEP range", "20000000", [3]bool{true, true, true}},
		{"next to the single CEP", "20000001", [3]bool{true, true, false}},
		{"RJ", "22041-001", [3]bool{true, true, false}},
		{"DF", "70040-010", [3]bool{true, false, false}},
		{"a gap no state owns", "00500000", [3]bool{true, false, false}},
		{"not a CEP", "123", [3]bool{false, false, false}},
		{"empty", "", [3]bool{false, false, false}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for i, r := range rules {
				if got := r.Matches(tt.cep); got != tt.want[i] {
					t.Errorf("%s.Matches(%q) = %v, want %v", r.Label(), tt.cep, got, tt.want[i])
				}
			}
		})
	}
}

func TestRule_Specificity(t *testing.T) {
	t.Parallel()

	rules := tableOf(t,
		RuleInput{Label: "A", Region: RegionAll},
		RuleInput{Label: "B", Region: RegionStates, States: []string{"SP"}},
		RuleInput{Label: "C", Region: RegionCEPRanges, CEPRanges: []CEPRange{{"01000000", "01999999"}}},
	)
	for i, want := range []int{1, 2, 3} {
		if got := rules[i].Specificity(); got != want {
			t.Errorf("%s: Specificity = %d, want %d", rules[i].Label(), got, want)
		}
	}
}

func TestTableOptions_SpecificityAndFree(t *testing.T) {
	t.Parallel()

	rules := tableOf(t,
		RuleInput{Label: "Brasil", Region: RegionAll, PriceCents: 5000, Days: 9},
		RuleInput{Label: "Sudeste", Region: RegionStates, States: []string{"SP", "RJ"}, PriceCents: 2500, Days: 4},
		RuleInput{Label: "Mesmo estado", Region: RegionStates, States: []string{"SP"}, PriceCents: 2000, Days: 3},
		RuleInput{Label: "Centro", Region: RegionCEPRanges, CEPRanges: []CEPRange{{"01000000", "01399999"}}, PriceCents: 1000, Days: 1},
		RuleInput{Label: "Centro expresso", Region: RegionCEPRanges, CEPRanges: []CEPRange{{"01300000", "01399999"}}, PriceCents: 1800, Days: 0, FreeAbove: ptr(int64(30000))},
	)
	cart := money

	t.Run("a CEP range beats the UF and all of Brazil, and two ranges make two options", func(t *testing.T) {
		t.Parallel()
		opts := TableOptions(rules, "01310100", cart(10000))
		if len(opts) != 2 || opts[0].ServiceName != "Centro" || opts[1].ServiceName != "Centro expresso" {
			t.Fatalf("options = %+v", opts)
		}
		if opts[0].Source != SourceTable || opts[0].Carrier != "" || opts[0].CarrierName != "" || opts[0].Price.Cents() != 1000 || opts[0].Days != 1 || opts[0].Free {
			t.Errorf("option = %+v", opts[0])
		}
		if opts[0].ID != RuleOptionID(rules[3].ID()) || opts[0].Service != rules[3].ID().String() {
			t.Errorf("ids = %q %q", opts[0].ID, opts[0].Service)
		}
	})
	t.Run("the UF beats all of Brazil", func(t *testing.T) {
		t.Parallel()
		opts := TableOptions(rules, "02000000", cart(10000)) // SP, outside the centro ranges
		if len(opts) != 2 || opts[0].ServiceName != "Sudeste" || opts[1].ServiceName != "Mesmo estado" {
			t.Fatalf("options = %+v", opts)
		}
	})
	t.Run("a UF rule matches by the CEP's UF", func(t *testing.T) {
		t.Parallel()
		opts := TableOptions(rules, "22041001", cart(10000)) // RJ
		if len(opts) != 1 || opts[0].ServiceName != "Sudeste" {
			t.Fatalf("options = %+v", opts)
		}
	})
	t.Run("all of Brazil is the last resort", func(t *testing.T) {
		t.Parallel()
		opts := TableOptions(rules, "70040010", cart(10000)) // DF
		if len(opts) != 1 || opts[0].ServiceName != "Brasil" || opts[0].Price.Cents() != 5000 {
			t.Fatalf("options = %+v", opts)
		}
	})
	t.Run("free above applies at the value and above, never below", func(t *testing.T) {
		t.Parallel()
		for value, wantFree := range map[int64]bool{29999: false, 30000: true, 30001: true} {
			opts := TableOptions(rules, "01310100", cart(value))
			express := opts[1]
			if express.Free != wantFree || (express.Price.Cents() == 0) != wantFree || (!wantFree && express.Price.Cents() != 1800) {
				t.Errorf("value %d: express = %+v", value, express)
			}
		}
	})
	t.Run("no match and no rules", func(t *testing.T) {
		t.Parallel()
		if got := TableOptions(nil, "01310100", cart(1)); len(got) != 0 {
			t.Errorf("options of an empty table = %v", got)
		}
		if got := TableOptions(rules, "bad", cart(1)); len(got) != 0 {
			t.Errorf("options of a bad CEP = %v", got)
		}
	})
}

func TestTableOptions_IgnoresATypedState(t *testing.T) {
	t.Parallel()

	// H1: the table has no way to be given a UF; a CEP of Rio never matches a São Paulo rule.
	rules := tableOf(t, RuleInput{Label: "SP", Region: RegionStates, States: []string{"SP"}})
	if got := TableOptions(rules, "22041001", money(100)); len(got) != 0 {
		t.Errorf("a Rio CEP matched a São Paulo rule: %+v", got)
	}
}

func TestRule_FreeAboveInAnotherCurrencyIsNeverFree(t *testing.T) {
	t.Parallel()

	rules := tableOf(t, RuleInput{Label: "X", Region: RegionAll, PriceCents: 900, FreeAbove: ptr(int64(100))})
	usd, err := shared.NewMoney(1_000_000, "USD")
	if err != nil {
		t.Fatal(err)
	}
	if got := TableOptions(rules, "01310100", usd); got[0].Free {
		t.Error("a cart in USD unlocked a BRL free-above")
	}
}
