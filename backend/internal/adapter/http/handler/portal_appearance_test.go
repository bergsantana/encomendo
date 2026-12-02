package handler_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func ptInt(n int) *int { return &n }

func ptGaragem() portal.Theme {
	return portal.Theme{Preset: portal.ThemeGaragem, Colours: portal.ThemeColours{
		Ground: "#0B0B0C", Section: "#141416", Surface: "#1E1F22", Text: "#F5F5F5", Muted: "#B8BBC2",
		Accent: "#E53935", Button: "#D32F2F", ButtonText: "#FFFFFF", Link: "#FF8A80",
		Header: "#000000", HeaderText: "#FFFFFF", Footer: "#0B0B0C", FooterText: "#E6E6E6",
	}}
}

// ptAppearanceView is ptView with every appearance setting (ADR 0037).
func ptAppearanceView() apportal.StorefrontView {
	v := ptView()
	v.Hero.Label, v.Hero.Shade, v.Hero.Panel = "Escolha a sua", ptInt(0), true
	v.Theme = ptGaragem()
	v.Header = portal.Header{Brand: portal.HeaderLogo, Cart: portal.CartIconText, CartLabel: "Carrinho", Links: []portal.HeaderLink{
		{Label: "Kits", Target: portal.TargetKits}, {Label: "Contato", Target: portal.TargetFooter},
	}}
	v.Strip = portal.Strip{Visible: true, Items: []portal.StripItem{
		{Text: "Atendimento por vídeo", Icon: portal.StripVideo, Kind: portal.StripInfo},
		{Text: "Agende", Kind: portal.StripButton, URL: "https://agenda.loja.com.br"},
		{Text: "Acompanhe", Kind: portal.StripLink, Target: portal.TargetTracking},
	}}
	v.CatalogDisplay = portal.CatalogDisplay{Priority: portal.PriorityInstallments, ShowCash: true}
	v.Footer = portal.Footer{
		Visible: true, ShowBrand: true, ShowAbout: true, ShowContact: true, ShowSocial: true, ShowImage: true,
		About: "Desde 1998.\nManaus.", Email: "contato@loja.com.br", Phone: "92987654321",
		Social:    []portal.SocialLink{{Network: portal.SocialInstagram, URL: "https://instagram.com/loja"}},
		ImageMode: portal.FooterBackground, ImageFocal: &portal.FocalPoint{X: 10, Y: 20}, ImageShade: ptInt(60),
		BannerTitle: "Orientação do início ao fim", BannerText: "Videoaulas e suporte.",
		ShowHighlight: true, HighlightTitle: "Sob encomenda", HighlightText: "Até 14 dias úteis.", HighlightNote: "Sábados não contam.",
	}
	v.FooterImage = &apportal.SignedPhoto{URL: "https://files.example/footer?sig=1", ExpiresAt: time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC)}
	return v
}

// ptAppearance answers every builder read and write with ptAppearanceView.
type ptAppearance struct{ *portalCases }

func (u ptAppearance) Storefront(ctx context.Context) (apportal.StorefrontView, error) {
	_, err := u.portalCases.Storefront(ctx)
	return ptAppearanceView(), err
}

func (u ptAppearance) SaveLook(ctx context.Context, in apportal.LookInput) (apportal.StorefrontView, error) {
	_, err := u.portalCases.SaveLook(ctx, in)
	return ptAppearanceView(), err
}

func (u ptAppearance) SaveSections(ctx context.Context, in apportal.SectionsInput) (apportal.StorefrontView, error) {
	_, err := u.portalCases.SaveSections(ctx, in)
	return ptAppearanceView(), err
}

func TestPortal_TheAppearanceFitsTheContract(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/api/v1/admin/portal", "/api/v1/admin/portal/look", "/api/v1/admin/portal/sections"} {
		method, body := "GET", ""
		switch path {
		case "/api/v1/admin/portal/look":
			method, body = "PUT", `{"colour":"azul","version":4}`
		case "/api/v1/admin/portal/sections":
			method, body = "PUT", `{"sections":{"kits":true,"build":true,"tracking":true},"filterAttributeId":null,"version":4}`
		}
		rec := ptCall(t, ptAppearance{&portalCases{}}, method, path, body)
		got := rec.Body.String()
		for _, want := range []string{
			`"theme":{"preset":"garagem","colours":{"ground":"#0B0B0C"`,
			`"header":{"brand":"logo","links":[{"label":"Kits","target":"kits"},{"label":"Contato","target":"footer"}],"cart":"icon_text","cartLabel":"Carrinho"}`,
			`"strip":{"visible":true,"items":[{"text":"Atendimento por vídeo","icon":"video","kind":"info"},{"text":"Agende","kind":"button","url":"https://agenda.loja.com.br"}`,
			`"catalogDisplay":{"priority":"installments","showCash":true,"showInstallments":false,"showInstallmentTotal":false}`,
			`"footer":{"visible":true,"showBrand":true`, `"about":"Desde 1998.\nManaus."`, `"phone":"92987654321"`,
			`"imageMode":"background","imageFocalPoint":{"x":10,"y":20},"imageShade":60`,
			`"bannerTitle":"Orientação do início ao fim","bannerText":"Videoaulas e suporte.","showHighlight":true`,
			`"highlightTitle":"Sob encomenda","highlightText":"Até 14 dias úteis.","highlightNote":"Sábados não contam."`,
			`"footerImage":{"url":"https://files.example/footer?sig=1"`,
			`"label":"Escolha a sua","shade":0,"panel":true`,
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s %s: no %s in %s", method, path, want, got)
			}
		}
	}
}

func TestPortal_AnUnsetAppearanceIsLeftOut(t *testing.T) {
	t.Parallel()
	rec := ptCall(t, &portalCases{}, "GET", "/api/v1/admin/portal", "")
	for _, key := range []string{`"theme"`, `"header"`, `"strip"`, `"catalogDisplay"`, `"footer"`, `"footerImage"`, `"label"`, `"shade"`, `"panel"`} {
		if strings.Contains(rec.Body.String(), key) {
			t.Errorf("an unset setting %s is in %s", key, rec.Body.String())
		}
	}
}

const (
	ptThemeBody  = `{"preset":"garagem","colours":{"ground":"#0b0b0c","section":"#141416","surface":"#1E1F22","text":"#F5F5F5","muted":"#B8BBC2","accent":"#E53935","button":"#D32F2F","buttonText":"#FFFFFF","link":"#FF8A80","header":"#000000","headerText":"#FFFFFF","footer":"#0B0B0C","footerText":"#E6E6E6"}}`
	ptHeaderBody = `{"brand":"logo","links":[{"label":"Kits","target":"kits"}],"cart":"icon","cartLabel":""}`
	ptStripBody  = `{"visible":true,"items":[{"text":"Agende","icon":"calendar","kind":"link","url":"https://agenda.loja.com.br"}]}`
	ptFooterBody = `{"visible":true,"showBrand":true,"showAbout":false,"showContact":true,"showSocial":true,"showImage":true,` +
		`"about":"","email":"a@b.com","phone":"(92) 98765-4321","social":[{"network":"instagram","url":"https://instagram.com/x"}],` +
		`"imageMode":"banner","imageFocalPoint":{"x":5,"y":6},"imageShade":40,` +
		`"bannerTitle":" Título ","bannerText":"Linha 1\nLinha 2","showHighlight":true,` +
		`"highlightTitle":"Sob encomenda","highlightText":"Até 14 dias","highlightNote":"Nota"}`
)

func TestPortal_LookAppearanceIsTriState(t *testing.T) {
	t.Parallel()
	look := func(t *testing.T, extra string) apportal.LookInput {
		t.Helper()
		uc := &portalCases{}
		rec := ptCall(t, uc, "PUT", "/api/v1/admin/portal/look", `{"colour":"azul",`+extra+`"version":4}`)
		in, ok := uc.got.(apportal.LookInput)
		if rec.Code != 200 || !ok {
			t.Fatalf("%s: %d %s", extra, rec.Code, rec.Body.String())
		}
		return in
	}
	t.Run("absent keeps every setting", func(t *testing.T) {
		t.Parallel()
		if in := look(t, ""); in.Theme != nil || in.Header != nil || in.Strip != nil || in.Footer != nil {
			t.Errorf("input = %+v", in)
		}
	})
	t.Run("null clears every setting", func(t *testing.T) {
		t.Parallel()
		in := look(t, `"theme":null,"header":null,"strip":null,"footer":null,`)
		if in.Theme == nil || !in.Theme.IsZero() || in.Header == nil || !in.Header.IsZero() ||
			in.Strip == nil || !in.Strip.IsZero() || in.Footer == nil || !in.Footer.IsZero() {
			t.Errorf("input = %+v", in)
		}
	})
	t.Run("values set them as sent", func(t *testing.T) {
		t.Parallel()
		in := look(t, `"theme":`+ptThemeBody+`,"header":`+ptHeaderBody+`,"strip":`+ptStripBody+`,"footer":`+ptFooterBody+
			`,"hero":{"cta":"about","label":" Ver ","shade":30,"panel":true},`)
		if in.Theme == nil || in.Theme.Preset != portal.ThemeGaragem || in.Theme.Colours.Ground != "#0b0b0c" {
			t.Errorf("theme = %+v", in.Theme)
		}
		wantHeader := portal.Header{Brand: portal.HeaderLogo, Cart: portal.CartIcon, Links: []portal.HeaderLink{{Label: "Kits", Target: portal.TargetKits}}}
		if in.Header == nil || !reflect.DeepEqual(*in.Header, wantHeader) {
			t.Errorf("header = %+v", in.Header)
		}
		wantStrip := portal.Strip{Visible: true, Items: []portal.StripItem{
			{Text: "Agende", Icon: portal.StripCalendar, Kind: portal.StripLink, URL: "https://agenda.loja.com.br"},
		}}
		if in.Strip == nil || !reflect.DeepEqual(*in.Strip, wantStrip) {
			t.Errorf("strip = %+v", in.Strip)
		}
		f := in.Footer
		if f == nil || !f.Visible || f.ShowAbout || f.Phone != "(92) 98765-4321" || f.ImageMode != portal.FooterBanner ||
			f.ImageFocal == nil || *f.ImageFocal != (portal.FocalPoint{X: 5, Y: 6}) || f.ImageShade == nil || *f.ImageShade != 40 ||
			len(f.Social) != 1 || f.Social[0].Network != portal.SocialInstagram {
			t.Errorf("footer = %+v", f)
		}
		if f.BannerTitle != " Título " || f.BannerText != "Linha 1\nLinha 2" || !f.ShowHighlight ||
			f.HighlightTitle != "Sob encomenda" || f.HighlightText != "Até 14 dias" || f.HighlightNote != "Nota" {
			t.Errorf("footer words = %+v", f)
		}
		h := in.Hero
		if h == nil || h.CTA != portal.CTAAbout || h.Label != " Ver " || h.Shade == nil || *h.Shade != 30 || !h.Panel {
			t.Errorf("hero = %+v", h)
		}
	})
}

func TestPortal_SectionsCatalogDisplayIsTriState(t *testing.T) {
	t.Parallel()
	const head = `{"sections":{"kits":true,"build":true,"tracking":true},"filterAttributeId":null,`
	for _, c := range []struct {
		name, extra string
		want        *portal.CatalogDisplay
	}{
		{"absent keeps", "", nil},
		{"null returns to the defaults", `"catalogDisplay":null,`, &portal.CatalogDisplay{}},
		{"a value sets it", `"catalogDisplay":{"priority":"cash","showCash":false,"showInstallments":true,"showInstallmentTotal":false},`,
			&portal.CatalogDisplay{Priority: portal.PriorityCash, ShowInstallments: true}},
	} {
		uc := &portalCases{}
		rec := ptCall(t, uc, "PUT", "/api/v1/admin/portal/sections", head+c.extra+`"version":4}`)
		in, _ := uc.got.(apportal.SectionsInput)
		if rec.Code != 200 || (in.CatalogDisplay == nil) != (c.want == nil) || (c.want != nil && *in.CatalogDisplay != *c.want) {
			t.Errorf("%s: %d, display %+v, want %+v", c.name, rec.Code, in.CatalogDisplay, c.want)
		}
	}
}

func TestPortal_AppearanceShapeRefusalsNameTheirFields(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, path, body string
		fields           []string
	}{
		{"a theme that is a word", "/api/v1/admin/portal/look", `{"colour":"azul","theme":"garagem","version":4}`, []string{"theme"}},
		{"a theme with an unknown colour role", "/api/v1/admin/portal/look",
			`{"colour":"azul","theme":{"preset":"garagem","colours":{"brand":"#000000"}},"version":4}`, []string{"theme"}},
		{"a theme with no preset", "/api/v1/admin/portal/look", `{"colour":"azul","theme":{"colours":{}},"version":4}`, []string{"theme.preset"}},
		{"a header without brand or links", "/api/v1/admin/portal/look", `{"colour":"azul","header":{},"version":4}`, []string{"header.brand", "header.links"}},
		{"a header with an empty brand", "/api/v1/admin/portal/look", `{"colour":"azul","header":{"brand":"","links":[]},"version":4}`, []string{"header.brand"}},
		{"a header link with a url", "/api/v1/admin/portal/look",
			`{"colour":"azul","header":{"brand":"logo","links":[{"label":"x","target":"kits","url":"https://a.com"}]},"version":4}`, []string{"header"}},
		{"a strip without its switch", "/api/v1/admin/portal/look", `{"colour":"azul","strip":{"items":[]},"version":4}`, []string{"strip.visible"}},
		{"a strip item with html", "/api/v1/admin/portal/look",
			`{"colour":"azul","strip":{"visible":true,"items":[{"text":"x","kind":"info","html":"<b>"}]},"version":4}`, []string{"strip"}},
		{"a footer with nothing", "/api/v1/admin/portal/look", `{"colour":"azul","footer":{},"version":4}`,
			[]string{"footer.visible", "footer.showBrand", "footer.showAbout", "footer.showContact", "footer.showSocial", "footer.showImage", "footer.social", "footer.imageMode"}},
		{"a footer focal point with one axis", "/api/v1/admin/portal/look",
			`{"colour":"azul","footer":{"visible":true,"showBrand":true,"showAbout":true,"showContact":true,"showSocial":true,"showImage":true,"social":[],"imageMode":"banner","imageFocalPoint":{"x":1}},"version":4}`,
			[]string{"footer.imageFocalPoint"}},
		{"a footer with an unknown highlight field", "/api/v1/admin/portal/look",
			`{"colour":"azul","footer":{"visible":true,"showBrand":true,"showAbout":true,"showContact":true,"showSocial":true,"showImage":true,"social":[],"imageMode":"banner","highlightHtml":"<b>"},"version":4}`,
			[]string{"footer"}},
		{"a display without its switches", "/api/v1/admin/portal/sections",
			`{"sections":{"kits":true,"build":true,"tracking":true},"filterAttributeId":null,"catalogDisplay":{"priority":""},"version":4}`,
			[]string{"catalogDisplay.priority", "catalogDisplay.showCash", "catalogDisplay.showInstallments", "catalogDisplay.showInstallmentTotal"}},
		{"a display of the wrong type", "/api/v1/admin/portal/sections",
			`{"sections":{"kits":true,"build":true,"tracking":true},"filterAttributeId":null,"catalogDisplay":[],"version":4}`, []string{"catalogDisplay"}},
	} {
		uc := &portalCases{}
		rec := ptCall(t, uc, "PUT", c.path, c.body)
		got := problemFields(t, rec.Body.Bytes())
		slices.Sort(got)
		want := slices.Clone(c.fields)
		slices.Sort(want)
		if rec.Code != 400 || !slices.Equal(slices.Compact(got), want) || uc.calls != 0 {
			t.Errorf("%s: %d, fields %v, want %v (calls %d)", c.name, rec.Code, got, want, uc.calls)
		}
	}
}

// A domain refusal of an appearance field comes back with the field and
// its message, such as a contrast pair.
func TestPortal_ADomainRefusalOfTheThemeNamesThePair(t *testing.T) {
	t.Parallel()
	msg := "Texto principal sobre Fundo da loja: 1,0:1 (mínimo 4,5:1)."
	uc := &portalCases{err: shared.NewValidationError(shared.FieldError{Field: "theme.colours.text", Message: msg})}
	rec := ptCall(t, uc, "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","theme":`+ptThemeBody+`,"version":4}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"field":"theme.colours.text"`) || !strings.Contains(rec.Body.String(), msg) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestPortal_TheFooterPhotoSlot(t *testing.T) {
	t.Parallel()
	uc := &portalCases{}
	rec := ptCall(t, uc, "POST", "/api/v1/admin/portal/photo-uploads", `{"slot":"footer","contentType":"image/webp"}`)
	if v, _ := uc.got.([]any); rec.Code != 201 || len(v) != 2 || v[0] != portal.SlotFooter {
		t.Errorf("upload: %d %s", rec.Code, rec.Body.String())
	}
	uc = &portalCases{}
	rec = ptCall(t, uc, "PUT", "/api/v1/admin/portal/photos/footer", `{"key":null,"version":4}`)
	if v, _ := uc.got.(apportal.PhotoInput); rec.Code != 200 || v.Slot != portal.SlotFooter || v.Key != nil {
		t.Errorf("remove: %d %s", rec.Code, rec.Body.String())
	}
}

func problemFields(t *testing.T, body []byte) []string {
	t.Helper()
	var p struct {
		Errors []struct {
			Field string `json:"field"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	var out []string
	for _, e := range p.Errors {
		out = append(out, e.Field)
	}
	return out
}

// spAppearance gives the published page every appearance setting, as the
// use case builds them.
func spAppearance(f *apportal.PageFacts) {
	theme, display := ptGaragem(), portal.CatalogDisplay{Priority: portal.PriorityCash}
	footerPhoto := shared.PhotoID(ctID(320))
	f.Theme = &theme
	f.Header = &apportal.PageHeader{Brand: portal.HeaderName, Cart: portal.CartIcon, CartLabel: "Sacola"}
	f.Hero.Label, f.Hero.Shade, f.Hero.Panel = "Ver kits", ptInt(50), true
	if !f.Published {
		return
	}
	f.Header.Links = []apportal.PageLink{{Label: "Kits", Target: portal.TargetKits}}
	f.Strip = &apportal.PageStrip{Items: []apportal.PageStripItem{
		{Text: "Atendimento por vídeo", Icon: portal.StripVideo, Kind: portal.StripInfo},
		{Text: "Agende", Kind: portal.StripButton, URL: "https://agenda.loja.com.br"},
	}}
	f.CatalogDisplay = &display
	f.Footer = &apportal.PageFooter{
		Brand: true, About: "Desde 1998.", Social: []apportal.PageSocial{{Network: portal.SocialYouTube, URL: "https://youtube.com/@loja"}},
		Contact: &apportal.PageContact{Email: "contato@loja.com.br", Phone: "92987654321", WhatsApp: true, Address: "Av. Brasil, 100"},
		Image: &apportal.PageFooterImage{
			Mode: portal.FooterBanner, Focal: &apportal.FocalPointView{X: 1, Y: 2}, Shade: ptInt(30), Title: "Orientação", Text: "Suporte.",
		},
		Highlight: &apportal.PageFooterHighlight{Title: "Sob encomenda", Text: "Até 14 dias.", Fineprint: "Sábados não contam."},
	}
	f.FooterImage = &footerPhoto
}

func TestStorePage_CarriesTheAppearance(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.uc.facts = func(f *apportal.PageFacts) {
		if f.Hero == nil {
			f.Hero = &apportal.PageHero{}
		}
		spAppearance(f)
	}
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	body := rec.Body.String()
	for _, want := range []string{
		`"theme":{"preset":"garagem"`,
		`"header":{"brand":"name","links":[{"label":"Kits","target":"kits"}],"cart":"icon","cartLabel":"Sacola"}`,
		`"strip":{"items":[{"text":"Atendimento por vídeo","icon":"video","kind":"info"},{"text":"Agende","kind":"button","url":"https://agenda.loja.com.br"}]}`,
		`"catalogDisplay":{"priority":"cash","showCash":false`,
		`"contact":{"email":"contato@loja.com.br","phone":"92987654321","whatsappUrl":"https://wa.me/5592999990000?text=Ol%C3%A1","address":"Av. Brasil, 100"}`,
		`"image":{"url":"/api/v1/store/photos/` + shared.PhotoID(ctID(320)).String() + `","mode":"banner","focalPoint":{"x":1,"y":2},"shade":30,"title":"Orientação","text":"Suporte."}`,
		`"highlight":{"title":"Sob encomenda","text":"Até 14 dias.","fineprint":"Sábados não contam."}`,
		`"label":"Ver kits","shade":50,"panel":true`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("no %s in %s", want, body)
		}
	}
}

func TestStorePage_UnpublishedCarriesOnlyTheThemeAndTheHeader(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.uc.unpublished = true
	s.uc.facts = func(f *apportal.PageFacts) {
		theme := ptGaragem()
		f.Theme = &theme
		f.Header = &apportal.PageHeader{Brand: portal.HeaderLogoName, CartLabel: "Carrinho"}
	}
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"theme":{`) || !strings.Contains(body, `"header":{"brand":"logo_name","links":[],"cartLabel":"Carrinho"}`) {
		t.Errorf("%d %s", rec.Code, body)
	}
	// "footer" is also a colour role, so the footer is looked for as an object.
	for _, key := range []string{`"strip"`, `"catalogDisplay"`, `"footer":{`, `"hero"`} {
		if strings.Contains(body, key) {
			t.Errorf("an unpublished page carries %s: %s", key, body)
		}
	}
}

// The appearance adds nothing internal to the store page: no PIX key, no
// version, no staff setting, no supplier, cost or margin (root rule 7).
func TestStorePage_AppearanceIsClientSafe(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.uc.facts = func(f *apportal.PageFacts) {
		if f.Hero == nil {
			f.Hero = &apportal.PageHero{}
		}
		spAppearance(f)
	}
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/page"})
	body := strings.ToLower(rec.Body.String())
	for _, banned := range []string{"pix", "receiver", "version", "whatsappphone", "supplier", "cost", "margin", "at_risk", "footerkey", "footer_key", "t/"} {
		if strings.Contains(body, banned) {
			t.Errorf("the public page holds %q: %s", banned, rec.Body.String())
		}
	}
}
