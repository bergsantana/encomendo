package portal

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Storefront is a store's page settings: everything the store page shows
// besides its catalog. It holds no catalog data and no order data. Fields are
// unexported; every change goes through a method that keeps the rules.
type Storefront struct {
	tenant   shared.TenantID
	template TemplateKey
	colour   Colour
	logoKey  string
	coverKey string
	sections Sections
	filter   shared.AttributeID
	info     Info
	pix      PixKey
	// presentation is the stored style key; empty is Padrão. It may name a
	// style the registry no longer has (ADR 0036): Presentation reads it
	// leniently and StoredPresentation returns it as it is.
	presentation PresentationKey
	hero         Hero
	publishedAt  time.Time // zero while unpublished
	version      int
}

// NewStorefront returns the settings of a store that has none yet: Genérico,
// grafite, Kits prontos, Monte o seu and Acompanhar pedido on, no photos, no
// filter, no information, no PIX key, Padrão with no hero, unpublished,
// version 1.
func NewStorefront(tenant shared.TenantID) *Storefront {
	return &Storefront{
		tenant:   tenant,
		template: GenericKey,
		colour:   Grafite,
		sections: Sections{Kits: true, Build: true, Tracking: true},
		version:  1,
	}
}

// StorefrontRecord is a storefront as a repository stores it. Empty photo
// keys, a zero Filter, a zero Pix, a zero Hero, an empty Presentation
// (Padrão) and a zero PublishedAt mean none.
type StorefrontRecord struct {
	Tenant   shared.TenantID
	Template TemplateKey
	Colour   Colour
	LogoKey  string
	CoverKey string
	Sections Sections
	Filter   shared.AttributeID
	Info     Info
	Pix      PixKey
	// Presentation is the stored style key, which may be one the registry
	// no longer lists.
	Presentation PresentationKey
	Hero         Hero
	PublishedAt  time.Time
	Version      int
}

// RestoreStorefront rebuilds a stored storefront. It returns an error
// matching ErrInvalidStorefront, and nothing in shared, when the record
// breaks a rule a stored one always keeps: no tenant, a version below 1, a
// bad template key or colour, sections with neither Kits nor Build, a photo
// key that is not this store's own, or information or a PIX key that is not
// in normal form, a style key that is not well formed (an unknown one is
// fine: a retired style must survive a round trip, ADR 0036), or a hero that
// is not in normal form. A bad stored row is a bug and must answer 500, not 400.
func RestoreStorefront(r StorefrontRecord) (*Storefront, error) {
	fail := func(why string) (*Storefront, error) {
		return nil, fmt.Errorf("restore storefront %v: %w: %s", r.Tenant, ErrInvalidStorefront, why)
	}
	if r.Tenant.IsZero() || r.Version < 1 {
		return fail("no tenant or version below 1")
	}
	if _, err := ParseTemplateKey(string(r.Template)); err != nil {
		return fail("template key")
	}
	if _, err := ParseColour(string(r.Colour)); err != nil {
		return fail("colour")
	}
	if err := r.Sections.Validate(); err != nil {
		return fail(err.Error())
	}
	if err := checkStoredKey(r.LogoKey, r.Tenant, SlotLogo); err != nil {
		return fail("logo key")
	}
	if err := checkStoredKey(r.CoverKey, r.Tenant, SlotCover); err != nil {
		return fail("cover key")
	}
	if !storedInfoIsNormal(r.Info) {
		return fail("information is not in normal form")
	}
	if !storedPixIsNormal(r.Pix) {
		return fail("PIX key is not in normal form")
	}
	if _, err := ParsePresentationKey(string(r.Presentation)); err != nil {
		return fail("presentation key")
	}
	if !storedHeroIsNormal(r.Hero) {
		return fail("hero is not in normal form")
	}
	return &Storefront{
		tenant: r.Tenant, template: r.Template, colour: r.Colour,
		logoKey: r.LogoKey, coverKey: r.CoverKey, sections: r.Sections, filter: r.Filter,
		info: r.Info, pix: r.Pix, presentation: r.Presentation, hero: r.Hero.copy(),
		publishedAt: r.PublishedAt, version: r.Version,
	}, nil
}

// checkStoredKey accepts an empty key, or exactly the key of this store's own
// photo in slot.
func checkStoredKey(key string, tenant shared.TenantID, slot PhotoSlot) error {
	if key == "" {
		return nil
	}
	_, err := ParsePortalPhotoKey(key, tenant, slot)
	return err
}

// storedInfoIsNormal reports whether normalizing i changes nothing, which is
// what every saved Info satisfies.
func storedInfoIsNormal(i Info) bool {
	n, err := NormalizeInfo(i)
	if err != nil || len(n.Extra) != len(i.Extra) {
		return false
	}
	for k := range n.Extra {
		if n.Extra[k] != i.Extra[k] {
			return false
		}
	}
	return n.Description == i.Description && n.Hours == i.Hours && n.PickupAddress == i.PickupAddress
}

func storedPixIsNormal(p PixKey) bool {
	if p.Zero() {
		return p.Receiver == ""
	}
	n, err := ParsePixKey(string(p.Kind), p.Value, p.Receiver)
	return err == nil && n == p
}

// Tenant returns the store the settings belong to.
func (s *Storefront) Tenant() shared.TenantID { return s.tenant }

// Template returns the key of the template in use.
func (s *Storefront) Template() TemplateKey { return s.template }

// Colour returns the brand colour.
func (s *Storefront) Colour() Colour { return s.colour }

// PhotoKey returns the storage key of the photo in slot, and whether there
// is one.
func (s *Storefront) PhotoKey(slot PhotoSlot) (string, bool) {
	var key string
	switch slot {
	case SlotLogo:
		key = s.logoKey
	case SlotCover:
		key = s.coverKey
	}
	return key, key != ""
}

// Sections returns which blocks the page shows.
func (s *Storefront) Sections() Sections { return s.sections }

// Filter returns the field the page asks first ("Filtro da página"), and
// whether there is one.
func (s *Storefront) Filter() (shared.AttributeID, bool) { return s.filter, !s.filter.IsZero() }

// Info returns a copy of the information block.
func (s *Storefront) Info() Info {
	i := s.info
	i.Extra = append([]InfoField(nil), s.info.Extra...)
	return i
}

// Pix returns the PIX key; Zero when there is none.
func (s *Storefront) Pix() PixKey { return s.pix }

// Presentation returns the style the page is shown with, and whether there
// is one. Reading is lenient (ADR 0036): a stored key the registry does not
// have, or one whose parents no longer list the template in use, reads as
// Padrão, ("", false). The stored key is untouched.
func (s *Storefront) Presentation() (PresentationKey, bool) {
	p, ok := LookupPresentation(s.presentation)
	if !ok || !p.Fits(s.template) {
		return "", false
	}
	return p.Key, true
}

// StoredPresentation returns the key as stored, retired or mismatched ones
// included, for the repository. Use Presentation to know what the page shows.
func (s *Storefront) StoredPresentation() PresentationKey { return s.presentation }

// Hero returns a copy of the hero; the zero Hero when there is none.
func (s *Storefront) Hero() Hero { return s.hero.copy() }

// Published reports whether the page is open to the public.
func (s *Storefront) Published() bool { return !s.publishedAt.IsZero() }

// PublishedAt returns when the page was published, and whether it is.
func (s *Storefront) PublishedAt() (time.Time, bool) { return s.publishedAt, s.Published() }

// Version returns the version the settings were read or created at.
func (s *Storefront) Version() int { return s.version }

// CheckVersion returns shared.ErrVersionConflict unless expected is the
// version the settings were read at.
func (s *Storefront) CheckVersion(expected int) error {
	if expected != s.version {
		return shared.ErrVersionConflict
	}
	return nil
}

// UseTemplate sets the template key and the style that goes with it:
// creating the template's categories and field is the use case's job,
// through the catalog (ADR 0033). When the niche changes, the style is kept
// only if the registry lists the new template as a parent of the stored key;
// otherwise it resets to Padrão in the same change, and the hero is kept
// (ADR 0036). Applying the template already in use changes nothing about the
// style, so a retired key is not cleared by it. A template with no valid key
// is ErrInvalidTemplate, and nothing changes.
func (s *Storefront) UseTemplate(t Template) error {
	if _, err := ParseTemplateKey(string(t.Key)); err != nil {
		return err
	}
	if t.Key != s.template {
		if p, ok := LookupPresentation(s.presentation); !ok || !p.Fits(t.Key) {
			s.presentation = ""
		}
	}
	s.template = t.Key
	return nil
}

// SetPresentation sets the page style. The empty key is Padrão and always
// allowed. Any other key must be in the registry and list the template in
// use as a parent, else it returns a ValidationError on "presentationKey"
// and nothing changes: writing is strict (ADR 0036).
func (s *Storefront) SetPresentation(k PresentationKey) error {
	if k != "" {
		if p, ok := LookupPresentation(k); !ok || !p.Fits(s.template) {
			return fieldError("presentationKey", msgPresentation)
		}
	}
	s.presentation = k
	return nil
}

// SetHero replaces the hero with h, normalized by NormalizeHero. It returns
// that ValidationError, and nothing changes. The focal point is accepted
// with no cover photo: the editor offers it only when there is one, and
// SetPhoto clears it when the cover changes.
func (s *Storefront) SetHero(h Hero) error {
	n, err := NormalizeHero(h)
	if err != nil {
		return err
	}
	s.hero = n
	return nil
}

// SetLook sets the brand colour. A colour not in the palette is
// ParseColour's ValidationError, and nothing changes.
func (s *Storefront) SetLook(c Colour) error {
	if _, err := ParseColour(string(c)); err != nil {
		return err
	}
	s.colour = c
	return nil
}

// SetPhoto sets the photo of slot to key. key must be exactly the key
// PortalPhotoKey builds for this store and slot, else it returns
// ErrInvalidPhotoKey and nothing changes. A different cover clears the
// hero's focal point, which belongs to one image (ADR 0036); the same cover
// again, and the logo, leave it.
func (s *Storefront) SetPhoto(slot PhotoSlot, key string) error {
	if _, err := ParsePortalPhotoKey(key, s.tenant, slot); err != nil {
		return err
	}
	if slot == SlotLogo {
		s.logoKey = key
		return nil
	}
	if key != s.coverKey {
		s.hero.Focal = nil
	}
	s.coverKey = key
	return nil
}

// RemovePhoto clears the photo of slot. An unknown slot or an empty one is a
// no-op. Removing the cover also clears the hero's focal point.
func (s *Storefront) RemovePhoto(slot PhotoSlot) {
	switch slot {
	case SlotLogo:
		s.logoKey = ""
	case SlotCover:
		s.coverKey = ""
		s.hero.Focal = nil
	}
}

// SetSections sets the sections and the filter field; a zero filter means
// none. It returns the ValidationError of Sections.Validate, and nothing
// changes. Whether the field exists is the use case's check.
func (s *Storefront) SetSections(x Sections, filter shared.AttributeID) error {
	if err := x.Validate(); err != nil {
		return err
	}
	s.sections, s.filter = x, filter
	return nil
}

// SetInfo replaces the information block with i, normalized by
// NormalizeInfo. It returns that ValidationError, and nothing changes.
func (s *Storefront) SetInfo(i Info) error {
	n, err := NormalizeInfo(i)
	if err != nil {
		return err
	}
	s.info = n
	return nil
}

// SetPix sets the PIX key; the zero PixKey removes it. A key ParsePixKey
// would not give as it is is ErrInvalidStorefront, and nothing changes: a
// stored key that fails the check would make every later read fail.
func (s *Storefront) SetPix(p PixKey) error {
	if !storedPixIsNormal(p) {
		return fmt.Errorf("portal: PIX key not normalized: %w", ErrInvalidStorefront)
	}
	s.pix = p
	return nil
}

// Publish opens the page to the public at now. hasPublished says whether the
// store's catalog has a published item or kit: the aggregate cannot know it,
// the use case asks the catalog. It returns ErrNothingPublished when it is
// false, and nothing changes. Publishing a page that is already open keeps
// its first publication time.
func (s *Storefront) Publish(now time.Time, hasPublished bool) error {
	if !hasPublished {
		return ErrNothingPublished
	}
	if s.Published() {
		return nil
	}
	s.publishedAt = now
	return nil
}

// Unpublish takes the page offline: clients see "Loja em preparação". Order
// tracking links keep working (ADR 0033).
func (s *Storefront) Unpublish() { s.publishedAt = time.Time{} }
