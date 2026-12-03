package catalog

import (
	"errors"
	"testing"
)

func TestItem_AsksDeposit_DefaultsOnAndSurvivesEdits(t *testing.T) {
	t.Parallel()

	i := newItem(t, 1, toOrderInput(t))
	if !i.AsksDeposit() || !i.Facts().AsksDeposit {
		t.Fatal("a new item does not ask for a sinal; ADR 0039 section 9 says it does by default")
	}
	i.SetAsksDeposit(false)
	in := toOrderInput(t)
	in.Name = "Outro nome"
	if err := i.Replace(in); err != nil {
		t.Fatal(err)
	}
	if err := i.Edit(in.ItemDetails); err != nil {
		t.Fatal(err)
	}
	if i.AsksDeposit() || i.Facts().AsksDeposit {
		t.Error("editing the details turned \"Pede sinal\" back on")
	}
	i.SetAsksDeposit(true)
	if !i.AsksDeposit() {
		t.Error("SetAsksDeposit(true) left it off")
	}
}

func TestRestoreItem_KeepsAsksDeposit(t *testing.T) {
	t.Parallel()

	for _, asks := range []bool{true, false} {
		rec := ItemRecord{
			Tenant: tenantID, ID: itemID(1), Name: "Banco", Price: moneyOf(t, 500),
			Sourcing: SourcingRecord{Mode: ModeInHouse, ProductionDays: 3}, Version: 1, AsksDeposit: asks,
		}
		it, err := RestoreItem(rec)
		if err != nil {
			t.Fatal(err)
		}
		if it.AsksDeposit() != asks {
			t.Errorf("restored AsksDeposit = %v, want %v", it.AsksDeposit(), asks)
		}
	}
}

// withAsks returns lookup with only the items in asking marked "Pede sinal".
func withAsks(lookup ItemLookup, asking ...byte) ItemLookup {
	for id, f := range lookup {
		f.AsksDeposit = false
		lookup[id] = f
	}
	for _, n := range asking {
		f := lookup[itemID(n)]
		f.AsksDeposit = true
		lookup[itemID(n)] = f
	}
	return lookup
}

func TestKit_AsksDeposit_WhenAnyItemAsks(t *testing.T) {
	t.Parallel()

	// ADR 0039, choice B: a kit has no switch and asks when any item does.
	tests := []struct {
		name   string
		asking []byte
		swaps  []Swap
		want   bool
	}{
		{name: "no item asks", want: false},
		{name: "only the exhaust asks", asking: []byte{exhaust}, want: true},
		{name: "every item asks", asking: []byte{seat, exhaust, handlebar}, want: true},
		{name: "an alternative that is not in the kit asks", asking: []byte{richSeat}, want: false},
		{name: "the asking seat is swapped out", asking: []byte{seat}, swaps: []Swap{{Item: itemID(seat), With: itemID(cheapSeat)}}, want: false},
		{name: "a swapped-in seat asks", asking: []byte{richSeat}, swaps: []Swap{{Item: itemID(seat), With: itemID(richSeat)}}, want: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lookup := withAsks(validLookup(t), tc.asking...)
			k := newKit(t, 1, validKitInput(t), lookup)
			got, err := k.AsksDepositWithSwaps(lookup, tc.swaps)
			if err != nil || got != tc.want {
				t.Errorf("AsksDepositWithSwaps = %v, %v; want %v", got, err, tc.want)
			}
			if len(tc.swaps) > 0 {
				return
			}
			if got, err := k.AsksDeposit(lookup); err != nil || got != tc.want {
				t.Errorf("AsksDeposit = %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

func TestKit_AsksDeposit_Refusals(t *testing.T) {
	t.Parallel()

	lookup := validLookup(t)
	k := newKit(t, 1, validKitInput(t), lookup)
	delete(lookup, itemID(exhaust))
	if _, err := k.AsksDeposit(lookup); !errors.Is(err, ErrItemMissing) {
		t.Errorf("missing item: err = %v, want ErrItemMissing", err)
	}
	if _, err := k.AsksDepositWithSwaps(validLookup(t), []Swap{{Item: itemID(exhaust), With: itemID(seat)}}); !errors.Is(err, ErrSwapNotAllowed) {
		t.Errorf("bad swap: err = %v, want ErrSwapNotAllowed", err)
	}
}
