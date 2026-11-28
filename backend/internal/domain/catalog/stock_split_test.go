package catalog

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/supplier"
)

// stockOptions returns two options: Tamanho, which splits the stock, and
// Gravação, which does not (ADR 0032).
func stockOptions(t testing.TB) []OptionInput {
	return []OptionInput{
		{ID: optionID(1), Name: "Tamanho", Required: true, SplitsStock: true, Choices: []ChoiceInput{
			{ID: choiceID(1), Label: "M", ExtraPrice: moneyOf(t, 0)},
			{ID: choiceID(2), Label: "G", ExtraPrice: moneyOf(t, 0)},
		}},
		{ID: optionID(2), Name: "Gravação", Choices: []ChoiceInput{
			{ID: choiceID(3), Label: "Com nome", ExtraPrice: moneyOf(t, 1500), ExtraDays: 2},
		}},
	}
}

func stockInput(t testing.TB) ItemInput {
	in := toOrderInput(t)
	in.Sourcing.Mode = ModeStock
	in.Options = stockOptions(t)
	return in
}

func TestNewOption_SplitsStock(t *testing.T) {
	t.Parallel()
	o, err := NewOption(stockOptions(t)[0])
	if err != nil {
		t.Fatal(err)
	}
	if !o.SplitsStock() {
		t.Error("SplitsStock() = false, want true")
	}
	plain, err := NewOption(stockOptions(t)[1])
	if err != nil {
		t.Fatal(err)
	}
	if plain.SplitsStock() {
		t.Error("an option without the flag splits stock")
	}
}

func TestItem_SplitsStockOnlyOnStockItems(t *testing.T) {
	t.Parallel()
	want := map[string]string{"options[0].splitsStock": msgSplitsStockNotStock}

	t.Run("a stock item lists the splitting options", func(t *testing.T) {
		t.Parallel()
		i := newItem(t, 1, stockInput(t))
		got := i.StockSplitting()
		if len(got) != 1 || got[0] != optionID(1) {
			t.Errorf("StockSplitting() = %v, want only Tamanho", got)
		}
	})
	t.Run("new to_order item with the flag", func(t *testing.T) {
		t.Parallel()
		in := stockInput(t)
		in.Sourcing.Mode = ModeToOrder
		_, err := NewItem(tenantID, itemID(2), in)
		wantFields(t, err, want)
	})
	t.Run("edit adds the flag to a to_order item", func(t *testing.T) {
		t.Parallel()
		in := toOrderInput(t)
		i := newItem(t, 3, in)
		d := in.ItemDetails
		d.Options = stockOptions(t)
		wantFields(t, i.Edit(d), want)
		if len(i.Options()) != 0 {
			t.Error("a refused edit changed the options")
		}
	})
	t.Run("replace to in_house keeping the flag", func(t *testing.T) {
		t.Parallel()
		i := newItem(t, 4, stockInput(t))
		in := inHouseInput(t)
		in.Options = stockOptions(t)
		wantFields(t, i.Replace(in), want)
	})
	t.Run("leaving Estoque clears the flag, so the form can be saved again", func(t *testing.T) {
		t.Parallel()
		i := newItem(t, 5, stockInput(t))
		if err := i.ReplaceSourcing(toOrderInput(t).Sourcing); err != nil {
			t.Fatal(err)
		}
		if got := i.StockSplitting(); got != nil || i.Options()[0].SplitsStock() {
			t.Errorf("StockSplitting() = %v, flag %v after leaving Estoque; want both gone", got, i.Options()[0].SplitsStock())
		}
		d := toOrderInput(t).ItemDetails
		for _, o := range i.Options() {
			d.Options = append(d.Options, OptionInput{ID: o.ID(), Name: o.Name(), Required: o.Required(), SplitsStock: o.SplitsStock(),
				Choices: []ChoiceInput{{ID: o.Choices()[0].ID(), Label: o.Choices()[0].Label(), ExtraPrice: moneyOf(t, 0)}}})
		}
		if err := i.Edit(d); err != nil {
			t.Errorf("Edit echoing the options back: %v", err)
		}
	})
}

func TestRestoreItem_KeepsTheFlagOfAnItemThatLeftEstoque(t *testing.T) {
	t.Parallel()
	main, err := supplier.NewSupplierItem(supplierID(1), supplier.RoleMain, 15, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := ItemRecord{
		Tenant: tenantID, ID: itemID(1), Name: "Camiseta", Price: moneyOf(t, 4000),
		Sourcing: SourcingRecord{Mode: ModeToOrder, Main: &main}, Options: stockOptions(t), Version: 1,
	}
	i, err := RestoreItem(r)
	if err != nil {
		t.Fatalf("RestoreItem = %v, want the stored flag accepted", err)
	}
	if !i.Options()[0].SplitsStock() || i.StockSplitting() != nil {
		t.Errorf("flag %v, splitting %v; want kept and ignored", i.Options()[0].SplitsStock(), i.StockSplitting())
	}
}
