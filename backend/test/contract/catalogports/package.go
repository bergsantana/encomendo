package catalogports

import (
	"context"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// "Peso e medidas" (ADR 0038): an item or kit with one reads it back through
// every read that returns it, and an edit changes or clears it. A package is
// weight in grams and three sides in centimetres.

func pack(t *testing.T, weightG, h, w, l int) *shipping.Package {
	t.Helper()
	p, err := shipping.ParsePackage(shipping.PackageInput{WeightGrams: &weightG, HeightCm: &h, WidthCm: &w, LengthCm: &l}, "package")
	if err != nil || p == nil {
		t.Fatalf("package: %v", err)
	}
	return p
}

// wantPackage fails unless p is the package want, or none when want is nil.
func wantPackage(t *testing.T, where string, got *shipping.Package, want *shipping.Package) {
	t.Helper()
	switch {
	case want == nil && got != nil:
		t.Errorf("%s: package %+v, want none", where, *got)
	case want != nil && (got == nil || *got != *want):
		t.Errorf("%s: package %v, want %+v", where, got, *want)
	}
}

// packageOf is want for the id of the item or kit that has one, else none.
func packageOf[ID comparable](id, withID ID, want *shipping.Package) *shipping.Package {
	if id == withID {
		return want
	}
	return nil
}

func optPackage(p shipping.Package, ok bool) *shipping.Package {
	if !ok {
		return nil
	}
	return &p
}

func itemPackage(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	want := pack(t, 850, 12, 30, 40)
	with := h.addItem(t, tn, itemSpec{name: "Banco", inHouse: true, published: true, pkg: want})
	without := h.addItem(t, tn, itemSpec{name: "Capa", inHouse: true, published: true})
	h.in(t, tn.scope(), func(ctx context.Context) error {
		for it, w := range map[*catalog.Item]*shipping.Package{with: want, without: nil} {
			got, err := h.Items.ByID(ctx, tn.id, it.ID())
			if err != nil {
				return err
			}
			p, ok := got.Package()
			wantPackage(t, "ByID "+it.Name(), optPackage(p, ok), w)
			if diff := sameItem(got, it, 1); diff != "" {
				t.Errorf("%s reads back with other %s", it.Name(), diff)
			}
		}
		facts, err := h.Items.ByIDs(ctx, tn.id, []shared.ItemID{with.ID(), without.ID()})
		if err != nil || len(facts) != 2 {
			t.Fatalf("ByIDs = %+v, %v", facts, err)
		}
		for _, f := range facts {
			wantPackage(t, "ByIDs "+f.Name, f.Facts.Package, packageOf(f.ID, with.ID(), want))
		}
		return nil
	})
	h.in(t, tn.storePage(), func(ctx context.Context) error {
		facts, err := h.Items.PublicFacts(ctx, tn.id, []shared.ItemID{with.ID(), without.ID()})
		if err != nil || len(facts) != 2 {
			t.Fatalf("PublicFacts = %+v, %v", facts, err)
		}
		for _, f := range facts {
			wantPackage(t, "PublicFacts "+f.Name, f.Facts.Package, packageOf(f.ID, with.ID(), want))
		}
		return nil
	})
	itemPackageEdits(t, h, tn, with.ID())
}

// itemPackageEdits changes the item's package, then clears it, reading it
// back after each save.
func itemPackageEdits(t *testing.T, h Harness, tn tenant, id shared.ItemID) {
	t.Helper()
	h.in(t, tn.scope(), func(ctx context.Context) error {
		got, err := h.Items.ByID(ctx, tn.id, id)
		if err != nil {
			return err
		}
		for _, step := range []struct {
			name string
			next *shipping.Package
		}{{"changed", pack(t, 1200, 15, 35, 45)}, {"cleared", nil}} {
			if err := got.Edit(catalog.ItemDetails{Name: got.Name(), Price: got.Price(), Package: step.next}); err != nil {
				return err
			}
			if err := h.Items.Update(ctx, got); err != nil {
				t.Fatalf("%s: Update: %v", step.name, err)
			}
			if got, err = h.Items.ByID(ctx, tn.id, id); err != nil {
				return err
			}
			p, ok := got.Package()
			wantPackage(t, step.name, optPackage(p, ok), step.next)
		}
		return nil
	})
}

func kitPackage(t *testing.T, h Harness) {
	tn := h.newTenant(t)
	it := h.addItem(t, tn, itemSpec{name: "Banco", inHouse: true})
	want := pack(t, 2400, 20, 40, 60)
	with := h.addKit(t, tn, kitSpec{name: "Kit com caixa", items: []catalog.KitItem{member(it.ID())}, published: true, pkg: want})
	without := h.addKit(t, tn, kitSpec{name: "Kit sem caixa", items: []catalog.KitItem{member(it.ID())}, published: true})
	h.in(t, tn.scope(), func(ctx context.Context) error {
		for k, w := range map[*catalog.Kit]*shipping.Package{with: want, without: nil} {
			got, err := h.Kits.ByID(ctx, tn.id, k.ID())
			if err != nil {
				return err
			}
			p, ok := got.Package()
			wantPackage(t, "ByID "+k.Name(), optPackage(p, ok), w)
			if diff := sameKit(got, k, 1); diff != "" {
				t.Errorf("%s reads back with other %s", k.Name(), diff)
			}
		}
		return nil
	})
	h.in(t, tn.storePage(), func(ctx context.Context) error {
		list, err := h.Kits.Published(ctx, tn.id)
		if err != nil || len(list) != 2 {
			t.Fatalf("Published = %d kits, %v", len(list), err)
		}
		for _, k := range list {
			p, ok := k.Package()
			wantPackage(t, "Published "+k.Name(), optPackage(p, ok), packageOf(k.ID(), with.ID(), want))
		}
		return nil
	})
	kitPackageEdits(t, h, tn, with.ID(), it)
}

// kitPackageEdits changes the kit's package, then clears it, reading it back
// after each save. member is the item the kit holds.
func kitPackageEdits(t *testing.T, h Harness, tn tenant, id shared.KitID, member *catalog.Item) {
	t.Helper()
	h.in(t, tn.scope(), func(ctx context.Context) error {
		got, err := h.Kits.ByID(ctx, tn.id, id)
		if err != nil {
			return err
		}
		lookup := catalog.ItemLookup{member.ID(): {Price: member.Price()}}
		for _, step := range []struct {
			name string
			next *shipping.Package
		}{{"changed", pack(t, 3000, 25, 45, 65)}, {"cleared", nil}} {
			in := catalog.KitInput{Name: got.Name(), Price: got.Price(), Items: []catalog.KitItem{{Item: member.ID(), Quantity: 1}}, Package: step.next}
			if err := got.Replace(in, lookup); err != nil {
				return err
			}
			if err := h.Kits.Update(ctx, got); err != nil {
				t.Fatalf("%s: Update: %v", step.name, err)
			}
			if got, err = h.Kits.ByID(ctx, tn.id, id); err != nil {
				return err
			}
			p, ok := got.Package()
			wantPackage(t, step.name, optPackage(p, ok), step.next)
		}
		return nil
	})
}
