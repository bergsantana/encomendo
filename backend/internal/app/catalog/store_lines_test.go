package catalog_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// storeScope is a store page request: the store from the subdomain, marked
// as the store page, with no user (ADR 0033).
func (h *harness) storeScope(tenant shared.TenantID) context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
}

// wheelChoice picks the wheel's required option: Preta, with no extra.
func wheelChoice(f storeFixture) appcatalog.OptionChoice {
	o := f.wheel.Options[0]
	return appcatalog.OptionChoice{Item: f.wheel.ID, Option: o.ID, Choice: o.Choices[1].ID}
}

func TestStoreLines_LooseItemAndKitSnapshots(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	red := appcatalog.OptionChoice{Item: f.wheel.ID, Option: f.wheel.Options[0].ID, Choice: f.wheel.Options[0].Choices[0].ID}

	lines, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{
		{Item: f.wheel.ID, Quantity: 3, Options: []appcatalog.OptionChoice{red}},
		{Kit: f.kit.ID, Options: []appcatalog.OptionChoice{red}},
	})
	if err != nil {
		t.Fatal(err)
	}
	// (100,00 + 5,00) × 3
	loose := lines[0]
	if loose.Price.Cents() != 31_500 || len(loose.Items) != 1 || loose.Items[0].Name != "Roda raiada" ||
		loose.Items[0].SourcingMode != catalog.ModeToOrder || loose.Items[0].ReadyDays != 7 || loose.Items[0].Options[0].ExtraDays != 2 {
		t.Errorf("loose line = %+v", loose)
	}
	// The kit's price, plus the wheel's option extra × its quantity of 2.
	kit := lines[1]
	if kit.Kit == nil || kit.Kit.Name != "Kit Scrambler CB 500X" || kit.Price.Cents() != 66_000 || len(kit.Items) != 2 || kit.Items[1].Quantity != 2 {
		t.Errorf("kit line = %+v", kit)
	}
}

func TestStoreLines_UnpublishedRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	cases := map[string]struct {
		scope context.Context
		req   appcatalog.OrderLineRequest
	}{
		"an unpublished item":      {h.storeScope(h.store1), appcatalog.OrderLineRequest{Item: f.draft.ID, Quantity: 1}},
		"an archived item":         {h.storeScope(h.store1), appcatalog.OrderLineRequest{Item: f.archived.ID, Quantity: 1}},
		"an unpublished kit":       {h.storeScope(h.store1), appcatalog.OrderLineRequest{Kit: f.hiddenKit.ID}},
		"an unknown item":          {h.storeScope(h.store1), appcatalog.OrderLineRequest{Item: shared.ItemID(h.ids.NewID()), Quantity: 1}},
		"an unknown kit":           {h.storeScope(h.store1), appcatalog.OrderLineRequest{Kit: shared.KitID(h.ids.NewID())}},
		"another store's item":     {h.storeScope(h.store2), appcatalog.OrderLineRequest{Item: f.wheel.ID, Quantity: 1}},
		"another store's kit":      {h.storeScope(h.store2), appcatalog.OrderLineRequest{Kit: f.kit.ID}},
		"a swap to an unpublished": {h.storeScope(h.store1), appcatalog.OrderLineRequest{Kit: f.kit.ID, Options: []appcatalog.OptionChoice{wheelChoice(f)}, Swaps: []catalog.Swap{{Item: f.seat.ID, With: f.draftAlt.ID}}}},
	}
	for name, c := range cases {
		good := appcatalog.OrderLineRequest{Item: f.wheel.ID, Quantity: 1, Options: []appcatalog.OptionChoice{wheelChoice(f)}}
		// The refused line is the second one: the error names its index.
		_, err := h.svc.StoreLines(c.scope, []appcatalog.OrderLineRequest{good, c.req})
		var ns *appcatalog.NotOnStoreError
		if name == "another store's item" || name == "another store's kit" {
			// Another store's scope has no line 0 either: the first line is refused.
			if !errors.As(err, &ns) || ns.Line != 0 {
				t.Errorf("%s: err = %v, want NotOnStoreError on line 0", name, err)
			}
			continue
		}
		if !errors.As(err, &ns) || ns.Line != 1 || ns.Field() != "lines[1]" || !errors.Is(err, appcatalog.ErrNotOnStore) || !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("%s: err = %v, want NotOnStoreError on line 1 matching ErrNotFound", name, err)
		}
	}
}

func TestStoreLines_NoSupplierOrCost(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	reqs := []appcatalog.OrderLineRequest{
		{Item: f.wheel.ID, Quantity: 1, Options: []appcatalog.OptionChoice{wheelChoice(f)}},
		{Kit: f.kit.ID, Options: []appcatalog.OptionChoice{wheelChoice(f)}},
	}
	// The same lines through OrderLines carry the staff data, so the check
	// below is not trivially true.
	staff, err := h.svc.OrderLines(h.staff(t), reqs)
	if err != nil {
		t.Fatal(err)
	}
	if staff[0].Items[0].MainSupplier == nil || staff[0].Items[0].Cost == nil || staff[1].Items[0].Cost == nil {
		t.Fatalf("the staff lines have no supplier or cost to leave out: %+v", staff)
	}

	lines, err := h.svc.StoreLines(h.storeScope(h.store1), reqs)
	if err != nil {
		t.Fatal(err)
	}
	for i, l := range lines {
		for j, it := range l.Items {
			v := reflect.ValueOf(it)
			for _, field := range []string{"MainSupplier", "BackupSupplier", "Cost"} {
				if !v.FieldByName(field).IsNil() {
					t.Errorf("line %d item %d: %s = %v, want nil", i, j, field, v.FieldByName(field).Interface())
				}
			}
		}
	}
	if lines[0].Price != staff[0].Price || lines[1].Price != staff[1].Price {
		t.Errorf("prices %v, %v differ from the staff lines %v, %v", lines[0].Price, lines[1].Price, staff[0].Price, staff[1].Price)
	}
}

func TestStoreLines_StaffScopeRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	reqs := []appcatalog.OrderLineRequest{{Item: f.wheel.ID, Quantity: 1, Options: []appcatalog.OptionChoice{wheelChoice(f)}}}
	client, err := shared.NewClientPrincipal(shared.ClientAccountID(h.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	staffOnStore := authz.WithPrincipal(h.storeScope(h.store1), h.principal(t, shared.RoleOwner))
	callers := map[string]context.Context{
		"the owner":                      h.owner(t),
		"an admin":                       h.admin(t),
		"a staff principal on the store": staffOnStore,
		"a store scope tenant-only":      h.storePage(h.store1),
		"no scope":                       context.Background(),
		"a client area scope":            authz.WithPrincipal(context.Background(), client),
	}
	before := len(h.tx.Scopes())
	for name, ctx := range callers {
		if _, err := h.svc.StoreLines(ctx, reqs); !errors.Is(err, authz.ErrNotStore) {
			t.Errorf("%s: err = %v, want ErrNotStore", name, err)
		}
	}
	if len(h.tx.Scopes()) != before {
		t.Error("a refused caller opened a transaction")
	}
	// A logged-in client on the store page is a store caller.
	ctx := authz.WithPrincipal(h.storeScope(h.store1), client)
	if _, err := h.svc.StoreLines(ctx, reqs); err != nil {
		t.Errorf("a client on the store page: %v", err)
	}
}

func (h *harness) principal(t *testing.T, role shared.Role) shared.Principal {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(shared.UserID(h.ids.NewID()), h.store1, role)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStoreLines_KitSwapPricesLikeOrderLines(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	swap := []catalog.Swap{{Item: f.seat.ID, With: f.tall.ID}}
	req := appcatalog.OrderLineRequest{Kit: f.kit.ID, Swaps: swap, Options: []appcatalog.OptionChoice{wheelChoice(f)}}

	got, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{req})
	if err != nil {
		t.Fatal(err)
	}
	want, err := h.svc.OrderLines(h.staff(t), []appcatalog.OrderLineRequest{req})
	if err != nil {
		t.Fatal(err)
	}
	// keep: 650,00 - 500,00 + 600,00
	if got[0].Price.Cents() != 75_000 || got[0].Price != want[0].Price || len(got[0].Kit.Swaps) != 1 || got[0].Items[0].Item != f.tall.ID {
		t.Errorf("store line = %+v, staff line price %v; want R$ 750,00 and the tall seat", got[0], want[0].Price)
	}
	req.Swaps = []catalog.Swap{{Item: f.wheel.ID, With: f.tall.ID}}
	if _, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{req}); !errors.Is(err, catalog.ErrSwapNotAllowed) {
		t.Errorf("a swap of a kit item that is not swappable: %v, want ErrSwapNotAllowed", err)
	}
}

func TestStoreLines_LineShapeAndOptionsAreValidated(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	cases := map[string]appcatalog.OrderLineRequest{
		"neither":          {Quantity: 1},
		"quantity 0":       {Item: f.wheel.ID, Quantity: 0, Options: []appcatalog.OptionChoice{wheelChoice(f)}},
		"quantity 100":     {Item: f.wheel.ID, Quantity: 100, Options: []appcatalog.OptionChoice{wheelChoice(f)}},
		"required missing": {Item: f.wheel.ID, Quantity: 1},
		"swaps on a loose": {Item: f.wheel.ID, Quantity: 1, Options: []appcatalog.OptionChoice{wheelChoice(f)}, Swaps: []catalog.Swap{{Item: f.wheel.ID, With: f.seat.ID}}},
	}
	for name, r := range cases {
		if _, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{r}); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestStoreLines_StockItemSplitsStock(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	in := h.suppliedInput("Banco")
	in.SourcingMode = catalog.ModeStock
	in.Options = []appcatalog.OptionInput{{Name: "Tamanho", Required: true, SplitsStock: true, Choices: []appcatalog.ChoiceInput{{Label: "P"}}}}
	item := h.createItem(t, in)
	if _, err := h.svc.SetItemPublished(h.owner(t), appcatalog.SetItemPublishedInput{ID: item.ID, Published: true, Version: item.Version}); err != nil {
		t.Fatal(err)
	}
	pick := appcatalog.OptionChoice{Item: item.ID, Option: item.Options[0].ID, Choice: item.Options[0].Choices[0].ID}

	lines, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{{Item: item.ID, Quantity: 1, Options: []appcatalog.OptionChoice{pick}}})
	if err != nil {
		t.Fatal(err)
	}
	it := lines[0].Items[0]
	if it.SourcingMode != catalog.ModeStock || len(it.Options) != 1 || !it.Options[0].SplitsStock {
		t.Errorf("item = %+v, want origin Estoque with the option splitting stock", it)
	}
}

func TestSourcing_GivesTheStaffSideOfChosenItems(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)

	got, err := h.svc.Sourcing(h.staff(t), []shared.ItemID{f.wheel.ID, f.seat.ID, f.wheel.ID})
	if err != nil {
		t.Fatal(err)
	}
	w, s := got[f.wheel.ID], got[f.seat.ID]
	if len(got) != 2 || w.MainSupplier == nil || w.MainSupplier.Name != "Couros Paulista" || w.MainSupplier.LeadDays != 7 ||
		w.BackupSupplier == nil || w.Cost == nil || w.Cost.Cents() != 4_000 {
		t.Errorf("wheel = %+v", w)
	}
	if s.MainSupplier != nil || s.Cost == nil || s.Cost.Cents() != 20_000 {
		t.Errorf("seat = %+v, want its production cost and no supplier", s)
	}
	if _, err := h.svc.Sourcing(h.staff(t), []shared.ItemID{shared.ItemID(h.ids.NewID())}); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Errorf("unknown item: %v, want ErrItemNotFound", err)
	}
	if _, err := h.svc.Sourcing(h.as(t, h.store2, shared.RoleOwner), []shared.ItemID{f.wheel.ID}); !errors.Is(err, catalog.ErrItemNotFound) {
		t.Errorf("another store's item: %v, want ErrItemNotFound", err)
	}
}

func TestSourcing_NeedsOrderWrite(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	ids := []shared.ItemID{f.wheel.ID}
	for name, ctx := range map[string]context.Context{
		"a viewer": h.viewer(t), "no caller": context.Background(), "the store page": h.storeScope(h.store1),
	} {
		if _, err := h.svc.Sourcing(ctx, ids); err == nil || errors.Is(err, catalog.ErrItemNotFound) {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
	}
}

// The Kit Scrambler CB 500X: the seat takes 15 days, so the kit takes 15 + 3
// + 2 = 20. Swapped for the tall seat (10 days, still the slowest) it is 10 + 3 + 2 = 15.
func TestPublicCatalog_KitAlternativePriceAndDays(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		mode      catalog.SwapMode
		wantPrice int64
	}{
		// 650,00 − 500,00 + 600,00: the kit's discount stays.
		"keep the discount": {catalog.SwapKeepDiscount, 75_000},
		// 600,00 + 2 × 100,00: the discount is lost.
		"lose the discount": {catalog.SwapLoseDiscount, 80_000},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			f := h.storeFixture(t)
			in := kitOf("Kit Scrambler CB 500X", 65_000,
				catalog.KitItem{Item: f.seat.ID, Quantity: 1, Swappable: true, Alternatives: []shared.ItemID{f.tall.ID, f.draftAlt.ID}},
				catalog.KitItem{Item: f.wheel.ID, Quantity: 2})
			in.Published, in.SwapDiscount = true, c.mode
			if _, err := h.svc.ReplaceKit(h.owner(t), appcatalog.ReplaceKitInput{ID: f.kit.ID, Kit: in, Version: 2}); err != nil {
				t.Fatal(err)
			}

			k, err := h.svc.PublicKit(h.storePage(h.store1), f.kit.ID)
			if err != nil {
				t.Fatal(err)
			}
			alts := k.Items[0].Alternatives
			if k.TotalDays != 20 || len(alts) != 1 || alts[0].ItemID != f.tall.ID {
				t.Fatalf("kit days %d, alternatives %+v; want 20 days and the tall seat only", k.TotalDays, alts)
			}
			if alts[0].KitPrice.Cents() != c.wantPrice || alts[0].KitTotalDays != 15 {
				t.Errorf("alternative = %+v, want kit price %d and 15 days", alts[0], c.wantPrice)
			}
			// What the order would charge for the same swap.
			lines, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{{
				Kit: f.kit.ID, Swaps: []catalog.Swap{{Item: f.seat.ID, With: f.tall.ID}}, Options: []appcatalog.OptionChoice{wheelChoice(f)},
			}})
			if err != nil || lines[0].Price != alts[0].KitPrice {
				t.Errorf("order line price %v, %v; want the alternative's kit price %v", lines[0].Price, err, alts[0].KitPrice)
			}
		})
	}
}

func TestPublicCatalog_KitItemsCarryTheirOptions(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)

	k, err := h.svc.PublicKit(h.storePage(h.store1), f.kit.ID)
	if err != nil {
		t.Fatal(err)
	}
	wheel := k.Items[1]
	if len(wheel.Options) != 1 || wheel.Options[0].Name != "Cor da costura" || len(wheel.Options[0].Choices) != 2 || len(k.Items[0].Options) != 0 {
		t.Errorf("kit item options = %+v / %+v", k.Items[0].Options, wheel.Options)
	}
}

// photoOf builds the photo row of owner in store1.
func (h *harness) photoOf(t *testing.T, tenant shared.TenantID, owner catalog.PhotoOwner) catalog.Photo {
	t.Helper()
	id := shared.PhotoID(h.ids.NewID())
	p, err := catalog.NewPhoto(id, catalog.PhotoKey(tenant, owner, id), catalog.ContentTypePNG, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStorePhoto_OnlyPublished(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	// Photos of published, unpublished, archived and other-store rows.
	onPublished := h.photoOf(t, h.store1, catalog.ItemPhotos(f.wheel.ID))
	onKit := h.photoOf(t, h.store1, catalog.KitPhotos(f.kit.ID))
	onDraft := h.photoOf(t, h.store1, catalog.ItemPhotos(f.draft.ID))
	onArchived := h.photoOf(t, h.store1, catalog.ItemPhotos(f.archived.ID))
	onHiddenKit := h.photoOf(t, h.store1, catalog.KitPhotos(f.hiddenKit.ID))
	h.store.SetItemPhotos(f.wheel.ID, []catalog.Photo{onPublished})
	h.store.SetKitPhotos(f.kit.ID, []catalog.Photo{onKit})
	h.store.SetItemPhotos(f.draft.ID, []catalog.Photo{onDraft})
	h.store.SetItemPhotos(f.archived.ID, []catalog.Photo{onArchived})
	h.store.SetKitPhotos(f.hiddenKit.ID, []catalog.Photo{onHiddenKit})
	receipt := shared.PhotoID(h.ids.NewID()) // a receipt photo has no catalog row

	for name, c := range map[string]struct {
		tenant shared.TenantID
		id     shared.PhotoID
		want   string
	}{
		"a published item's photo": {h.store1, onPublished.ID(), onPublished.Key()},
		"a published kit's photo":  {h.store1, onKit.ID(), onKit.Key()},
	} {
		got, err := h.svc.StorePhoto(h.storeScope(c.tenant), c.id)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want its key %q", name, got, err, c.want)
		}
	}
	for name, c := range map[string]struct {
		tenant shared.TenantID
		id     shared.PhotoID
	}{
		"an unpublished item's photo": {h.store1, onDraft.ID()},
		"an archived item's photo":    {h.store1, onArchived.ID()},
		"an unpublished kit's photo":  {h.store1, onHiddenKit.ID()},
		"another store's request":     {h.store2, onPublished.ID()},
		"a receipt photo":             {h.store1, receipt},
		"an unknown photo":            {h.store1, shared.PhotoID(h.ids.NewID())},
	} {
		if got, err := h.svc.StorePhoto(h.storeScope(c.tenant), c.id); !errors.Is(err, catalog.ErrPhotoNotFound) || got != "" {
			t.Errorf("%s: %q, %v; want ErrPhotoNotFound", name, got, err)
		}
	}
	if _, err := h.svc.StorePhoto(context.Background(), onPublished.ID()); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("no store: %v, want ErrTenantRequired", err)
	}
}

func TestStoreTypes_PhotosAreIDsNotKeys(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	p := h.photoOf(t, h.store1, catalog.ItemPhotos(f.wheel.ID))
	h.store.SetItemPhotos(f.wheel.ID, []catalog.Photo{p})

	c, err := h.svc.PublicCatalog(h.storePage(h.store1))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range c.Items {
		if it.ID == f.wheel.ID && (len(it.Photos) != 1 || it.Photos[0].ID != p.ID()) {
			t.Errorf("wheel photos = %+v, want the one photo's id", it.Photos)
		}
	}
	assertNoInternalKeys(t, "StoreCatalog", c)
	if raw, _ := internalKeys(t, "x", c); len(raw) != 0 {
		t.Errorf("internal keys %v", raw)
	}
}

func TestHasPublished(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if got, err := h.svc.HasPublished(h.owner(t)); err != nil || got {
		t.Errorf("an empty catalog: %v, %v; want false", got, err)
	}
	item := h.createItem(t, inHouseInput("Capa", 3_000, 2))
	if got, err := h.svc.HasPublished(h.owner(t)); err != nil || got {
		t.Errorf("a draft item: %v, %v; want false", got, err)
	}
	if _, err := h.svc.SetItemPublished(h.owner(t), appcatalog.SetItemPublishedInput{ID: item.ID, Published: true, Version: item.Version}); err != nil {
		t.Fatal(err)
	}
	if got, err := h.svc.HasPublished(h.owner(t)); err != nil || !got {
		t.Errorf("a published item: %v, %v; want true", got, err)
	}
	if got, err := h.svc.HasPublished(h.as(t, h.store2, shared.RoleOwner)); err != nil || got {
		t.Errorf("another store: %v, %v; want false", got, err)
	}
	// A published kit counts alone.
	h2 := newHarness(t)
	f := h2.storeFixture(t)
	if _, err := h2.svc.SetItemPublished(h2.owner(t), appcatalog.SetItemPublishedInput{ID: f.seat.ID, Published: false, Version: 2}); err != nil {
		t.Fatal(err)
	}
	if got, err := h2.svc.HasPublished(h2.owner(t)); err != nil || !got {
		t.Errorf("kits and items: %v, %v; want true", got, err)
	}
}

func TestEnsureCategories_AddsOnlyMissingAndNeverRenames(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	existing := h.categories(t, "  Bancos ")[0]

	err := h.svc.EnsureCategories(h.owner(t), []string{"bancos", "Capas", "CAPAS", "Rodas"})
	if err != nil {
		t.Fatal(err)
	}

	list, err := h.svc.ListCategories(h.owner(t))
	if err != nil || len(list) != 3 {
		t.Fatalf("categories = %+v, %v; want Bancos, Capas, Rodas", list, err)
	}
	if list[0].ID != existing.ID || list[0].Name != existing.Name || list[1].Name != "Capas" || list[2].Name != "Rodas" || list[2].Position != 2 {
		t.Errorf("categories = %+v; want the existing one first and untouched, then the two new at the end", list)
	}
	if err := h.svc.EnsureCategories(h.owner(t), []string{""}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a blank name: %v, want ErrInvalid", err)
	}
}

func TestEnsureCategories_DropsTheCachedCatalog(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.storeFixture(t)
	if _, err := h.svc.PublicCatalog(h.storePage(h.store1)); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.EnsureCategories(h.owner(t), []string{"Bancos"}); err != nil || !h.cached(t, h.store1) {
		t.Fatalf("nothing to add: %v, cached %v; want the cache kept", err, h.cached(t, h.store1))
	}
	if err := h.svc.EnsureCategories(h.owner(t), []string{"Novos"}); err != nil || h.cached(t, h.store1) {
		t.Errorf("a category added: %v, cached %v; want the cache dropped", err, h.cached(t, h.store1))
	}
}

func TestEnsureField_KeepsExistingValues(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	existing := h.attribute(t, "Serve em", "CB 500X", "XRE 300")

	id, err := h.svc.EnsureField(h.owner(t), " serve EM ", []string{"Biz", "Pop", "CB 500X"})
	if err != nil || id != existing.ID {
		t.Fatalf("EnsureField = %v, %v; want the existing field %v", id, err, existing.ID)
	}
	list, err := h.svc.ListAttributes(h.owner(t))
	if err != nil || len(list) != 1 || list[0].Name != "Serve em" || len(list[0].Values) != 2 ||
		list[0].Values[0].Label != "CB 500X" || list[0].Values[1].Label != "XRE 300" {
		t.Errorf("fields = %+v, %v; want the field exactly as it was", list, err)
	}
}

func TestEnsureField_AddsTheFieldWithItsValuesWhenMissing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.attribute(t, "Material", "Couro")

	id, err := h.svc.EnsureField(h.owner(t), "Serve em", []string{"Biz", "Pop"})
	if err != nil || id.IsZero() {
		t.Fatalf("EnsureField = %v, %v", id, err)
	}
	list, err := h.svc.ListAttributes(h.owner(t))
	if err != nil || len(list) != 2 || list[1].ID != id || list[1].Position != 1 || len(list[1].Values) != 2 || list[1].Values[1].Label != "Pop" {
		t.Errorf("fields = %+v, %v; want the new one last with its values in order", list, err)
	}
	again, err := h.svc.EnsureField(h.owner(t), "Serve em", []string{"Biz", "Pop"})
	if err != nil || again != id {
		t.Errorf("a second call = %v, %v; want the same field", again, err)
	}
	if _, err := h.svc.EnsureField(h.owner(t), "", []string{"A"}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a blank name: %v, want ErrInvalid", err)
	}
}
