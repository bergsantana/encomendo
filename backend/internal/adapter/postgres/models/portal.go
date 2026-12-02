package models

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Storefront maps storefronts (0020): one row per store, made on its first
// portal write. The template is not here: it is the store's niche,
// tenants.niche, which ToRecord takes. Sections and Info are jsonb
// documents written through the structs below; Info's keys are the ones
// 0021's client_orders reads (info ->> 'pickupAddress').
type Storefront struct {
	TenantID          string     `gorm:"column:tenant_id;primaryKey"`
	Colour            string     `gorm:"column:colour"`
	LogoKey           *string    `gorm:"column:logo_key"`
	CoverKey          *string    `gorm:"column:cover_key"`
	Sections          []byte     `gorm:"column:sections;type:jsonb"`
	FilterAttributeID *string    `gorm:"column:filter_attribute_id"`
	Info              []byte     `gorm:"column:info;type:jsonb"`
	PixKind           *string    `gorm:"column:pix_kind"`
	PixValue          *string    `gorm:"column:pix_value"`
	PixReceiver       *string    `gorm:"column:pix_receiver"`
	PublishedAt       *time.Time `gorm:"column:published_at"`
	Version           int        `gorm:"column:version"`
	// The style and the hero (0026). Every column is NULL when unset: the
	// CHECKs refuse an empty title or text, so '' is never written.
	PresentationKey *string `gorm:"column:presentation_key"`
	HeroTitle       *string `gorm:"column:hero_title"`
	HeroText        *string `gorm:"column:hero_text"`
	HeroCTA         *string `gorm:"column:hero_cta"`
	CoverFocalX     *int16  `gorm:"column:cover_focal_x"`
	CoverFocalY     *int16  `gorm:"column:cover_focal_y"`
}

// TableName returns storefronts.
func (Storefront) TableName() string { return "storefronts" }

// StorefrontUpdate returns the columns a save may change, which are the
// ones 0020 and 0026 grant, and the next version. It is a map, not a
// struct, so a style, a hero field or a focal point cleared to NULL is
// written: Updates(struct) would skip it.
func StorefrontUpdate(m Storefront, version int) map[string]any {
	return map[string]any{
		"colour": m.Colour, "logo_key": nilable(m.LogoKey), "cover_key": nilable(m.CoverKey), "sections": m.Sections,
		"filter_attribute_id": nilable(m.FilterAttributeID), "info": m.Info, "pix_kind": nilable(m.PixKind),
		"pix_value": nilable(m.PixValue), "pix_receiver": nilable(m.PixReceiver), "published_at": nilable(m.PublishedAt),
		"presentation_key": nilable(m.PresentationKey), "hero_title": nilable(m.HeroTitle), "hero_text": nilable(m.HeroText),
		"hero_cta": nilable(m.HeroCTA), "cover_focal_x": nilable(m.CoverFocalX), "cover_focal_y": nilable(m.CoverFocalY),
		"version": version,
	}
}

type sectionsJSON struct {
	Kits     bool `json:"kits"`
	Build    bool `json:"build"`
	Tracking bool `json:"tracking"`
}

type infoJSON struct {
	Description   string          `json:"description,omitempty"`
	Hours         string          `json:"hours,omitempty"`
	PickupAddress string          `json:"pickupAddress,omitempty"`
	Extra         []infoFieldJSON `json:"extra,omitempty"`
}

type infoFieldJSON struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// StorefrontFromDomain returns the row of s at the version a save stores,
// s.Version()+1.
func StorefrontFromDomain(s *portal.Storefront) (Storefront, error) {
	sections, err := json.Marshal(sectionsJSON(s.Sections()))
	if err != nil {
		return Storefront{}, err
	}
	i := s.Info()
	doc := infoJSON{Description: i.Description, Hours: i.Hours, PickupAddress: i.PickupAddress}
	for _, f := range i.Extra {
		doc.Extra = append(doc.Extra, infoFieldJSON(f))
	}
	info, err := json.Marshal(doc)
	if err != nil {
		return Storefront{}, err
	}
	m := Storefront{
		TenantID: s.Tenant().String(), Colour: string(s.Colour()), Sections: sections, Info: info, Version: s.Version() + 1,
	}
	if k, ok := s.PhotoKey(portal.SlotLogo); ok {
		m.LogoKey = &k
	}
	if k, ok := s.PhotoKey(portal.SlotCover); ok {
		m.CoverKey = &k
	}
	if f, ok := s.Filter(); ok {
		m.FilterAttributeID = optID(f)
	}
	if p := s.Pix(); !p.Zero() {
		kind := string(p.Kind)
		m.PixKind, m.PixValue, m.PixReceiver = &kind, &p.Value, optString(p.Receiver)
	}
	if at, ok := s.PublishedAt(); ok {
		at = at.UTC()
		m.PublishedAt = &at
	}
	// The stored key, not the effective one: a retired style survives a save
	// (ADR 0036, reading is lenient).
	m.PresentationKey = optString(string(s.StoredPresentation()))
	h := s.Hero()
	m.HeroTitle, m.HeroText, m.HeroCTA = optString(h.Title), optString(h.Text), optString(string(h.CTA))
	if h.Focal != nil {
		x, y := int16(h.Focal.X), int16(h.Focal.Y) //nolint:gosec // G115: the domain keeps both axes within 0 to 100
		m.CoverFocalX, m.CoverFocalY = &x, &y
	}
	return m, nil
}

// ToRecord rebuilds the stored settings, with niche as their template:
// tenants.niche, Genérico when the store never picked one.
func (m Storefront) ToRecord(niche *string) (portal.StorefrontRecord, error) {
	r := portal.StorefrontRecord{
		Template: portal.GenericKey, Colour: portal.Colour(m.Colour), Version: m.Version,
		LogoKey: deref(m.LogoKey), CoverKey: deref(m.CoverKey),
	}
	if niche != nil {
		r.Template = portal.TemplateKey(*niche)
	}
	var err error
	if r.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return r, err
	}
	var sections sectionsJSON
	if err := json.Unmarshal(m.Sections, &sections); err != nil {
		return r, fmt.Errorf("storefront sections: %w", err)
	}
	r.Sections = portal.Sections(sections)
	var info infoJSON
	if err := json.Unmarshal(m.Info, &info); err != nil {
		return r, fmt.Errorf("storefront info: %w", err)
	}
	r.Info = portal.Info{Description: info.Description, Hours: info.Hours, PickupAddress: info.PickupAddress}
	for _, f := range info.Extra {
		r.Info.Extra = append(r.Info.Extra, portal.InfoField(f))
	}
	if r.Filter, err = parseOptID[shared.AttributeID](m.FilterAttributeID); err != nil {
		return r, err
	}
	if m.PixKind != nil {
		r.Pix = portal.PixKey{Kind: portal.PixKind(*m.PixKind), Value: deref(m.PixValue), Receiver: deref(m.PixReceiver)}
	}
	if m.PublishedAt != nil {
		r.PublishedAt = m.PublishedAt.UTC()
	}
	r.Presentation = portal.PresentationKey(deref(m.PresentationKey))
	r.Hero = portal.Hero{Title: deref(m.HeroTitle), Text: deref(m.HeroText), CTA: portal.CTATarget(deref(m.HeroCTA))}
	// The columns hold both axes or neither (storefronts_cover_focal_pair).
	if m.CoverFocalX != nil && m.CoverFocalY != nil {
		r.Hero.Focal = &portal.FocalPoint{X: int(*m.CoverFocalX), Y: int(*m.CoverFocalY)}
	}
	return r, nil
}
