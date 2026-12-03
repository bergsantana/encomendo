package order_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The sinal leaves the frete out (ADR 0038 answer 3, amending ADR 0030).

func TestDepositDue_LeavesFreightOut(t *testing.T) {
	t.Parallel()

	// R$ 1.000,00 of items and R$ 100,00 of frete, 30%: R$ 300,00, not R$ 330,00.
	o := testkit.NewOrder().WithFreight(10_000).WithTerms(func(tr *order.Terms) { tr.DepositPercent = 30 }).Build(t)
	if total, _ := o.Total(); total.Cents() != 110_000 {
		t.Fatalf("total = %v, want items + frete", total)
	}
	if got := o.DepositBase().Cents(); got != 100_000 {
		t.Errorf("deposit base = %d, want the items only", got)
	}
	if got := o.DepositDue().Cents(); got != 30_000 {
		t.Errorf("deposit due = %d, want 30000", got)
	}
	if got := o.DepositOwed().Cents(); got != 30_000 {
		t.Errorf("deposit owed = %d, want 30000", got)
	}
}

func TestDepositDue_DiscountStillLowersTheBase(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithFreight(10_000).WithTerms(func(tr *order.Terms) {
		tr.DepositPercent, tr.Discount = 50, brl(t, 20_000)
	}).Build(t)
	if got := o.DepositBase().Cents(); got != 80_000 {
		t.Errorf("deposit base = %d, want items − discount", got)
	}
	if got := o.DepositDue().Cents(); got != 40_000 {
		t.Errorf("deposit due = %d, want 40000", got)
	}
}

func TestDepositDue_ZeroPercent(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithFreight(10_000).WithTerms(func(tr *order.Terms) { tr.DepositPercent = 0 }).Build(t)
	if !o.DepositDue().IsZero() || !o.NoDepositDue() {
		t.Errorf("deposit due = %v with a frete and no percent", o.DepositDue())
	}
}

func TestDepositDue_OnlyAFreightIsNoDepositDue(t *testing.T) {
	t.Parallel()

	// A 100% discount leaves only the frete: nothing to take a sinal of.
	o := testkit.NewOrder().WithFreight(10_000).WithTerms(func(tr *order.Terms) { tr.Discount = brl(t, 100_000) }).Build(t)
	if !o.DepositBase().IsZero() || !o.NoDepositDue() {
		t.Errorf("base = %v, deposit due = %v", o.DepositBase(), o.DepositDue())
	}
	if total, _ := o.Total(); total.Cents() != 10_000 {
		t.Errorf("total = %v, want the frete", total)
	}
}

func TestDepositDue_FrozenStaysAndIsCappedAtTheBase(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithFreight(10_000).Build(t) // 50% of 100.000
	if got := o.DepositDue().Cents(); got != 50_000 {
		t.Fatalf("deposit due = %d", got)
	}
	frozen := restoreAt(t, o, "awaiting_deposit", func(r *order.Record) {
		c := int64(50_000)
		r.DepositConfirmedCents = &c
	})
	if got := frozen.DepositDue().Cents(); got != 50_000 {
		t.Errorf("frozen deposit = %d, want 50000", got)
	}
	// A frozen deposit above the base (a discount came later) is capped at the base, not at the total.
	capped := restoreAt(t, o, "awaiting_deposit", func(r *order.Record) {
		c := int64(105_000) // above the base 100.000 but below the total 110.000
		r.DepositConfirmedCents = &c
	})
	if got := capped.DepositDue().Cents(); got != 100_000 {
		t.Errorf("a frozen deposit above the base = %d, want the base 100000", got)
	}
}

func TestDepositDue_FreightChangedAfterAPayment(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithFreight(10_000).Build(t)
	if _, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-01"); err != nil {
		t.Fatal(err)
	}
	if got := o.DepositDue().Cents(); got != 50_000 || !o.DepositPaid() {
		t.Fatalf("deposit = %d paid %v", got, o.DepositPaid())
	}
	before := o.BalanceDue().Cents() // 60.000: items 50.000 + frete 10.000
	spec := changeSpecOf(t, o, func(tr *order.Terms) { tr.Freight = brl(t, 30_000) })
	res, err := o.Change(spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := o.DepositDue().Cents(); got != 50_000 {
		t.Errorf("deposit after a frete change = %d, want it frozen at 50000", got)
	}
	if got := o.BalanceDue().Cents(); got != before+20_000 {
		t.Errorf("balance = %d, want %d: the frete adds to the balance", got, before+20_000)
	}
	if !res.DueChanged || !res.Paid {
		t.Errorf("result = %+v, want a paid-order change that moved what is due", res)
	}
}

func TestDepositDue_OpenOrderAfterDeploy(t *testing.T) {
	t.Parallel()

	// An order saved before the release: a frete, a 50% sinal never confirmed.
	// The sinal is computed, so it asks for the items only from now on.
	old := testkit.NewOrder().WithFreight(10_000).Build(t)
	restored := restoreAt(t, old, "awaiting_deposit", nil)
	if got := restored.DepositDue().Cents(); got != 50_000 {
		t.Errorf("deposit due = %d, want 50000 (was 55000 before ADR 0038)", got)
	}
	// A sinal already paid and frozen at the old amount is capped by the base, never raised.
	paid := restoreAt(t, old, "purchasing", func(r *order.Record) {
		c := int64(55_000)
		r.DepositConfirmedCents = &c
		r.Payments = []order.PaymentRecord{payment(t, order.PaymentDeposit, 55_000)}
		r.ReleaseDate = date(t, "2026-12-01")
	})
	if got := paid.DepositDue().Cents(); got != 55_000 {
		t.Errorf("a frozen sinal = %d, want it kept at 55000", got)
	}
	if !paid.DepositPaid() {
		t.Error("a sinal paid before the release stopped being paid")
	}
}

func TestDepositDue_StoreOrderWithAQuotedFreight(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithShipping(2_490).FromStore().WithTerms(func(tr *order.Terms) { tr.DepositPercent = 50 }).Build(t)
	if got := o.DepositDue().Cents(); got != 50_000 {
		t.Errorf("store order sinal = %d, want half the items without the frete", got)
	}
	if total, _ := o.Total(); total.Cents() != 102_490 {
		t.Errorf("total = %v", total)
	}
}

// changeSpecOf returns a ChangeSpec that keeps o's lines and changes its terms.
func changeSpecOf(t *testing.T, o *order.Order, edit func(*order.Terms)) order.ChangeSpec {
	t.Helper()
	var lines []order.LineSpec
	for _, l := range o.Lines() {
		spec := order.LineSpec{ID: l.ID(), Price: l.Price()}
		if k, ok := l.Kit(); ok {
			spec.Kit = &k
		}
		for _, it := range l.Items() {
			spec.Items = append(spec.Items, order.ItemSpec{ID: it.ID(), Snapshot: it.Snapshot(), Sourcing: it.Sourcing()})
		}
		lines = append(lines, spec)
	}
	terms := o.Terms()
	edit(&terms)
	return order.ChangeSpec{
		Lines: lines, Terms: terms, CustomerApproved: true, By: owner(t, o),
		Now: day1, Today: date(t, "2026-12-01"),
	}
}

// The store page's frete comes from a quote (ADR 0038 replaces ADR 0033's refusal).

func TestNew_StoreOrderFreightFromChoice(t *testing.T) {
	t.Parallel()

	t.Run("with a choice the frete is its price", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithShipping(2_490).FromStore().Build(t)
		terms := o.Terms()
		if terms.Freight.Cents() != 2_490 || terms.Shipping == nil || terms.Shipping.Option.Price.Cents() != 2_490 {
			t.Errorf("terms = %+v", terms)
		}
		if o.ShippingStale() {
			t.Error("a fresh quote is stale")
		}
	})
	t.Run("without a choice the frete is zero, a combinar", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().FromStore().Build(t)
		if !o.Terms().Freight.IsZero() || o.Terms().Shipping != nil || o.ShippingStale() {
			t.Errorf("terms = %+v", o.Terms())
		}
	})
	t.Run("a typed frete is refused", func(t *testing.T) {
		t.Parallel()
		spec := testkit.NewOrder().FromStore().WithFreight(500).Spec(t)
		if _, err := order.New(spec); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("error = %v, want shared.ErrInvalid", err)
		}
	})
	t.Run("a frete that is not the choice's price is refused", func(t *testing.T) {
		t.Parallel()
		spec := testkit.NewOrder().FromStore().WithShipping(2_490).Spec(t)
		spec.Terms.Freight = brl(t, 100)
		if _, err := order.New(spec); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("error = %v, want shared.ErrInvalid", err)
		}
		spec.Terms.Freight = brl(t, 0)
		if _, err := order.New(spec); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("a zero frete with a choice: error = %v, want shared.ErrInvalid", err)
		}
	})
	t.Run("a discount is still refused", func(t *testing.T) {
		t.Parallel()
		spec := testkit.NewOrder().FromStore().WithShipping(2_490).Spec(t)
		spec.Terms.Discount = brl(t, 100)
		if _, err := order.New(spec); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("error = %v, want shared.ErrInvalid", err)
		}
	})
}

func TestNew_AdminOrderMayAdjustTheQuotedFreight(t *testing.T) {
	t.Parallel()

	spec := testkit.NewOrder().WithShipping(2_490).Spec(t)
	spec.Terms.Freight = brl(t, 1_000)
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	if o.Terms().Freight.Cents() != 1_000 || o.Terms().Shipping.Option.Price.Cents() != 2_490 {
		t.Errorf("terms = %+v: staff adjust the frete, the choice stays as quoted", o.Terms())
	}
}

func TestNew_ChoiceNeedsDelivery(t *testing.T) {
	t.Parallel()

	spec := testkit.NewOrder().WithShipping(2_490).Spec(t)
	spec.Terms.Handover, spec.Terms.Address, spec.Terms.Freight = order.HandoverPickup, nil, brl(t, 0)
	_, err := order.New(spec)
	if got := fieldsOf(err)["shipping"]; got != "O frete por transportadora é só para entrega." {
		t.Errorf("fields = %v (error %v)", fieldsOf(err), err)
	}
}

func TestNew_ChoiceInAnotherCurrency(t *testing.T) {
	t.Parallel()

	spec := testkit.NewOrder().WithShipping(2_490).Spec(t)
	c := *spec.Terms.Shipping
	usd, err := shared.NewMoney(2_490, "USD")
	if err != nil {
		t.Fatal(err)
	}
	c.Option.Price = usd
	spec.Terms.Shipping = &c
	_, err = order.New(spec)
	if got := fieldsOf(err)["freightCents"]; got != "Use a moeda da loja." {
		t.Errorf("fields = %v (error %v)", fieldsOf(err), err)
	}
}

// H1: the UF is the CEP's (docs/plans/m11-code-design.md section 11).

func TestNew_DeliveryAddressStateMustMatchItsCEP(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		cep, state string
		ok         bool
	}{
		"matching":                         {"01310100", "SP", true},
		"matching Manaus":                  {"69057000", "AM", true},
		"a typed UF that is not the CEP's": {"01310100", "RJ", false},
		"an empty UF":                      {"01310100", "", false},
		"a CEP no state owns":              {"00500000", "SP", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			spec := testkit.NewOrder().WithFreight(100).Spec(t)
			spec.Terms.Address = testkit.Address(tt.cep, tt.state)
			_, err := order.New(spec)
			if tt.ok {
				if err != nil {
					t.Errorf("error = %v", err)
				}
				return
			}
			if got := fieldsOf(err)["address.state"]; got != "O estado não confere com o CEP." {
				t.Errorf("fields = %v (error %v)", fieldsOf(err), err)
			}
		})
	}
}

func TestChange_RefusesAnAddressWhoseStateIsNotItsCEPs(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithFreight(100).Build(t)
	spec := changeSpecOf(t, o, func(tr *order.Terms) { tr.Address = testkit.Address("01310100", "RJ") })
	spec.CustomerApproved = false
	_, err := o.Change(spec)
	if got := fieldsOf(err)["address.state"]; got != "O estado não confere com o CEP." {
		t.Errorf("fields = %v (error %v)", fieldsOf(err), err)
	}
}

// legacyOrder is an order saved before H1, whose address has a UF that is not
// its CEP's: Restore never checks it, as it checks no stored order.
func legacyOrder(t *testing.T) *order.Order {
	t.Helper()
	o := testkit.NewOrder().WithFreight(100).Build(t)
	r := o.Record()
	bad := *testkit.Address("01310100", "RJ")
	r.Terms.Address = &bad
	legacy, err := order.Restore(r, testkit.Preset(t, testkit.PresetEncomendaMontagem))
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return legacy
}

// Amendment A20: the UF is checked for a new or changed address, or a frete
// option set in the change, and never blocks an unrelated change.
func TestChange_ALegacyAddressIsNotRecheckedForAnUnrelatedChange(t *testing.T) {
	t.Parallel()

	for name, edit := range map[string]func(*order.Terms){
		"a new frete typed by staff": func(tr *order.Terms) { tr.Freight = brl(t, 900) },
		"a discount":                 func(tr *order.Terms) { tr.Discount = brl(t, 50) },
		"the sinal":                  func(tr *order.Terms) { tr.DepositPercent = 30 },
		"nothing":                    func(*order.Terms) {},
		"the same address, resent":   func(tr *order.Terms) { a := *tr.Address; tr.Address = &a },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := legacyOrder(t)
			if _, err := o.Change(changeSpecOf(t, o, edit)); err != nil {
				t.Errorf("error = %v, want the change accepted", err)
			}
		})
	}
}

func TestChange_ALegacyAddressIsCheckedWhenItChangesOrAChoiceIsSet(t *testing.T) {
	t.Parallel()

	for name, edit := range map[string]func(*order.Terms){
		"another address with the same wrong UF": func(tr *order.Terms) { tr.Address = testkit.Address("01310100", "RJ") },
		"the street edited":                      func(tr *order.Terms) { a := *tr.Address; a.Street = "Rua Nova"; tr.Address = &a },
		"a frete option taken": func(tr *order.Terms) {
			c := testkit.ShippingChoice(t, 2_490, "01310100", strings.Repeat("ab", 32))
			tr.Shipping = &c
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := legacyOrder(t)
			_, err := o.Change(changeSpecOf(t, o, edit))
			if got := fieldsOf(err)["address.state"]; got != "O estado não confere com o CEP." {
				t.Errorf("fields = %v (error %v)", fieldsOf(err), err)
			}
		})
	}
}

// A choice already on the order, left as it is, is no new choice.
func TestChange_AKeptChoiceDoesNotRecheckALegacyAddress(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithShipping(2_490).Build(t)
	r := o.Record()
	bad := *testkit.Address("01310100", "RJ")
	r.Terms.Address = &bad
	legacy, err := order.Restore(r, testkit.Preset(t, testkit.PresetEncomendaMontagem))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Change(changeSpecOf(t, legacy, func(tr *order.Terms) { tr.Discount = brl(t, 10) })); err != nil {
		t.Errorf("error = %v, want the change accepted", err)
	}
}

// LinesKey and "Recalcular frete".

func TestLinesKey_StableAndSensitive(t *testing.T) {
	t.Parallel()

	b := testkit.NewOrder().WithItem(testkit.ItemOpts{Name: "A", Price: 10_000, Quantity: 2}).WithItem(testkit.ItemOpts{Name: "B", Price: 5_000})
	spec := b.Spec(t)
	key := order.LinesKey(spec.Lines)
	if len(key) != 64 || order.LinesKey(spec.Lines) != key {
		t.Fatalf("key %q is not a stable SHA-256 hex", key)
	}
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	if o.LinesKey() != key {
		t.Error("the order's key differs from its specs' key")
	}

	mutations := map[string]func(l []order.LineSpec) []order.LineSpec{
		"a price":    func(l []order.LineSpec) []order.LineSpec { l[0].Price = brl(t, l[0].Price.Cents()+1); return l },
		"a quantity": func(l []order.LineSpec) []order.LineSpec { l[0].Items[0].Snapshot.Quantity++; return l },
		"an item": func(l []order.LineSpec) []order.LineSpec {
			l[0].Items[0].Snapshot.CatalogItem = shared.ItemID(testkit.NextID())
			return l
		},
		"a choice": func(l []order.LineSpec) []order.LineSpec {
			l[0].Items[0].Snapshot.Options = []order.ChosenOption{{Choice: shared.ChoiceID(testkit.NextID())}}
			return l
		},
		"a kit": func(l []order.LineSpec) []order.LineSpec {
			l[0].Kit = &order.KitSnapshot{Kit: shared.KitID(testkit.NextID())}
			return l
		},
		"a line":     func(l []order.LineSpec) []order.LineSpec { return append(l, l[0]) },
		"a line out": func(l []order.LineSpec) []order.LineSpec { return l[:1] },
		"the order":  func(l []order.LineSpec) []order.LineSpec { l[0], l[1] = l[1], l[0]; return l },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := order.LinesKey(mutate(cloneSpecs(spec.Lines))); got == key {
				t.Errorf("changing %s kept the key", name)
			}
		})
	}
	t.Run("ids, names and sourcing are not in the key", func(t *testing.T) {
		t.Parallel()
		lines := cloneSpecs(spec.Lines)
		lines[0].ID = shared.OrderLineID(testkit.NextID())
		lines[0].Items[0].ID = shared.OrderItemID(testkit.NextID())
		lines[0].Items[0].Snapshot.Name = "Outro nome"
		lines[0].Items[0].Sourcing = order.Sourcing{}
		if order.LinesKey(lines) != key {
			t.Error("an id, a name or a sourcing change moved the key")
		}
	})
}

func cloneSpecs(in []order.LineSpec) []order.LineSpec {
	out := make([]order.LineSpec, len(in))
	for i, l := range in {
		l.Items = append([]order.ItemSpec(nil), l.Items...)
		out[i] = l
	}
	return out
}

func TestShippingStale(t *testing.T) {
	t.Parallel()

	t.Run("lines changed", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithShipping(2_490).Build(t)
		if o.ShippingStale() {
			t.Fatal("stale at once")
		}
		spec := changeSpecOf(t, o, func(*order.Terms) {})
		spec.Lines[0].Items[0].Snapshot.Quantity = 2
		spec.Lines[0].Price = brl(t, 200_000)
		if _, err := o.Change(spec); err != nil {
			t.Fatal(err)
		}
		if !o.ShippingStale() {
			t.Error("the lines changed and the frete is not stale")
		}
		if got := o.Terms().Freight.Cents(); got != 2_490 {
			t.Errorf("frete = %d: it stays until staff recalculate", got)
		}
	})
	t.Run("address moved to another CEP", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithShipping(2_490).Build(t)
		spec := changeSpecOf(t, o, func(tr *order.Terms) { tr.Address = testkit.Address("20040020", "RJ") })
		spec.CustomerApproved = false
		if _, err := o.Change(spec); err != nil {
			t.Fatal(err)
		}
		if !o.ShippingStale() {
			t.Error("the CEP changed and the frete is not stale")
		}
	})
	t.Run("the same CEP typed with a hyphen is not stale", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithShipping(2_490).Build(t)
		spec := changeSpecOf(t, o, func(tr *order.Terms) { tr.Address = testkit.Address("01310-100", "SP") })
		spec.CustomerApproved = false
		if _, err := o.Change(spec); err != nil {
			t.Fatal(err)
		}
		if o.ShippingStale() {
			t.Error("a hyphen made the frete stale")
		}
	})
	t.Run("a typed frete is never stale", func(t *testing.T) {
		t.Parallel()
		if testkit.NewOrder().WithFreight(500).Build(t).ShippingStale() {
			t.Error("a frete with no choice is stale")
		}
	})
}

func TestRestore_StoreChoice(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithShipping(2_490).FromStore().Build(t)
	back, err := order.Restore(o.Record(), o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	if c := back.Terms().Shipping; c == nil || c.Option.Price.Cents() != 2_490 || c.LinesKey != o.LinesKey() {
		t.Errorf("restored choice = %+v", c)
	}
	// Staff may have adjusted the frete after the placement: it still restores.
	adjusted := o.Record()
	adjusted.Terms.Freight = brl(t, 9_999)
	if _, err := order.Restore(adjusted, o.Workflow()); err != nil {
		t.Errorf("an adjusted frete: %v", err)
	}
	// A choice on a pickup is a broken row.
	pickup := o.Record()
	pickup.Terms.Handover, pickup.Terms.Address = order.HandoverPickup, nil
	if _, err := order.Restore(pickup, o.Workflow()); !errors.Is(err, order.ErrInvalidRecord) {
		t.Errorf("a choice on a pickup: error = %v, want ErrInvalidRecord", err)
	}
}

func TestStoreOrder_KitScramblerDatesWithAFrete(t *testing.T) {
	t.Parallel()

	// The Kit Scrambler reference (15 + 3 + 2 = day 20) holds for a store
	// page order with a quoted frete: the frete moves no date (ADR 0038).
	spec := testkit.NewOrder().WithLine(cb500x(t)).WithShipping(2_490).FromStore().Spec(t)
	spec.Now = time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	spec.Today = date(t, "2026-11-28")
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := o.Promise(); got != date(t, "2026-12-18") {
		t.Errorf("promise = %s, want 20 days from today", got)
	}
}

// Tracking codes and the hand-over by the carrier.

func trackingRef(t *testing.T) shipping.TrackingRef {
	t.Helper()
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func TestNoteTrackingCode(t *testing.T) {
	t.Parallel()

	t.Run("a delivery", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithFreight(100).Build(t)
		before := len(o.PendingHistory())
		if err := o.NoteTrackingCode(trackingRef(t), owner(t, o), day1); err != nil {
			t.Fatal(err)
		}
		h := o.PendingHistory()
		e := h[len(h)-1]
		if len(h) != before+1 || e.Kind != order.HistoryTrackingCode || e.By.IsZero() || e.Carrier != shipping.CarrierCorreios ||
			e.CarrierName != "Correios" || e.TrackingCode != "AA123456789BR" {
			t.Errorf("entry = %+v", e)
		}
	})
	t.Run("a pickup is refused", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().Build(t)
		err := o.NoteTrackingCode(trackingRef(t), owner(t, o), day1)
		if !errors.Is(err, order.ErrNotDelivery) || !errors.Is(err, shared.ErrInvalid) || fieldsOf(err)["handover"] != "O código de rastreio é só para pedidos com entrega." {
			t.Errorf("error = %v (%v)", err, fieldsOf(err))
		}
	})
	t.Run("a cancelled order is refused", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithFreight(100).Build(t)
		if err := o.Cancel("Desistiu", owner(t, o), day1); err != nil {
			t.Fatal(err)
		}
		if err := o.NoteTrackingCode(trackingRef(t), owner(t, o), day1); !errors.Is(err, order.ErrOrderClosed) {
			t.Errorf("error = %v, want ErrOrderClosed", err)
		}
	})
	t.Run("no code is refused", func(t *testing.T) {
		t.Parallel()
		o := testkit.NewOrder().WithFreight(100).Build(t)
		if err := o.NoteTrackingCode(shipping.RestoreTrackingRef(shipping.CarrierCorreios, "Correios", ""), owner(t, o), day1); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("error = %v", err)
		}
	})
}
