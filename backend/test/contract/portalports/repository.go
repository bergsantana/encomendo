// Package portalports holds the contract suites of app/portal's driven
// ports (docs/plans/m7-code-design.md sections 3.3 and 4.1): the
// Repository and the PhotoStore. The fakes in app/portal/fake run them in
// make test; Postgres and the S3 store run them in make test-integration. A
// fake that fails its contract is a bug.
package portalports

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite with a staff user of it.
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

func (s Store) staff() appshared.Scope { return appshared.Scope{TenantID: s.Tenant, UserID: s.User} }
func (s Store) page() appshared.Scope  { return appshared.Scope{TenantID: s.Tenant, Store: true} }

// RepositoryHarness is the portal repository with what its suite needs.
// The four seeded templates (0020) must be readable through it.
type RepositoryHarness struct {
	Repo appportal.Repository
	Tx   appshared.TxManager
	// NewID returns a fresh id.
	NewID func() shared.ID
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// NewField returns an item field of the store, for the page's filter
	// (Postgres has a foreign key to attributes).
	NewField func(t *testing.T, tenant shared.TenantID) shared.AttributeID
	// NewClient returns a client account with an order in each of tenants.
	NewClient func(t *testing.T, tenants ...shared.TenantID) shared.ClientAccountID
}

// RunRepositoryContract checks appportal.Repository: the defaults of a
// store that never saved, the first save at version 2, optimistic saves,
// every setting read back whole (the template as the store's niche),
// isolation between stores and from the store page's writes, the global
// templates, and the logos a client may see.
func RunRepositoryContract(t *testing.T, newHarness func(t *testing.T) RepositoryHarness) {
	t.Helper()
	cases := []struct {
		name string
		run  func(*testing.T, RepositoryHarness)
	}{
		{"a store that never saved reads the defaults", repoDefaults},
		{"the first save stores version 2; a second first save conflicts", repoFirstSave},
		{"a stale version conflicts", repoStale},
		{"every setting reads back whole, and clears", repoRoundTrip},
		{"a style and a full hero read back whole", repoStyleAndHero},
		{"a retired style survives a save and reads as Padrão", repoRetiredStyle},
		{"clearing the style and the hero stores none", repoClearStyleAndHero},
		{"a template change resets a style that does not fit and keeps the hero", repoTemplateChangeResetsStyle},
		{"a new cover photo clears the focal point", repoCoverChangeClearsFocal},
		{"each appearance setting reads back on its own", repoAppearanceParts},
		{"a new footer photo clears its focal point", repoFooterChangeClearsFocal},
		{"a stale version conflicts with the style and hero changed", repoStaleStyleAndHero},
		{"another store neither reads nor writes the row", repoIsolation},
		{"the store page reads the row and writes none", repoStorePage},
		{"the templates: one by key, all Genérico first then by name", repoTemplates},
		{"logos: the scope's own store, or a client's stores", repoLogos},
		{"needs a transaction", repoNeedsTx},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { c.run(t, newHarness(t)) })
	}
}

func (h RepositoryHarness) try(s appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), s), fn)
}

func (h RepositoryHarness) get(t *testing.T, s appshared.Scope, tenant shared.TenantID) *portal.Storefront {
	t.Helper()
	var sf *portal.Storefront
	if err := h.try(s, func(ctx context.Context) error {
		var err error
		sf, err = h.Repo.Get(ctx, tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return sf
}

func (h RepositoryHarness) save(s appshared.Scope, sf *portal.Storefront) (int, error) {
	var v int
	err := h.try(s, func(ctx context.Context) error {
		var err error
		v, err = h.Repo.Save(ctx, sf)
		return err
	})
	return v, err
}

func (h RepositoryHarness) mustSave(t *testing.T, s Store, sf *portal.Storefront) int {
	t.Helper()
	v, err := h.save(s.staff(), sf)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// recordOf is everything a Storefront holds, for comparing.
func recordOf(s *portal.Storefront) portal.StorefrontRecord {
	r := portal.StorefrontRecord{
		Tenant: s.Tenant(), Template: s.Template(), Colour: s.Colour(), Sections: s.Sections(),
		Info: s.Info(), Pix: s.Pix(), Version: s.Version(),
		// The stored key, not the effective one: a retired style must survive.
		Presentation: s.StoredPresentation(), Hero: s.Hero(),
		Theme: s.Theme(), Header: s.Header(), Strip: s.Strip(), CatalogDisplay: s.CatalogDisplay(), Footer: s.Footer(),
	}
	r.LogoKey, _ = s.PhotoKey(portal.SlotLogo)
	r.CoverKey, _ = s.PhotoKey(portal.SlotCover)
	r.FooterKey, _ = s.PhotoKey(portal.SlotFooter)
	r.Filter, _ = s.Filter()
	r.PublishedAt, _ = s.PublishedAt()
	return r
}

func same(t *testing.T, what string, got, want portal.StorefrontRecord) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s differs\n got: %+v\nwant: %+v", what, got, want)
	}
}

func repoDefaults(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	same(t, "a store that never saved", recordOf(h.get(t, s.staff(), s.Tenant)), recordOf(portal.NewStorefront(s.Tenant)))
}

func repoFirstSave(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	sf := h.get(t, s.staff(), s.Tenant)
	if err := sf.SetLook(portal.Colour("azul")); err != nil {
		t.Fatal(err)
	}
	if v := h.mustSave(t, s, sf); v != 2 {
		t.Errorf("first save stored version %d, want 2", v)
	}
	got := h.get(t, s.staff(), s.Tenant)
	if got.Version() != 2 || got.Colour() != "azul" {
		t.Errorf("read back version %d colour %q, want 2 and azul", got.Version(), got.Colour())
	}
	// A racing first save read the defaults too, at version 1.
	if _, err := h.save(s.staff(), portal.NewStorefront(s.Tenant)); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a second first save: %v, want ErrVersionConflict", err)
	}
}

func repoStale(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	h.mustSave(t, s, h.get(t, s.staff(), s.Tenant))
	a, b := h.get(t, s.staff(), s.Tenant), h.get(t, s.staff(), s.Tenant)
	if v := h.mustSave(t, s, a); v != 3 {
		t.Errorf("save at 2 stored %d, want 3", v)
	}
	if _, err := h.save(s.staff(), b); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save: %v, want ErrVersionConflict", err)
	}
}

// fullHero sets every field of the hero.
var fullHero = portal.Hero{
	Title: "Peças para a sua moto", Text: "Do pedido à entrega, você acompanha.",
	CTA: portal.CTABuild, Focal: &portal.FocalPoint{X: 0, Y: 100},
	Label: "Monte a sua", Shade: func() *int { n := 0; return &n }(), Panel: true,
}

// fullAppearance sets every appearance setting of sf (ADR 0037) with every
// field of each, and a footer photo.
func (h RepositoryHarness) fullAppearance(s Store, sf *portal.Storefront) []error {
	shade := 45
	return []error{
		sf.SetTheme(portal.Theme{Preset: portal.ThemeGaragem, Colours: portal.ThemeColours{
			Ground: "#0B0B0C", Section: "#141416", Surface: "#1E1F22", Text: "#F5F5F5", Muted: "#B8BBC2",
			Accent: "#E53935", Button: "#D32F2F", ButtonText: "#FFFFFF", Link: "#FF8A80",
			Header: "#000000", HeaderText: "#FFFFFF", Footer: "#0B0B0C", FooterText: "#E6E6E6",
		}}),
		sf.SetHeader(portal.Header{Brand: portal.HeaderLogo, Cart: portal.CartIconText, CartLabel: "Sacola", Links: []portal.HeaderLink{
			{Label: "Kits", Target: portal.TargetKits}, {Label: "Sobre", Target: portal.TargetAbout}, {Label: "Contato", Target: portal.TargetFooter},
		}}),
		sf.SetStrip(portal.Strip{Visible: true, Items: []portal.StripItem{
			{Text: "Atendimento por vídeo", Icon: portal.StripVideo, Kind: portal.StripInfo},
			{Text: "Agende", Icon: portal.StripCalendar, Kind: portal.StripButton, URL: "https://agenda.loja.com.br/x?y=1"},
			{Text: "Acompanhe", Kind: portal.StripLink, Target: portal.TargetTracking},
		}}),
		sf.SetCatalogDisplay(portal.CatalogDisplay{Priority: portal.PriorityInstallments, ShowCash: true}),
		sf.SetPhoto(portal.SlotFooter, portal.PortalPhotoKey(s.Tenant, portal.SlotFooter, shared.PhotoID(h.NewID()))),
		sf.SetFooter(portal.Footer{
			Visible: true, ShowBrand: true, ShowAbout: true, ShowContact: true, ShowSocial: true, ShowImage: true,
			About: "Oficina desde 1998.\nManaus, AM.", Email: "contato@loja.com.br", Phone: "92987654321",
			Social: []portal.SocialLink{
				{Network: portal.SocialInstagram, URL: "https://instagram.com/loja"}, {Network: portal.SocialSite, URL: "https://loja.com.br"},
			},
			ImageMode: portal.FooterBackground, ImageFocal: &portal.FocalPoint{X: 20, Y: 80}, ImageShade: &shade,
			BannerTitle: "Você recebe orientação.", BannerText: "Videoaulas e suporte.\nGrupo de apoio.",
			ShowHighlight: true, HighlightTitle: "Sob encomenda", HighlightText: "Até 14 dias úteis.", HighlightNote: "Sábados não contam.",
		}),
	}
}

// full sets every setting of sf.
func (h RepositoryHarness) full(t *testing.T, s Store, sf *portal.Storefront) {
	t.Helper()
	tpl := h.template(t, s, "motos")
	logo := portal.PortalPhotoKey(s.Tenant, portal.SlotLogo, shared.PhotoID(h.NewID()))
	cover := portal.PortalPhotoKey(s.Tenant, portal.SlotCover, shared.PhotoID(h.NewID()))
	pix, err := portal.ParsePixKey("email", "loja@altarpm.com.br", "Alta RPM")
	if err != nil {
		t.Fatal(err)
	}
	info := portal.Info{
		Description: "Peças para a sua moto.", Hours: "Seg a sex, 8h às 18h", PickupAddress: "Av. Djalma Batista, 100",
		Extra: []portal.InfoField{{Title: "Garantia", Text: "90 dias\nem todas as peças"}, {Title: "Entrega", Text: "Manaus"}},
	}
	for _, err := range []error{
		sf.UseTemplate(tpl), sf.SetLook("vinho"), sf.SetPhoto(portal.SlotLogo, logo), sf.SetPhoto(portal.SlotCover, cover),
		sf.SetSections(portal.Sections{Kits: true, Build: false, Tracking: true}, h.NewField(t, s.Tenant)),
		sf.SetInfo(info), sf.SetPix(pix), sf.SetPresentation(portal.MotosSport), sf.SetHero(fullHero),
		sf.Publish(time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC), true),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range h.fullAppearance(s, sf) {
		if err != nil {
			t.Fatal(err)
		}
	}
}

func (h RepositoryHarness) template(t *testing.T, s Store, key portal.TemplateKey) portal.Template {
	t.Helper()
	var tpl portal.Template
	if err := h.try(s.staff(), func(ctx context.Context) error {
		var err error
		tpl, err = h.Repo.Template(ctx, key)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return tpl
}

func repoRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	sf := h.get(t, s.staff(), s.Tenant)
	h.full(t, s, sf)
	want := recordOf(sf)
	want.Version = h.mustSave(t, s, sf)
	got := h.get(t, s.staff(), s.Tenant)
	same(t, "every setting", recordOf(got), want)

	if err := got.UseTemplate(h.template(t, s, portal.GenericKey)); err != nil {
		t.Fatal(err)
	}
	got.RemovePhoto(portal.SlotLogo)
	got.RemovePhoto(portal.SlotCover)
	got.RemovePhoto(portal.SlotFooter)
	got.Unpublish()
	for _, err := range []error{
		got.SetPresentation(""), got.SetHero(portal.Hero{}), got.SetPix(portal.PixKey{}), got.SetInfo(portal.Info{}), got.SetSections(portal.Sections{Kits: true}, shared.AttributeID{}),
		got.SetTheme(portal.Theme{}), got.SetHeader(portal.Header{}), got.SetStrip(portal.Strip{}),
		got.SetCatalogDisplay(portal.CatalogDisplay{}), got.SetFooter(portal.Footer{}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	cleared := recordOf(got)
	cleared.Version = h.mustSave(t, s, got)
	same(t, "every setting cleared", recordOf(h.get(t, s.staff(), s.Tenant)), cleared)
}

// motosStore returns a new store that picked Motos and saved, with its page.
func (h RepositoryHarness) motosStore(t *testing.T) (Store, *portal.Storefront) {
	t.Helper()
	s := h.NewStore(t)
	sf := h.get(t, s.staff(), s.Tenant)
	if err := sf.UseTemplate(h.template(t, s, "motos")); err != nil {
		t.Fatal(err)
	}
	h.mustSave(t, s, sf)
	return s, h.get(t, s.staff(), s.Tenant)
}

func repoStyleAndHero(t *testing.T, h RepositoryHarness) {
	s, sf := h.motosStore(t)
	for _, err := range []error{sf.SetPresentation(portal.MotosCruiser2), sf.SetHero(fullHero)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := recordOf(sf)
	want.Version = h.mustSave(t, s, sf)
	got := h.get(t, s.staff(), s.Tenant)
	same(t, "the style and the hero", recordOf(got), want)
	if key, ok := got.Presentation(); !ok || key != portal.MotosCruiser2 {
		t.Errorf("Presentation() = %q, %v, want %q", key, ok, portal.MotosCruiser2)
	}
	if hero := got.Hero(); !reflect.DeepEqual(hero, fullHero) {
		t.Errorf("hero = %+v, want %+v", hero, fullHero)
	}
}

// retiredStyle is a key the registry never listed, as a retired one.
const retiredStyle = portal.PresentationKey("motos_retired")

func repoRetiredStyle(t *testing.T, h RepositoryHarness) {
	s, sf := h.motosStore(t)
	rec := recordOf(sf)
	rec.Presentation = retiredStyle
	retired, err := portal.RestoreStorefront(rec)
	if err != nil {
		t.Fatal(err)
	}
	want := recordOf(retired)
	want.Version = h.mustSave(t, s, retired)
	got := h.get(t, s.staff(), s.Tenant)
	same(t, "the retired style", recordOf(got), want)
	if got.StoredPresentation() != retiredStyle {
		t.Errorf("stored key = %q, want %q", got.StoredPresentation(), retiredStyle)
	}
	if key, ok := got.Presentation(); ok || key != "" {
		t.Errorf("Presentation() = %q, %v, want Padrão", key, ok)
	}
	// Saving other settings keeps the retired key.
	if err := got.SetLook("azul"); err != nil {
		t.Fatal(err)
	}
	h.mustSave(t, s, got)
	if k := h.get(t, s.staff(), s.Tenant).StoredPresentation(); k != retiredStyle {
		t.Errorf("stored key after another save = %q, want %q", k, retiredStyle)
	}
}

func repoClearStyleAndHero(t *testing.T, h RepositoryHarness) {
	s, sf := h.motosStore(t)
	for _, err := range []error{sf.SetPresentation(portal.MotosSport), sf.SetHero(fullHero)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.mustSave(t, s, sf)

	got := h.get(t, s.staff(), s.Tenant)
	for _, err := range []error{got.SetPresentation(""), got.SetHero(portal.Hero{})} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := recordOf(got)
	want.Version = h.mustSave(t, s, got)
	cleared := h.get(t, s.staff(), s.Tenant)
	same(t, "the cleared style and hero", recordOf(cleared), want)
	if cleared.StoredPresentation() != "" || !reflect.DeepEqual(cleared.Hero(), portal.Hero{}) {
		t.Errorf("read back style %q and hero %+v, want none", cleared.StoredPresentation(), cleared.Hero())
	}

	// Each hero field clears on its own: only one is set at a time.
	for _, hero := range []portal.Hero{
		{Title: "Só o título"}, {Text: "Só o texto"}, {CTA: portal.CTAFit}, {Focal: &portal.FocalPoint{X: 50, Y: 50}}, {},
	} {
		sf := h.get(t, s.staff(), s.Tenant)
		if err := sf.SetHero(hero); err != nil {
			t.Fatal(err)
		}
		h.mustSave(t, s, sf)
		if got := h.get(t, s.staff(), s.Tenant).Hero(); !reflect.DeepEqual(got, hero) {
			t.Errorf("hero read back = %+v, want %+v", got, hero)
		}
	}
}

func repoTemplateChangeResetsStyle(t *testing.T, h RepositoryHarness) {
	s, sf := h.motosStore(t)
	hero := portal.Hero{Title: "Peças", CTA: portal.CTAKits}
	for _, err := range []error{sf.SetPresentation(portal.MotosSport), sf.SetHero(hero)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.mustSave(t, s, sf)

	// "Usar este modelo": the new template and the reset style in one save.
	got := h.get(t, s.staff(), s.Tenant)
	if err := got.UseTemplate(h.template(t, s, "solar")); err != nil {
		t.Fatal(err)
	}
	h.mustSave(t, s, got)
	after := h.get(t, s.staff(), s.Tenant)
	if after.Template() != "solar" {
		t.Errorf("template = %q, want solar", after.Template())
	}
	if after.StoredPresentation() != "" {
		t.Errorf("stored style = %q, want none: the style does not fit solar", after.StoredPresentation())
	}
	if !reflect.DeepEqual(after.Hero(), hero) {
		t.Errorf("hero = %+v, want it kept: %+v", after.Hero(), hero)
	}
}

func repoCoverChangeClearsFocal(t *testing.T, h RepositoryHarness) {
	s, sf := h.motosStore(t)
	cover := func() string { return portal.PortalPhotoKey(s.Tenant, portal.SlotCover, shared.PhotoID(h.NewID())) }
	hero := portal.Hero{Title: "Peças", Focal: &portal.FocalPoint{X: 30, Y: 70}}
	for _, err := range []error{sf.SetPhoto(portal.SlotCover, cover()), sf.SetHero(hero)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.mustSave(t, s, sf)
	if got := h.get(t, s.staff(), s.Tenant).Hero(); !reflect.DeepEqual(got, hero) {
		t.Fatalf("hero = %+v, want %+v", got, hero)
	}

	got := h.get(t, s.staff(), s.Tenant)
	if err := got.SetPhoto(portal.SlotCover, cover()); err != nil {
		t.Fatal(err)
	}
	h.mustSave(t, s, got)
	after := h.get(t, s.staff(), s.Tenant)
	if want := (portal.Hero{Title: "Peças"}); !reflect.DeepEqual(after.Hero(), want) {
		t.Errorf("hero after a new cover = %+v, want %+v: the focal point goes, the text stays", after.Hero(), want)
	}
	if _, ok := after.PhotoKey(portal.SlotCover); !ok {
		t.Error("the new cover was not stored")
	}
}

func repoStaleStyleAndHero(t *testing.T, h RepositoryHarness) {
	s, _ := h.motosStore(t)
	a, b := h.get(t, s.staff(), s.Tenant), h.get(t, s.staff(), s.Tenant)
	if err := a.SetPresentation(portal.MotosCruiser1); err != nil {
		t.Fatal(err)
	}
	if err := b.SetHero(fullHero); err != nil {
		t.Fatal(err)
	}
	want := recordOf(a)
	want.Version = h.mustSave(t, s, a)
	if _, err := h.save(s.staff(), b); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale save: %v, want ErrVersionConflict", err)
	}
	same(t, "the row after the stale save", recordOf(h.get(t, s.staff(), s.Tenant)), want)
}

func repoIsolation(t *testing.T, h RepositoryHarness) {
	a, b := h.NewStore(t), h.NewStore(t)
	sf := h.get(t, a.staff(), a.Tenant)
	h.full(t, a, sf)
	stored := recordOf(sf)
	stored.Version = h.mustSave(t, a, sf)
	same(t, "store A's row as store B", recordOf(h.get(t, b.staff(), a.Tenant)), recordOf(portal.NewStorefront(a.Tenant)))
	theirs := h.get(t, a.staff(), a.Tenant)
	if err := theirs.SetLook("azul"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.save(b.staff(), theirs); err == nil {
		t.Error("store B saved store A's page")
	}
	same(t, "store A's row after store B's save", recordOf(h.get(t, a.staff(), a.Tenant)), stored)
}

func repoStorePage(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	sf := h.get(t, s.staff(), s.Tenant)
	h.full(t, s, sf)
	want := recordOf(sf)
	want.Version = h.mustSave(t, s, sf)
	got := h.get(t, s.page(), s.Tenant)
	same(t, "the row as the store page", recordOf(got), want)
	if err := got.SetLook("azul"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.save(s.page(), got); err == nil {
		t.Error("the store page saved its settings")
	}
}

func repoTemplates(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	motos := h.template(t, s, "motos")
	if motos.Name != "Motos" || motos.Words.Items != "Peças" || motos.Field == nil || motos.Field.Name != "Moto" {
		t.Errorf("motos = %+v", motos)
	}
	err := h.try(s.staff(), func(ctx context.Context) error {
		_, err := h.Repo.Template(ctx, "padaria")
		return err
	})
	if !errors.Is(err, portal.ErrTemplateNotFound) {
		t.Errorf("an unknown template: %v, want ErrTemplateNotFound", err)
	}
	var all []portal.Template
	if err := h.try(s.page(), func(ctx context.Context) error {
		var err error
		all, err = h.Repo.Templates(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	var keys []portal.TemplateKey
	for _, tpl := range all {
		keys = append(keys, tpl.Key)
	}
	if want := []portal.TemplateKey{"generico", "solar", "motos", "moveis"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("templates = %v, want %v (Genérico, then by name)", keys, want)
	}
}

func (h RepositoryHarness) withLogo(t *testing.T, s Store) string {
	t.Helper()
	sf := h.get(t, s.staff(), s.Tenant)
	key := portal.PortalPhotoKey(s.Tenant, portal.SlotLogo, shared.PhotoID(h.NewID()))
	if err := sf.SetPhoto(portal.SlotLogo, key); err != nil {
		t.Fatal(err)
	}
	h.mustSave(t, s, sf)
	return key
}

func (h RepositoryHarness) logos(t *testing.T, s appshared.Scope, tenants ...shared.TenantID) map[shared.TenantID]string {
	t.Helper()
	var out map[shared.TenantID]string
	if err := h.try(s, func(ctx context.Context) error {
		var err error
		out, err = h.Repo.Logos(ctx, tenants)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func repoLogos(t *testing.T, h RepositoryHarness) {
	a, b, c := h.NewStore(t), h.NewStore(t), h.NewStore(t)
	logoA, logoB := h.withLogo(t, a), h.withLogo(t, b)
	h.mustSave(t, c, h.get(t, c.staff(), c.Tenant)) // a row with no logo
	if got := h.logos(t, a.staff(), a.Tenant, b.Tenant, c.Tenant); !reflect.DeepEqual(got, map[shared.TenantID]string{a.Tenant: logoA}) {
		t.Errorf("logos as store A = %v, want A's only", got)
	}
	account := h.NewClient(t, b.Tenant, c.Tenant)
	got := h.logos(t, appshared.Scope{ClientAccountID: account}, a.Tenant, b.Tenant, c.Tenant)
	if !reflect.DeepEqual(got, map[shared.TenantID]string{b.Tenant: logoB}) {
		t.Errorf("logos as a client of B and C = %v, want B's only", got)
	}
	if got := h.logos(t, a.staff()); len(got) != 0 {
		t.Errorf("logos of no store = %v", got)
	}
}

func repoNeedsTx(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	ctx := appshared.WithScope(context.Background(), s.staff())
	if _, err := h.Repo.Get(ctx, s.Tenant); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Get outside a transaction: %v", err)
	}
	if _, err := h.Repo.Save(ctx, portal.NewStorefront(s.Tenant)); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Save outside a transaction: %v", err)
	}
}

func repoAppearanceParts(t *testing.T, h RepositoryHarness) {
	s, _ := h.motosStore(t)
	shade := 80
	for name, set := range map[string]func(*portal.Storefront) error{
		"a bare header": func(sf *portal.Storefront) error { return sf.SetHeader(portal.Header{Brand: portal.HeaderName}) },
		"a hidden strip keeps its items": func(sf *portal.Storefront) error {
			return sf.SetStrip(portal.Strip{Items: []portal.StripItem{{Text: "Entrega", Kind: portal.StripInfo}}})
		},
		"every price hidden": func(sf *portal.Storefront) error {
			return sf.SetCatalogDisplay(portal.CatalogDisplay{Priority: portal.PriorityCash})
		},
		"a footer with only a shade": func(sf *portal.Storefront) error {
			return sf.SetFooter(portal.Footer{ImageMode: portal.FooterBanner, ImageShade: &shade})
		},
		"a hero with only a label": func(sf *portal.Storefront) error { return sf.SetHero(portal.Hero{Label: "Ver"}) },
	} {
		sf := h.get(t, s.staff(), s.Tenant)
		if err := set(sf); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := recordOf(sf)
		want.Version = h.mustSave(t, s, sf)
		same(t, name, recordOf(h.get(t, s.staff(), s.Tenant)), want)
	}
}

func repoFooterChangeClearsFocal(t *testing.T, h RepositoryHarness) {
	s, sf := h.motosStore(t)
	photo := func() string { return portal.PortalPhotoKey(s.Tenant, portal.SlotFooter, shared.PhotoID(h.NewID())) }
	footer := portal.Footer{Visible: true, ShowImage: true, ImageMode: portal.FooterBanner, ImageFocal: &portal.FocalPoint{X: 10, Y: 90}}
	for _, err := range []error{sf.SetPhoto(portal.SlotFooter, photo()), sf.SetFooter(footer)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.mustSave(t, s, sf)
	got := h.get(t, s.staff(), s.Tenant)
	if !reflect.DeepEqual(got.Footer(), footer) {
		t.Fatalf("footer = %+v, want %+v", got.Footer(), footer)
	}
	if err := got.SetPhoto(portal.SlotFooter, photo()); err != nil {
		t.Fatal(err)
	}
	h.mustSave(t, s, got)
	after := h.get(t, s.staff(), s.Tenant)
	footer.ImageFocal = nil
	if !reflect.DeepEqual(after.Footer(), footer) {
		t.Errorf("footer after a new photo = %+v, want %+v", after.Footer(), footer)
	}
}
