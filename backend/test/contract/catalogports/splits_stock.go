package catalogports

import (
	"context"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
)

// itemSplitsStock: an option's "Separa o estoque" is stored, read by the item
// and cleared by an edit (ADR 0032).
func itemSplitsStock(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", splitsStock: true, published: true})
	if got := it.StockSplitting(); len(got) != 1 {
		t.Fatalf("the built item splits %v, want its one option", got)
	}
	h.in(t, tn.scope(), func(ctx context.Context) error {
		got, err := h.Items.ByID(ctx, tn.id, it.ID())
		if err != nil {
			return err
		}
		if !got.Options()[0].SplitsStock() || !slices.Equal(got.StockSplitting(), it.StockSplitting()) {
			t.Errorf("ByID: splits %v, want the flag back", got.StockSplitting())
		}
		d := catalog.ItemDetails{
			Name: got.Name(), Description: got.Description(), Category: got.CategoryID(), Price: got.Price(),
			AttributeValues: got.AttributeValueIDs(),
		}
		for _, o := range got.Options() {
			in := catalog.OptionInput{ID: o.ID(), Name: o.Name(), Required: o.Required()} // SplitsStock left false
			for _, c := range o.Choices() {
				in.Choices = append(in.Choices, catalog.ChoiceInput{ID: c.ID(), Label: c.Label(), ExtraPrice: c.ExtraPrice(), ExtraDays: c.ExtraDays()})
			}
			d.Options = append(d.Options, in)
		}
		if err := got.Edit(d); err != nil {
			return err
		}
		return h.Items.Update(ctx, got)
	})
	h.in(t, tn.scope(), func(ctx context.Context) error {
		got, err := h.Items.ByID(ctx, tn.id, it.ID())
		if err != nil {
			return err
		}
		if got.Options()[0].SplitsStock() || got.StockSplitting() != nil {
			t.Errorf("after clearing it: splits %v, want none", got.StockSplitting())
		}
		return nil
	})
}

// itemSplitsStockOnStorePage: the published list carries the flag too.
func itemSplitsStockOnStorePage(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", splitsStock: true, published: true})
	h.in(t, tn.storePage(), func(ctx context.Context) error {
		list, err := h.Items.Published(ctx, tn.id)
		if err != nil || len(list) != 1 || !list[0].Options[0].SplitsStock() || list[0].ID != it.ID() {
			t.Errorf("Published = %+v, %v; want the item with its flag", list, err)
		}
		return nil
	})
}
