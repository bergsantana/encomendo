package dto_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func lookInput(t *testing.T, body string) (apportal.LookInput, error) {
	t.Helper()
	var r dto.PortalLookRequest
	if err := json.Unmarshal([]byte(body), &r); err != nil {
		t.Fatalf("decode %s: %v", body, err)
	}
	return r.Input()
}

func issueFields(err error) map[string]bool {
	out := map[string]bool{}
	var v *shared.ValidationError
	if errors.As(err, &v) {
		for _, f := range v.Fields {
			out[f.Field] = true
		}
	}
	return out
}

func TestPortalLookRequest_PresentationIsTriState(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, body string
		want       *portal.PresentationKey
	}{
		{"absent keeps", `{"colour":"azul","version":2}`, nil},
		{"null clears", `{"colour":"azul","presentationKey":null,"version":2}`, keyPtr("")},
		{"an empty key clears", `{"colour":"azul","presentationKey":"","version":2}`, keyPtr("")},
		{"a key sets", `{"colour":"azul","presentationKey":"motos_sport","version":2}`, keyPtr("motos_sport")},
	} {
		in, err := lookInput(t, c.body)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if (in.Presentation == nil) != (c.want == nil) || (c.want != nil && *in.Presentation != *c.want) {
			t.Errorf("%s: presentation = %v, want %v", c.name, in.Presentation, c.want)
		}
		if in.Hero != nil {
			t.Errorf("%s: a hero appeared from nowhere: %+v", c.name, in.Hero)
		}
	}
}

func keyPtr(k string) *portal.PresentationKey { p := portal.PresentationKey(k); return &p }

func TestPortalLookRequest_HeroIsTriState(t *testing.T) {
	t.Parallel()
	in, err := lookInput(t, `{"colour":"azul","version":2}`)
	if err != nil || in.Hero != nil {
		t.Errorf("absent: %+v, %v", in.Hero, err)
	}
	in, err = lookInput(t, `{"colour":"azul","hero":null,"version":2}`)
	if err != nil || in.Hero == nil || *in.Hero != (portal.Hero{}) {
		t.Errorf("null: %+v, %v", in.Hero, err)
	}
	in, err = lookInput(t, `{"colour":"azul","hero":{"title":"Alta","text":"Peças","cta":"fit","focalPoint":{"x":0,"y":100}},"version":2}`)
	want := portal.Hero{Title: "Alta", Text: "Peças", CTA: portal.CTAFit, Focal: &portal.FocalPoint{X: 0, Y: 100}}
	if err != nil || in.Hero == nil || in.Hero.Title != want.Title || in.Hero.Text != want.Text || in.Hero.CTA != want.CTA ||
		in.Hero.Focal == nil || *in.Hero.Focal != *want.Focal {
		t.Errorf("a value: %+v, %v", in.Hero, err)
	}
	in, err = lookInput(t, `{"colour":"azul","hero":{},"version":2}`)
	if err != nil || in.Hero == nil || *in.Hero != (portal.Hero{}) {
		t.Errorf("an empty object sets the empty hero: %+v, %v", in.Hero, err)
	}
	in, err = lookInput(t, `{"colour":"azul","hero":{"title":"Só o título"},"version":2}`)
	if err != nil || in.Hero == nil || in.Hero.Title != "Só o título" || in.Hero.Focal != nil || in.Hero.CTA != "" {
		t.Errorf("a partial hero: %+v, %v", in.Hero, err)
	}
}

func TestPortalLookRequest_RefusesAMalformedShape(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, body, field string
	}{
		{"a number for the style", `{"colour":"azul","presentationKey":7,"version":2}`, "presentationKey"},
		{"a key in the wrong form", `{"colour":"azul","presentationKey":"Motos Sport","version":2}`, "presentationKey"},
		{"a string for the hero", `{"colour":"azul","hero":"capa","version":2}`, "hero"},
		{"an array for the hero", `{"colour":"azul","hero":[],"version":2}`, "hero"},
		{"an unknown hero field", `{"colour":"azul","hero":{"title":"a","image":"x"},"version":2}`, "hero"},
		{"a number for the title", `{"colour":"azul","hero":{"title":3},"version":2}`, "hero"},
		{"a string for the focal point", `{"colour":"azul","hero":{"focalPoint":"centro"},"version":2}`, "hero"},
		{"a float for an axis", `{"colour":"azul","hero":{"focalPoint":{"x":1.5,"y":2}},"version":2}`, "hero"},
		{"a focal point with only x", `{"colour":"azul","hero":{"focalPoint":{"x":5}},"version":2}`, "hero.focalPoint"},
		{"a focal point with only y", `{"colour":"azul","hero":{"focalPoint":{"y":5}},"version":2}`, "hero.focalPoint"},
		{"an unknown focal field", `{"colour":"azul","hero":{"focalPoint":{"x":5,"y":5,"z":1}},"version":2}`, "hero"},
	} {
		_, err := lookInput(t, c.body)
		if !errors.Is(err, shared.ErrInvalid) || !issueFields(err)[c.field] {
			t.Errorf("%s: %v, want an issue on %q", c.name, err, c.field)
		}
	}
}

// The hero's limits are the domain's: the handler passes a long title and an
// out-of-range focal point through untouched.
func TestPortalLookRequest_LeavesTheLimitsToTheDomain(t *testing.T) {
	t.Parallel()
	in, err := lookInput(t, `{"colour":"azul","hero":{"title":"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx","cta":"nowhere","focalPoint":{"x":900,"y":-4}},"version":2}`)
	if err != nil || in.Hero == nil || len(in.Hero.Title) != 61 || in.Hero.CTA != "nowhere" || in.Hero.Focal == nil || in.Hero.Focal.X != 900 || in.Hero.Focal.Y != -4 {
		t.Errorf("%+v, %v", in.Hero, err)
	}
}

func TestStorefront_CarriesTheEffectiveStyleAndTheStoredHero(t *testing.T) {
	t.Parallel()
	origins := dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}
	padrao := marshal(t, origins.NewStorefront(apportal.StorefrontView{Slug: "a", Version: 1}))
	if _, ok := padrao["presentationKey"]; ok {
		t.Errorf("Padrão has a key: %v", padrao)
	}
	if _, ok := padrao["hero"]; ok {
		t.Errorf("an empty hero is shown: %v", padrao)
	}
	styled := marshal(t, origins.NewStorefront(apportal.StorefrontView{
		Slug: "a", Version: 1, Presentation: portal.MotosSport, Hero: portal.Hero{Text: "Peças", Focal: &portal.FocalPoint{X: 1, Y: 2}},
	}))
	hero, _ := styled["hero"].(map[string]any)
	focal, _ := hero["focalPoint"].(map[string]any)
	if styled["presentationKey"] != "motos_sport" || hero["text"] != "Peças" || focal["x"] != float64(1) || focal["y"] != float64(2) {
		t.Errorf("styled = %v", styled)
	}
	if _, ok := hero["title"]; ok {
		t.Errorf("an empty title is sent: %v", hero)
	}
}

func TestTemplate_ListsItsStylesWithoutPadrao(t *testing.T) {
	t.Parallel()
	none := marshal(t, dto.NewTemplate(apportal.TemplateView{Key: "generico", Name: "Genérico"}))
	if _, ok := none["presentations"]; ok {
		t.Errorf("a template with no styles lists some: %v", none)
	}
	got := marshal(t, dto.NewTemplate(apportal.TemplateView{
		Key: "motos", Name: "Motos", Presentations: []apportal.PresentationView{{Key: portal.MotosCruiser2, Name: "Clássica"}},
	}))
	list, _ := got["presentations"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["key"] != "motos_cruiser_2" || list[0].(map[string]any)["name"] != "Clássica" {
		t.Errorf("presentations = %v", got["presentations"])
	}
}

func TestTemplateApplied_ReportsAResetOnlyWhenOneHappened(t *testing.T) {
	t.Parallel()
	origins := dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}
	if _, ok := marshal(t, origins.NewTemplateApplied(apportal.TemplateApplied{}))["presentationReset"]; ok {
		t.Error("presentationReset is sent when false")
	}
	if got := marshal(t, origins.NewTemplateApplied(apportal.TemplateApplied{PresentationReset: true}))["presentationReset"]; got != true {
		t.Errorf("presentationReset = %v", got)
	}
}

func TestStorePage_CarriesTheStyleAndTheHero(t *testing.T) {
	t.Parallel()
	// A page cached before styles existed has neither.
	old := marshal(t, dto.NewStorePage(storefront.PageView{PageFacts: apportal.PageFacts{Name: "A"}}))
	if _, ok := old["presentationKey"]; ok {
		t.Errorf("an old page has a style: %v", old)
	}
	if _, ok := old["hero"]; ok {
		t.Errorf("an old page has a hero: %v", old)
	}
	got := marshal(t, dto.NewStorePage(storefront.PageView{PageFacts: apportal.PageFacts{
		Name: "A", PresentationKey: portal.MotosCruiser1,
		Hero: &apportal.PageHero{Title: "T", CTA: portal.CTABuild, Focal: &apportal.FocalPointView{X: 5, Y: 6}},
	}}))
	hero, _ := got["hero"].(map[string]any)
	if got["presentationKey"] != "motos_cruiser_1" || hero["title"] != "T" || hero["cta"] != "build" || hero["focalPoint"] == nil {
		t.Errorf("page = %v", got)
	}
	if _, ok := hero["text"]; ok {
		t.Errorf("an empty text is sent: %v", hero)
	}
}

func marshal(t *testing.T, v any) map[string]any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A footer whose only part is the store's WhatsApp, with a stored number
// that builds no link, is left out rather than drawn empty; with a link it
// is the page's own "Falar com a loja".
func TestStorePage_AFooterLeftWithNothingIsLeftOut(t *testing.T) {
	t.Parallel()
	facts := apportal.PageFacts{Published: true, Footer: &apportal.PageFooter{Contact: &apportal.PageContact{WhatsApp: true}}}
	if got := dto.NewStorePage(storefront.PageView{PageFacts: facts}); got.Footer != nil {
		t.Errorf("footer = %+v, want none", got.Footer)
	}
	got := dto.NewStorePage(storefront.PageView{PageFacts: facts, WhatsAppURL: "https://wa.me/5511"})
	if got.Footer == nil || got.Footer.Contact == nil || got.Footer.Contact.WhatsAppURL != "https://wa.me/5511" {
		t.Errorf("footer = %+v", got.Footer)
	}
	facts.Footer = &apportal.PageFooter{Image: &apportal.PageFooterImage{Mode: portal.FooterBanner}}
	if got := dto.NewStorePage(storefront.PageView{PageFacts: facts}); got.Footer != nil {
		t.Errorf("a footer image with no photo id = %+v, want no footer", got.Footer)
	}
}

// The highlight needs no photo, so a footer with only a highlight is kept;
// the words over the photo travel with the image and only with it.
func TestStorePage_TheFooterCarriesTheHighlightAndTheBannerWords(t *testing.T) {
	t.Parallel()
	photo := shared.PhotoID{1} // any id: the page only builds its URL
	facts := apportal.PageFacts{Published: true, Footer: &apportal.PageFooter{
		Highlight: &apportal.PageFooterHighlight{Title: "T", Fineprint: "N"},
	}}
	got := dto.NewStorePage(storefront.PageView{PageFacts: facts})
	if got.Footer == nil || got.Footer.Highlight == nil || *got.Footer.Highlight != (dto.StorePageHighlight{Title: "T", Fineprint: "N"}) {
		t.Fatalf("highlight only = %+v", got.Footer)
	}
	facts.Footer = &apportal.PageFooter{Image: &apportal.PageFooterImage{Mode: portal.FooterBanner, Title: "A", Text: "B"}}
	facts.FooterImage = &photo
	got = dto.NewStorePage(storefront.PageView{PageFacts: facts})
	if got.Footer == nil || got.Footer.Image == nil || got.Footer.Image.Title != "A" || got.Footer.Image.Text != "B" || got.Footer.Highlight != nil {
		t.Errorf("banner words = %+v", got.Footer)
	}
}
