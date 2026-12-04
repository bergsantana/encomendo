package shipping

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Settings is a store's shipping settings: the origin, "Declarar o valor dos
// produtos" (on by default), the "Remuneração por postagem" (none by default,
// ADR 0040) and the "Tabela de frete". One version covers them all; the
// screen saves the origin, the switch and the fee together, and the table on
// its own (ADR 0038). The repository raises the version on every save.
type Settings struct {
	tenant       shared.TenantID
	origin       *Origin
	declareValue bool
	postingFee   PostingFee
	rules        []Rule
	version      int
}

// SettingsRecord is the stored form of Settings, for the repository.
type SettingsRecord struct {
	Tenant       shared.TenantID
	Origin       *Origin
	DeclareValue bool
	PostingFee   PostingFee
	Rules        []RuleInput // with their ids, trusted as stored
	Version      int
}

// NewSettings returns the settings of a store that has set nothing: no
// origin, "Declarar o valor dos produtos" on, no posting fee, no rules,
// version 1.
func NewSettings(tenant shared.TenantID) *Settings {
	return &Settings{tenant: tenant, declareValue: true, version: 1}
}

// RestoreSettings rebuilds stored settings. It returns ErrInvalidSettings for
// a missing tenant, a version below 1 or a rule without an id; the rules
// themselves were checked when they were saved.
func RestoreSettings(r SettingsRecord) (*Settings, error) {
	if r.Tenant.IsZero() || r.Version < 1 {
		return nil, fmt.Errorf("tenant %s version %d: %w", r.Tenant, r.Version, ErrInvalidSettings)
	}
	rules := make([]Rule, 0, len(r.Rules))
	for _, in := range r.Rules {
		if in.ID.IsZero() {
			return nil, fmt.Errorf("a rule has no id: %w", ErrInvalidSettings)
		}
		rule, err := buildRule("rules", in)
		if err != nil {
			rule = restoredRule(in)
		}
		rule.id = in.ID
		rules = append(rules, rule)
	}
	s := &Settings{tenant: r.Tenant, declareValue: r.DeclareValue, postingFee: r.PostingFee, rules: rules, version: r.Version}
	if r.Origin != nil {
		o := *r.Origin
		s.origin = &o
	}
	return s, nil
}

// restoredRule builds a rule from stored input without checking it, so a
// limit tightened after a rule was saved never makes the store unreadable.
func restoredRule(in RuleInput) Rule {
	r := Rule{label: in.Label, region: in.Region, states: in.States, ranges: in.CEPRanges, price: brl(in.PriceCents), days: in.Days}
	if in.FreeAbove != nil {
		m := brl(*in.FreeAbove)
		r.freeAbove = &m
	}
	return r
}

// SetOrigin sets the sender ("Endereço de envio"); nil clears it.
func (s *Settings) SetOrigin(o *Origin) {
	if o == nil {
		s.origin = nil
		return
	}
	c := *o
	s.origin = &c
}

// SetDeclareValue turns "Declarar o valor dos produtos" on or off.
func (s *Settings) SetDeclareValue(on bool) { s.declareValue = on }

// SetPostingFee sets the "Remuneração por postagem"; the zero PostingFee is
// none.
func (s *Settings) SetPostingFee(f PostingFee) { s.postingFee = f }

// ReplaceRules validates every rule (see buildRules for the messages) and
// replaces the table, keeping the order. A rule whose id is one of the
// current rules keeps it, so a chosen option stays valid; any other rule
// gets one from ids. On error the table is unchanged.
func (s *Settings) ReplaceRules(rules []RuleInput, ids func() shared.ShippingRuleID) error {
	known := make(map[shared.ShippingRuleID]bool, len(s.rules))
	for _, r := range s.rules {
		known[r.id] = true
	}
	built, err := buildRules(rules, known, ids)
	if err != nil {
		return err
	}
	s.rules = built
	return nil
}

// Tenant returns the store.
func (s *Settings) Tenant() shared.TenantID { return s.tenant }

// Origin returns the sender and whether the store set one.
func (s *Settings) Origin() (Origin, bool) {
	if s.origin == nil {
		return Origin{}, false
	}
	return *s.origin, true
}

// DeclareValue reports whether products declare their value.
func (s *Settings) DeclareValue() bool { return s.declareValue }

// PostingFee returns the "Remuneração por postagem", zero for none.
func (s *Settings) PostingFee() PostingFee { return s.postingFee }

// Rules returns the table in order, a copy.
func (s *Settings) Rules() []Rule { return append([]Rule(nil), s.rules...) }

// CheckVersion returns shared.ErrVersionConflict unless expected is the
// version the settings were read at.
func (s *Settings) CheckVersion(expected int) error {
	if s.version != expected {
		return shared.ErrVersionConflict
	}
	return nil
}

// Version returns the version for optimistic locking; new settings are 1.
func (s *Settings) Version() int { return s.version }

// Record returns the stored form.
func (s *Settings) Record() SettingsRecord {
	r := SettingsRecord{Tenant: s.tenant, DeclareValue: s.declareValue, PostingFee: s.postingFee, Version: s.version}
	if s.origin != nil {
		o := *s.origin
		r.Origin = &o
	}
	for _, rule := range s.rules {
		r.Rules = append(r.Rules, rule.Input())
	}
	return r
}
