package dto

import (
	"bytes"
	"encoding/json"

	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
)

// The appearance settings of ADR 0037 as the API spells them: the
// StoreTheme, StoreHeader, StoreStrip, CatalogDisplay and StoreFooter
// schemas for the builder, and StorePageHeader, StorePageStrip and
// StorePageFooter for the store page. The rules (lengths, targets, colours,
// contrast, links) are the domain's; a request only has to have the shape.

// StoreThemeColours is the StoreThemeColours schema.
type StoreThemeColours struct {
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

// StoreTheme is the StoreTheme schema, as a response and as a request.
type StoreTheme struct {
	Preset  string            `json:"preset"`
	Colours StoreThemeColours `json:"colours"`
}

func newStoreTheme(t portal.Theme) *StoreTheme {
	if t.IsZero() {
		return nil
	}
	c := t.Colours
	return &StoreTheme{Preset: string(t.Preset), Colours: StoreThemeColours{
		Ground: c.Ground, Section: c.Section, Surface: c.Surface, Text: c.Text, Muted: c.Muted, Accent: c.Accent,
		Button: c.Button, ButtonText: c.ButtonText, Link: c.Link, Header: c.Header, HeaderText: c.HeaderText,
		Footer: c.Footer, FooterText: c.FooterText,
	}}
}

func (t StoreTheme) domain() portal.Theme {
	c := t.Colours
	return portal.Theme{Preset: portal.ThemePreset(t.Preset), Colours: portal.ThemeColours{
		Ground: c.Ground, Section: c.Section, Surface: c.Surface, Text: c.Text, Muted: c.Muted, Accent: c.Accent,
		Button: c.Button, ButtonText: c.ButtonText, Link: c.Link, Header: c.Header, HeaderText: c.HeaderText,
		Footer: c.Footer, FooterText: c.FooterText,
	}}
}

// StoreHeaderLink is the StoreHeaderLink schema.
type StoreHeaderLink struct {
	Label  string `json:"label"`
	Target string `json:"target"`
}

// StoreHeader is the StoreHeader schema and, with Links filtered, the
// StorePageHeader schema: the two have the same shape.
type StoreHeader struct {
	Brand     string            `json:"brand"`
	Links     []StoreHeaderLink `json:"links"`
	Cart      string            `json:"cart,omitempty"`
	CartLabel string            `json:"cartLabel"`
}

func newStoreHeader(h portal.Header) *StoreHeader {
	if h.IsZero() {
		return nil
	}
	out := &StoreHeader{Brand: string(h.Brand), Cart: string(h.Cart), CartLabel: h.CartLabel, Links: make([]StoreHeaderLink, 0, len(h.Links))}
	for _, l := range h.Links {
		out.Links = append(out.Links, StoreHeaderLink{Label: l.Label, Target: string(l.Target)})
	}
	return out
}

func newPageHeader(h *apportal.PageHeader) *StoreHeader {
	if h == nil {
		return nil
	}
	out := &StoreHeader{Brand: string(h.Brand), Cart: string(h.Cart), CartLabel: h.CartLabel, Links: make([]StoreHeaderLink, 0, len(h.Links))}
	for _, l := range h.Links {
		out.Links = append(out.Links, StoreHeaderLink{Label: l.Label, Target: string(l.Target)})
	}
	return out
}

// HeaderRequest is the StoreHeaderRequest schema.
type HeaderRequest struct {
	Brand     *string           `json:"brand"`
	Links     []StoreHeaderLink `json:"links"`
	Cart      string            `json:"cart"`
	CartLabel string            `json:"cartLabel"`
}

func (r HeaderRequest) input(f *fields) portal.Header {
	out := portal.Header{Cart: portal.CartDisplay(r.Cart), CartLabel: r.CartLabel}
	// An empty brand would make the zero Header, which clears: it is a
	// missing field here, never a way to clear.
	if out.Brand = portal.HeaderBrand(need(f, r.Brand, "header.brand")); r.Brand != nil && out.Brand == "" {
		f.add("header.brand", "Escolha o que mostrar no cabeçalho.")
	}
	for _, l := range needList(f, r.Links, "header.links") {
		out.Links = append(out.Links, portal.HeaderLink{Label: l.Label, Target: portal.SectionTarget(l.Target)})
	}
	return out
}

// StoreStripItem is the StoreStripItem schema, and an item of a strip
// request.
type StoreStripItem struct {
	Text   string `json:"text"`
	Icon   string `json:"icon,omitempty"`
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	URL    string `json:"url,omitempty"`
}

// StoreStrip is the StoreStrip schema.
type StoreStrip struct {
	Visible bool             `json:"visible"`
	Items   []StoreStripItem `json:"items"`
}

func newStoreStrip(s portal.Strip) *StoreStrip {
	if s.IsZero() {
		return nil
	}
	out := &StoreStrip{Visible: s.Visible, Items: make([]StoreStripItem, 0, len(s.Items))}
	for _, i := range s.Items {
		out.Items = append(out.Items, StoreStripItem{Text: i.Text, Icon: string(i.Icon), Kind: string(i.Kind), Target: string(i.Target), URL: i.URL})
	}
	return out
}

// StorePageStrip is the StorePageStrip schema.
type StorePageStrip struct {
	Items []StoreStripItem `json:"items"`
}

func newPageStrip(s *apportal.PageStrip) *StorePageStrip {
	if s == nil || len(s.Items) == 0 {
		return nil
	}
	out := &StorePageStrip{Items: make([]StoreStripItem, 0, len(s.Items))}
	for _, i := range s.Items {
		out.Items = append(out.Items, StoreStripItem{Text: i.Text, Icon: string(i.Icon), Kind: string(i.Kind), Target: string(i.Target), URL: i.URL})
	}
	return out
}

// StripRequest is the StoreStripRequest schema.
type StripRequest struct {
	Visible *bool            `json:"visible"`
	Items   []StoreStripItem `json:"items"`
}

func (r StripRequest) input(f *fields) portal.Strip {
	out := portal.Strip{Visible: need(f, r.Visible, "strip.visible")}
	for _, i := range needList(f, r.Items, "strip.items") {
		out.Items = append(out.Items, portal.StripItem{
			Text: i.Text, Icon: portal.StripIcon(i.Icon), Kind: portal.StripKind(i.Kind), Target: portal.SectionTarget(i.Target), URL: i.URL,
		})
	}
	return out
}

// CatalogDisplay is the CatalogDisplay schema.
type CatalogDisplay struct {
	Priority             string `json:"priority"`
	ShowCash             bool   `json:"showCash"`
	ShowInstallments     bool   `json:"showInstallments"`
	ShowInstallmentTotal bool   `json:"showInstallmentTotal"`
}

func newCatalogDisplay(d portal.CatalogDisplay) *CatalogDisplay {
	if d.IsZero() {
		return nil
	}
	return &CatalogDisplay{
		Priority: string(d.Priority), ShowCash: d.ShowCash, ShowInstallments: d.ShowInstallments, ShowInstallmentTotal: d.ShowInstallmentTotal,
	}
}

// CatalogDisplayRequest is the CatalogDisplay schema as a request: every
// key is required.
type CatalogDisplayRequest struct {
	Priority             *string `json:"priority"`
	ShowCash             *bool   `json:"showCash"`
	ShowInstallments     *bool   `json:"showInstallments"`
	ShowInstallmentTotal *bool   `json:"showInstallmentTotal"`
}

func (r CatalogDisplayRequest) input(f *fields) portal.CatalogDisplay {
	out := portal.CatalogDisplay{
		Priority: portal.PricePriority(need(f, r.Priority, "catalogDisplay.priority")),
		ShowCash: need(f, r.ShowCash, "catalogDisplay.showCash"), ShowInstallments: need(f, r.ShowInstallments, "catalogDisplay.showInstallments"),
		ShowInstallmentTotal: need(f, r.ShowInstallmentTotal, "catalogDisplay.showInstallmentTotal"),
	}
	if r.Priority != nil && out.Priority == "" {
		f.add("catalogDisplay.priority", "Escolha um destaque da lista.")
	}
	return out
}

// SocialLink is the SocialLink schema, and a social link of a footer
// request.
type SocialLink struct {
	Network string `json:"network"`
	URL     string `json:"url"`
}

// StoreFooter is the StoreFooter schema.
type StoreFooter struct {
	Visible     bool         `json:"visible"`
	ShowBrand   bool         `json:"showBrand"`
	ShowAbout   bool         `json:"showAbout"`
	ShowContact bool         `json:"showContact"`
	ShowSocial  bool         `json:"showSocial"`
	ShowImage   bool         `json:"showImage"`
	About       string       `json:"about,omitempty"`
	Email       string       `json:"email,omitempty"`
	Phone       string       `json:"phone,omitempty"`
	Social      []SocialLink `json:"social"`
	ImageMode   string       `json:"imageMode"`
	ImageFocal  *FocalPoint  `json:"imageFocalPoint,omitempty"`
	ImageShade  *int         `json:"imageShade,omitempty"`

	BannerTitle    string `json:"bannerTitle,omitempty"`
	BannerText     string `json:"bannerText,omitempty"`
	ShowHighlight  bool   `json:"showHighlight"`
	HighlightTitle string `json:"highlightTitle,omitempty"`
	HighlightText  string `json:"highlightText,omitempty"`
	HighlightNote  string `json:"highlightNote,omitempty"`
}

func newStoreFooter(f portal.Footer) *StoreFooter {
	if f.IsZero() {
		return nil
	}
	out := &StoreFooter{
		Visible: f.Visible, ShowBrand: f.ShowBrand, ShowAbout: f.ShowAbout, ShowContact: f.ShowContact,
		ShowSocial: f.ShowSocial, ShowImage: f.ShowImage, About: f.About, Email: f.Email, Phone: f.Phone,
		Social: make([]SocialLink, 0, len(f.Social)), ImageMode: string(f.ImageMode), ImageShade: f.ImageShade,
		BannerTitle: f.BannerTitle, BannerText: f.BannerText, ShowHighlight: f.ShowHighlight,
		HighlightTitle: f.HighlightTitle, HighlightText: f.HighlightText, HighlightNote: f.HighlightNote,
	}
	for _, l := range f.Social {
		out.Social = append(out.Social, SocialLink{Network: string(l.Network), URL: l.URL})
	}
	if f.ImageFocal != nil {
		out.ImageFocal = &FocalPoint{X: f.ImageFocal.X, Y: f.ImageFocal.Y}
	}
	return out
}

// FooterRequest is the StoreFooterRequest schema: the switches, the social
// list and the image mode are required. The banner words and the highlight
// (its switch included) are optional: absent is none, so a client written
// before them keeps working.
type FooterRequest struct {
	Visible     *bool              `json:"visible"`
	ShowBrand   *bool              `json:"showBrand"`
	ShowAbout   *bool              `json:"showAbout"`
	ShowContact *bool              `json:"showContact"`
	ShowSocial  *bool              `json:"showSocial"`
	ShowImage   *bool              `json:"showImage"`
	About       string             `json:"about"`
	Email       string             `json:"email"`
	Phone       string             `json:"phone"`
	Social      []SocialLink       `json:"social"`
	ImageMode   *string            `json:"imageMode"`
	ImageFocal  *FocalPointRequest `json:"imageFocalPoint"`
	ImageShade  *int               `json:"imageShade"`

	BannerTitle    string `json:"bannerTitle"`
	BannerText     string `json:"bannerText"`
	ShowHighlight  bool   `json:"showHighlight"`
	HighlightTitle string `json:"highlightTitle"`
	HighlightText  string `json:"highlightText"`
	HighlightNote  string `json:"highlightNote"`
}

func (r FooterRequest) input(f *fields) portal.Footer {
	out := portal.Footer{
		Visible: need(f, r.Visible, "footer.visible"), ShowBrand: need(f, r.ShowBrand, "footer.showBrand"),
		ShowAbout: need(f, r.ShowAbout, "footer.showAbout"), ShowContact: need(f, r.ShowContact, "footer.showContact"),
		ShowSocial: need(f, r.ShowSocial, "footer.showSocial"), ShowImage: need(f, r.ShowImage, "footer.showImage"),
		About: r.About, Email: r.Email, Phone: r.Phone, ImageShade: r.ImageShade,
		BannerTitle: r.BannerTitle, BannerText: r.BannerText, ShowHighlight: r.ShowHighlight,
		HighlightTitle: r.HighlightTitle, HighlightText: r.HighlightText, HighlightNote: r.HighlightNote,
		ImageMode: portal.FooterImageMode(need(f, r.ImageMode, "footer.imageMode")),
	}
	if r.ImageMode != nil && out.ImageMode == "" {
		f.add("footer.imageMode", "Escolha como usar a imagem.")
	}
	for _, l := range needList(f, r.Social, "footer.social") {
		out.Social = append(out.Social, portal.SocialLink{Network: portal.SocialNetwork(l.Network), URL: l.URL})
	}
	out.ImageFocal = r.ImageFocal.point(f, "footer.imageFocalPoint")
	return out
}

// point returns the focal point, nil when none was sent, recording an issue
// on field when an axis is missing.
func (p *FocalPointRequest) point(f *fields, field string) *portal.FocalPoint {
	if p == nil {
		return nil
	}
	if p.X == nil || p.Y == nil {
		f.add(field, "Informe os dois valores do ponto da foto.")
		return nil
	}
	return &portal.FocalPoint{X: *p.X, Y: *p.Y}
}

// StorePageContact is the contact of the StorePageFooter schema.
type StorePageContact struct {
	Email       string `json:"email,omitempty"`
	Phone       string `json:"phone,omitempty"`
	WhatsAppURL string `json:"whatsappUrl,omitempty"`
	Address     string `json:"address,omitempty"`
}

// StorePageFooterImage is the image of the StorePageFooter schema.
type StorePageFooterImage struct {
	URL        string      `json:"url"`
	Mode       string      `json:"mode"`
	FocalPoint *FocalPoint `json:"focalPoint,omitempty"`
	Shade      *int        `json:"shade,omitempty"`
	Title      string      `json:"title,omitempty"`
	Text       string      `json:"text,omitempty"`
}

// StorePageHighlight is the highlight of the StorePageFooter schema.
type StorePageHighlight struct {
	Title     string `json:"title,omitempty"`
	Text      string `json:"text,omitempty"`
	Fineprint string `json:"fineprint,omitempty"`
}

// StorePageFooter is the StorePageFooter schema: only the parts that are on
// and have something to show.
type StorePageFooter struct {
	Brand     bool                  `json:"brand"`
	About     string                `json:"about,omitempty"`
	Contact   *StorePageContact     `json:"contact,omitempty"`
	Social    []SocialLink          `json:"social"`
	Image     *StorePageFooterImage `json:"image,omitempty"`
	Highlight *StorePageHighlight   `json:"highlight,omitempty"`
}

// newPageFooter maps the footer of the page facts. The WhatsApp link is the
// page's own "Falar com a loja" link, whatsappURL; a contact or a footer
// left with nothing (a stored number that builds no link) is left out.
func newPageFooter(v *apportal.PageFooter, image *StorePhoto, whatsappURL string) *StorePageFooter {
	if v == nil {
		return nil
	}
	out := &StorePageFooter{Brand: v.Brand, About: v.About, Social: make([]SocialLink, 0, len(v.Social))}
	if c := v.Contact; c != nil {
		contact := StorePageContact{Email: c.Email, Phone: c.Phone, Address: c.Address}
		if c.WhatsApp {
			contact.WhatsAppURL = whatsappURL
		}
		if contact != (StorePageContact{}) {
			out.Contact = &contact
		}
	}
	for _, l := range v.Social {
		out.Social = append(out.Social, SocialLink{Network: string(l.Network), URL: l.URL})
	}
	if i := v.Image; i != nil && image != nil {
		out.Image = &StorePageFooterImage{URL: image.URL, Mode: string(i.Mode), Shade: i.Shade, Title: i.Title, Text: i.Text}
		if i.Focal != nil {
			out.Image.FocalPoint = &FocalPoint{X: i.Focal.X, Y: i.Focal.Y}
		}
	}
	if h := v.Highlight; h != nil {
		out.Highlight = &StorePageHighlight{Title: h.Title, Text: h.Text, Fineprint: h.Fineprint}
	}
	if !out.Brand && out.About == "" && out.Contact == nil && len(out.Social) == 0 && out.Image == nil && out.Highlight == nil {
		return nil
	}
	return out
}

// strictDoc decodes the value of a tri-state key into a new T, refusing
// unknown fields: nil when the key is absent, a pointer to the zero D when
// it is null (clear), and the converted value otherwise. A value of another
// shape records shapeMsg on field and returns nil.
func strictDoc[T, D any](f *fields, o Optional[json.RawMessage], field, shapeMsg string, convert func(T, *fields) D) *D {
	if !o.Set {
		return nil
	}
	var out D
	if o.Null {
		return &out
	}
	var req T
	dec := json.NewDecoder(bytes.NewReader(o.Value))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		f.add(field, shapeMsg)
		return nil
	}
	out = convert(req, f)
	return &out
}
