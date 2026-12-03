package catalog

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

func packageOf(t testing.TB, weight, h, w, l int) *shipping.Package {
	t.Helper()
	p, err := shipping.ParsePackage(shipping.PackageInput{WeightGrams: &weight, HeightCm: &h, WidthCm: &w, LengthCm: &l}, "package")
	if err != nil || p == nil {
		t.Fatalf("ParsePackage = %v, %v", p, err)
	}
	return p
}

func TestItem_Package_RoundTrip(t *testing.T) {
	t.Parallel()

	in := toOrderInput(t)
	if i := newItem(t, 1, in); true {
		if _, ok := i.Package(); ok {
			t.Error("an item without a package reports one")
		}
	}
	pkg := packageOf(t, 1200, 10, 20, 30)
	in.Package = pkg
	it := newItem(t, 1, in)
	got, ok := it.Package()
	if !ok || got != *pkg {
		t.Fatalf("Package = %+v, %v", got, ok)
	}

	back, err := RestoreItem(ItemRecord{
		Tenant: tenantID, ID: itemID(1), Name: it.Name(), Price: it.Price(), Version: 1, AsksDeposit: true,
		Sourcing: SourcingRecord{Mode: ModeInHouse, ProductionDays: 3}, Package: pkg,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := back.Package(); !ok || got != *pkg {
		t.Errorf("restored Package = %+v, %v", got, ok)
	}

	// Edit replaces the whole details, so editing without a package clears it.
	d := in.ItemDetails
	d.Package = nil
	if err := it.Edit(d); err != nil {
		t.Fatal(err)
	}
	if _, ok := it.Package(); ok {
		t.Error("Edit without a package kept the old one")
	}
}

func TestItem_Package_IsACopyAndTheZeroIsNone(t *testing.T) {
	t.Parallel()

	pkg := packageOf(t, 500, 5, 5, 5)
	in := toOrderInput(t)
	in.Package = pkg
	it := newItem(t, 1, in)
	*pkg = shipping.Package{}
	if got, ok := it.Package(); !ok || got.WeightGrams() != 500 {
		t.Errorf("the item shares the caller's package: %+v, %v", got, ok)
	}
	in.Package = &shipping.Package{}
	if _, ok := newItem(t, 2, in).Package(); ok {
		t.Error("a zero Package counts as a package")
	}
}

func TestItem_Package_DoesNotChangePriceOrPublishing(t *testing.T) {
	t.Parallel()

	in := toOrderInput(t)
	without := newItem(t, 1, in)
	in.Package = packageOf(t, 500, 5, 5, 5)
	with := newItem(t, 1, in)
	if without.Price() != with.Price() || with.Published() != without.Published() || with.ReadyDays() != without.ReadyDays() {
		t.Error("a package changed the price, publishing or the ready days")
	}
	// An item on request keeps its package (ADR 0038): it may still be quoted when sold some other way.
	req := onRequestItemInput(t)
	req.Package = in.Package
	if _, ok := newItem(t, 3, req).Package(); !ok {
		t.Error("an item on request lost its package")
	}
}

func TestItemFacts_CarriesPackage(t *testing.T) {
	t.Parallel()

	in := toOrderInput(t)
	if f := newItem(t, 1, in).Facts(); f.Package != nil {
		t.Errorf("Facts.Package = %+v for an item without one", f.Package)
	}
	pkg := packageOf(t, 800, 8, 8, 8)
	in.Package = pkg
	f := newItem(t, 1, in).Facts()
	if f.Package == nil || *f.Package != *pkg {
		t.Fatalf("Facts.Package = %+v", f.Package)
	}
	*f.Package = shipping.Package{}
	if got, _ := newItem(t, 1, in).Package(); got.IsZero() {
		t.Error("Facts shares the item's package")
	}
}

func TestKit_Package_Optional(t *testing.T) {
	t.Parallel()

	lookup := validLookup(t)
	k := newKit(t, 1, validKitInput(t), lookup)
	if _, ok := k.Package(); ok {
		t.Error("a kit without a package reports one")
	}

	// A kit's package never comes from its items.
	itemPkg := packageOf(t, 300, 3, 3, 3)
	for id, f := range lookup {
		f.Package = itemPkg
		lookup[id] = f
	}
	if _, ok := newKit(t, 2, validKitInput(t), lookup).Package(); ok {
		t.Error("a kit took its items' package")
	}

	pkg := packageOf(t, 5000, 30, 40, 50)
	in := validKitInput(t)
	in.Package = pkg
	k = newKit(t, 3, in, lookup)
	if got, ok := k.Package(); !ok || got != *pkg {
		t.Fatalf("Package = %+v, %v", got, ok)
	}

	back, err := RestoreKit(KitRecord{
		Tenant: tenantID, ID: kitID(3), Name: k.Name(), Price: k.Price(), SwapMode: SwapKeepDiscount,
		Items: in.Items, Version: 1, Package: pkg,
	}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := back.Package(); !ok || got != *pkg {
		t.Errorf("restored Package = %+v, %v", got, ok)
	}

	// Replace swaps the whole input: without a package the kit goes back to its items.
	if err := k.Replace(validKitInput(t), lookup); err != nil {
		t.Fatal(err)
	}
	if _, ok := k.Package(); ok {
		t.Error("Replace without a package kept the old one")
	}
}
