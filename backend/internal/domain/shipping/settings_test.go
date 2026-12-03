package shipping

import (
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestSettings_Defaults(t *testing.T) {
	t.Parallel()

	s := NewSettings(testTenant)
	if _, ok := s.Origin(); ok || !s.DeclareValue() || len(s.Rules()) != 0 || s.Version() != 1 || s.Tenant() != testTenant {
		t.Errorf("new settings = %+v", s.Record())
	}
	if err := s.CheckVersion(1); err != nil {
		t.Error(err)
	}
	if err := s.CheckVersion(2); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("CheckVersion(2) = %v", err)
	}
}

func TestSettings_OriginAndSwitch(t *testing.T) {
	t.Parallel()

	s := NewSettings(testTenant)
	o, err := NewOrigin(goodOrigin())
	if err != nil {
		t.Fatal(err)
	}
	s.SetOrigin(&o)
	o.Name = "changed after the fact"
	if got, ok := s.Origin(); !ok || got.Name != "Alta RPM Motos" {
		t.Errorf("Origin = %+v, %v; want a copy", got, ok)
	}
	s.SetDeclareValue(false)
	if s.DeclareValue() {
		t.Error("DeclareValue still on")
	}
	s.SetOrigin(nil)
	if _, ok := s.Origin(); ok {
		t.Error("origin not cleared")
	}
}

func TestSettings_ReplaceRules_KeepsAndAssignsIds(t *testing.T) {
	t.Parallel()

	s := NewSettings(testTenant)
	ids := sequentialIDs()
	in := []RuleInput{
		{Label: "Local", Region: RegionStates, States: []string{"sp"}, PriceCents: 1500, Days: 2},
		{Label: "Brasil", Region: RegionAll, PriceCents: 4000, Days: 8, FreeAbove: ptr(int64(30000))},
	}
	if err := s.ReplaceRules(in, ids); err != nil {
		t.Fatal(err)
	}
	rules := s.Rules()
	if len(rules) != 2 || rules[0].ID().IsZero() || rules[0].ID() == rules[1].ID() {
		t.Fatalf("rules = %+v", rules)
	}
	if got := rules[0].States(); len(got) != 1 || got[0] != "SP" {
		t.Errorf("States = %v, want SP in capitals", got)
	}
	if fa, ok := rules[1].FreeAbove(); !ok || fa.Cents() != 30000 {
		t.Errorf("FreeAbove = %v, %v", fa, ok)
	}

	// Saving the form back: known ids stay, a stranger's id and a repeat are replaced.
	back := []RuleInput{rules[1].Input(), rules[0].Input(), {ID: rules[0].ID(), Label: "Repetida", Region: RegionAll}, {ID: ids(), Label: "Estranha", Region: RegionAll}}
	if err := s.ReplaceRules(back, ids); err != nil {
		t.Fatal(err)
	}
	got := s.Rules()
	if got[0].ID() != rules[1].ID() || got[1].ID() != rules[0].ID() {
		t.Errorf("known ids changed: %v %v", got[0].ID(), got[1].ID())
	}
	seen := map[shared.ShippingRuleID]bool{}
	for _, r := range got {
		if r.ID().IsZero() || seen[r.ID()] {
			t.Errorf("repeated or zero id %v", r.ID())
		}
		seen[r.ID()] = true
	}
	if got[2].ID() == rules[0].ID() {
		t.Error("a repeated id was kept twice")
	}
}

func TestSettings_ReplaceRules_Messages(t *testing.T) {
	t.Parallel()

	good := RuleInput{Label: "Local", Region: RegionAll, PriceCents: 1000, Days: 3}
	tests := []struct {
		name    string
		mutate  func(*RuleInput)
		field   string
		message string
	}{
		{"label empty", func(r *RuleInput) { r.Label = " " }, "rules[0].label", "Informe o nome da regra."},
		{"label long", func(r *RuleInput) { r.Label = strings.Repeat("a", 41) }, "rules[0].label", "Use um nome de até 40 caracteres."},
		{"region unknown", func(r *RuleInput) { r.Region = "moon" }, "rules[0].region", "Escolha a região."},
		{"region empty", func(r *RuleInput) { r.Region = "" }, "rules[0].region", "Escolha a região."},
		{"states none", func(r *RuleInput) { r.Region = RegionStates }, "rules[0].states", "Escolha ao menos uma UF."},
		{"states unknown", func(r *RuleInput) { r.Region, r.States = RegionStates, []string{"SP", "XX"} }, "rules[0].states", "Escolha UFs da lista."},
		{"states repeated", func(r *RuleInput) { r.Region, r.States = RegionStates, []string{"SP", "sp"} }, "rules[0].states", "Esta UF já está na regra."},
		{"ranges none", func(r *RuleInput) { r.Region = RegionCEPRanges }, "rules[0].cepRanges", "Informe ao menos uma faixa de CEP."},
		{"ranges too many", func(r *RuleInput) {
			r.Region = RegionCEPRanges
			r.CEPRanges = make([]CEPRange, 21)
		}, "rules[0].cepRanges", "Use até 20 faixas de CEP."},
		{"range from bad", func(r *RuleInput) {
			r.Region, r.CEPRanges = RegionCEPRanges, []CEPRange{{"123", "01310100"}}
		}, "rules[0].cepRanges[0].from", "Confira o CEP: use 8 dígitos."},
		{"range to bad", func(r *RuleInput) {
			r.Region, r.CEPRanges = RegionCEPRanges, []CEPRange{{"01310100", "x"}}
		}, "rules[0].cepRanges[0].to", "Confira o CEP: use 8 dígitos."},
		{"range reversed", func(r *RuleInput) {
			r.Region, r.CEPRanges = RegionCEPRanges, []CEPRange{{"02000000", "01000000"}}
		}, "rules[0].cepRanges[0]", "O CEP inicial vem antes do final."},
		{"price negative", func(r *RuleInput) { r.PriceCents = -1 }, "rules[0].priceCents", "Use um frete de R$ 0,00 a R$ 10.000,00."},
		{"price too high", func(r *RuleInput) { r.PriceCents = MaxRuleCents + 1 }, "rules[0].priceCents", "Use um frete de R$ 0,00 a R$ 10.000,00."},
		{"days negative", func(r *RuleInput) { r.Days = -1 }, "rules[0].days", "Use de 0 a 60 dias úteis."},
		{"days too many", func(r *RuleInput) { r.Days = 61 }, "rules[0].days", "Use de 0 a 60 dias úteis."},
		{"free above zero", func(r *RuleInput) { r.FreeAbove = ptr(int64(0)) }, "rules[0].freeAboveCents", "Use um valor maior que zero."},
		{"free above huge", func(r *RuleInput) { r.FreeAbove = ptr(int64(100_000_000_001)) }, "rules[0].freeAboveCents", "Use um valor maior que zero."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			s := NewSettings(testTenant)
			r := good
			tt.mutate(&r)
			err := s.ReplaceRules([]RuleInput{r}, sequentialIDs())
			assertField(t, err, tt.field, tt.message)
			if len(s.Rules()) != 0 {
				t.Error("the table changed on an error")
			}
		})
	}
}

func TestSettings_ReplaceRules_Limits(t *testing.T) {
	t.Parallel()

	s := NewSettings(testTenant)
	many := make([]RuleInput, MaxRules+1)
	for i := range many {
		many[i] = RuleInput{Label: "R", Region: RegionAll}
	}
	assertField(t, s.ReplaceRules(many, sequentialIDs()), "rules", "Use até 30 regras.")
	if err := s.ReplaceRules(many[:MaxRules], sequentialIDs()); err != nil || len(s.Rules()) != MaxRules {
		t.Errorf("30 rules = %v", err)
	}
	ranges := make([]CEPRange, MaxCEPRanges)
	for i := range ranges {
		ranges[i] = CEPRange{"01000000", "01999999"}
	}
	if err := s.ReplaceRules([]RuleInput{{Label: "Faixas", Region: RegionCEPRanges, CEPRanges: ranges}}, sequentialIDs()); err != nil {
		t.Errorf("20 ranges = %v", err)
	}
	if err := s.ReplaceRules([]RuleInput{{Label: "Edge", Region: RegionAll, PriceCents: MaxRuleCents, Days: MaxRuleDays, FreeAbove: ptr(int64(1))}}, sequentialIDs()); err != nil {
		t.Errorf("limit values = %v", err)
	}
}

func TestSettings_ReplaceRules_DropsTheOtherKindsFields(t *testing.T) {
	t.Parallel()

	s := NewSettings(testTenant)
	in := RuleInput{
		Label: "Todo", Region: RegionAll, States: []string{"XX"},
		CEPRanges: []CEPRange{{"bad", "bad"}},
	}
	if err := s.ReplaceRules([]RuleInput{in}, sequentialIDs()); err != nil {
		t.Fatalf("a rule of all Brazil is checked on its stale fields: %v", err)
	}
	r := s.Rules()[0]
	if r.States() != nil || r.CEPRanges() != nil {
		t.Errorf("kept %v %v", r.States(), r.CEPRanges())
	}
}

func TestSettings_RecordRoundTrip(t *testing.T) {
	t.Parallel()

	s := NewSettings(testTenant)
	o, _ := NewOrigin(goodOrigin())
	s.SetOrigin(&o)
	s.SetDeclareValue(false)
	if err := s.ReplaceRules([]RuleInput{
		{Label: "A", Region: RegionCEPRanges, CEPRanges: []CEPRange{{"01000-000", "01999-999"}}, PriceCents: 900, Days: 1, FreeAbove: ptr(int64(5000))},
		{Label: "B", Region: RegionStates, States: []string{"RJ", "MG"}, PriceCents: 2000, Days: 4},
	}, sequentialIDs()); err != nil {
		t.Fatal(err)
	}
	back, err := RestoreSettings(s.Record())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := back.Record(), s.Record(); len(got.Rules) != 2 || got.Rules[0].ID != want.Rules[0].ID ||
		got.Rules[0].CEPRanges[0].From != "01000000" || got.DeclareValue || got.Origin == nil || got.Origin.Name != o.Name ||
		*got.Rules[0].FreeAbove != 5000 || got.Rules[1].States[1] != "MG" {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
}

func TestRestoreSettings_Refuses(t *testing.T) {
	t.Parallel()

	for name, r := range map[string]SettingsRecord{
		"no tenant":  {Version: 1},
		"version 0":  {Tenant: testTenant},
		"rule no id": {Tenant: testTenant, Version: 1, Rules: []RuleInput{{Label: "A", Region: RegionAll}}},
	} {
		if _, err := RestoreSettings(r); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%s: error = %v, want ErrInvalidSettings", name, err)
		}
	}
	// A rule that no longer passes today's limits still loads: the store must stay readable.
	old := SettingsRecord{Tenant: testTenant, Version: 3, Rules: []RuleInput{{ID: sequentialIDs()(), Label: "Velha", Region: RegionAll, PriceCents: MaxRuleCents * 2}}}
	s, err := RestoreSettings(old)
	if err != nil || s.Rules()[0].Price().Cents() != MaxRuleCents*2 {
		t.Errorf("stored rule over today's limit = %v, %v", s, err)
	}
}
