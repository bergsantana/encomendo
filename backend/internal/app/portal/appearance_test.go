package portal_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func intPtr(n int) *int { return &n }

func garagem() portal.Theme {
	return portal.Theme{Preset: portal.ThemeGaragem, Colours: portal.ThemeColours{
		Ground: "#0B0B0C", Section: "#141416", Surface: "#1E1F22", Text: "#F5F5F5", Muted: "#B8BBC2",
		Accent: "#E53935", Button: "#D32F2F", ButtonText: "#FFFFFF", Link: "#FF8A80",
		Header: "#000000", HeaderText: "#FFFFFF", Footer: "#0B0B0C", FooterText: "#E6E6E6",
	}}
}

func fullHeader() portal.Header {
	return portal.Header{Brand: portal.HeaderLogo, Cart: portal.CartIcon, CartLabel: "Carrinho", Links: []portal.HeaderLink{
		{Label: "Kits", Target: portal.TargetKits}, {Label: "Sobre", Target: portal.TargetAbout}, {Label: "Contato", Target: portal.TargetFooter},
	}}
}

func fullStrip() portal.Strip {
	return portal.Strip{Visible: true, Items: []portal.StripItem{
		{Text: "Atendimento por vídeo", Icon: portal.StripVideo, Kind: portal.StripInfo},
		{Text: "Agende", Kind: portal.StripButton, URL: "https://agenda.loja.com.br"},
		{Text: "Acompanhe", Icon: portal.StripTruck, Kind: portal.StripLink, Target: portal.TargetTracking},
		{Text: "Monte o seu", Kind: portal.StripLink, Target: portal.TargetBuild},
	}}
}

func fullFooter() portal.Footer {
	return portal.Footer{
		Visible: true, ShowBrand: true, ShowAbout: true, ShowContact: true, ShowSocial: true, ShowImage: true,
		About: "Desde 1998.", Email: "contato@loja.com.br", Phone: "11987654321",
		Social:    []portal.SocialLink{{Network: portal.SocialInstagram, URL: "https://instagram.com/loja"}},
		ImageMode: portal.FooterBackground, ImageFocal: &portal.FocalPoint{X: 10, Y: 20}, ImageShade: intPtr(50),
		BannerTitle: "Orientação", BannerText: "Suporte.",
		ShowHighlight: true, HighlightTitle: "Sob encomenda", HighlightText: "Até 14 dias.", HighlightNote: "Sábados não contam.",
	}
}

func TestSaveLook_SetsKeepsAndClearsTheAppearance(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	theme, header, strip, footer := garagem(), fullHeader(), fullStrip(), fullFooter()
	v, err := h.svc.SaveLook(h.admin(t), appportal.LookInput{
		Colour: portal.Grafite, Theme: &theme, Header: &header, Strip: &strip, Footer: &footer, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if v.Version != 2 || v.Theme != theme || !reflect.DeepEqual(v.Header, header) || !reflect.DeepEqual(v.Strip, strip) || !reflect.DeepEqual(v.Footer, footer) {
		t.Fatalf("view = %+v", v)
	}
	if len(h.events.Names()) != 0 {
		t.Errorf("a look save published %v", h.events.Names())
	}

	kept, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Version: 2})
	if err != nil || kept.Theme != theme || !reflect.DeepEqual(kept.Footer, footer) || kept.Colour != portal.Azul {
		t.Fatalf("absent settings were not kept: %+v, %v", kept, err)
	}

	cleared, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{
		Colour: portal.Azul, Theme: &portal.Theme{}, Header: &portal.Header{}, Strip: &portal.Strip{}, Footer: &portal.Footer{}, Version: 3,
	})
	if err != nil || !cleared.Theme.IsZero() || !cleared.Header.IsZero() || !cleared.Strip.IsZero() || !cleared.Footer.IsZero() {
		t.Errorf("zero values did not clear: %+v, %v", cleared, err)
	}
	if rec, _ := h.repo.Stored(h.store1); !rec.Theme.IsZero() || !rec.Footer.IsZero() {
		t.Errorf("stored = %+v", rec)
	}
}

func TestSaveLook_EveryBadAppearanceFieldAtOnceAndNothingSaved(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	theme := garagem()
	theme.Colours.Text = "#000000"
	header := portal.Header{Links: []portal.HeaderLink{{Label: "", Target: portal.TargetKits}}}
	strip := portal.Strip{Visible: true, Items: []portal.StripItem{{Text: "a", Kind: portal.StripLink, URL: "http://a.com"}}}
	footer := portal.Footer{Visible: true, Phone: "123"}

	_, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{
		Colour: "rosa", Theme: &theme, Header: &header, Strip: &strip, Footer: &footer, Hero: &portal.Hero{Label: "a\nb"}, Version: 1,
	})

	got := fieldsOf(t, err)
	for _, want := range []string{"colour", "hero.label", "theme.colours.text", "header.links[0].label", "strip.items[0].url", "footer.phone"} {
		if !slices.Contains(got, want) {
			t.Errorf("no error on %s: %v", want, got)
		}
	}
	if v, err := h.svc.Storefront(h.owner(t)); err != nil || v.Version != 1 || !v.Theme.IsZero() || !v.Footer.IsZero() {
		t.Errorf("a refused save changed the settings: %+v, %v", v, err)
	}
}

func TestSaveLook_AppearanceNeedsPortalWrite(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	theme := garagem()
	for name, ctx := range map[string]context.Context{"a viewer": h.viewer(t), "a staff member": h.staff(t)} {
		if _, err := h.svc.SaveLook(ctx, appportal.LookInput{Colour: portal.Grafite, Theme: &theme, Version: 1}); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want ErrForbidden", name, err)
		}
	}
}

func TestSaveSections_CatalogDisplay(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	on := portal.Sections{Kits: true, Build: true, Tracking: true}
	display := portal.CatalogDisplay{Priority: portal.PriorityInstallments, ShowCash: true}

	v, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, CatalogDisplay: &display, Version: 1})
	if err != nil || v.CatalogDisplay != display {
		t.Fatalf("set: %+v, %v", v.CatalogDisplay, err)
	}
	if v, err = h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, Version: 2}); err != nil || v.CatalogDisplay != display {
		t.Fatalf("absent must keep: %+v, %v", v.CatalogDisplay, err)
	}
	if v, err = h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, CatalogDisplay: &portal.CatalogDisplay{}, Version: 3}); err != nil || !v.CatalogDisplay.IsZero() {
		t.Fatalf("zero must clear: %+v, %v", v.CatalogDisplay, err)
	}
	bad := portal.CatalogDisplay{Priority: "pix"}
	field := h.catalog.AddField(h.store1, "Moto", "CB 500")
	_, err = h.svc.SaveSections(h.owner(t), appportal.SectionsInput{
		Sections: portal.Sections{Tracking: true}, Filter: shared.AttributeID(h.ids.NewID()), CatalogDisplay: &bad, Version: 4,
	})
	if got := fieldsOf(t, err); !slices.Equal(got, []string{"sections", "filterAttributeId", "catalogDisplay.priority"}) {
		t.Errorf("fields = %v, want all three at once", got)
	}
	if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, Filter: field.ID, Version: 4}); err != nil {
		t.Errorf("a real filter: %v", err)
	}
	h.catalog.Fail(errBoom)
	if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, Filter: field.ID, Version: 5}); !errors.Is(err, errBoom) {
		t.Errorf("a catalog that fails: %v", err)
	}
}

// appearancePage saves every appearance setting and an information block,
// and publishes store1 on the sport style.
func (h *harness) appearancePage(t *testing.T, hero portal.Hero) int {
	t.Helper()
	version := h.styledPage(t, hero)
	theme, header, strip, footer := garagem(), fullHeader(), fullStrip(), fullFooter()
	display := portal.CatalogDisplay{Priority: portal.PriorityCash}
	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Theme: &theme, Header: &header, Strip: &strip, Footer: &footer, Version: version})
	if err != nil {
		t.Fatal(err)
	}
	v, err = h.svc.SaveInfo(h.owner(t), appportal.InfoInput{Info: portal.Info{PickupAddress: "Av. Brasil, 100"}, Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	v, err = h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: portal.Sections{Kits: true, Build: true, Tracking: true}, CatalogDisplay: &display, Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	return v.Version
}

func TestPage_CarriesTheAppearanceOfAPublishedPage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.appearancePage(t, portal.Hero{CTA: portal.CTAFooter, Label: "Fale com a gente", Shade: intPtr(0), Panel: true})
	key := h.upload(t, portal.SlotFooter, jpegBytes)
	if _, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotFooter, Key: &key, Version: version}); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil {
		t.Fatal(err)
	}
	if p.Theme == nil || *p.Theme != garagem() || p.CatalogDisplay == nil || p.CatalogDisplay.Priority != portal.PriorityCash {
		t.Errorf("theme %+v, display %+v", p.Theme, p.CatalogDisplay)
	}
	wantHeader := &appportal.PageHeader{Brand: portal.HeaderLogo, Cart: portal.CartIcon, CartLabel: "Carrinho", Links: []appportal.PageLink{
		{Label: "Kits", Target: portal.TargetKits}, {Label: "Sobre", Target: portal.TargetAbout}, {Label: "Contato", Target: portal.TargetFooter},
	}}
	if !reflect.DeepEqual(p.Header, wantHeader) {
		t.Errorf("header = %+v", p.Header)
	}
	if p.Strip == nil || len(p.Strip.Items) != 4 || p.Strip.Items[2].Kind != portal.StripLink {
		t.Errorf("strip = %+v", p.Strip)
	}
	wantFooter := &appportal.PageFooter{
		Brand: true, About: "Desde 1998.",
		Contact: &appportal.PageContact{Email: "contato@loja.com.br", Phone: "11987654321", WhatsApp: true, Address: "Av. Brasil, 100"},
		Social:  []appportal.PageSocial{{Network: portal.SocialInstagram, URL: "https://instagram.com/loja"}},
		// The new photo cleared the focal point the footer had. The words
		// over the photo are for the banner mode only.
		Image:     &appportal.PageFooterImage{Mode: portal.FooterBackground, Shade: intPtr(50)},
		Highlight: &appportal.PageFooterHighlight{Title: "Sob encomenda", Text: "Até 14 dias.", Fineprint: "Sábados não contam."},
	}
	if !reflect.DeepEqual(p.Footer, wantFooter) || p.FooterImage == nil {
		t.Errorf("footer = %+v, image %v; want %+v", p.Footer, p.FooterImage, wantFooter)
	}
	if p.Hero == nil || p.Hero.CTA != portal.CTAFooter || p.Hero.Label != "Fale com a gente" || p.Hero.Shade == nil || *p.Hero.Shade != 0 || !p.Hero.Panel {
		t.Errorf("hero = %+v", p.Hero)
	}
	if got, err := h.svc.Photo(h.storePage(h.store1), *p.FooterImage); err != nil || got != key {
		t.Errorf("Photo(footer) = %q, %v; want %q", got, err, key)
	}
}

func TestPage_AnUnpublishedPageShowsTheThemeAndTheHeaderWithoutLinks(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.appearancePage(t, portal.Hero{})
	if _, err := h.svc.Unpublish(h.owner(t), version); err != nil {
		t.Fatal(err)
	}

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.Theme == nil || p.Header == nil || len(p.Header.Links) != 0 || p.Header.Cart != portal.CartIcon {
		t.Fatalf("page = theme %+v, header %+v, %v", p.Theme, p.Header, err)
	}
	if p.Strip != nil || p.CatalogDisplay != nil || p.Footer != nil || p.FooterImage != nil {
		t.Errorf("an unpublished page carries strip %+v, display %+v, footer %+v", p.Strip, p.CatalogDisplay, p.Footer)
	}
}

func TestPage_NoAppearanceIsTodaysPage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.styledPage(t, portal.Hero{})

	p, err := h.svc.Page(h.storePage(h.store1))

	if err != nil || p.Theme != nil || p.Header != nil || p.Strip != nil || p.CatalogDisplay != nil || p.Footer != nil || p.FooterImage != nil {
		t.Errorf("page = %+v, %v; want no appearance setting", p, err)
	}
}

func TestPage_TheFooterShowsOnlyThePartsThatAreOnAndFilled(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		footer   portal.Footer
		noPhone  bool
		want     *appportal.PageFooter
		wantNone bool
	}{
		{name: "hidden", footer: portal.Footer{ShowBrand: true, ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "on with every part off", footer: portal.Footer{Visible: true, About: "x", ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "about switched on but empty", footer: portal.Footer{Visible: true, ShowAbout: true, ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "contact with only the store's WhatsApp", footer: portal.Footer{Visible: true, ShowContact: true, ImageMode: portal.FooterBanner},
			want: &appportal.PageFooter{Contact: &appportal.PageContact{WhatsApp: true}}},
		{name: "contact with no channel at all", noPhone: true, footer: portal.Footer{Visible: true, ShowContact: true, ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "an image switched on with no photo", footer: portal.Footer{Visible: true, ShowImage: true, ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "highlight switched on but empty", footer: portal.Footer{Visible: true, ShowHighlight: true, HighlightNote: "só a nota", ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "highlight filled but switched off", footer: portal.Footer{Visible: true, HighlightTitle: "x", HighlightText: "y", ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "highlight with only a text", footer: portal.Footer{Visible: true, ShowHighlight: true, HighlightText: "Até 14 dias", ImageMode: portal.FooterBanner},
			want: &appportal.PageFooter{Highlight: &appportal.PageFooterHighlight{Text: "Até 14 dias"}}},
		{name: "highlight needs no photo", footer: portal.Footer{Visible: true, ShowHighlight: true, ShowImage: true, HighlightTitle: "T", HighlightNote: "N", ImageMode: portal.FooterBanner},
			want: &appportal.PageFooter{Highlight: &appportal.PageFooterHighlight{Title: "T", Fineprint: "N"}}},
		{name: "highlight of a hidden footer", footer: portal.Footer{ShowHighlight: true, HighlightTitle: "T", ImageMode: portal.FooterBanner}, wantNone: true},
		{name: "social switched off", footer: portal.Footer{Visible: true, ShowBrand: true, ImageMode: portal.FooterBanner,
			Social: []portal.SocialLink{{Network: portal.SocialSite, URL: "https://a.com.br"}}}, want: &appportal.PageFooter{Brand: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			if tt.noPhone {
				h.tenancy.AddStore(h.store1, appportal.StoreFacts{Slug: "bancos-do-ze", Name: "Bancos do Zé"})
			}
			version := h.styledPage(t, portal.Hero{})
			if _, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Footer: &tt.footer, Version: version}); err != nil {
				t.Fatal(err)
			}
			p, err := h.svc.Page(h.storePage(h.store1))
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantNone {
				if p.Footer != nil {
					t.Errorf("footer = %+v, want none", p.Footer)
				}
				return
			}
			if !reflect.DeepEqual(p.Footer, tt.want) {
				t.Errorf("footer = %+v, want %+v", p.Footer, tt.want)
			}
		})
	}
}

func TestPage_TheBannerWordsAreForTheBannerPhoto(t *testing.T) {
	t.Parallel()
	words := portal.Footer{
		Visible: true, ShowImage: true, BannerTitle: "Orientação", BannerText: "Suporte.\nGrupo.",
		ImageShade: intPtr(30),
	}
	tests := []struct {
		name      string
		mode      portal.FooterImageMode
		showImage bool
		want      *appportal.PageFooterImage
	}{
		{name: "banner", mode: portal.FooterBanner, showImage: true,
			want: &appportal.PageFooterImage{Mode: portal.FooterBanner, Shade: intPtr(30), Title: "Orientação", Text: "Suporte.\nGrupo."}},
		{name: "background", mode: portal.FooterBackground, showImage: true,
			want: &appportal.PageFooterImage{Mode: portal.FooterBackground, Shade: intPtr(30)}},
		{name: "image switched off", mode: portal.FooterBanner, showImage: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			version := h.styledPage(t, portal.Hero{})
			key := h.upload(t, portal.SlotFooter, jpegBytes)
			v, err := h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotFooter, Key: &key, Version: version})
			if err != nil {
				t.Fatal(err)
			}
			footer := words
			footer.ImageMode, footer.ShowImage = tt.mode, tt.showImage
			footer.ShowBrand = true // keeps the footer from vanishing when the image is off
			if _, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Footer: &footer, Version: v.Version}); err != nil {
				t.Fatal(err)
			}
			p, err := h.svc.Page(h.storePage(h.store1))
			if err != nil || p.Footer == nil {
				t.Fatalf("page footer = %+v, %v", p.Footer, err)
			}
			if !reflect.DeepEqual(p.Footer.Image, tt.want) {
				t.Errorf("image = %+v, want %+v", p.Footer.Image, tt.want)
			}
		})
	}
}

func TestPage_LinksToSectionsThePageDoesNotShowAreLeftOut(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		sections    portal.Sections
		info        portal.Info
		footer      *portal.Footer // nil: fullFooter
		cta         portal.CTATarget
		wantCTA     portal.CTATarget
		wantLinks   []portal.SectionTarget
		wantInfoAt2 bool // the tracking strip item became plain text
	}{
		{name: "everything on", sections: portal.Sections{Kits: true, Build: true, Tracking: true}, info: portal.Info{Hours: "8h"},
			cta: portal.CTATracking, wantCTA: portal.CTATracking, wantLinks: []portal.SectionTarget{portal.TargetKits, portal.TargetAbout, portal.TargetFooter}},
		{name: "tracking off", sections: portal.Sections{Kits: true, Build: true}, info: portal.Info{Hours: "8h"},
			cta: portal.CTATracking, wantCTA: "", wantLinks: []portal.SectionTarget{portal.TargetKits, portal.TargetAbout, portal.TargetFooter}, wantInfoAt2: true},
		{name: "nothing about the store", sections: portal.Sections{Kits: true, Build: true, Tracking: true}, info: portal.Info{Description: "  "},
			cta: portal.CTAAbout, wantCTA: "", wantLinks: []portal.SectionTarget{portal.TargetKits, portal.TargetFooter}},
		{name: "about from an extra field", sections: portal.Sections{Kits: true, Build: true, Tracking: true},
			info: portal.Info{Extra: []portal.InfoField{{Title: "Frete", Text: "Grátis"}}}, cta: portal.CTAAbout, wantCTA: portal.CTAAbout,
			wantLinks: []portal.SectionTarget{portal.TargetKits, portal.TargetAbout, portal.TargetFooter}},
		{name: "a hidden footer", sections: portal.Sections{Build: true, Tracking: true}, info: portal.Info{Hours: "8h"}, footer: &portal.Footer{ShowBrand: true},
			cta: portal.CTAFooter, wantCTA: "", wantLinks: []portal.SectionTarget{portal.TargetAbout}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			version := h.appearancePage(t, portal.Hero{CTA: tt.cta})
			footer := fullFooter()
			if tt.footer != nil {
				footer = *tt.footer
			}
			v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Footer: &footer, Version: version})
			if err == nil {
				v, err = h.svc.SaveInfo(h.owner(t), appportal.InfoInput{Info: tt.info, Version: v.Version})
			}
			if err == nil {
				_, err = h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: tt.sections, Version: v.Version})
			}
			if err != nil {
				t.Fatal(err)
			}

			p, err := h.svc.Page(h.storePage(h.store1))

			if err != nil || p.Hero == nil || p.Hero.CTA != tt.wantCTA {
				t.Fatalf("hero = %+v, %v; want cta %q", p.Hero, err, tt.wantCTA)
			}
			var links []portal.SectionTarget
			for _, l := range p.Header.Links {
				links = append(links, l.Target)
			}
			if !slices.Equal(links, tt.wantLinks) {
				t.Errorf("links = %v, want %v", links, tt.wantLinks)
			}
			if item := p.Strip.Items[2]; (item.Kind == portal.StripInfo) != tt.wantInfoAt2 || (tt.wantInfoAt2 && (item.Target != "" || item.Icon != portal.StripTruck)) {
				t.Errorf("strip item = %+v, plain text %v", item, tt.wantInfoAt2)
			}
			if p.Strip.Items[1].URL == "" || p.Strip.Items[1].Kind != portal.StripButton {
				t.Errorf("an external link must always stay: %+v", p.Strip.Items[1])
			}
		})
	}
}

func TestPage_DroppingLinksDoesNotChangeTheCachedPage(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	version := h.appearancePage(t, portal.Hero{CTA: portal.CTATracking})
	if _, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: portal.Sections{Build: true}, Version: version}); err != nil {
		t.Fatal(err)
	}
	ctx := h.storePage(h.store1)
	first, _ := h.svc.Page(ctx)
	second, err := h.svc.Page(ctx)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("two reads differ: %+v / %+v (%v)", first, second, err)
	}
	var cached appportal.PageFacts
	if _, err := h.cache.Get(context.Background(), pageKey(t, h.store1), &cached); err != nil {
		t.Fatal(err)
	}
	if len(cached.Header.Links) != 3 || cached.Strip.Items[2].Kind != portal.StripLink || cached.Hero.CTA != portal.CTATracking {
		t.Errorf("the cached page lost its links: %+v %+v", cached.Header, cached.Strip)
	}
	if len(second.Header.Links) != 2 || second.Strip.Items[2].Kind != portal.StripInfo {
		t.Errorf("the page kept a link to an off section: %+v %+v", second.Header, second.Strip)
	}
}

func TestStorefront_TheBuilderSeesTheFooterPhoto(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	footer := fullFooter()
	v, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Grafite, Footer: &footer, Version: 1})
	if err != nil {
		t.Fatal(err)
	}
	key := h.upload(t, portal.SlotFooter, jpegBytes)
	v, err = h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotFooter, Key: &key, Version: v.Version})
	if err != nil || v.FooterImage == nil || v.FooterImage.URL != "https://photos.test/"+key || v.Footer.ImageFocal != nil {
		t.Fatalf("view = image %+v, footer %+v, %v; want the photo signed and the focal point cleared", v.FooterImage, v.Footer, err)
	}
	v, err = h.svc.SetPhoto(h.owner(t), appportal.PhotoInput{Slot: portal.SlotFooter, Version: v.Version})
	if err != nil || v.FooterImage != nil || !v.Footer.Visible {
		t.Errorf("removed: image %+v, footer %+v, %v", v.FooterImage, v.Footer, err)
	}
	// A footer photo no longer on the page is no store photo.
	if _, err := h.svc.Photo(h.storePage(h.store1), shared.PhotoID(h.ids.NewID())); !errors.Is(err, catalog.ErrPhotoNotFound) {
		t.Errorf("Photo = %v", err)
	}
}
