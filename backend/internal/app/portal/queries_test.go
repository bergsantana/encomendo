package portal_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestPage_UnpublishedShowsOnlyWhatLojaEmPreparacaoNeeds(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	field := h.catalog.AddField(h.store1, "Moto", "CB 500X")
	if _, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SaveInfo(h.owner(t), appportal.InfoInput{Info: portal.Info{Description: "Olá"}, Version: 2}); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil {
		t.Fatal(err)
	}
	if p.Published || p.Name != "Bancos do Zé" || p.Words.Items != "Peças" || p.Colour != portal.Grafite || p.WhatsAppPhone != "5511999990000" {
		t.Errorf("page = %+v", p)
	}
	if p.Sections != nil || p.Filter != nil || p.Info != nil {
		t.Errorf("an unpublished page carries sections %v, filter %v, info %v; want none", p.Sections, p.Filter, p.Info)
	}
	_ = field
}

func TestPage_PublishedCarriesSectionsFilterAndInfo(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	field := h.catalog.AddField(h.store1, "Moto", "CB 500X", "XRE 300")
	h.catalog.SetPublished(h.store1, true)
	applied, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.svc.SaveInfo(h.owner(t), appportal.InfoInput{Info: portal.Info{Description: "Olá", PickupAddress: "Rua A, 10"}, Version: applied.Storefront.Version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Publish(h.owner(t), v.Version); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || !p.Published {
		t.Fatalf("page = %+v, %v", p, err)
	}
	if p.Sections == nil || !p.Sections.Kits || p.Info == nil || p.Info.Description != "Olá" || p.Info.PickupAddress != "Rua A, 10" {
		t.Errorf("sections %v, info %v", p.Sections, p.Info)
	}
	f := p.Filter
	if f == nil || f.AttributeID != field.ID || f.Name != "Moto" || f.Question != "Qual a sua moto?" || len(f.Values) != 2 || f.Values[0].Label != "CB 500X" {
		t.Errorf("filter = %+v, want the field with its question and values", f)
	}
}

func TestPage_FilterValuesAreReadLiveNotCached(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	field := h.catalog.AddField(h.store1, "Moto", "CB 500X")
	h.publishedStore(t)
	if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: portal.Sections{Kits: true}, Filter: field.ID, Version: 2}); err != nil {
		t.Fatal(err)
	}
	first, err := h.svc.Page(h.storePage(h.store1))
	if err != nil || first.Filter == nil || len(first.Filter.Values) != 1 {
		t.Fatalf("first read = %+v, %v", first.Filter, err)
	}
	if !h.cached(t, h.store1) {
		t.Fatal("the page was not cached")
	}
	// The owner adds a value in the catalog: the portal cache is not told.
	h.catalog.AddFieldValue(h.store1, field.ID, "XRE 300")

	second, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || len(second.Filter.Values) != 2 {
		t.Errorf("second read = %+v, %v; want the new value at once", second.Filter, err)
	}
	// The cached copy holds no values, so none can go stale in it.
	var raw map[string]json.RawMessage
	if _, err := h.cache.Get(context.Background(), pageKey(t, h.store1), &raw); err != nil || strings.Contains(string(raw["filter"]), "XRE") || strings.Contains(string(raw["filter"]), "CB 500X") {
		t.Errorf("cached filter = %s, want only the field's id and the question", raw["filter"])
	}
	// A field deleted from the catalog drops the filter from the page.
	h.catalog.RemoveField(h.store1, field.ID)
	third, err := h.svc.Page(h.storePage(h.store1))
	if err != nil || third.Filter != nil {
		t.Errorf("third read = %+v, %v; want no filter", third.Filter, err)
	}
}

func TestPage_IsCachedForFiveMinutes(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := h.storePage(h.store1)
	if _, err := h.svc.Page(ctx); err != nil {
		t.Fatal(err)
	}
	reads, stores := h.repo.Gets(), h.tenancy.Reads()

	if _, err := h.svc.Page(ctx); err != nil {
		t.Fatal(err)
	}

	if h.repo.Gets() != reads || h.tenancy.Reads() != stores {
		t.Error("a cached read went to the repositories")
	}
	h.clock.Advance(5*time.Minute + time.Second)
	if h.cached(t, h.store1) {
		t.Error("the entry outlived its 5 minutes")
	}
	if h.cached(t, h.store2) {
		t.Error("another store has an entry it never read")
	}
}

func TestPage_ACacheThatFailsFallsBackToTheRepositories(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.cache.SetDown(true)

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.Name != "Bancos do Zé" {
		t.Errorf("with the cache down = %+v, %v", p, err)
	}
	h.cache.SetDown(false)
	if h.cached(t, h.store1) {
		t.Error("the down cache stored the page")
	}
}

func TestPage_RefusesAScopeWithoutAStore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	account := shared.ClientAccountID(h.ids.NewID())
	if _, err := h.svc.Page(h.storePage(h.store1)); err != nil { // fills the cache a mixed scope must not reach
		t.Fatal(err)
	}
	cases := map[string]struct {
		scope appshared.Scope
		want  error
	}{
		"no scope":        {appshared.Scope{}, authz.ErrTenantRequired},
		"the client area": {appshared.Scope{ClientAccountID: account}, authz.ErrTenantRequired},
		"a mixed scope":   {appshared.Scope{TenantID: h.store1, ClientAccountID: account}, appshared.ErrInvalidScope},
	}
	for name, c := range cases {
		ctx := appshared.WithScope(context.Background(), c.scope)
		if _, err := h.svc.Page(ctx); !errors.Is(err, c.want) {
			t.Errorf("%s: Page: %v, want %v", name, err, c.want)
		}
		if _, err := h.svc.Pix(ctx); !errors.Is(err, c.want) {
			t.Errorf("%s: Pix: %v, want %v", name, err, c.want)
		}
		if _, err := h.svc.Photo(ctx, shared.PhotoID(h.ids.NewID())); !errors.Is(err, c.want) {
			t.Errorf("%s: Photo: %v, want %v", name, err, c.want)
		}
	}
}

func TestPix_NeverCached(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	ctx := h.storePage(h.store1)
	if k, err := h.svc.Pix(ctx); err != nil || !k.Zero() {
		t.Fatalf("a store with no key: %+v, %v", k, err)
	}
	if _, err := h.svc.SavePix(h.owner(t), appportal.PixInput{Pix: &appportal.PixFields{Kind: "email", Key: "loja@exemplo.com.br", Receiver: "Zé"}, Version: 1}); err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}

	got, err := h.svc.Pix(ctx)

	if err != nil || got.Value != "loja@exemplo.com.br" || got.Receiver != "Zé" {
		t.Fatalf("Pix = %+v, %v", got, err)
	}
	// The page, cached or not, carries no key.
	raw, err := json.Marshal(page)
	if err != nil || strings.Contains(string(raw), "exemplo") {
		t.Errorf("the page holds the PIX key: %s", raw)
	}
	var cachedRaw json.RawMessage
	if hit, err := h.cache.Get(context.Background(), pageKey(t, h.store1), &cachedRaw); err != nil || !hit || strings.Contains(string(cachedRaw), "exemplo") {
		t.Errorf("the cached page (hit %v) holds the PIX key: %s", hit, cachedRaw)
	}
	// Every call reads the repository, and a removed key stops at once even
	// while the page stays cached.
	reads := h.repo.Gets()
	if _, err := h.svc.Pix(ctx); err != nil || h.repo.Gets() != reads+1 {
		t.Errorf("a second Pix read the repository %d times, want 1", h.repo.Gets()-reads)
	}
	h.cache.SetDown(true) // a failed invalidation must not keep a removed key alive
	if _, err := h.svc.SavePix(h.owner(t), appportal.PixInput{Version: 2}); err != nil {
		t.Fatal(err)
	}
	h.cache.SetDown(false)
	if k, err := h.svc.Pix(ctx); err != nil || !k.Zero() {
		t.Errorf("after removing: %+v, %v; want none at once", k, err)
	}
	// Another store never sees it.
	if k, err := h.svc.Pix(h.storePage(h.store2)); err != nil || !k.Zero() {
		t.Errorf("another store: %+v, %v", k, err)
	}
}

func TestPhoto_OnlyTheStoresLogoAndCover(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	logo, cover := h.upload(t, portal.SlotLogo, jpegBytes), h.upload(t, portal.SlotCover, jpegBytes)
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &logo, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotCover, Key: &cover, Version: 2}); err != nil {
		t.Fatal(err)
	}
	ctx := h.storePage(h.store1)
	page, err := h.svc.Page(ctx)
	if err != nil || page.Published || page.Logo == nil || page.Cover == nil {
		t.Fatalf("page = %+v, %v; want both photos on an unpublished page", page, err)
	}

	for name, c := range map[string]struct {
		id   shared.PhotoID
		want string
	}{"the logo": {*page.Logo, logo}, "the cover": {*page.Cover, cover}} {
		if got, err := h.svc.Photo(ctx, c.id); err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, c.want)
		}
	}
	for name, c := range map[string]struct {
		ctx context.Context
		id  shared.PhotoID
	}{
		"an unknown photo":    {ctx, shared.PhotoID(h.ids.NewID())},
		"another store asks":  {h.storePage(h.store2), *page.Logo},
		"a removed logo's id": {ctx, *page.Logo},
	} {
		if name == "a removed logo's id" {
			if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Version: 3}); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := h.svc.Photo(c.ctx, c.id); !errors.Is(err, catalog.ErrPhotoNotFound) || got != "" {
			t.Errorf("%s: %q, %v; want ErrPhotoNotFound", name, got, err)
		}
	}
}

func TestStores_ForMinhasEncomendas(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	account := shared.ClientAccountID(h.ids.NewID())
	h.tenancy.LinkClient(account, h.store1)
	h.repo.LinkClient(account, h.store1)
	key := h.upload(t, portal.SlotLogo, jpegBytes)
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotLogo, Key: &key, Version: 1}); err != nil {
		t.Fatal(err)
	}

	stores, err := h.svc.Stores(h.client(t, account), []shared.TenantID{h.store2, h.store1, h.store1, {}})

	if err != nil || len(stores) != 1 {
		t.Fatalf("Stores = %+v, %v; want only the store the account has an order with", stores, err)
	}
	s := stores[0]
	if s.Tenant != h.store1 || s.Slug != "bancos-do-ze" || s.Name != "Bancos do Zé" || s.Logo == nil || s.Logo.URL != "https://photos.test/"+key {
		t.Errorf("store = %+v", s)
	}
	if none, err := h.svc.Stores(h.client(t, account), nil); err != nil || len(none) != 0 {
		t.Errorf("no ids = %v, %v", none, err)
	}
	other := shared.ClientAccountID(h.ids.NewID())
	if got, err := h.svc.Stores(h.client(t, other), []shared.TenantID{h.store1}); err != nil || len(got) != 0 {
		t.Errorf("another account = %+v, %v; want nothing", got, err)
	}
}

// A logo key that is not the store's own logo is never signed for a
// client (security review of 7.11): the key comes from a client view.
func TestStores_SignsOnlyTheStoresOwnLogo(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	account := shared.ClientAccountID(h.ids.NewID())
	h.tenancy.LinkClient(account, h.store1)
	h.repo.LinkClient(account, h.store1)
	h.repo.PlantLogoKey(h.store1, portal.PortalPhotoKey(h.store2, portal.SlotLogo, shared.PhotoID(h.ids.NewID())))
	stores, err := h.svc.Stores(h.client(t, account), []shared.TenantID{h.store1})
	if err != nil || len(stores) != 1 || stores[0].Logo != nil {
		t.Errorf("Stores = %+v, %v; want the store with no logo", stores, err)
	}
}

func TestStores_NeedsAClientAccount(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for name, ctx := range map[string]context.Context{
		"no caller": context.Background(), "the owner": h.owner(t), "a viewer": h.viewer(t), "the store page": h.storePage(h.store1),
	} {
		if _, err := h.svc.Stores(ctx, []shared.TenantID{h.store1}); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
}
