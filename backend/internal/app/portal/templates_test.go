package portal_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestTemplates_ListsThemInOrderWithTheSuggestedList(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	list, err := h.svc.Templates(h.admin(t))

	if err != nil || len(list) != 2 || list[0].Key != portal.GenericKey || list[1].Key != "motos" {
		t.Fatalf("Templates = %+v, %v; want Genérico, then Motos", list, err)
	}
	motos := list[1]
	if motos.Words.Items != "Peças" || !slices.Equal(motos.Categories, []string{"Bancos", "Capas"}) || motos.Field == nil || motos.Field.Name != "Moto" {
		t.Errorf("motos = %+v", motos)
	}
	if s := motos.SuggestedWorkflow; s == nil || s.ID != h.other.ID() || s.Name != "Produção própria" || len(s.Statuses) != 4 || s.Statuses[0].Key != "rascunho" {
		t.Errorf("suggested = %+v, want the preset with its statuses", s)
	}
	if list[0].SuggestedWorkflow != nil {
		t.Errorf("Genérico suggests %+v, want none", list[0].SuggestedWorkflow)
	}
}

func TestTemplates_APresetThatIsGoneIsNoSuggestion(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	t2 := h.motos()
	t2.Key, t2.Name, t2.SuggestedWorkflow = "moveis", "Móveis", "retirado"
	h.repo.AddTemplate(t2)

	list, err := h.svc.Templates(h.owner(t))

	if err != nil || len(list) != 3 {
		t.Fatalf("Templates = %d, %v", len(list), err)
	}
	for _, v := range list {
		if v.Key == "moveis" && v.SuggestedWorkflow != nil {
			t.Errorf("a retired preset is suggested: %+v", v.SuggestedWorkflow)
		}
	}
	h.workflows.Fail(errBoom)
	if _, err := h.svc.Templates(h.owner(t)); !errors.Is(err, errBoom) {
		t.Errorf("a failing preset read: %v, want it passed through", err)
	}
}

func TestUseTemplate_AddsOnlyMissing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.catalog.AddCategory(h.store1, "capas") // the owner's own spelling stays
	existing := h.catalog.AddField(h.store1, "MOTO", "Biz")

	got, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1})

	if err != nil {
		t.Fatal(err)
	}
	if cats := h.catalog.Categories(h.store1); !slices.Equal(cats, []string{"capas", "Bancos"}) {
		t.Errorf("categories = %v; want the existing one untouched and only Bancos added", cats)
	}
	fields := h.catalog.Fields(h.store1)
	if len(fields) != 1 || fields[0].ID != existing.ID || fields[0].Name != "MOTO" || len(fields[0].Values) != 1 {
		t.Errorf("fields = %+v; want the owner's field as it was, with no value added", fields)
	}
	if got.Storefront.Template.Key != "motos" || got.Storefront.Template.Name != "Motos" || got.Storefront.Filter != existing.ID || got.Storefront.Version != 2 {
		t.Errorf("view = %+v", got.Storefront)
	}
	if k, ok := h.tenancy.Niche(h.store1); !ok || k != "motos" {
		t.Errorf("niche = %q, %v; want motos", k, ok)
	}
	// A second time adds nothing more.
	if _, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 2}); err != nil {
		t.Fatal(err)
	}
	if cats := h.catalog.Categories(h.store1); len(cats) != 2 || len(h.catalog.Fields(h.store1)) != 1 {
		t.Errorf("after twice: %v and %d fields; want no repeats", cats, len(h.catalog.Fields(h.store1)))
	}
}

func TestUseTemplate_AddsTheFieldWithItsValuesWhenMissing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	got, err := h.svc.UseTemplate(h.admin(t), appportal.UseTemplateInput{Key: "motos", Version: 1})

	if err != nil {
		t.Fatal(err)
	}
	fields := h.catalog.Fields(h.store1)
	if len(fields) != 1 || fields[0].Name != "Moto" || len(fields[0].Values) != 2 || fields[0].Values[1].Label != "XRE 300" || got.Storefront.Filter != fields[0].ID {
		t.Errorf("fields = %+v, filter %v; want the template's field, made the filter", fields, got.Storefront.Filter)
	}
	if len(h.catalog.Fields(h.store2)) != 0 || len(h.catalog.Categories(h.store2)) != 0 {
		t.Error("another store's catalog was seeded")
	}
}

func TestUseTemplate_SetsFilterOnlyWhenNone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	chosen := h.catalog.AddField(h.store1, "Material", "Couro")
	if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: portal.Sections{Kits: true}, Filter: chosen.ID, Version: 1}); err != nil {
		t.Fatal(err)
	}

	got, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 2})

	if err != nil || got.Storefront.Filter != chosen.ID {
		t.Errorf("filter = %v, %v; want the owner's choice %v kept", got.Storefront.Filter, err, chosen.ID)
	}
	if len(h.catalog.Fields(h.store1)) != 2 {
		t.Errorf("fields = %+v; the template's field should still be added", h.catalog.Fields(h.store1))
	}
	// A template with no field leaves the filter as it is.
	h.repo.AddTemplate(portal.Template{Key: "moveis", Name: "Móveis", Words: portal.GenericWords()})
	again, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "moveis", Version: 3})
	if err != nil || again.Storefront.Filter != chosen.ID || again.Storefront.Template.Key != "moveis" {
		t.Errorf("a template without a field = %+v, %v", again.Storefront, err)
	}
}

func TestUseTemplate_SuggestsTheStatusListOnlyWhenItDiffers(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	got, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1})

	if err != nil || got.SuggestedWorkflow == nil || got.SuggestedWorkflow.ID != h.other.ID() || got.CurrentWorkflow.ID != h.current.ID() || got.CurrentWorkflow.Name != "Encomenda com montagem" {
		t.Fatalf("UseTemplate = %+v, %v; want the other list suggested next to the current one", got, err)
	}
	// The store already takes the suggested list: nothing to suggest.
	h2 := newHarness(t)
	same := h2.motos()
	same.SuggestedWorkflow = "encomenda_com_montagem"
	h2.repo.AddTemplate(portal.Template{Key: "mesmo", Name: "Mesmo", Words: same.Words, SuggestedWorkflow: same.SuggestedWorkflow})
	got, err = h2.svc.UseTemplate(h2.owner(t), appportal.UseTemplateInput{Key: "mesmo", Version: 1})
	if err != nil || got.SuggestedWorkflow != nil || got.CurrentWorkflow.ID != h2.current.ID() {
		t.Errorf("same list = %+v, %v; want no suggestion", got.SuggestedWorkflow, err)
	}
	// The template never changes the store's own list.
	if f, _ := h.tenancy.StoreFacts(h.storePage(h.store1)); f.Workflow.ID != h.current.ID() {
		t.Errorf("the store's workflow = %v, want it untouched", f.Workflow)
	}
}

func TestUseTemplate_Refusals(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "nao_existe", Version: 1}); !errors.Is(err, portal.ErrTemplateNotFound) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("an unknown template: %v, want ErrTemplateNotFound", err)
	}
	if _, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 7}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale version: %v, want ErrVersionConflict", err)
	}
	if len(h.catalog.Categories(h.store1)) != 0 {
		t.Error("a refused template seeded the catalog")
	}
}

// A failure in any step undoes the others: the catalog, the niche and the
// settings are one transaction.
func TestUseTemplate_AFailureUndoesEveryStep(t *testing.T) {
	t.Parallel()
	steps := map[string]func(h *harness){
		"the catalog":   func(h *harness) { h.catalog.Fail(errBoom) },
		"the settings":  func(h *harness) { h.repo.Fail("Save", errBoom) },
		"the read-back": func(h *harness) { h.tenancy.Fail(errBoom) },
	}
	for name, fail := range steps {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			fail(h)

			_, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1})

			if !errors.Is(err, errBoom) {
				t.Fatalf("err = %v, want the failure", err)
			}
			h.catalog.Fail(nil)
			if _, ok := h.repo.Stored(h.store1); ok || len(h.catalog.Categories(h.store1)) != 0 || len(h.catalog.Fields(h.store1)) != 0 {
				t.Error("a step stayed behind")
			}
			if _, ok := h.tenancy.Niche(h.store1); ok && name != "the catalog" {
				t.Error("the niche stayed behind")
			}
		})
	}
}

// The catalog drops its own cache inside the transaction, before the commit;
// the portal drops it again once the template is committed, so a store page
// read in between cannot leave the old categories cached.
func TestUseTemplate_DropsTheCatalogCacheAfterCommit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	key, err := appshared.TenantKey(h.store1, "catalog", "store")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.cache.Set(context.Background(), key, map[string]int{"stale": 1}, time.Minute); err != nil {
		t.Fatal(err)
	}

	if _, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1}); err != nil {
		t.Fatal(err)
	}

	var got map[string]int
	if hit, err := h.cache.Get(context.Background(), key, &got); err != nil || hit {
		t.Errorf("the catalog cache after the template = hit %v, %v; want it dropped", hit, err)
	}
}

// The niche is the owner's or an admin's to set: the template use case
// reaches tenancy in the caller's own scope.
func TestUseTemplate_NicheFollowsTenancyRules(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	for _, ctx := range []context.Context{h.staff(t), h.viewer(t)} {
		if _, err := h.svc.UseTemplate(ctx, appportal.UseTemplateInput{Key: "motos", Version: 1}); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("err = %v, want ErrForbidden", err)
		}
	}
	if _, ok := h.tenancy.Niche(h.store1); ok {
		t.Error("a refused caller set the niche")
	}
}
