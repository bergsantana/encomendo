package models

import (
	"encoding/json"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
)

// The jsonb documents of the appearance settings (0027). They have their own
// shapes with explicit keys, never a marshalled domain struct, so renaming a
// Go field never changes a stored row. Each is NULL while its setting is
// unset.

type themeJSON struct {
	Preset  string           `json:"preset"`
	Colours themeColoursJSON `json:"colours"`
}

type themeColoursJSON struct {
	Ground     string `json:"ground"`
	Section    string `json:"section"`
	Surface    string `json:"surface"`
	Text       string `json:"text"`
	Muted      string `json:"muted"`
	Accent     string `json:"accent"`
	Button     string `json:"button"`
	ButtonText string `json:"buttonText"`
	Link       string `json:"link"`
	Header     string `json:"header"`
	HeaderText string `json:"headerText"`
	Footer     string `json:"footer"`
	FooterText string `json:"footerText"`
}

type headerJSON struct {
	Brand     string           `json:"brand"`
	Links     []headerLinkJSON `json:"links,omitempty"`
	Cart      string           `json:"cart,omitempty"`
	CartLabel string           `json:"cartLabel"`
}

type headerLinkJSON struct {
	Label  string `json:"label"`
	Target string `json:"target"`
}

type stripJSON struct {
	Visible bool            `json:"visible"`
	Items   []stripItemJSON `json:"items,omitempty"`
}

type stripItemJSON struct {
	Text   string `json:"text"`
	Icon   string `json:"icon,omitempty"`
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	URL    string `json:"url,omitempty"`
}

type catalogDisplayJSON struct {
	Priority             string `json:"priority"`
	ShowCash             bool   `json:"showCash"`
	ShowInstallments     bool   `json:"showInstallments"`
	ShowInstallmentTotal bool   `json:"showInstallmentTotal"`
}

type footerJSON struct {
	Visible     bool             `json:"visible"`
	ShowBrand   bool             `json:"showBrand"`
	ShowAbout   bool             `json:"showAbout"`
	ShowContact bool             `json:"showContact"`
	ShowSocial  bool             `json:"showSocial"`
	ShowImage   bool             `json:"showImage"`
	About       string           `json:"about,omitempty"`
	Email       string           `json:"email,omitempty"`
	Phone       string           `json:"phone,omitempty"`
	Social      []socialLinkJSON `json:"social,omitempty"`
	ImageMode   string           `json:"imageMode"`
	ImageFocal  *focalJSON       `json:"imageFocalPoint,omitempty"`
	ImageShade  *int             `json:"imageShade,omitempty"`

	BannerTitle    string `json:"bannerTitle,omitempty"`
	BannerText     string `json:"bannerText,omitempty"`
	ShowHighlight  bool   `json:"showHighlight,omitempty"`
	HighlightTitle string `json:"highlightTitle,omitempty"`
	HighlightText  string `json:"highlightText,omitempty"`
	HighlightNote  string `json:"highlightNote,omitempty"`
}

type socialLinkJSON struct {
	Network string `json:"network"`
	URL     string `json:"url"`
}

type focalJSON struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// encodeAppearance writes the appearance settings of s into m's jsonb
// columns, leaving a column nil (NULL) for a setting that is unset.
func encodeAppearance(m *Storefront, s *portal.Storefront) error {
	var err error
	if t := s.Theme(); !t.IsZero() {
		if m.Theme, err = json.Marshal(themeToJSON(t)); err != nil {
			return err
		}
	}
	if h := s.Header(); !h.IsZero() {
		if m.Header, err = json.Marshal(headerToJSON(h)); err != nil {
			return err
		}
	}
	if x := s.Strip(); !x.IsZero() {
		if m.Strip, err = json.Marshal(stripToJSON(x)); err != nil {
			return err
		}
	}
	if d := s.CatalogDisplay(); !d.IsZero() {
		if m.CatalogDisplay, err = json.Marshal(catalogDisplayJSON{
			Priority: string(d.Priority), ShowCash: d.ShowCash, ShowInstallments: d.ShowInstallments, ShowInstallmentTotal: d.ShowInstallmentTotal,
		}); err != nil {
			return err
		}
	}
	if f := s.Footer(); !f.IsZero() {
		m.Footer, err = json.Marshal(footerToJSON(f))
	}
	return err
}

// decodeAppearance reads m's jsonb columns into r; a NULL column leaves the
// setting unset. A document that does not decode is an error; one that
// decodes but breaks a rule is RestoreStorefront's to refuse.
func decodeAppearance(m Storefront, r *portal.StorefrontRecord) error {
	var theme themeJSON
	var header headerJSON
	var strip stripJSON
	var display catalogDisplayJSON
	var footer footerJSON
	for _, doc := range []struct {
		name string
		raw  []byte
		into any
	}{
		{"theme", m.Theme, &theme}, {"header", m.Header, &header}, {"strip", m.Strip, &strip},
		{"catalog display", m.CatalogDisplay, &display}, {"footer", m.Footer, &footer},
	} {
		if doc.raw == nil {
			continue
		}
		if err := json.Unmarshal(doc.raw, doc.into); err != nil {
			return fmt.Errorf("storefront %s: %w", doc.name, err)
		}
	}
	if m.Theme != nil {
		r.Theme = themeFromJSON(theme)
	}
	r.Header, r.Strip, r.Footer = headerFromJSON(header), stripFromJSON(strip), footerFromJSON(footer)
	r.CatalogDisplay = portal.CatalogDisplay{
		Priority: portal.PricePriority(display.Priority), ShowCash: display.ShowCash,
		ShowInstallments: display.ShowInstallments, ShowInstallmentTotal: display.ShowInstallmentTotal,
	}
	return nil
}

func themeToJSON(t portal.Theme) themeJSON {
	c := t.Colours
	return themeJSON{Preset: string(t.Preset), Colours: themeColoursJSON{
		Ground: c.Ground, Section: c.Section, Surface: c.Surface, Text: c.Text, Muted: c.Muted, Accent: c.Accent,
		Button: c.Button, ButtonText: c.ButtonText, Link: c.Link, Header: c.Header, HeaderText: c.HeaderText,
		Footer: c.Footer, FooterText: c.FooterText,
	}}
}

func themeFromJSON(t themeJSON) portal.Theme {
	c := t.Colours
	return portal.Theme{Preset: portal.ThemePreset(t.Preset), Colours: portal.ThemeColours{
		Ground: c.Ground, Section: c.Section, Surface: c.Surface, Text: c.Text, Muted: c.Muted, Accent: c.Accent,
		Button: c.Button, ButtonText: c.ButtonText, Link: c.Link, Header: c.Header, HeaderText: c.HeaderText,
		Footer: c.Footer, FooterText: c.FooterText,
	}}
}

func headerToJSON(h portal.Header) headerJSON {
	out := headerJSON{Brand: string(h.Brand), Cart: string(h.Cart), CartLabel: h.CartLabel}
	for _, l := range h.Links {
		out.Links = append(out.Links, headerLinkJSON{Label: l.Label, Target: string(l.Target)})
	}
	return out
}

// headerFromJSON builds the links by appending, so none stays nil, as the
// domain keeps it.
func headerFromJSON(h headerJSON) portal.Header {
	out := portal.Header{Brand: portal.HeaderBrand(h.Brand), Cart: portal.CartDisplay(h.Cart), CartLabel: h.CartLabel}
	for _, l := range h.Links {
		out.Links = append(out.Links, portal.HeaderLink{Label: l.Label, Target: portal.SectionTarget(l.Target)})
	}
	return out
}

func stripToJSON(s portal.Strip) stripJSON {
	out := stripJSON{Visible: s.Visible}
	for _, i := range s.Items {
		out.Items = append(out.Items, stripItemJSON{
			Text: i.Text, Icon: string(i.Icon), Kind: string(i.Kind), Target: string(i.Target), URL: i.URL,
		})
	}
	return out
}

func stripFromJSON(s stripJSON) portal.Strip {
	out := portal.Strip{Visible: s.Visible}
	for _, i := range s.Items {
		out.Items = append(out.Items, portal.StripItem{
			Text: i.Text, Icon: portal.StripIcon(i.Icon), Kind: portal.StripKind(i.Kind), Target: portal.SectionTarget(i.Target), URL: i.URL,
		})
	}
	return out
}

func footerToJSON(f portal.Footer) footerJSON {
	out := footerJSON{
		Visible: f.Visible, ShowBrand: f.ShowBrand, ShowAbout: f.ShowAbout, ShowContact: f.ShowContact,
		ShowSocial: f.ShowSocial, ShowImage: f.ShowImage, About: f.About, Email: f.Email, Phone: f.Phone,
		ImageMode: string(f.ImageMode), ImageShade: f.ImageShade,
		BannerTitle: f.BannerTitle, BannerText: f.BannerText, ShowHighlight: f.ShowHighlight,
		HighlightTitle: f.HighlightTitle, HighlightText: f.HighlightText, HighlightNote: f.HighlightNote,
	}
	for _, l := range f.Social {
		out.Social = append(out.Social, socialLinkJSON{Network: string(l.Network), URL: l.URL})
	}
	if f.ImageFocal != nil {
		out.ImageFocal = &focalJSON{X: f.ImageFocal.X, Y: f.ImageFocal.Y}
	}
	return out
}

func footerFromJSON(f footerJSON) portal.Footer {
	out := portal.Footer{
		Visible: f.Visible, ShowBrand: f.ShowBrand, ShowAbout: f.ShowAbout, ShowContact: f.ShowContact,
		ShowSocial: f.ShowSocial, ShowImage: f.ShowImage, About: f.About, Email: f.Email, Phone: f.Phone,
		ImageMode: portal.FooterImageMode(f.ImageMode), ImageShade: f.ImageShade,
		BannerTitle: f.BannerTitle, BannerText: f.BannerText, ShowHighlight: f.ShowHighlight,
		HighlightTitle: f.HighlightTitle, HighlightText: f.HighlightText, HighlightNote: f.HighlightNote,
	}
	for _, l := range f.Social {
		out.Social = append(out.Social, portal.SocialLink{Network: portal.SocialNetwork(l.Network), URL: l.URL})
	}
	if f.ImageFocal != nil {
		out.ImageFocal = &portal.FocalPoint{X: f.ImageFocal.X, Y: f.ImageFocal.Y}
	}
	return out
}
