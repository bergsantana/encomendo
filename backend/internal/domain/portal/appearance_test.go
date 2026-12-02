package portal

import (
	"reflect"
	"strings"
	"testing"
)

func intPtr(n int) *int { return &n }

func TestNormalizeHeader(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		in     Header
		field  string
		msg    string // empty: valid
		expect *Header
	}{
		{name: "defaults fill brand and cart words", in: Header{Links: []HeaderLink{{" Kits ", TargetKits}}},
			expect: &Header{Brand: HeaderLogoName, Links: []HeaderLink{{"Kits", TargetKits}}, CartLabel: "Carrinho"}},
		{name: "three links and a cart", in: Header{Brand: HeaderLogo, Cart: CartIconText, CartLabel: " Sacola ", Links: []HeaderLink{
			{"Kits", TargetKits}, {"Monte", TargetBuild}, {"Contato", TargetFooter},
		}}, expect: &Header{Brand: HeaderLogo, Cart: CartIconText, CartLabel: "Sacola", Links: []HeaderLink{
			{"Kits", TargetKits}, {"Monte", TargetBuild}, {"Contato", TargetFooter},
		}}},
		{name: "four links", in: Header{Links: make([]HeaderLink, 4)}, field: "header.links", msg: "Use até 3 links."},
		{name: "a blank label", in: Header{Links: []HeaderLink{{"  ", TargetKits}}}, field: "header.links[0].label", msg: "Informe o texto do link."},
		{name: "a label of 25", in: Header{Links: []HeaderLink{{strings.Repeat("a", 25), TargetKits}}}, field: "header.links[0].label", msg: "Use um texto de até 24 caracteres."},
		{name: "a label on two lines", in: Header{Links: []HeaderLink{{"a\nb", TargetKits}}}, field: "header.links[0].label", msg: msgSingleLine},
		{name: "fit is no section", in: Header{Links: []HeaderLink{{"Moto", "fit"}}}, field: "header.links[0].target", msg: "Escolha um destino da lista."},
		{name: "an anchor typed by hand", in: Header{Links: []HeaderLink{{"x", "#sobre"}}}, field: "header.links[0].target", msg: "Escolha um destino da lista."},
		{name: "unknown brand", in: Header{Brand: "banner"}, field: "header.brand", msg: "Escolha o que mostrar no cabeçalho."},
		{name: "unknown cart", in: Header{Cart: "badge"}, field: "header.cart", msg: "Escolha como mostrar o carrinho."},
		{name: "cart words of 21", in: Header{CartLabel: strings.Repeat("a", 21)}, field: "header.cartLabel", msg: "Use um texto de até 20 caracteres."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeHeader(tt.in)
			if tt.msg != "" {
				wantField(t, err, tt.field, tt.msg)
				return
			}
			if err != nil || !reflect.DeepEqual(got, *tt.expect) {
				t.Errorf("NormalizeHeader = %+v, %v; want %+v", got, err, *tt.expect)
			}
			if !storedHeaderIsNormal(got) {
				t.Error("a normalized header is not in normal form")
			}
		})
	}
}

func TestStoredHeaderIsNormal(t *testing.T) {
	t.Parallel()
	ok := Header{Brand: HeaderName, CartLabel: "Carrinho", Links: []HeaderLink{{"Kits", TargetKits}}}
	for name, h := range map[string]Header{
		"no cart words":    {Brand: HeaderName},
		"untrimmed link":   {Brand: HeaderName, CartLabel: "Carrinho", Links: []HeaderLink{{" Kits", TargetKits}}},
		"bad target":       {Brand: HeaderName, CartLabel: "Carrinho", Links: []HeaderLink{{"Kits", "x"}}},
		"untrimmed words":  {Brand: HeaderName, CartLabel: "Carrinho "},
		"another cart set": {Brand: HeaderName, CartLabel: "Carrinho", Cart: "x"},
	} {
		if storedHeaderIsNormal(h) {
			t.Errorf("%s: reads as normal", name)
		}
	}
	if !storedHeaderIsNormal(ok) || !storedHeaderIsNormal(Header{}) {
		t.Error("a normal header or the zero header reads as not normal")
	}
}

func TestNormalizeStrip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		items []StripItem
		field string
		msg   string // empty: valid
	}{
		{name: "four mixed items", items: []StripItem{
			{Text: "Atendimento por vídeo", Icon: StripVideo, Kind: StripInfo},
			{Text: "Agende", Icon: StripCalendar, Kind: StripLink, URL: "https://agenda.loja.com.br"},
			{Text: "Acompanhe", Kind: StripButton, Target: TargetTracking},
			{Text: "Fale conosco", Icon: StripWhatsApp, Kind: StripLink, Target: TargetFooter},
		}},
		{name: "five items", items: make([]StripItem, 5), field: "strip.items", msg: "Use até 4 itens."},
		{name: "no text", items: []StripItem{{Kind: StripInfo}}, field: "strip.items[0].text", msg: "Informe o texto do item."},
		{name: "text of 41", items: []StripItem{{Text: strings.Repeat("a", 41), Kind: StripInfo}}, field: "strip.items[0].text", msg: "Use um texto de até 40 caracteres."},
		{name: "unknown icon", items: []StripItem{{Text: "a", Icon: "rocket", Kind: StripInfo}}, field: "strip.items[0].icon", msg: "Escolha um ícone da lista."},
		{name: "no kind", items: []StripItem{{Text: "a"}}, field: "strip.items[0].kind", msg: "Escolha o tipo do item."},
		{name: "info with a target", items: []StripItem{{Text: "a", Kind: StripInfo, Target: TargetKits}}, field: "strip.items[0].target", msg: "Um item só de texto não leva a nenhum lugar."},
		{name: "info with a url", items: []StripItem{{Text: "a", Kind: StripInfo, URL: "https://a.com"}}, field: "strip.items[0].target", msg: "Um item só de texto não leva a nenhum lugar."},
		{name: "a link to nowhere", items: []StripItem{{Text: "a", Kind: StripLink}}, field: "strip.items[0].target", msg: "Escolha para onde o item leva."},
		{name: "a button with both", items: []StripItem{{Text: "a", Kind: StripButton, Target: TargetKits, URL: "https://a.com"}}, field: "strip.items[0].url", msg: "Escolha uma seção ou um endereço, não os dois."},
		{name: "an http link", items: []StripItem{{Text: "a", Kind: StripLink, URL: "http://a.com"}}, field: "strip.items[0].url", msg: "Use um endereço que comece com https://."},
		{name: "an unknown target", items: []StripItem{{Text: "a", Kind: StripLink, Target: "fit"}}, field: "strip.items[0].target", msg: "Escolha um destino da lista."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeStrip(Strip{Visible: true, Items: tt.items})
			if tt.msg != "" {
				wantField(t, err, tt.field, tt.msg)
				return
			}
			if err != nil || len(got.Items) != len(tt.items) || !storedStripIsNormal(got) {
				t.Errorf("NormalizeStrip = %+v, %v", got, err)
			}
		})
	}
}

func TestNormalizeStrip_TrimsAndCopies(t *testing.T) {
	t.Parallel()
	in := Strip{Items: []StripItem{{Text: "  Entrega ", Kind: StripLink, URL: " https://a.com.br "}}}
	got, err := NormalizeStrip(in)
	want := Strip{Items: []StripItem{{Text: "Entrega", Kind: StripLink, URL: "https://a.com.br"}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeStrip = %+v, %v; want %+v", got, err, want)
	}
	in.Items[0].Text = "x"
	if got.Items[0].Text != "Entrega" {
		t.Error("the result shares its items with the input")
	}
	if storedStripIsNormal(in) || !storedStripIsNormal(Strip{}) {
		t.Error("an untrimmed strip reads as normal, or no strip does not")
	}
}

func TestStripIcon_Valid(t *testing.T) {
	t.Parallel()
	for _, i := range []StripIcon{StripVideo, StripHeadset, StripUsers, StripCalendar, StripTruck, StripShield,
		StripTool, StripClock, StripStar, StripWhatsApp, StripPackage, StripHeart} {
		if !i.Valid() {
			t.Errorf("%s is not valid", i)
		}
	}
	if StripIcon("").Valid() {
		t.Error("no icon is a valid icon")
	}
}

func TestCatalogDisplay(t *testing.T) {
	t.Parallel()
	if d := DefaultCatalogDisplay(); d.Priority != PriorityCash || !d.ShowCash || !d.ShowInstallments || !d.ShowInstallmentTotal || d.IsZero() {
		t.Errorf("defaults = %+v", d)
	}
	if !(CatalogDisplay{}).IsZero() {
		t.Error("the zero display is set")
	}
	if err := (CatalogDisplay{Priority: PriorityInstallments}).Validate(); err != nil {
		t.Errorf("installments first, everything hidden: %v", err)
	}
	wantField(t, CatalogDisplay{Priority: "pix", ShowCash: true}.Validate(), "catalogDisplay.priority", "Escolha um destaque da lista.")
}

func validFooter() Footer {
	return Footer{
		Visible: true, ShowBrand: true, ShowAbout: true, ShowContact: true, ShowSocial: true, ShowImage: true,
		About: "Oficina desde 1998.\nAtendemos em todo o Brasil.", Email: "contato@loja.com.br", Phone: "11987654321",
		Social: []SocialLink{
			{SocialInstagram, "https://instagram.com/loja"}, {SocialYouTube, "https://youtube.com/@loja"},
			{SocialSite, "https://loja.com.br"},
		},
		ImageMode: FooterBackground, ImageFocal: &FocalPoint{30, 70}, ImageShade: intPtr(60),
		BannerTitle: "Você recebe orientação.", BannerText: "Videoaulas e suporte.\nGrupo de apoio.",
		ShowHighlight: true, HighlightTitle: "Preparado sob encomenda", HighlightText: "Até 14 dias úteis.", HighlightNote: "Sábados não contam.",
	}
}

func TestNormalizeFooter(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		change func(*Footer)
		field  string
		msg    string
	}{
		{name: "about of 301", change: func(f *Footer) { f.About = strings.Repeat("a", 301) }, field: "footer.about", msg: "Use um texto de até 300 caracteres."},
		{name: "about with a tab", change: func(f *Footer) { f.About = "a\tb" }, field: "footer.about", msg: msgTextControl},
		{name: "email without @", change: func(f *Footer) { f.Email = "loja.com.br" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with two @", change: func(f *Footer) { f.Email = "a@b@c.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email without a dot", change: func(f *Footer) { f.Email = "a@localhost" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with a space", change: func(f *Footer) { f.Email = "a b@c.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with a mailto parameter", change: func(f *Footer) { f.Email = "x?bcc=y@evil.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with an ampersand", change: func(f *Footer) { f.Email = "a&b@c.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with an escape", change: func(f *Footer) { f.Email = "a%3Fb@c.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with a hash", change: func(f *Footer) { f.Email = "a#b@c.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email with a comma", change: func(f *Footer) { f.Email = "a,b@c.com" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "email of 121", change: func(f *Footer) { f.Email = strings.Repeat("a", 113) + "@loja.br" }, field: "footer.email", msg: "Confira o e-mail."},
		{name: "phone of 9 digits", change: func(f *Footer) { f.Phone = "987654321" }, field: "footer.phone", msg: "Informe o telefone com DDD, com 10 ou 11 dígitos."},
		{name: "phone of 12 digits", change: func(f *Footer) { f.Phone = "+55 11 8765-4321" }, field: "footer.phone", msg: "Informe o telefone com DDD, com 10 ou 11 dígitos."},
		{name: "phone with letters", change: func(f *Footer) { f.Phone = "11 9876 ABCD" }, field: "footer.phone", msg: "Informe o telefone com DDD, com 10 ou 11 dígitos."},
		{name: "seven networks", change: func(f *Footer) { f.Social = make([]SocialLink, 7) }, field: "footer.social", msg: "Use até 6 redes."},
		{name: "a network twice", change: func(f *Footer) { f.Social[1] = SocialLink{SocialInstagram, "https://instagram.com/b"} }, field: "footer.social[1].network", msg: "Cada rede aparece uma vez só."},
		{name: "unknown network", change: func(f *Footer) { f.Social[0].Network = "orkut" }, field: "footer.social[0].network", msg: "Escolha uma rede da lista."},
		{name: "a site as instagram", change: func(f *Footer) { f.Social[0].URL = "https://loja.com.br" }, field: "footer.social[0].url", msg: "Use um endereço do Instagram."},
		{name: "unknown mode", change: func(f *Footer) { f.ImageMode = "tile" }, field: "footer.imageMode", msg: "Escolha como usar a imagem."},
		{name: "focal out of range", change: func(f *Footer) { f.ImageFocal = &FocalPoint{101, 0} }, field: "footer.imageFocalPoint", msg: "Escolha um ponto da imagem do rodapé."},
		{name: "shade 29", change: func(f *Footer) { f.ImageShade = intPtr(29) }, field: "footer.imageShade", msg: "Escolha quanto escurecer a foto, de 30 a 80 %."},
		{name: "banner title of 81", change: func(f *Footer) { f.BannerTitle = strings.Repeat("a", 81) }, field: "footer.bannerTitle", msg: "Use um texto de até 80 caracteres."},
		{name: "banner title with a line break", change: func(f *Footer) { f.BannerTitle = "a\nb" }, field: "footer.bannerTitle", msg: msgSingleLine},
		{name: "banner text of 241", change: func(f *Footer) { f.BannerText = strings.Repeat("a", 241) }, field: "footer.bannerText", msg: "Use um texto de até 240 caracteres."},
		{name: "banner text with a tab", change: func(f *Footer) { f.BannerText = "a\tb" }, field: "footer.bannerText", msg: msgTextControl},
		{name: "highlight title of 41", change: func(f *Footer) { f.HighlightTitle = strings.Repeat("a", 41) }, field: "footer.highlightTitle", msg: "Use um texto de até 40 caracteres."},
		{name: "highlight title with a line break", change: func(f *Footer) { f.HighlightTitle = "a\nb" }, field: "footer.highlightTitle", msg: msgSingleLine},
		{name: "highlight text of 161", change: func(f *Footer) { f.HighlightText = strings.Repeat("a", 161) }, field: "footer.highlightText", msg: "Use um texto de até 160 caracteres."},
		{name: "highlight text with a line break", change: func(f *Footer) { f.HighlightText = "a\nb" }, field: "footer.highlightText", msg: msgSingleLine},
		{name: "highlight note of 201", change: func(f *Footer) { f.HighlightNote = strings.Repeat("a", 201) }, field: "footer.highlightNote", msg: "Use um texto de até 200 caracteres."},
		{name: "highlight note with a control", change: func(f *Footer) { f.HighlightNote = "a\u0007b" }, field: "footer.highlightNote", msg: msgSingleLine},
		{name: "shade 81", change: func(f *Footer) { f.ImageShade = intPtr(81) }, field: "footer.imageShade", msg: "Escolha quanto escurecer a foto, de 30 a 80 %."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := validFooter()
			f.Social = append([]SocialLink(nil), f.Social...)
			tt.change(&f)
			_, err := NormalizeFooter(f)
			wantField(t, err, tt.field, tt.msg)
		})
	}
}

func TestNormalizeFooter_CleansAndCopies(t *testing.T) {
	t.Parallel()
	in := Footer{
		Visible: true, ShowContact: true, About: "  Linha 1\r\nLinha 2 ", Email: " a@b.com ", Phone: "(11) 98765-4321",
		Social: []SocialLink{{SocialTikTok, " https://www.tiktok.com/@loja "}}, ImageShade: intPtr(30),
	}
	got, err := NormalizeFooter(in)
	want := Footer{
		Visible: true, ShowContact: true, About: "Linha 1\nLinha 2", Email: "a@b.com", Phone: "11987654321",
		Social: []SocialLink{{SocialTikTok, "https://www.tiktok.com/@loja"}}, ImageMode: FooterBanner, ImageShade: intPtr(30),
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeFooter = %+v, %v; want %+v", got, err, want)
	}
	*in.ImageShade = 80
	if *got.ImageShade != 30 {
		t.Error("the result shares its shade with the input")
	}
	if !storedFooterIsNormal(got) || storedFooterIsNormal(in) || !storedFooterIsNormal(Footer{}) {
		t.Error("stored normal form is wrong")
	}
	if valid := validFooter(); !storedFooterIsNormal(valid) {
		t.Error("a valid footer reads as not normal")
	}
}

func TestNormalizeFooter_BannerWordsAndHighlight(t *testing.T) {
	t.Parallel()
	in := Footer{
		Visible: true, ShowHighlight: true,
		BannerTitle: "  Orientação  ", BannerText: " Linha 1\r\nLinha 2 ",
		HighlightTitle: " Sob encomenda ", HighlightText: " Até 14 dias ", HighlightNote: " Sábados não contam ",
	}
	got, err := NormalizeFooter(in)
	if err != nil {
		t.Fatal(err)
	}
	if got.BannerTitle != "Orientação" || got.BannerText != "Linha 1\nLinha 2" || got.HighlightTitle != "Sob encomenda" ||
		got.HighlightText != "Até 14 dias" || got.HighlightNote != "Sábados não contam" || !got.ShowHighlight {
		t.Errorf("not cleaned: %+v", got)
	}
	// The limits are inclusive, counted in characters, not bytes.
	edge := Footer{
		BannerTitle: strings.Repeat("ã", 80), BannerText: strings.Repeat("ã", 240), HighlightTitle: strings.Repeat("ã", 40),
		HighlightText: strings.Repeat("ã", 160), HighlightNote: strings.Repeat("ã", 200),
	}
	if _, err := NormalizeFooter(edge); err != nil {
		t.Errorf("limits: %v", err)
	}
	for name, f := range map[string]Footer{
		"banner title": {BannerTitle: "a"}, "banner text": {BannerText: "a"}, "highlight switch": {ShowHighlight: true},
		"highlight title": {HighlightTitle: "a"}, "highlight text": {HighlightText: "a"}, "highlight note": {HighlightNote: "a"},
	} {
		if f.IsZero() {
			t.Errorf("%s: a footer with it reads as none", name)
		}
	}
	if !storedFooterIsNormal(got) {
		t.Error("a normal footer with words reads as not normal")
	}
	for name, f := range map[string]Footer{
		"banner title": {BannerTitle: " a", ImageMode: FooterBanner}, "banner text": {BannerText: "a\r\nb", ImageMode: FooterBanner},
		"highlight title": {HighlightTitle: "a ", ImageMode: FooterBanner}, "highlight text": {HighlightText: " a", ImageMode: FooterBanner},
		"highlight note": {HighlightNote: "a ", ImageMode: FooterBanner},
	} {
		if storedFooterIsNormal(f) {
			t.Errorf("%s: an untrimmed value reads as normal", name)
		}
	}
}

func TestNormalizeHero_LabelShadeAndTargets(t *testing.T) {
	t.Parallel()
	for _, cta := range []CTATarget{CTATracking, CTAAbout, CTAFooter} {
		if _, err := NormalizeHero(Hero{CTA: cta}); err != nil {
			t.Errorf("cta %s: %v", cta, err)
		}
	}
	got, err := NormalizeHero(Hero{Label: "  Quero o meu  ", Shade: intPtr(0), Panel: true})
	if err != nil || got.Label != "Quero o meu" || got.Shade == nil || *got.Shade != 0 || !got.Panel {
		t.Errorf("NormalizeHero = %+v, %v", got, err)
	}
	_, err = NormalizeHero(Hero{Label: strings.Repeat("a", 31), Shade: intPtr(81)})
	wantField(t, err, "hero.label", "Use um texto de até 30 caracteres.")
	wantField(t, err, "hero.shade", "Escolha quanto escurecer a foto, de 0 a 80 %.")
	_, err = NormalizeHero(Hero{Label: "a\nb", Shade: intPtr(-1)})
	wantField(t, err, "hero.label", msgSingleLine)
	if storedHeroIsNormal(Hero{Label: " a"}) {
		t.Error("an untrimmed label reads as normal")
	}
}

func TestStorefront_AppearanceSetters(t *testing.T) {
	t.Parallel()
	s := NewStorefront(tenantID)
	if err := s.SetTheme(Theme{Preset: ThemeGaragem, Colours: with(garagem(), "ground", "#0b0b0c")}); err != nil {
		t.Fatal(err)
	}
	if s.Theme().Colours.Ground != "#0B0B0C" {
		t.Errorf("theme not normalized: %+v", s.Theme())
	}
	if err := s.SetTheme(Theme{Preset: ThemeGaragem, Colours: with(garagem(), "text", "#000000")}); err == nil || s.Theme().Colours.Text != "#F5F5F5" {
		t.Errorf("a failing theme: %v, kept %+v", err, s.Theme())
	}
	mustSet(t, s.SetHeader(Header{Links: []HeaderLink{{"Kits", TargetKits}}}))
	mustSet(t, s.SetStrip(Strip{Visible: true, Items: []StripItem{{Text: "a", Kind: StripInfo}}}))
	mustSet(t, s.SetCatalogDisplay(CatalogDisplay{Priority: PriorityCash}))
	mustSet(t, s.SetFooter(validFooter()))
	if s.Header().CartLabel != "Carrinho" || len(s.Strip().Items) != 1 || s.CatalogDisplay().Priority != PriorityCash || !s.Footer().Visible {
		t.Fatal("a setting was not kept")
	}
	for name, err := range map[string]error{
		"header": s.SetHeader(Header{Brand: "x"}), "strip": s.SetStrip(Strip{Items: make([]StripItem, 5)}),
		"display": s.SetCatalogDisplay(CatalogDisplay{Priority: "x"}), "footer": s.SetFooter(Footer{Phone: "1"}),
	} {
		if err == nil {
			t.Errorf("%s: a bad value was accepted", name)
		}
	}
	if s.Header().Brand != HeaderLogoName || s.Strip().IsZero() || s.CatalogDisplay().IsZero() || s.Footer().IsZero() {
		t.Error("a refused value changed the setting")
	}
	mustSet(t, s.SetTheme(Theme{}))
	mustSet(t, s.SetHeader(Header{}))
	mustSet(t, s.SetStrip(Strip{}))
	mustSet(t, s.SetCatalogDisplay(CatalogDisplay{}))
	mustSet(t, s.SetFooter(Footer{}))
	if !s.Theme().IsZero() || !s.Header().IsZero() || !s.Strip().IsZero() || !s.CatalogDisplay().IsZero() || !s.Footer().IsZero() {
		t.Error("the zero values did not clear")
	}
}

func mustSet(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestStorefront_AppearanceGettersAreCopies(t *testing.T) {
	t.Parallel()
	r := validRecord()
	r.Header = Header{Brand: HeaderLogo, CartLabel: "Carrinho", Links: []HeaderLink{{"Kits", TargetKits}}}
	r.Strip = Strip{Visible: true, Items: []StripItem{{Text: "a", Kind: StripInfo}}}
	r.Footer = validFooter()
	s, err := RestoreStorefront(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Links[0].Label = "x"
	r.Footer.ImageFocal.X = 0
	h, st, f := s.Header(), s.Strip(), s.Footer()
	h.Links[0].Label, st.Items[0].Text, f.Social[0].URL, *f.ImageShade = "y", "y", "y", 80
	if s.Header().Links[0].Label != "Kits" || s.Strip().Items[0].Text != "a" || s.Footer().ImageFocal.X != 30 ||
		s.Footer().Social[0].URL != "https://instagram.com/loja" || *s.Footer().ImageShade != 60 {
		t.Error("the stored settings are shared with the record or a getter")
	}
}

func TestStorefront_FooterPhotoClearsItsFocalPoint(t *testing.T) {
	t.Parallel()
	s := NewStorefront(tenantID)
	first, second := PortalPhotoKey(tenantID, SlotFooter, photoID(1)), PortalPhotoKey(tenantID, SlotFooter, photoID(2))
	mustSet(t, s.SetPhoto(SlotFooter, first))
	mustSet(t, s.SetFooter(Footer{Visible: true, ShowImage: true, ImageFocal: &FocalPoint{10, 10}}))
	mustSet(t, s.SetPhoto(SlotFooter, first))
	if s.Footer().ImageFocal == nil {
		t.Error("the same photo again cleared the focal point")
	}
	mustSet(t, s.SetPhoto(SlotFooter, second))
	if key, ok := s.PhotoKey(SlotFooter); !ok || key != second || s.Footer().ImageFocal != nil {
		t.Errorf("a new photo: key %q, focal %+v", key, s.Footer().ImageFocal)
	}
	mustSet(t, s.SetFooter(Footer{Visible: true, ImageFocal: &FocalPoint{10, 10}}))
	s.RemovePhoto(SlotFooter)
	if _, ok := s.PhotoKey(SlotFooter); ok || s.Footer().ImageFocal != nil || !s.Footer().Visible {
		t.Error("removing the photo must clear the key and the focal point and keep the footer")
	}
	if err := s.SetPhoto(SlotFooter, PortalPhotoKey(tenantID, SlotCover, photoID(3))); err == nil {
		t.Error("a cover key was accepted as the footer photo")
	}
	if slot, err := ParsePhotoSlot("footer"); err != nil || slot != SlotFooter {
		t.Errorf("ParsePhotoSlot(footer) = %q, %v", slot, err)
	}
}

func TestRestoreStorefront_Appearance(t *testing.T) {
	t.Parallel()
	full := validRecord()
	full.Theme = Theme{Preset: ThemeGaragem, Colours: garagem()}
	full.Header = Header{Brand: HeaderLogo, CartLabel: "Carrinho"}
	full.Strip = Strip{Visible: true, Items: []StripItem{{Text: "a", Kind: StripInfo}}}
	full.CatalogDisplay = DefaultCatalogDisplay()
	full.Footer = validFooter()
	full.FooterKey = PortalPhotoKey(tenantID, SlotFooter, photoID(5))
	full.Hero = Hero{Label: "Ver", Shade: intPtr(40), Panel: true}
	s, err := RestoreStorefront(full)
	if err != nil {
		t.Fatalf("a full appearance: %v", err)
	}
	if s.Theme() != full.Theme || s.CatalogDisplay() != full.CatalogDisplay || !s.Hero().Panel {
		t.Error("a setting was lost")
	}
	bad := map[string]func(*StorefrontRecord){
		"lower-case colour":   func(r *StorefrontRecord) { r.Theme.Colours.Ground = "#0b0b0c" },
		"failing contrast":    func(r *StorefrontRecord) { r.Theme.Colours.Text = "#000000" },
		"header without word": func(r *StorefrontRecord) { r.Header.CartLabel = "" },
		"strip too long":      func(r *StorefrontRecord) { r.Strip.Items = make([]StripItem, 5) },
		"bad display":         func(r *StorefrontRecord) { r.CatalogDisplay.Priority = "pix" },
		"footer no mode":      func(r *StorefrontRecord) { r.Footer.ImageMode = "" },
		"footer bad phone":    func(r *StorefrontRecord) { r.Footer.Phone = "(11) 98765-4321" },
		"footer key of cover": func(r *StorefrontRecord) { r.FooterKey = r.CoverKey },
		"untrimmed label":     func(r *StorefrontRecord) { r.Hero.Label = "Ver " },
		"shade above 80":      func(r *StorefrontRecord) { r.Hero.Shade = intPtr(81) },
	}
	for name, change := range bad {
		r := full // every change below replaces a value, never writes into a shared one
		change(&r)
		if _, err := RestoreStorefront(r); err == nil {
			t.Errorf("%s: restored", name)
		}
	}
}
