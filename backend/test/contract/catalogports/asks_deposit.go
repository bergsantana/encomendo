package catalogports

import (
	"context"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// "Pede sinal" (ADR 0039 section 9): a new item asks, and the switch reads
// back as it was saved through ByID, ByIDs and PublicFacts, off and on
// again. A repository that stored or read it wrongly would turn every
// order of the item into one with no sinal, with nothing failing.

func itemAsksDeposit(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", inHouse: true, published: true})
	want := func(label string, asks bool) {
		t.Helper()
		h.in(t, tn.scope(), func(ctx context.Context) error {
			got, err := h.Items.ByID(ctx, tn.id, it.ID())
			if err != nil || got.AsksDeposit() != asks {
				t.Errorf("%s: ByID asks = %v (err %v), want %v", label, got != nil && got.AsksDeposit(), err, asks)
			}
			facts, err := h.Items.ByIDs(ctx, tn.id, []shared.ItemID{it.ID()})
			if err != nil || len(facts) != 1 || facts[0].Facts.AsksDeposit != asks {
				t.Errorf("%s: ByIDs = %+v, %v; want asks %v", label, facts, err, asks)
			}
			return nil
		})
		h.in(t, tn.storePage(), func(ctx context.Context) error {
			facts, err := h.Items.PublicFacts(ctx, tn.id, []shared.ItemID{it.ID()})
			if err != nil || len(facts) != 1 || facts[0].Facts.AsksDeposit != asks {
				t.Errorf("%s: PublicFacts = %+v, %v; want asks %v", label, facts, err, asks)
			}
			return nil
		})
	}
	want("a new item", true)
	for _, asks := range []bool{false, true} {
		h.in(t, tn.scope(), func(ctx context.Context) error {
			got, err := h.Items.ByID(ctx, tn.id, it.ID())
			if err != nil {
				return err
			}
			got.SetAsksDeposit(asks)
			return h.Items.Update(ctx, got)
		})
		want("after the switch", asks)
	}
}
