package shippingports

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// SettingsCases are the contract of SettingsRepo, StoreSource's origin and
// StoreRules.
var SettingsCases = []reposCase{
	{"a store with no settings gets the defaults", settingsDefaults},
	{"settings round-trip, and a save raises the version by one", settingsRoundTrip},
	{"a stale version is a conflict, a second save from one read too", settingsStale},
	{"rules are replaced whole and a kept rule keeps its id", settingsReplaceRules},
	{"a store sees its own settings only", settingsIsolation},
	{"the store page reads the origin CEP, the switch and the rules, nothing else", settingsStorePage},
	{"a failed transaction saves nothing, and a call outside one is refused", settingsTransactions},
}

func (h Harness) ruleIDs() func() shared.ShippingRuleID {
	return func() shared.ShippingRuleID { return shared.ShippingRuleID(h.NewID()) }
}

// fullSettings returns the settings of the store with an origin, the switch
// off and three rules of each region kind.
func (h Harness) fullSettings(t *testing.T, s Store) *shipping.Settings {
	t.Helper()
	st := shipping.NewSettings(s.Tenant)
	o, err := shipping.NewOrigin(originInput())
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigin(&o)
	st.SetDeclareValue(false)
	err = st.ReplaceRules([]shipping.RuleInput{
		{Label: "Entrega local", Region: shipping.RegionCEPRanges, CEPRanges: []shipping.CEPRange{{From: "01000000", To: "01999999"}, {From: "05000000", To: "05999999"}}, PriceCents: 1500, Days: 1},
		{Label: "Sudeste", Region: shipping.RegionStates, States: []string{"SP", "RJ", "MG"}, PriceCents: 3000, Days: 4, FreeAbove: ptr(int64(50000))},
		{Label: "Brasil", Region: shipping.RegionAll, PriceCents: 6000, Days: 9},
	}, h.ruleIDs())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func (h Harness) getSettings(t *testing.T, s Store) *shipping.Settings {
	t.Helper()
	var st *shipping.Settings
	h.must(t, s.Staff(), func(ctx context.Context) error {
		var err error
		st, err = h.Settings.Get(ctx)
		return err
	})
	return st
}

func settingsDefaults(t *testing.T, h Harness) {
	s := h.NewStore(t)
	st := h.getSettings(t, s)
	if _, ok := st.Origin(); ok || !st.DeclareValue() || len(st.Rules()) != 0 || st.Version() != 1 || st.Tenant() != s.Tenant {
		t.Errorf("defaults = %+v", st.Record())
	}
}

func settingsRoundTrip(t *testing.T, h Harness) {
	s := h.NewStore(t)
	st := h.fullSettings(t, s)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, st) })
	got := h.getSettings(t, s)
	if got.Version() != st.Version()+1 {
		t.Errorf("version = %d, want %d", got.Version(), st.Version()+1)
	}
	want, have := st.Record(), got.Record()
	if have.Origin == nil || *have.Origin != *want.Origin || have.DeclareValue != want.DeclareValue || len(have.Rules) != 3 {
		t.Fatalf("settings = %+v, want %+v", have, want)
	}
	for i := range want.Rules {
		w, g := want.Rules[i], have.Rules[i]
		if g.ID != w.ID || g.Label != w.Label || g.Region != w.Region || g.PriceCents != w.PriceCents || g.Days != w.Days ||
			len(g.States) != len(w.States) || len(g.CEPRanges) != len(w.CEPRanges) || (g.FreeAbove == nil) != (w.FreeAbove == nil) {
			t.Errorf("rule %d = %+v, want %+v", i, g, w)
		}
	}
	if have.Rules[1].FreeAbove == nil || *have.Rules[1].FreeAbove != 50000 || have.Rules[0].CEPRanges[1].To != "05999999" {
		t.Errorf("rule details lost: %+v", have.Rules)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, got) })
	if again := h.getSettings(t, s); again.Version() != got.Version()+1 {
		t.Errorf("second save version = %d, want %d", again.Version(), got.Version()+1)
	}
}

func settingsStale(t *testing.T, h Harness) {
	s := h.NewStore(t)
	first := h.getSettings(t, s) // version 1, no row yet
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, first) })
	err := h.in(s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, first) })
	if !isConflict(err) {
		t.Errorf("saving twice from one read = %v, want a version conflict", err)
	}
	fresh := h.getSettings(t, s)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, fresh) })
	err = h.in(s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, fresh) })
	if !isConflict(err) {
		t.Errorf("a stale update = %v, want a version conflict", err)
	}
}

func settingsReplaceRules(t *testing.T, h Harness) {
	s := h.NewStore(t)
	st := h.fullSettings(t, s)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, st) })
	cur := h.getSettings(t, s)
	keep := cur.Rules()[2].Input()
	keep.PriceCents = 7000
	if err := cur.ReplaceRules([]shipping.RuleInput{keep}, h.ruleIDs()); err != nil {
		t.Fatal(err)
	}
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, cur) })
	got := h.getSettings(t, s).Rules()
	if len(got) != 1 || got[0].ID() != keep.ID || got[0].Price().Cents() != 7000 {
		t.Errorf("rules = %+v, want only the kept one at R$ 70,00", got)
	}
}

func settingsIsolation(t *testing.T, h Harness) {
	a, b := h.NewStore(t), h.NewStore(t)
	h.must(t, a.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, h.fullSettings(t, a)) })
	if got := h.getSettings(t, b); len(got.Rules()) != 0 || got.Version() != 1 {
		t.Errorf("store B sees %+v", got.Record())
	}
	// Saving settings of one store in another's scope is refused.
	err := h.in(b.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, h.fullSettings(t, a)) })
	if err == nil {
		t.Error("a store saved another store's settings")
	}
}

func settingsStorePage(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, h.fullSettings(t, s)) })
	h.must(t, s.Page(), func(ctx context.Context) error {
		facts, err := h.StoreSource.Get(ctx)
		if err != nil {
			return err
		}
		if facts.OriginPostalCode != "04538132" || facts.DeclareValue || facts.Connected {
			t.Errorf("source = %+v, want the CEP, the switch off and no connection", facts)
		}
		rules, err := h.StoreRules.All(ctx)
		if err != nil {
			return err
		}
		if len(rules) != 3 || rules[0].Label() != "Entrega local" || rules[1].Price().Cents() != 3000 {
			t.Errorf("rules = %+v", rules)
		}
		if _, err := h.Settings.Get(ctx); err == nil {
			t.Error("the store page read the settings table")
		}
		if _, _, err := h.Connections.Get(ctx); err == nil {
			t.Error("the store page read the connection table")
		}
		return nil
	})
	if err := h.in(s.Staff(), func(ctx context.Context) error { _, err := h.StoreSource.Get(ctx); return err }); err == nil {
		t.Error("a staff scope read the store page's source")
	}
	other := h.NewStore(t)
	h.must(t, other.Page(), func(ctx context.Context) error {
		rules, err := h.StoreRules.All(ctx)
		if err != nil || len(rules) != 0 {
			t.Errorf("another store's page sees %d rules, %v", len(rules), err)
		}
		return nil
	})
}

func settingsTransactions(t *testing.T, h Harness) {
	s := h.NewStore(t)
	st := h.fullSettings(t, s)
	boom := context.Canceled
	err := h.in(s.Staff(), func(ctx context.Context) error {
		if err := h.Settings.Save(ctx, st); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("transaction = %v", err)
	}
	if got := h.getSettings(t, s); got.Version() != 1 || len(got.Rules()) != 0 {
		t.Errorf("a failed transaction kept %+v", got.Record())
	}
	if _, err := h.Settings.Get(appshared.WithScope(context.Background(), s.Staff())); err == nil {
		t.Error("Get outside a transaction succeeded")
	}
}
