package catalogports

import (
	"context"
	"slices"
	"strings"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/test/contract/ptbrnames"
)

// namesOf maps a list to the names of its elements.
func namesOf[T any](list []T, name func(T) string) []string {
	out := make([]string, 0, len(list))
	for _, e := range list {
		out = append(out, name(e))
	}
	return out
}

// expectNames fails the test unless got is the contract names in order.
func expectNames(t *testing.T, what string, got []string) {
	t.Helper()
	if !slices.Equal(got, ptbrnames.ContractNames) {
		t.Errorf("%s = %q, want %q", what, got, ptbrnames.ContractNames)
	}
}

// itemPtBR inserts the contract names in a scrambled order and expects the
// pt-BR order (ADR 0034) from the paged list and from Published, across page
// boundaries.
func itemPtBR(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	for _, name := range ptbrnames.Scrambled(ptbrnames.ContractNames) {
		h.addItem(t, tn, itemSpec{name: name, inHouse: true, published: true})
	}
	h.in(t, tn.scope(), func(ctx context.Context) error {
		var got []string
		cursor := ""
		for range 10 {
			p, err := h.Items.List(ctx, tn.id, appcatalog.ItemFilter{}, page(t, cursor, 6))
			if err != nil || len(p.Items) > 6 {
				t.Fatalf("List = %v, %v", itemNames(p), err)
			}
			got = append(got, itemNames(p)...)
			if cursor = p.NextCursor; cursor == "" {
				break
			}
		}
		expectNames(t, "item names across pages", got)
		list, err := h.Items.Published(ctx, tn.id)
		if err != nil {
			t.Fatalf("Published: %v", err)
		}
		expectNames(t, "published item names", namesOf(list, func(p appcatalog.PublishedItem) string { return p.Name }))
		return nil
	})
}

// kitPtBR is itemPtBR for kits: the paged list, Published, and the kits that
// hold an item.
func kitPtBR(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", inHouse: true})
	for _, name := range ptbrnames.Scrambled(ptbrnames.ContractNames) {
		h.addKit(t, tn, kitSpec{name: name, items: []catalog.KitItem{member(it.ID())}, published: true})
	}
	h.in(t, tn.scope(), func(ctx context.Context) error {
		var got []string
		cursor := ""
		for range 10 {
			p, err := h.Kits.List(ctx, tn.id, appcatalog.KitFilter{}, page(t, cursor, 6))
			if err != nil || len(p.Items) > 6 {
				t.Fatalf("List = %v, %v", kitNames(p), err)
			}
			got = append(got, kitNames(p)...)
			if cursor = p.NextCursor; cursor == "" {
				break
			}
		}
		expectNames(t, "kit names across pages", got)
		list, err := h.Kits.Published(ctx, tn.id)
		if err != nil {
			t.Fatalf("Published: %v", err)
		}
		expectNames(t, "published kit names", namesOf(list, func(k *catalog.Kit) string { return k.Name() }))
		refs, err := h.Items.ActiveKitsHolding(ctx, tn.id, it.ID())
		if err != nil {
			t.Fatalf("ActiveKitsHolding: %v", err)
		}
		expectNames(t, "kits holding the item", namesOf(refs, func(r appcatalog.Reference) string { return r.Name }))
		return nil
	})
}

// categoriesPtBR expects the pt-BR order within a position. A category name
// is unique ignoring case, so only the first of each case pair is used; the
// others of ContractNames keep their order.
func categoriesPtBR(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	var want []string
	seen := map[string]bool{}
	for _, name := range ptbrnames.ContractNames {
		if !seen[strings.ToLower(name)] {
			seen[strings.ToLower(name)] = true
			want = append(want, name)
		}
	}
	for _, name := range ptbrnames.Scrambled(want) {
		h.addCategory(t, tn, name, 0)
	}
	h.addCategory(t, tn, "Abacate", 1) // a later position sorts after every name of position 0
	want = append(want, "Abacate")
	h.in(t, tn.scope(), func(ctx context.Context) error {
		list, err := h.Categories.List(ctx, tn.id)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		got := namesOf(list, func(c *catalog.Category) string { return c.Name() })
		if !slices.Equal(got, want) {
			t.Errorf("category names = %q, want %q", got, want)
		}
		return nil
	})
}
