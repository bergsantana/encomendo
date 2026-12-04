package shippingports

import (
	"context"
	"errors"
	"testing"
	"time"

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
	{"the store page reads the origin CEP, the switch, the posting fee and the rules, nothing else", settingsStorePage},
	{"a store with no settings row gives the store page no posting fee", settingsStorePageDefaults},
	{"a failed transaction saves nothing, and a call outside one is refused", settingsTransactions},
	{"a sender's save and a fee save write only their part, under the shared version", settingsNarrowSaves},
	{"a narrow save keeps the version lock, and a first one makes the row", settingsNarrowVersion},
}

func (h Harness) ruleIDs() func() shared.ShippingRuleID {
	return func() shared.ShippingRuleID { return shared.ShippingRuleID(h.NewID()) }
}

// fullSettings returns the settings of the store with an origin, the switch
// off, a posting fee of 12,5% + R$ 2,00 and three rules of each region kind.
func (h Harness) fullSettings(t *testing.T, s Store) *shipping.Settings {
	t.Helper()
	st := shipping.NewSettings(s.Tenant)
	o, err := shipping.NewOrigin(originInput())
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigin(&o)
	st.SetDeclareValue(false)
	fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: 1250, FixedCents: 200})
	if err != nil {
		t.Fatal(err)
	}
	st.SetPostingFee(fee)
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
	if _, ok := st.Origin(); ok || !st.DeclareValue() || !st.PostingFee().IsZero() || len(st.Rules()) != 0 || st.Version() != 1 || st.Tenant() != s.Tenant {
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
	if have.Origin == nil || *have.Origin != *want.Origin || have.DeclareValue != want.DeclareValue || have.PostingFee != want.PostingFee ||
		len(have.Rules) != 3 {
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
		if facts.OriginPostalCode != "04538132" || facts.DeclareValue || facts.Connected ||
			facts.PostingFee.Input() != (shipping.PostingFeeInput{BasisPoints: 1250, FixedCents: 200}) {
			t.Errorf("source = %+v, want the CEP, the switch off, the fee and no connection", facts)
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

// A store that saved nothing but connected Melhor Envio has a source row
// with the defaults: the switch on and no fee (ADR 0040).
func settingsStorePageDefaults(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.connect(t, s, 30*24*time.Hour)
	h.must(t, s.Page(), func(ctx context.Context) error {
		facts, err := h.StoreSource.Get(ctx)
		if err != nil {
			return err
		}
		if !facts.DeclareValue || !facts.PostingFee.IsZero() || !facts.Connected || facts.OriginPostalCode != "" {
			t.Errorf("source = %+v, want the defaults and the connection", facts)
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

// changedEverything returns st with a new sender, the switch on, a new fee
// and one rule less, so a save shows which parts it wrote.
func (h Harness) changedEverything(t *testing.T, st *shipping.Settings) {
	t.Helper()
	in := originInput()
	in.Name = "Outra Loja Ltda"
	o, err := shipping.NewOrigin(in)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigin(&o)
	st.SetDeclareValue(true)
	fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: 500, FixedCents: 0})
	if err != nil {
		t.Fatal(err)
	}
	st.SetPostingFee(fee)
	if err := st.ReplaceRules(st.Record().Rules[:1], h.ruleIDs()); err != nil {
		t.Fatal(err)
	}
}

func settingsNarrowSaves(t *testing.T, h Harness) {
	s := h.NewStore(t)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.Save(ctx, h.fullSettings(t, s)) })
	before := h.getSettings(t, s)
	st := h.getSettings(t, s)
	h.changedEverything(t, st)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.SaveOrigin(ctx, st) })
	got := h.getSettings(t, s)
	o, _ := got.Origin()
	if o.Name != "Outra Loja Ltda" || !got.DeclareValue() || got.Version() != before.Version()+1 {
		t.Errorf("after the sender's save: %+v, want the new sender and switch at version %d", got.Record(), before.Version()+1)
	}
	if got.PostingFee() != before.PostingFee() || !sameRuleIDs(got, before) {
		t.Errorf("the sender's save wrote the fee or the rules: %+v", got.Record())
	}

	st = h.getSettings(t, s)
	h.changedEverything(t, st)
	in := originInput()
	in.Name = "Nome que não vai"
	o2, err := shipping.NewOrigin(in)
	if err != nil {
		t.Fatal(err)
	}
	st.SetOrigin(&o2)
	st.SetDeclareValue(false)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.SavePostingFee(ctx, st) })
	after := h.getSettings(t, s)
	o3, _ := after.Origin()
	if after.PostingFee().Input() != (shipping.PostingFeeInput{BasisPoints: 500}) || after.Version() != got.Version()+1 {
		t.Errorf("after the fee save: %+v, want 5%% at version %d", after.Record(), got.Version()+1)
	}
	if o3.Name != "Outra Loja Ltda" || !after.DeclareValue() || !sameRuleIDs(after, before) {
		t.Errorf("the fee save wrote the sender, the switch or the rules: %+v", after.Record())
	}
}

func sameRuleIDs(a, b *shipping.Settings) bool {
	ra, rb := a.Rules(), b.Rules()
	if len(ra) != len(rb) {
		return false
	}
	for i := range ra {
		if ra[i].ID() != rb[i].ID() {
			return false
		}
	}
	return true
}

func settingsNarrowVersion(t *testing.T, h Harness) {
	s := h.NewStore(t)
	first := h.getSettings(t, s) // version 1, no row yet
	fee, err := shipping.NewPostingFee(shipping.PostingFeeInput{BasisPoints: 1000, FixedCents: 200})
	if err != nil {
		t.Fatal(err)
	}
	first.SetPostingFee(fee)
	h.must(t, s.Staff(), func(ctx context.Context) error { return h.Settings.SavePostingFee(ctx, first) })
	got := h.getSettings(t, s)
	if got.Version() != 2 || got.PostingFee() != fee || !got.DeclareValue() || len(got.Rules()) != 0 {
		t.Errorf("a first fee save = %+v, want the fee and the defaults at version 2", got.Record())
	}
	for name, save := range map[string]func(context.Context, *shipping.Settings) error{
		"SaveOrigin": h.Settings.SaveOrigin, "SavePostingFee": h.Settings.SavePostingFee, "Save": h.Settings.Save,
	} {
		// first was read at version 1: another store's first save beat it.
		if err := h.in(s.Staff(), func(ctx context.Context) error { return save(ctx, first) }); !isConflict(err) {
			t.Errorf("%s from a stale read = %v, want a version conflict", name, err)
		}
	}
	other := h.NewStore(t)
	err = h.in(other.Staff(), func(ctx context.Context) error { return h.Settings.SavePostingFee(ctx, got) })
	if err == nil {
		t.Error("a store saved another store's fee")
	}
}
