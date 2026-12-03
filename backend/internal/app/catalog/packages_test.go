package catalog_test

import (
	"errors"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// "Peso e medidas" (ADR 0038): optional on items and kits, written with
// catalog:write and no cost rule, read for quotes and labels with order:write
// and, on the store page, only for what the page offers.

func pkgInput(weight, h, w, l int) *shipping.PackageInput {
	return &shipping.PackageInput{WeightGrams: &weight, HeightCm: &h, WidthCm: &w, LengthCm: &l}
}

func TestReplaceItem_Package(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	in := h.suppliedInput("Banco")
	in.Package = pkgInput(800, 20, 30, 40)
	v, err := h.svc.CreateItem(h.admin(t), in) // catalog:write, not the owner's costs
	if err != nil {
		t.Fatal(err)
	}
	want, _ := shipping.RestorePackage(800, 20, 30, 40)
	if v.Package == nil || *v.Package != want {
		t.Fatalf("created package = %v", v.Package)
	}
	got, err := h.svc.GetItem(h.viewer(t), v.ID)
	if err != nil || got.Package == nil || *got.Package != want {
		t.Errorf("read by a viewer = %v %v", got.Package, err)
	}
	// Some fields and not others, and out-of-range values, name the fields.
	partial := h.suppliedInput("Banco")
	weight := 800
	partial.Package = &shipping.PackageInput{WeightGrams: &weight}
	if _, err := h.svc.ReplaceItem(h.admin(t), appcatalog.ReplaceItemInput{ID: v.ID, Item: partial, Version: v.Version}); !errors.Is(err, shared.ErrInvalid) || !hasField(err, "package") {
		t.Errorf("partial: err = %v", err)
	}
	heavy := h.suppliedInput("Banco")
	heavy.Package = pkgInput(shipping.MaxWeightGrams+1, 20, 30, 40)
	if _, err := h.svc.ReplaceItem(h.admin(t), appcatalog.ReplaceItemInput{ID: v.ID, Item: heavy, Version: v.Version}); !hasField(err, "package.weightGrams") {
		t.Errorf("too heavy: err = %v", err)
	}
	// An empty package clears it.
	cleared, err := h.svc.ReplaceItem(h.admin(t), appcatalog.ReplaceItemInput{ID: v.ID, Item: h.suppliedInput("Banco"), Version: v.Version})
	if err != nil || cleared.Package != nil {
		t.Errorf("cleared = %v %v", cleared.Package, err)
	}
	if _, err := h.svc.CreateItem(h.viewer(t), in); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: err = %v", err)
	}
}

func hasField(err error, name string) bool {
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		return false
	}
	for _, f := range ve.Fields {
		if f.Field == name {
			return true
		}
	}
	return false
}

func TestReplaceKit_PackageOptional(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := h.scrambler(t)
	if s.kit.Package != nil {
		t.Fatalf("a kit starts with no package of its own, got %v (never its items')", s.kit.Package)
	}
	in := kitOf("Kit Scrambler CB 500X", 65000,
		catalog.KitItem{Item: s.seat.ID, Quantity: 1}, catalog.KitItem{Item: s.wheel.ID, Quantity: 2})
	in.Package = pkgInput(5_000, 40, 50, 60)
	v, err := h.svc.ReplaceKit(h.admin(t), appcatalog.ReplaceKitInput{ID: s.kit.ID, Kit: in, Version: s.kit.Version})
	if err != nil || v.Package == nil || v.Package.WeightGrams() != 5_000 || v.Package.LengthCm() != 60 {
		t.Fatalf("with a package: %v %v", v.Package, err)
	}
	in.Package = pkgInput(5_000, 0, 50, 60)
	if _, err := h.svc.ReplaceKit(h.admin(t), appcatalog.ReplaceKitInput{ID: s.kit.ID, Kit: in, Version: v.Version}); !hasField(err, "package.heightCm") {
		t.Errorf("height 0: err = %v", err)
	}
	in.Package = nil
	v, err = h.svc.ReplaceKit(h.admin(t), appcatalog.ReplaceKitInput{ID: s.kit.ID, Kit: in, Version: v.Version})
	if err != nil || v.Package != nil {
		t.Errorf("cleared: %v %v", v.Package, err)
	}
}

func TestPackages_StaffReadsWhatHasOne(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := h.scrambler(t)
	boxed := h.suppliedInput("Com caixa")
	boxed.Package = pkgInput(300, 10, 10, 10)
	item := h.createItem(t, boxed)
	kitIn := kitOf("Kit com caixa", 9000, one(s.seat.ID))
	kitIn.Package = pkgInput(900, 20, 20, 20)
	kit := h.createKit(t, kitIn)

	got, err := h.svc.Packages(h.staff(t), []shared.ItemID{item.ID, s.wheel.ID, shared.ItemID(h.ids.NewID())}, []shared.KitID{kit.ID, s.kit.ID, shared.KitID(h.ids.NewID())})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[item.ID].WeightGrams() != 300 || len(got.Kits) != 1 || got.Kits[kit.ID].WeightGrams() != 900 {
		t.Errorf("packages = %+v, want only the item and the kit that have one", got)
	}
	if _, err := h.svc.Packages(h.viewer(t), []shared.ItemID{item.ID}, nil); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: err = %v, want forbidden (order:write)", err)
	}
	// Another store's products are never found.
	other, err := h.svc.Packages(h.as(t, h.store2, shared.RoleOwner), []shared.ItemID{item.ID}, []shared.KitID{kit.ID})
	if err != nil || len(other.Items) != 0 || len(other.Kits) != 0 {
		t.Errorf("another store read %+v %v", other, err)
	}
}

func TestStorePackages_OnlyWhatThePageOffers(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	owner := h.owner(t)
	// Give the published wheel and the unpublished draft a package, and the kit its own.
	for _, id := range []shared.ItemID{f.wheel.ID, f.draft.ID} {
		cur, err := h.svc.GetItem(owner, id)
		if err != nil {
			t.Fatal(err)
		}
		in := h.costedInput(cur.Name)
		in.Package = pkgInput(400, 10, 20, 30)
		in.Published = cur.Published
		if cur.MainSupplier == nil {
			in = inHouseInput(cur.Name, cur.Price.Cents(), 5)
			in.Package = pkgInput(400, 10, 20, 30)
		}
		if _, err := h.svc.ReplaceItem(owner, appcatalog.ReplaceItemInput{ID: id, Item: in, Version: cur.Version}); err != nil {
			t.Fatalf("ReplaceItem %s: %v", cur.Name, err)
		}
	}
	kit, err := h.svc.GetKit(owner, f.kit.ID)
	if err != nil {
		t.Fatal(err)
	}
	kin := kitOf(kit.Name, kit.Price.Cents(), catalog.KitItem{Item: f.seat.ID, Quantity: 1}, catalog.KitItem{Item: f.wheel.ID, Quantity: 2})
	kin.Published, kin.Package = true, pkgInput(2_000, 30, 30, 30)
	if _, err := h.svc.ReplaceKit(owner, appcatalog.ReplaceKitInput{ID: f.kit.ID, Kit: kin, Version: kit.Version}); err != nil {
		t.Fatal(err)
	}

	got, err := h.svc.StorePackages(h.storeScope(h.store1), []shared.ItemID{f.wheel.ID, f.draft.ID, f.seat.ID}, []shared.KitID{f.kit.ID, f.hiddenKit.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || got.Items[f.wheel.ID].WeightGrams() != 400 || len(got.Kits) != 1 || got.Kits[f.kit.ID].WeightGrams() != 2_000 {
		t.Errorf("packages = %+v, want the published wheel and kit only", got)
	}
	for name, ctx := range map[string]func() error{
		"staff": func() error { _, err := h.svc.StorePackages(owner, nil, nil); return err },
		"none":  func() error { _, err := h.svc.StorePackages(h.storeScope(shared.TenantID{}), nil, nil); return err },
	} {
		if err := ctx(); err == nil {
			t.Errorf("%s: a non store page caller was answered", name)
		}
	}
	if err := func() error { _, err := h.svc.StorePackages(owner, nil, nil); return err }(); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("staff: err = %v, want ErrNotStore", err)
	}
	// Another store's page reads none of this store's products.
	foreign, err := h.svc.StorePackages(h.storeScope(h.store2), []shared.ItemID{f.wheel.ID}, []shared.KitID{f.kit.ID})
	if err != nil || len(foreign.Items) != 0 || len(foreign.Kits) != 0 {
		t.Errorf("another store's page read %+v %v", foreign, err)
	}
}
