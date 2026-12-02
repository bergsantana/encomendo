package catalogports

import (
	"context"
	"slices"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// "Preço sob consulta" (ADR 0037): an item or kit on request is stored with
// no price and reads back with the flag, through every read.

func itemOnRequest(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco sob medida", inHouse: true, published: true, onRequest: true})
	h.in(t, tn.scope(), func(ctx context.Context) error {
		got, err := h.Items.ByID(ctx, tn.id, it.ID())
		if err != nil || !got.PriceOnRequest() || got.Price() != brl(t, 0) {
			t.Fatalf("ByID = %+v, %v; want on request with no price", got, err)
		}
		facts, err := h.Items.ByIDs(ctx, tn.id, []shared.ItemID{it.ID()})
		if err != nil || len(facts) != 1 || !facts[0].Facts.PriceOnRequest {
			t.Errorf("ByIDs = %+v, %v", facts, err)
		}
		// The price comes back when the flag is turned off.
		if err := got.Edit(catalog.ItemDetails{Name: got.Name(), Price: brl(t, 9000)}); err != nil {
			return err
		}
		if err := h.Items.Update(ctx, got); err != nil {
			return err
		}
		back, err := h.Items.ByID(ctx, tn.id, it.ID())
		if err != nil || back.PriceOnRequest() || back.Price() != brl(t, 9000) {
			t.Errorf("after pricing it: %+v, %v", back, err)
		}
		return nil
	})
	other := h.addItem(t, tn, itemSpec{name: "Capa sob medida", inHouse: true, published: true, onRequest: true})
	h.in(t, tn.storePage(), func(ctx context.Context) error {
		facts, err := h.Items.PublicFacts(ctx, tn.id, []shared.ItemID{other.ID()})
		if err != nil || len(facts) != 1 || !facts[0].Facts.PriceOnRequest {
			t.Errorf("PublicFacts = %+v, %v", facts, err)
		}
		list, err := h.Items.Published(ctx, tn.id)
		i := slices.IndexFunc(list, func(p appcatalog.PublishedItem) bool { return p.ID == other.ID() })
		if err != nil || i < 0 || !list[i].PriceOnRequest || list[i].Price.Cents() != 0 {
			t.Errorf("Published = %+v, %v", list, err)
		}
		return nil
	})
}

func itemAnyKits(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", inHouse: true})
	alt := h.addItem(t, tn, itemSpec{name: "Banco reserva", inHouse: true})
	alfa := h.addKit(t, tn, kitSpec{name: "Alfa", items: []catalog.KitItem{{Item: alt.ID(), Quantity: 1, Swappable: true, Alternatives: []shared.ItemID{it.ID()}}}})
	old := h.addKit(t, tn, kitSpec{name: "Arquivado", items: []catalog.KitItem{member(it.ID())}, archived: true})
	h.in(t, tn.scope(), func(ctx context.Context) error {
		refs, err := h.Items.KitsHolding(ctx, tn.id, it.ID())
		want := []appcatalog.Reference{{ID: shared.ID(alfa.ID()), Name: "Alfa"}, {ID: shared.ID(old.ID()), Name: "Arquivado"}}
		if err != nil || !slices.Equal(refs, want) {
			t.Errorf("KitsHolding = %+v, %v; want Alfa (alternative) and the archived kit", refs, err)
		}
		if refs, err := h.Items.KitsHolding(ctx, tn.id, shared.ItemID(h.NewID())); err != nil || len(refs) != 0 {
			t.Errorf("an item in no kit = %v, %v", refs, err)
		}
		return nil
	})
	other := h.newTenant(t)
	h.in(t, other.scope(), func(ctx context.Context) error {
		if refs, err := h.Items.KitsHolding(ctx, other.id, it.ID()); err != nil || len(refs) != 0 {
			t.Errorf("another store's kits = %v, %v", refs, err)
		}
		return nil
	})
}

func kitOnRequest(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", inHouse: true})
	k := h.addKit(t, tn, kitSpec{name: "Kit sob medida", items: []catalog.KitItem{member(it.ID())}, published: true, onRequest: true})
	h.in(t, tn.scope(), func(ctx context.Context) error {
		got, err := h.Kits.ByID(ctx, tn.id, k.ID())
		if err != nil || !got.PriceOnRequest() || got.Price() != brl(t, 0) {
			t.Errorf("ByID = %+v, %v; want on request with no price", got, err)
		}
		return nil
	})
	h.in(t, tn.storePage(), func(ctx context.Context) error {
		list, err := h.Kits.Published(ctx, tn.id)
		if err != nil || len(list) != 1 || !list[0].PriceOnRequest() {
			t.Errorf("Published = %+v, %v", list, err)
		}
		return nil
	})
}
