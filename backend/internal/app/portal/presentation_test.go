package portal_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func keyPtr(k portal.PresentationKey) *portal.PresentationKey { return &k }
func heroPtr(h portal.Hero) *portal.Hero                      { return &h }

// onMotos puts store1 on the Motos template and returns the version to write
// with next.
func (h *harness) onMotos(t *testing.T) int {
	t.Helper()
	a, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	return a.Storefront.Version
}

// withSolar adds a template with no family of styles.
func (h *harness) withSolar() {
	s := h.motos()
	s.Key, s.Name, s.Field, s.SuggestedWorkflow = "solar", "Solar", nil, ""
	h.repo.AddTemplate(s)
}

func TestSaveLook_Presentation(t *testing.T) {
	t.Parallel()
	retired := portal.PresentationKey("motos_retired")
	tests := []struct {
		name   string
		before *portal.PresentationKey // set before the write, nil for none
		in     *portal.PresentationKey
		want   portal.PresentationKey
		fields []string // the ValidationError fields; nil for success
	}{
		{name: "a style of the template in use", in: keyPtr(portal.MotosSport), want: portal.MotosSport},
		{name: "an absent key keeps the stored style", before: keyPtr(portal.MotosCruiser2), want: portal.MotosCruiser2},
		{name: "a pointer to the empty key clears it", before: keyPtr(portal.MotosCruiser1), in: keyPtr(""), want: ""},
		{name: "an unknown key", before: keyPtr(portal.MotosSport), in: &retired, want: portal.MotosSport, fields: []string{"presentationKey"}},
		{name: "a malformed key", in: keyPtr("Moto Sport"), want: "", fields: []string{"presentationKey"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			version := h.onMotos(t)
			if tt.before != nil {
				v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Presentation: tt.before, Version: version})
				if err != nil {
					t.Fatal(err)
				}
				version = v.Version
			}

			v, err := h.svc.SaveLook(h.admin(t), appportal.LookInput{Colour: portal.Vinho, Presentation: tt.in, Version: version})

			if tt.fields != nil {
				if got := fieldsOf(t, err); !slices.Equal(got, tt.fields) {
					t.Fatalf("fields = %v, want %v", got, tt.fields)
				}
				assertUnchanged(t, h, version, tt.want)
				return
			}
			if err != nil || v.Presentation != tt.want || v.Version != version+1 || v.Colour != portal.Vinho {
				t.Fatalf("SaveLook = %+v, %v; want style %q, vinho, version %d", v, err, tt.want, version+1)
			}
			if rec, _ := h.repo.Stored(h.store1); rec.Presentation != tt.want {
				t.Errorf("stored style = %q, want %q", rec.Presentation, tt.want)
			}
		})
	}
}

// assertUnchanged checks a refused save left the style, the colour and the
// version as they were.
func assertUnchanged(t *testing.T, h *harness, version int, style portal.PresentationKey) {
	t.Helper()
	got, err := h.svc.Storefront(h.owner(t))
	if err != nil || got.Version != version || got.Presentation != style || got.Colour != portal.Grafite {
		t.Errorf("after a refused save: %+v, %v; want version %d, style %q, grafite", got, err, version, style)
	}
}

func TestSaveLook_OnlyOwnerAndAdminChooseAStyle(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.onMotos(t)
	in := appportal.LookInput{Colour: portal.Azul, Presentation: keyPtr(portal.MotosSport), Hero: heroPtr(portal.Hero{Title: "Olá"}), Version: version}

	for name, ctx := range map[string]context.Context{"a viewer": h.viewer(t), "a staff member": h.staff(t)} {
		if _, err := h.svc.SaveLook(ctx, in); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want ErrForbidden", name, err)
		}
	}
	assertUnchanged(t, h, version, "")
	if _, err := h.svc.SaveLook(h.admin(t), in); err != nil {
		t.Errorf("an admin: %v", err)
	}
}

func TestSaveLook_AStyleOfAnotherParentIsRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t) // Genérico: no family

	_, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Presentation: keyPtr(portal.MotosSport), Version: 1})

	if got := fieldsOf(t, err); !slices.Equal(got, []string{"presentationKey"}) || !errors.Is(err, shared.ErrInvalid) {
		t.Fatalf("err = %v, fields %v; want ErrInvalid on presentationKey", err, got)
	}
	if _, ok := h.repo.Stored(h.store1); ok {
		t.Error("a refused save stored a row")
	}
	assertUnchanged(t, h, 1, "")
}

func TestSaveLook_Hero(t *testing.T) {
	t.Parallel()
	full := portal.Hero{Title: "  Peças para a sua moto ", Text: "Feito sob medida", CTA: portal.CTAKits, Focal: &portal.FocalPoint{X: 30, Y: 70}}
	trimmed := full
	trimmed.Title = "Peças para a sua moto"
	tests := []struct {
		name   string
		before *portal.Hero
		in     *portal.Hero
		want   portal.Hero
	}{
		{name: "set", in: &full, want: trimmed},
		{name: "absent keeps the stored hero", before: &full, want: trimmed},
		{name: "a pointer to the zero hero clears it", before: &full, in: heroPtr(portal.Hero{}), want: portal.Hero{}},
		{name: "a button alone", in: heroPtr(portal.Hero{CTA: portal.CTAFit}), want: portal.Hero{CTA: portal.CTAFit}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			version := h.onMotos(t)
			if tt.before != nil {
				v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Hero: tt.before, Version: version})
				if err != nil {
					t.Fatal(err)
				}
				version = v.Version
			}

			v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Hero: tt.in, Version: version})

			if err != nil || !reflect.DeepEqual(v.Hero, tt.want) || v.Version != version+1 {
				t.Fatalf("SaveLook = %+v, %v; want hero %+v at version %d", v.Hero, err, tt.want, version+1)
			}
			if rec, _ := h.repo.Stored(h.store1); !reflect.DeepEqual(rec.Hero, tt.want) {
				t.Errorf("stored hero = %+v, want %+v", rec.Hero, tt.want)
			}
		})
	}
}

func TestSaveLook_TheHeroShowsToTheOwnerWhileTheStyleIsPadrao(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.onMotos(t)
	hero := portal.Hero{Title: "Olá", CTA: portal.CTABuild}

	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Hero: &hero, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.svc.Storefront(h.owner(t))

	if err != nil || got.Presentation != "" || got.Hero.Title != "Olá" || v.Hero.CTA != portal.CTABuild {
		t.Errorf("Storefront = style %q, hero %+v, %v; want Padrão with the stored hero", got.Presentation, got.Hero, err)
	}
}

func TestSaveLook_InvalidFieldsAreMergedAndNothingIsSaved(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.onMotos(t)
	bad := portal.Hero{Title: strings.Repeat("a", 61), Text: strings.Repeat("b", 161), CTA: "loja", Focal: &portal.FocalPoint{X: 101, Y: 0}}

	_, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{
		Colour: "rosa", Presentation: keyPtr("motos_retired"), Hero: &bad, Version: version,
	})

	want := []string{"colour", "presentationKey", "hero.title", "hero.text", "hero.cta", "hero.focalPoint"}
	if got := fieldsOf(t, err); !slices.Equal(got, want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	assertUnchanged(t, h, version, "")
	if rec, _ := h.repo.Stored(h.store1); !reflect.DeepEqual(rec.Hero, portal.Hero{}) {
		t.Errorf("a refused save stored the hero %+v", rec.Hero)
	}
}

func TestSaveLook_StaleVersionChangesNothing(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.onMotos(t)

	_, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{
		Colour: portal.Azul, Presentation: keyPtr(portal.MotosSport), Hero: heroPtr(portal.Hero{Title: "x"}), Version: version - 1,
	})

	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Fatalf("err = %v, want ErrVersionConflict", err)
	}
	assertUnchanged(t, h, version, "")
}

// Choosing a style is a visual change: it must never run the template flow
// (ADR 0036, How it is saved). The catalog fake records every call, the
// tenancy fake holds the niche, and the events are the outbox.
func TestSaveLook_AVisualSaveTouchesOnlyTheStorefront(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.onMotos(t)
	callsBefore := h.catalog.Calls()
	categories, fields := h.catalog.Categories(h.store1), h.catalog.Fields(h.store1)

	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{
		Colour: portal.Azul, Presentation: keyPtr(portal.MotosSport),
		Hero: heroPtr(portal.Hero{Title: "Olá", CTA: portal.CTAKits}), Version: version,
	})

	if err != nil || v.Presentation != portal.MotosSport {
		t.Fatalf("SaveLook = %+v, %v", v, err)
	}
	if got := h.catalog.Calls(); !slices.Equal(got, callsBefore) {
		t.Errorf("the catalog was called: %v", got[len(callsBefore):])
	}
	if got := h.catalog.Categories(h.store1); !slices.Equal(got, categories) {
		t.Errorf("categories = %v, want %v", got, categories)
	}
	if got := h.catalog.Fields(h.store1); !reflect.DeepEqual(got, fields) {
		t.Errorf("fields = %v, want %v", got, fields)
	}
	if niche, _ := h.tenancy.Niche(h.store1); niche != "motos" {
		t.Errorf("niche = %q: a visual save changed it", niche)
	}
	if n := len(h.events.Records()); n != 0 {
		t.Errorf("%d events published, want none: the audit trigger records the change", n)
	}
}

func TestUseTemplate_ReportsAStyleThatWasReset(t *testing.T) {
	t.Parallel()
	hero := portal.Hero{Title: "Olá", Text: "Texto", CTA: portal.CTAKits, Focal: &portal.FocalPoint{X: 10, Y: 20}}
	tests := []struct {
		name  string
		start string // the template in use before; "" for Genérico
		style portal.PresentationKey
		to    portal.TemplateKey
		reset bool
		kept  portal.PresentationKey
	}{
		{name: "motos with a style to a niche with no family", start: "motos", style: portal.MotosSport, to: "solar", reset: true, kept: ""},
		{name: "motos with a style to Genérico", start: "motos", style: portal.MotosSport, to: portal.GenericKey, reset: true, kept: ""},
		{name: "motos with a style to motos", start: "motos", style: portal.MotosSport, to: "motos", reset: false, kept: portal.MotosSport},
		{name: "motos on Padrão to solar", start: "motos", to: "solar", reset: false, kept: ""},
		{name: "Genérico to motos", start: "", to: "motos", reset: false, kept: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.withSolar()
			version := 1
			if tt.start != "" {
				version = h.onMotos(t)
			}
			if tt.style != "" {
				v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Presentation: &tt.style, Hero: &hero, Version: version})
				if err != nil {
					t.Fatal(err)
				}
				version = v.Version
			}

			applied, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: tt.to, Version: version})

			if err != nil || applied.PresentationReset != tt.reset {
				t.Fatalf("UseTemplate = reset %v, %v; want reset %v", applied.PresentationReset, err, tt.reset)
			}
			v := applied.Storefront
			if v.Presentation != tt.kept || v.Version != version+1 || v.Template.Key != tt.to {
				t.Errorf("view = style %q, version %d, template %q; want style %q at version %d", v.Presentation, v.Version, v.Template.Key, tt.kept, version+1)
			}
			if tt.style != "" && !reflect.DeepEqual(v.Hero, hero) {
				t.Errorf("hero = %+v, want it kept: %+v", v.Hero, hero)
			}
			rec, _ := h.repo.Stored(h.store1)
			if rec.Presentation != tt.kept || rec.Version != version+1 {
				t.Errorf("stored style %q at version %d, want %q at %d in the same bump", rec.Presentation, rec.Version, tt.kept, version+1)
			}
		})
	}
}

func TestUseTemplate_AResetStyleComesBackWithTheHeroWhenChosenAgain(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.withSolar()
	version := h.onMotos(t)
	hero := portal.Hero{Title: "Olá", CTA: portal.CTAKits}
	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Presentation: keyPtr(portal.MotosSport), Hero: &hero, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	away, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "solar", Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	back, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: away.Storefront.Version})
	if err != nil {
		t.Fatal(err)
	}

	got, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Presentation: keyPtr(portal.MotosSport), Version: back.Storefront.Version})

	if err != nil || got.Presentation != portal.MotosSport || !reflect.DeepEqual(got.Hero, hero) {
		t.Errorf("SaveLook = %+v, %v; want the style back with the kept hero", got, err)
	}
}

func TestUseTemplate_ARetiredStyleIsNotReportedAsReset(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.withSolar()
	version := h.onMotos(t)
	if _, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Version: version}); err != nil {
		t.Fatal(err)
	}
	h.repo.PlantPresentation(h.store1, "motos_retired") // already read as Padrão

	applied, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "solar", Version: version + 1})

	if err != nil || applied.PresentationReset {
		t.Errorf("UseTemplate = reset %v, %v; the page showed Padrão, nothing was reset", applied.PresentationReset, err)
	}
}

func TestTemplates_ListTheirPresentations(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.withSolar()

	list, err := h.svc.Templates(h.owner(t))

	if err != nil || len(list) != 3 {
		t.Fatalf("Templates = %d, %v", len(list), err)
	}
	want := []appportal.PresentationView{
		{Key: portal.MotosCruiser1, Name: "Custom"},
		{Key: portal.MotosCruiser2, Name: "Clássica"},
		{Key: portal.MotosSport, Name: "Esportiva"},
	}
	for _, tpl := range list {
		if tpl.Key == "motos" {
			if !slices.Equal(tpl.Presentations, want) {
				t.Errorf("motos presentations = %+v, want %+v", tpl.Presentations, want)
			}
			continue
		}
		if len(tpl.Presentations) != 0 {
			t.Errorf("%s lists %+v, want none: it has only Padrão", tpl.Key, tpl.Presentations)
		}
	}
}

// --- the public page facts ---

// styledPage puts store1 on Motos with the sport style and a hero, and
// publishes it. It returns the last version.
func (h *harness) styledPage(t *testing.T, hero portal.Hero) int {
	t.Helper()
	h.catalog.SetPublished(h.store1, true)
	version := h.onMotos(t)
	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Presentation: keyPtr(portal.MotosSport), Hero: &hero, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	v, err = h.svc.Publish(h.owner(t), v.Version)
	if err != nil {
		t.Fatal(err)
	}
	return v.Version
}

func TestPage_ThePublishedStyleCarriesItsHero(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.styledPage(t, portal.Hero{Title: "Olá", Text: "Texto", CTA: portal.CTAFit, Focal: &portal.FocalPoint{X: 25, Y: 75}})

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.PresentationKey != portal.MotosSport {
		t.Fatalf("page = key %q, %v", p.PresentationKey, err)
	}
	want := &appportal.PageHero{Title: "Olá", Text: "Texto", CTA: portal.CTAFit, Focal: &appportal.FocalPointView{X: 25, Y: 75}}
	if !reflect.DeepEqual(p.Hero, want) {
		t.Errorf("hero = %+v, want %+v", p.Hero, want)
	}
}

func TestPage_AStyleWithNoHeroTextStillHasAHero(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.styledPage(t, portal.Hero{})

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.Hero == nil || !reflect.DeepEqual(*p.Hero, appportal.PageHero{}) {
		t.Errorf("hero = %+v, %v; want an empty hero: the page falls back to the store's name and description", p.Hero, err)
	}
}

func TestPage_AnUnpublishedPageKeepsItsStyleAndNoHero(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.styledPage(t, portal.Hero{Title: "Olá", CTA: portal.CTAKits})
	if _, err := h.svc.Unpublish(h.owner(t), version); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.Published || p.PresentationKey != portal.MotosSport || p.Hero != nil || p.Sections != nil {
		t.Errorf("page = published %v, key %q, hero %+v, %v; want the style and no hero", p.Published, p.PresentationKey, p.Hero, err)
	}
}

func TestPage_PadraoCarriesNeitherKeyNorHero(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.catalog.SetPublished(h.store1, true)
	version := h.onMotos(t)
	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Hero: heroPtr(portal.Hero{Title: "Olá"}), Version: version})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Publish(h.owner(t), v.Version); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || !p.Published || p.PresentationKey != "" || p.Hero != nil {
		t.Errorf("page = key %q, hero %+v, %v; want neither", p.PresentationKey, p.Hero, err)
	}
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "presentationKey") || strings.Contains(string(raw), `"hero"`) {
		t.Errorf("json %s names the new fields for Padrão", raw)
	}
}

func TestPage_ARetiredStyleReadsAsPadrao(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.styledPage(t, portal.Hero{Title: "Olá"})
	h.repo.PlantPresentation(h.store1, "motos_retired")

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || !p.Published || p.PresentationKey != "" || p.Hero != nil {
		t.Errorf("page = key %q, hero %+v, %v; want neither for a retired key", p.PresentationKey, p.Hero, err)
	}
	if rec, _ := h.repo.Stored(h.store1); rec.Presentation != "motos_retired" {
		t.Errorf("the stored key = %q: reading must leave it", rec.Presentation)
	}
}

func TestPage_AHeroButtonWhoseTargetIsGoneIsDropped(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		cta      portal.CTATarget
		sections portal.Sections
		filter   bool
		keep     bool
	}{
		{name: "kits with the section on", cta: portal.CTAKits, sections: portal.Sections{Kits: true}, filter: true, keep: true},
		{name: "kits with the section off", cta: portal.CTAKits, sections: portal.Sections{Build: true}, filter: true},
		{name: "build with the section on", cta: portal.CTABuild, sections: portal.Sections{Build: true}, keep: true},
		{name: "build with the section off", cta: portal.CTABuild, sections: portal.Sections{Kits: true}, filter: true},
		{name: "fit with a filter", cta: portal.CTAFit, sections: portal.Sections{Kits: true}, filter: true, keep: true},
		{name: "fit without a filter", cta: portal.CTAFit, sections: portal.Sections{Kits: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			version := h.styledPage(t, portal.Hero{Title: "Olá", CTA: tt.cta})
			var filter shared.AttributeID
			if tt.filter {
				filter = h.catalog.Fields(h.store1)[0].ID
			}
			if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: tt.sections, Filter: filter, Version: version}); err != nil {
				t.Fatal(err)
			}

			p, err := h.svc.Page(h.storePage(h.store1))

			if err != nil || p.Hero == nil {
				t.Fatalf("page hero = %+v, %v", p.Hero, err)
			}
			if got, want := p.Hero.CTA != "", tt.keep; got != want {
				t.Errorf("CTA = %q, kept %v, want kept %v", p.Hero.CTA, got, want)
			}
			if p.Hero.Title != "Olá" {
				t.Errorf("title = %q: dropping the button must keep the rest", p.Hero.Title)
			}
		})
	}
}

func TestPage_AFitButtonIsDroppedWhenTheFilterFieldWasDeleted(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.styledPage(t, portal.Hero{CTA: portal.CTAFit})
	if _, err := h.svc.Page(h.storePage(h.store1)); err != nil { // fills the cache
		t.Fatal(err)
	}
	h.catalog.RemoveField(h.store1, h.catalog.Fields(h.store1)[0].ID)

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.Filter != nil || p.Hero == nil || p.Hero.CTA != "" {
		t.Errorf("page = filter %+v, hero %+v, %v; want no filter and no button", p.Filter, p.Hero, err)
	}
}

func TestPage_DroppingTheButtonDoesNotChangeTheCachedPage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.styledPage(t, portal.Hero{CTA: portal.CTABuild})
	if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: portal.Sections{Kits: true}, Version: version}); err != nil {
		t.Fatal(err)
	}
	ctx := h.storePage(h.store1)

	first, _ := h.svc.Page(ctx)
	second, _ := h.svc.Page(ctx)

	if first.Hero.CTA != "" || second.Hero.CTA != "" {
		t.Errorf("buttons = %q, %q; want both dropped", first.Hero.CTA, second.Hero.CTA)
	}
	var cached appportal.PageFacts
	if hit, err := h.cache.Get(context.Background(), pageKey(t, h.store1), &cached); err != nil || !hit || cached.Hero == nil || cached.Hero.CTA != portal.CTABuild {
		t.Errorf("cached hero = %+v (hit %v, %v); want the stored button kept in the cache", cached.Hero, hit, err)
	}
}

// A page cached by a build that knew no styles has neither field: it must
// read as Padrão, not fail.
func TestPage_AnOldCachedPageReadsAsPadrao(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	old := `{"published":true,"name":"Bancos do Zé","words":{},"colour":"azul","Sections":null}`
	if err := h.cache.Set(context.Background(), pageKey(t, h.store1), json.RawMessage(old), time.Minute); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || !p.Published || p.Name != "Bancos do Zé" || p.PresentationKey != "" || p.Hero != nil {
		t.Errorf("page = %+v, %v; want Padrão from the old entry", p, err)
	}
	if h.repo.Gets() != 0 {
		t.Error("the old entry was not used")
	}
}
