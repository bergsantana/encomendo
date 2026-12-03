package shipping

import (
	"fmt"
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RegionKind is how a rule names where it delivers.
type RegionKind string

// The three kinds of region.
const (
	RegionAll       RegionKind = "all"        // "Todo o Brasil"
	RegionStates    RegionKind = "states"     // "Estados (UF)"
	RegionCEPRanges RegionKind = "cep_ranges" // "Faixas de CEP"
)

// Limits of the table, shared with the contract.
const (
	MaxRules     = 30
	MaxCEPRanges = 20
	// MaxRuleCents is R$ 10.000,00, the highest frete a rule may charge.
	MaxRuleCents = 1_000_000
	// MaxRuleDays is the longest delivery time a rule may promise, in
	// business days.
	MaxRuleDays = 60
	// maxFreeAboveCents is R$ 1.000.000.000,00, far above any cart.
	maxFreeAboveCents = 100_000_000_000
	maxRuleLabel      = 40
)

const (
	msgRulesTooMany    = "Use até 30 regras."
	msgRuleLabel       = "Informe o nome da regra."
	msgRuleLabelLong   = "Use um nome de até 40 caracteres."
	msgRuleRegion      = "Escolha a região."
	msgRuleNoStates    = "Escolha ao menos uma UF."
	msgRuleBadState    = "Escolha UFs da lista."
	msgRuleStateRepeat = "Esta UF já está na regra."
	msgRuleNoRanges    = "Informe ao menos uma faixa de CEP."
	msgRuleManyRanges  = "Use até 20 faixas de CEP."
	msgRuleCEP         = "Confira o CEP: use 8 dígitos."
	msgRuleRangeOrder  = "O CEP inicial vem antes do final."
	msgRulePrice       = "Use um frete de R$ 0,00 a R$ 10.000,00."
	msgRuleDays        = "Use de 0 a 60 dias úteis."
	msgRuleFreeAbove   = "Use um valor maior que zero."
)

// CEPRange is one inclusive range of 8-digit CEPs.
type CEPRange struct{ From, To string }

// RuleInput is a rule as the form sends it, before it is checked.
type RuleInput struct {
	ID         shared.ShippingRuleID // zero for a new rule
	Label      string
	Region     RegionKind
	States     []string
	CEPRanges  []CEPRange
	PriceCents int64
	Days       int
	FreeAbove  *int64 // "Grátis acima de", cents; nil for none
}

// Rule is one row of the "Tabela de frete". Its price is in BRL (Melhor Envio
// and the store page quote in reais only). A rule is immutable: Settings
// replaces the whole list.
type Rule struct {
	id        shared.ShippingRuleID
	label     string
	region    RegionKind
	states    []string
	ranges    []CEPRange
	price     shared.Money
	days      int
	freeAbove *shared.Money
}

// ID returns the rule's id.
func (r Rule) ID() shared.ShippingRuleID { return r.id }

// Label returns the rule's name, such as "Entrega local".
func (r Rule) Label() string { return r.label }

// Region returns how the rule names where it delivers.
func (r Rule) Region() RegionKind { return r.region }

// States returns the UFs of a RegionStates rule, a copy; nil for the others.
func (r Rule) States() []string { return slices.Clone(r.states) }

// CEPRanges returns the ranges of a RegionCEPRanges rule, a copy; nil for the
// others.
func (r Rule) CEPRanges() []CEPRange { return slices.Clone(r.ranges) }

// Price returns the frete the rule charges, before "Grátis acima de".
func (r Rule) Price() shared.Money { return r.price }

// Days returns the delivery time in business days after it is sent.
func (r Rule) Days() int { return r.days }

// FreeAbove returns the cart value from which the rule is free, if it has one.
func (r Rule) FreeAbove() (shared.Money, bool) {
	if r.freeAbove == nil {
		return shared.Money{}, false
	}
	return *r.freeAbove, true
}

// Input returns the rule as the form would send it, with its id.
func (r Rule) Input() RuleInput {
	in := RuleInput{
		ID: r.id, Label: r.label, Region: r.region, States: r.States(), CEPRanges: r.CEPRanges(),
		PriceCents: r.price.Cents(), Days: r.days,
	}
	if r.freeAbove != nil {
		c := r.freeAbove.Cents()
		in.FreeAbove = &c
	}
	return in
}

// Specificity is how narrow a rule's region is: CEP ranges 3, UFs 2, all of
// Brazil 1.
func (r Rule) Specificity() int {
	switch r.region {
	case RegionCEPRanges:
		return 3
	case RegionStates:
		return 2
	default:
		return 1
	}
}

// Matches reports whether the destination CEP is in the rule's region. cep
// may be typed with a hyphen; one that is not 8 digits matches nothing. A
// RegionStates rule matches by the UF the CEP belongs to (StateOfCEP), never
// by a UF typed with the address, so a client cannot pick a cheaper region
// (code design section 11, H1).
func (r Rule) Matches(cep string) bool {
	cep, ok := shared.NormalizeCEP(cep)
	if !ok {
		return false
	}
	switch r.region {
	case RegionAll:
		return true
	case RegionStates:
		return slices.Contains(r.states, StateOfCEP(cep))
	case RegionCEPRanges:
		for _, rg := range r.ranges {
			if cep >= rg.From && cep <= rg.To {
				return true
			}
		}
	}
	return false
}

// buildRules validates every input and returns the rules in order. ids gives
// the id of a rule that has none (or none of the existing ones). It returns a
// *shared.ValidationError on "rules" and on "rules[i].<field>":
//   - label 1 to 40: "Informe o nome da regra." / "Use um nome de até 40
//     caracteres.";
//   - region: "Escolha a região.";
//   - states of a RegionStates rule: none "Escolha ao menos uma UF.", unknown
//     "Escolha UFs da lista.", repeated "Esta UF já está na regra.";
//   - cepRanges of a RegionCEPRanges rule: none "Informe ao menos uma faixa de
//     CEP.", over 20 "Use até 20 faixas de CEP.", cepRanges[j].from or .to
//     "Confira o CEP: use 8 dígitos.", and a start after the end on
//     cepRanges[j] "O CEP inicial vem antes do final.";
//   - priceCents 0 to R$ 10.000,00: "Use um frete de R$ 0,00 a R$ 10.000,00.";
//   - days 0 to 60: "Use de 0 a 60 dias úteis.";
//   - freeAboveCents, when given, at least 1: "Use um valor maior que zero.".
//
// The fields of the other kinds of region are dropped.
func buildRules(inputs []RuleInput, known map[shared.ShippingRuleID]bool, ids func() shared.ShippingRuleID) ([]Rule, error) {
	if len(inputs) > MaxRules {
		return nil, fieldError("rules", msgRulesTooMany)
	}
	var errs []error
	rules := make([]Rule, 0, len(inputs))
	used := make(map[shared.ShippingRuleID]bool, len(inputs))
	for i, in := range inputs {
		r, err := buildRule(fmt.Sprintf("rules[%d]", i), in)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !known[in.ID] || used[in.ID] {
			r.id = ids()
		} else {
			r.id = in.ID
		}
		used[r.id] = true
		rules = append(rules, r)
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return nil, err
	}
	return rules, nil
}

// buildRule checks one rule; its id is the caller's.
func buildRule(at string, in RuleInput) (Rule, error) {
	r := Rule{region: in.Region, days: in.Days}
	var errs []error
	label, err := checkText(textRule{at + ".label", in.Label, maxRuleLabel, true, msgRuleLabel, msgRuleLabelLong})
	if err != nil {
		errs = append(errs, err)
	}
	r.label = label
	switch in.Region {
	case RegionAll:
	case RegionStates:
		r.states, err = checkStates(at+".states", in.States)
	case RegionCEPRanges:
		r.ranges, err = checkRanges(at+".cepRanges", in.CEPRanges)
	default:
		err = fieldError(at+".region", msgRuleRegion)
	}
	if err != nil {
		errs = append(errs, err)
	}
	errs = append(errs, checkRuleMoney(at, in, &r)...)
	if err := shared.MergeValidation(errs...); err != nil {
		return Rule{}, err
	}
	return r, nil
}

// checkRuleMoney checks the price, the days and "Grátis acima de" of in and
// sets them on r.
func checkRuleMoney(at string, in RuleInput, r *Rule) []error {
	var errs []error
	if in.PriceCents < 0 || in.PriceCents > MaxRuleCents {
		errs = append(errs, fieldError(at+".priceCents", msgRulePrice))
	}
	if in.Days < 0 || in.Days > MaxRuleDays {
		errs = append(errs, fieldError(at+".days", msgRuleDays))
	}
	if in.FreeAbove != nil {
		if *in.FreeAbove < 1 || *in.FreeAbove > maxFreeAboveCents {
			errs = append(errs, fieldError(at+".freeAboveCents", msgRuleFreeAbove))
		} else {
			m := brl(*in.FreeAbove)
			r.freeAbove = &m
		}
	}
	r.price = brl(in.PriceCents)
	return errs
}

// checkStates returns the UFs in capitals, in the order given.
func checkStates(field string, states []string) ([]string, error) {
	if len(states) == 0 {
		return nil, fieldError(field, msgRuleNoStates)
	}
	out := make([]string, 0, len(states))
	for _, s := range states {
		uf := asciiUpper(strings.TrimSpace(s))
		switch {
		case !shared.ValidUF(uf):
			return nil, fieldError(field, msgRuleBadState)
		case slices.Contains(out, uf):
			return nil, fieldError(field, msgRuleStateRepeat)
		}
		out = append(out, uf)
	}
	return out, nil
}

// checkRanges returns the ranges as 8 digits each.
func checkRanges(field string, ranges []CEPRange) ([]CEPRange, error) {
	switch {
	case len(ranges) == 0:
		return nil, fieldError(field, msgRuleNoRanges)
	case len(ranges) > MaxCEPRanges:
		return nil, fieldError(field, msgRuleManyRanges)
	}
	var errs []error
	out := make([]CEPRange, 0, len(ranges))
	for j, rg := range ranges {
		at := fmt.Sprintf("%s[%d]", field, j)
		from, okFrom := shared.NormalizeCEP(rg.From)
		to, okTo := shared.NormalizeCEP(rg.To)
		if !okFrom {
			errs = append(errs, fieldError(at+".from", msgRuleCEP))
		}
		if !okTo {
			errs = append(errs, fieldError(at+".to", msgRuleCEP))
		}
		if okFrom && okTo && from > to {
			errs = append(errs, fieldError(at, msgRuleRangeOrder))
		}
		out = append(out, CEPRange{From: from, To: to})
	}
	if err := shared.MergeValidation(errs...); err != nil {
		return nil, err
	}
	return out, nil
}

// TableOptions returns the options of the table for a destination CEP and a cart
// value (the items' total): every matching rule of the most specific level
// that has a match (a CEP range beats a UF, which beats all of Brazil;
// several matching rules of that level make several options, in the table's
// order). A rule with "Grátis acima de" at or below value costs zero and is
// marked Free. A table option has no carrier: it is the store's own delivery.
func TableOptions(rules []Rule, cep string, value shared.Money) []Option {
	best := 0
	var matched []Rule
	for _, r := range rules {
		if !r.Matches(cep) {
			continue
		}
		switch spec := r.Specificity(); {
		case spec > best:
			best, matched = spec, []Rule{r}
		case spec == best:
			matched = append(matched, r)
		}
	}
	opts := make([]Option, 0, len(matched))
	for _, r := range matched {
		opts = append(opts, r.option(value))
	}
	return opts
}

// option makes the quote option of r for a cart worth value.
func (r Rule) option(value shared.Money) Option {
	price, free := r.price, false
	if r.freeAbove != nil && r.freeAbove.Currency() == value.Currency() && value.Cents() >= r.freeAbove.Cents() {
		price, free = brl(0), true
	}
	return Option{
		ID: RuleOptionID(r.id), Source: SourceTable, Service: r.id.String(),
		ServiceName: r.label, Price: price, Days: r.days, Free: free,
	}
}
