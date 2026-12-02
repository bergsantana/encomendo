package catalog_test

import (
	"errors"
	"slices"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The pt-BR messages of "Preço sob consulta" (docs/product/design-document.md).
const (
	msgOnRequestLine  = "Este item está com preço sob consulta. Defina um preço para vendê-lo."
	msgOnRequestInKit = "Este item está em um kit. Tire-o dos kits antes de marcar Preço sob consulta."
	msgOnRequestPrice = "Tire o preço ou desmarque Preço sob consulta."
)

// onRequest is in marked "Preço sob consulta", with no price.
func onRequest(in appcatalog.ItemInput) appcatalog.ItemInput {
	in.PriceCents, in.PriceOnRequest = 0, true
	return in
}

// wantField fails unless err is a ValidationError on exactly field, with
// message.
func wantField(t *testing.T, err error, field, message string) {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a ValidationError on %s", err, field)
	}
	if len(ve.Fields) != 1 || ve.Fields[0].Field != field || ve.Fields[0].Message != message {
		t.Errorf("fields = %+v, want %s: %q", ve.Fields, field, message)
	}
}

// onRequestFixture is the store fixture plus a published loose item and a
// published kit, both on request.
type onRequestFixture struct {
	storeFixture
	item appcatalog.ItemView
	kit  appcatalog.KitView
}

func (h *harness) onRequestFixture(t *testing.T) onRequestFixture {
	t.Helper()
	f := onRequestFixture{storeFixture: h.storeFixture(t)}
	in := onRequest(inHouseInput("Banco sob medida", 0, 10))
	in.Published = true
	f.item = h.createItem(t, in)
	kit := kitOf("Kit sob medida", 0, one(f.tall.ID))
	kit.PriceOnRequest, kit.Published = true, true
	f.kit = h.createKit(t, kit)
	return f
}

func TestCreateItem_PriceOnRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	v := h.createItem(t, onRequest(inHouseInput("Banco sob medida", 0, 10)))
	if !v.PriceOnRequest || v.Price.Cents() != 0 {
		t.Errorf("view = (onRequest %v, price %v), want on request with no price", v.PriceOnRequest, v.Price)
	}
	if v.Costs == nil || v.Costs.Margin != nil {
		t.Errorf("owner costs = %+v, want costs with no margin", v.Costs)
	}
	got, err := h.svc.GetItem(h.owner(t), v.ID)
	if err != nil || !got.PriceOnRequest {
		t.Errorf("GetItem = %+v, %v; want on request", got.PriceOnRequest, err)
	}
	page, err := h.svc.ListItems(h.staff(t), appcatalog.ItemFilter{}, mustPage(t, "", 10))
	if err != nil || len(page.Items) != 1 || !page.Items[0].PriceOnRequest {
		t.Errorf("ListItems = %+v, %v; want the row on request", page.Items, err)
	}

	in := onRequest(inHouseInput("Com preço", 0, 10))
	in.PriceCents = 500
	_, err = h.svc.CreateItem(h.owner(t), in)
	wantField(t, err, "priceCents", msgOnRequestPrice)
}

func TestReplaceItem_PriceOnRequest_RefusedForAnItemInAnyKit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := h.scrambler(t)
	owner := h.owner(t)
	archivedKitItem := h.createItem(t, inHouseInput("Só no arquivo", 1000, 2))
	old := h.createKit(t, kitOf("Kit antigo", 900, one(archivedKitItem.ID)))
	if _, err := h.svc.ArchiveKit(owner, appcatalog.KitVersionInput{ID: old.ID, Version: 1}); err != nil {
		t.Fatal(err)
	}

	cases := map[string]appcatalog.ItemView{
		"a kit item":                 s.seat,
		"a swap alternative":         s.tall,
		"an item of an archived kit": archivedKitItem,
	}
	for name, it := range cases {
		in := onRequest(inHouseInput(it.Name, 0, 5))
		_, err := h.svc.ReplaceItem(owner, appcatalog.ReplaceItemInput{ID: it.ID, Item: in, Version: it.Version})
		wantField(t, err, "priceOnRequest", msgOnRequestInKit)
		if name == "a kit item" {
			if got, _ := h.svc.GetItem(owner, it.ID); got.PriceOnRequest {
				t.Errorf("%s: the refused write changed the item", name)
			}
		}
	}

	free := h.createItem(t, inHouseInput("Avulso", 1000, 2))
	v, err := h.svc.ReplaceItem(owner, appcatalog.ReplaceItemInput{ID: free.ID, Item: onRequest(inHouseInput("Avulso", 0, 2)), Version: 1})
	if err != nil || !v.PriceOnRequest {
		t.Fatalf("an item in no kit: %+v, %v", v.PriceOnRequest, err)
	}
	// Turning it off asks for a price.
	_, err = h.svc.ReplaceItem(owner, appcatalog.ReplaceItemInput{ID: free.ID, Item: inHouseInput("Avulso", 0, 2), Version: 2})
	wantField(t, err, "priceCents", "Informe o preço.")
}

func TestReplaceItem_PriceOnRequest_KitReadFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	it := h.createItem(t, inHouseInput("Avulso", 1000, 2))
	h.store.Fail("ItemsKitsHolding", errBoom)
	_, err := h.svc.ReplaceItem(h.owner(t), appcatalog.ReplaceItemInput{ID: it.ID, Item: onRequest(inHouseInput("Avulso", 0, 2)), Version: 1})
	if !errors.Is(err, errBoom) {
		t.Errorf("error = %v, want the repository's", err)
	}
}

func TestKit_PriceOnRequest_ViewsAndRefusals(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	s := h.scrambler(t)
	f := h.createItem(t, onRequest(inHouseInput("Banco sob medida", 0, 10)))

	in := kitOf("Kit sob medida", 0, one(s.seat.ID), one(s.wheel.ID))
	in.PriceOnRequest = true
	v := h.createKit(t, in)
	if !v.PriceOnRequest || v.SingleItemsTotal != brl(t, 60000) || v.Discount != (shared.Money{}) {
		t.Errorf("kit view = %+v", v)
	}
	if v.Costs == nil || v.Costs.Cost == nil || v.Costs.Margin != nil {
		t.Errorf("owner costs = %+v, want a cost and no margin", v.Costs)
	}
	page, err := h.svc.ListKits(h.owner(t), appcatalog.KitFilter{}, mustPage(t, "", 10))
	if err != nil || !slices.ContainsFunc(page.Items, func(k appcatalog.KitSummaryView) bool { return k.ID == v.ID && k.PriceOnRequest }) {
		t.Errorf("ListKits = %+v, %v; want the kit on request", page.Items, err)
	}

	_, err = h.svc.CreateKit(h.owner(t), kitOf("Kit com sob consulta", 1000, one(f.ID)))
	wantField(t, err, "items[0].itemId", "Este item está com preço sob consulta e não pode entrar em um kit.")
	alt := kitOf("Kit com troca", 1000, catalog.KitItem{Item: s.seat.ID, Quantity: 1, Swappable: true, Alternatives: []shared.ItemID{f.ID}})
	_, err = h.svc.CreateKit(h.owner(t), alt)
	wantField(t, err, "items[0].alternativeItemIds[0]", "Este item está com preço sob consulta e não pode entrar em um kit.")
}

func TestOrderLines_RefuseItemsAndKitsOnRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.onRequestFixture(t)
	good := appcatalog.OrderLineRequest{Item: f.wheel.ID, Quantity: 1, Options: []appcatalog.OptionChoice{wheelChoice(f.storeFixture)}}

	for name, req := range map[string]appcatalog.OrderLineRequest{
		"an item on request": {Item: f.item.ID, Quantity: 1},
		"a kit on request":   {Kit: f.kit.ID},
	} {
		_, err := h.svc.OrderLines(h.staff(t), []appcatalog.OrderLineRequest{good, req})
		wantField(t, err, "lines[1]", msgOnRequestLine)
		if !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("%s: error = %v, want 400 invalid", name, err)
		}
	}
}

func TestStoreLines_RefuseItemsAndKitsOnRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.onRequestFixture(t)
	good := appcatalog.OrderLineRequest{Item: f.wheel.ID, Quantity: 1, Options: []appcatalog.OptionChoice{wheelChoice(f.storeFixture)}}

	// StoreLines is what both the store quote ("Monte o seu") and the store
	// order ("Fazer pedido") resolve their lines with.
	for _, req := range []appcatalog.OrderLineRequest{{Item: f.item.ID, Quantity: 1}, {Kit: f.kit.ID}} {
		_, err := h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{good, req})
		wantField(t, err, "lines[1]", msgOnRequestLine)
	}
}

func TestPublicCatalog_PriceOnRequest(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.onRequestFixture(t)

	c, err := h.svc.PublicCatalog(h.storePage(h.store1))
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(c.Items, func(it appcatalog.StoreItem) bool { return it.ID == f.item.ID })
	if i < 0 || !c.Items[i].PriceOnRequest || c.Items[i].InquiryURL != "" {
		t.Fatalf("store items = %+v; want the item on request, with no link before the store page adds one", c.Items)
	}
	k := storeKitByID(t, c, f.kit.ID)
	if !k.PriceOnRequest || k.Discount != (shared.Money{}) || k.Items[0].Swappable || len(k.Items[0].Alternatives) != 0 {
		t.Errorf("store kit = %+v; want on request, no discount, nothing to swap", k)
	}
	if scr := storeKitByID(t, c, f.scrambler.kit.ID); scr.PriceOnRequest || !scr.Items[0].Swappable {
		t.Errorf("a priced kit = %+v; want it unchanged", scr)
	}
}

func TestPublicCatalog_LeavesOutAnAlternativeMarkedOnRequestSinceTheKitWasSaved(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	f := h.storeFixture(t)
	// A write that raced the kit's left an alternative on request.
	if err := h.store.ForcePriceOnRequest(f.tall.ID); err != nil {
		t.Fatal(err)
	}

	c, err := h.svc.PublicCatalog(h.storePage(h.store1))
	if err != nil {
		t.Fatal(err)
	}
	k := storeKitByID(t, c, f.kit.ID)
	if k.Items[0].Swappable || len(k.Items[0].Alternatives) != 0 {
		t.Errorf("seat = %+v; want no alternative", k.Items[0])
	}
	_, err = h.svc.OrderLines(h.staff(t), []appcatalog.OrderLineRequest{{
		Kit: f.kit.ID, Options: []appcatalog.OptionChoice{wheelChoice(f)}, Swaps: []catalog.Swap{{Item: f.seat.ID, With: f.tall.ID}},
	}})
	wantField(t, err, "lines[0]", msgOnRequestLine)
	_, err = h.svc.StoreLines(h.storeScope(h.store1), []appcatalog.OrderLineRequest{{
		Kit: f.kit.ID, Options: []appcatalog.OptionChoice{wheelChoice(f)}, Swaps: []catalog.Swap{{Item: f.seat.ID, With: f.tall.ID}},
	}})
	wantField(t, err, "lines[0]", msgOnRequestLine)
	// A loose line of it is refused on the line too.
	_, err = h.svc.OrderLines(h.staff(t), []appcatalog.OrderLineRequest{{Item: f.tall.ID, Quantity: 1}})
	wantField(t, err, "lines[0]", msgOnRequestLine)
}
