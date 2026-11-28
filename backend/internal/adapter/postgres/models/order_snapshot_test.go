package models

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func snapshotWithOptions(t *testing.T, splits ...bool) order.ItemSnapshot {
	t.Helper()
	price, err := shared.NewMoney(10_000, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	snap := order.ItemSnapshot{
		CatalogItem: shared.ItemID(shared.NewV7(1, [10]byte{1})), Name: "Banco", SourcingMode: catalog.ModeStock,
		UnitPrice: price, Quantity: 1, LeadDays: 2,
	}
	for i, s := range splits {
		snap.Options = append(snap.Options, order.ChosenOption{
			Option: shared.OptionID(shared.NewV7(1, [10]byte{2, byte(i)})), Choice: shared.ChoiceID(shared.NewV7(1, [10]byte{3, byte(i)})),
			Name: "Tamanho", Label: "M", ExtraPrice: price, SplitsStock: s,
		})
	}
	return snap
}

// A chosen option's "Separa o estoque" is part of the order's snapshot
// (ADR 0032): it reads back as stored.
func TestItemSnapshot_SplitsStockRoundTrips(t *testing.T) {
	t.Parallel()
	want := snapshotWithOptions(t, true, false)
	raw, err := marshalItemSnapshot(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := unmarshalItemSnapshot(raw, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Options) != 2 || !got.Options[0].SplitsStock || got.Options[1].SplitsStock {
		t.Errorf("options = %+v, want the first to split stock and the second not", got.Options)
	}
}

// A snapshot stored before milestone 6 has no "splitsStock" key and reads
// back as false.
func TestItemSnapshot_OldSnapshotWithoutSplitsStockReadsFalse(t *testing.T) {
	t.Parallel()
	raw := []byte(`{"catalogItem":"` + shared.NewV7(1, [10]byte{1}).String() + `","name":"Banco","sourcingMode":"stock",` +
		`"unitPriceCents":10000,"quantity":1,"leadDays":2,"options":[{"option":"` + shared.NewV7(1, [10]byte{2}).String() +
		`","choice":"` + shared.NewV7(1, [10]byte{3}).String() + `","name":"Tamanho","label":"M","extraPriceCents":0,"extraDays":0}]}`)
	got, err := unmarshalItemSnapshot(raw, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Options) != 1 || got.Options[0].SplitsStock {
		t.Errorf("options = %+v, want one that does not split stock", got.Options)
	}
}
