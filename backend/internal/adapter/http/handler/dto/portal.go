package dto

import (
	"bytes"
	"encoding/json"
	"time"

	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdminPortalPhoto is the AdminPortalPhoto schema: a logo or cover with a
// URL signed for the builder.
type AdminPortalPhoto struct {
	URL       string    `json:"url"`
	ExpiresAt time.Time `json:"expiresAt"`
}

func newAdminPhoto(p *apportal.SignedPhoto) *AdminPortalPhoto {
	if p == nil {
		return nil
	}
	return &AdminPortalPhoto{URL: p.URL, ExpiresAt: p.ExpiresAt.UTC()}
}

// StorefrontTemplate names the template in use.
type StorefrontTemplate struct {
	Key  portal.TemplateKey `json:"key"`
	Name string             `json:"name"`
}

// Storefront is the Storefront schema: Página da loja as the owner and
// admins edit it. The PIX key is theirs to see; it is never in a store page
// type.
type Storefront struct {
	Template          StorefrontTemplate  `json:"template"`
	Colour            portal.Colour       `json:"colour"`
	Logo              *AdminPortalPhoto   `json:"logo,omitempty"`
	Cover             *AdminPortalPhoto   `json:"cover,omitempty"`
	Sections          StoreSections       `json:"sections"`
	FilterAttributeID *shared.AttributeID `json:"filterAttributeId,omitempty"`
	Info              StoreInfo           `json:"info"`
	Pix               *Pix                `json:"pix,omitempty"`
	Published         bool                `json:"published"`
	// OnlinePaymentApproved is true while the store's Asaas account is
	// approved: the page then shows the Asaas Pix, not the PIX key above
	// (ADR 0039). False while online payment is off.
	OnlinePaymentApproved bool       `json:"onlinePaymentApproved"`
	PublishedAt           *time.Time `json:"publishedAt,omitempty"`
	Address               string     `json:"address"`
	Version               int        `json:"version"`
	// PresentationKey is the effective style, absent for Padrão. Hero is the
	// stored one, absent when empty (ADR 0036).
	PresentationKey portal.PresentationKey `json:"presentationKey,omitempty"`
	Hero            *StoreHero             `json:"hero,omitempty"`
	// The appearance settings as stored (ADR 0037), each absent while unset.
	FooterImage    *AdminPortalPhoto `json:"footerImage,omitempty"`
	Theme          *StoreTheme       `json:"theme,omitempty"`
	Header         *StoreHeader      `json:"header,omitempty"`
	Strip          *StoreStrip       `json:"strip,omitempty"`
	CatalogDisplay *CatalogDisplay   `json:"catalogDisplay,omitempty"`
	Footer         *StoreFooter      `json:"footer,omitempty"`
}

// FocalPoint is the CoverFocalPoint schema: percent of each axis, 0 to 100.
type FocalPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// StoreHero is the StoreHero schema: the "Capa" text over the cover photo.
// An absent title, text, cta or label means the store's default or no
// button; an absent shade the style's own; an absent panel none.
type StoreHero struct {
	Title      string           `json:"title,omitempty"`
	Text       string           `json:"text,omitempty"`
	CTA        portal.CTATarget `json:"cta,omitempty"`
	FocalPoint *FocalPoint      `json:"focalPoint,omitempty"`
	Label      string           `json:"label,omitempty"`
	Shade      *int             `json:"shade,omitempty"`
	Panel      bool             `json:"panel,omitempty"`
}

// newStoreHero maps a stored hero; the zero Hero is nil, so the key is left
// out.
func newStoreHero(h portal.Hero) *StoreHero {
	if h.Title == "" && h.Text == "" && h.CTA == "" && h.Focal == nil && h.Label == "" && h.Shade == nil && !h.Panel {
		return nil
	}
	out := &StoreHero{Title: h.Title, Text: h.Text, CTA: h.CTA, Label: h.Label, Shade: h.Shade, Panel: h.Panel}
	if h.Focal != nil {
		out.FocalPoint = &FocalPoint{X: h.Focal.X, Y: h.Focal.Y}
	}
	return out
}

// NewStorefront maps the builder's view; the address is built on the
// platform's domain.
func (u StoreOrigins) NewStorefront(v apportal.StorefrontView) Storefront {
	out := Storefront{
		Template: StorefrontTemplate{Key: v.Template.Key, Name: v.Template.Name}, Colour: v.Colour,
		Logo: newAdminPhoto(v.Logo), Cover: newAdminPhoto(v.Cover), Sections: newStoreSections(v.Sections),
		Info: newStoreInfo(v.Info), Published: v.Published, Address: u.Origin(v.Slug), Version: v.Version,
		PresentationKey: v.Presentation, Hero: newStoreHero(v.Hero), FooterImage: newAdminPhoto(v.FooterImage),
		Theme: newStoreTheme(v.Theme), Header: newStoreHeader(v.Header), Strip: newStoreStrip(v.Strip),
		CatalogDisplay: newCatalogDisplay(v.CatalogDisplay), Footer: newStoreFooter(v.Footer),
	}
	if !v.Filter.IsZero() {
		out.FilterAttributeID = &v.Filter
	}
	if v.Pix != nil && !v.Pix.Zero() {
		out.Pix = &Pix{Kind: v.Pix.Kind, Key: v.Pix.Value, Receiver: v.Pix.Receiver}
	}
	if v.PublishedAt != nil {
		t := v.PublishedAt.UTC()
		out.PublishedAt = &t
	}
	return out
}

// TemplateField is the "Serve em" field a template adds.
type TemplateField struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// Template is the Template schema.
type Template struct {
	Key               portal.TemplateKey `json:"key"`
	Name              string             `json:"name"`
	Words             StoreWords         `json:"words"`
	Categories        []string           `json:"categories"`
	Field             *TemplateField     `json:"field,omitempty"`
	SuggestedWorkflow *StatusWorkflowRef `json:"suggestedWorkflow,omitempty"`
	// Presentations are the page styles of the template, without Padrão.
	Presentations []TemplatePresentation `json:"presentations,omitempty"`
}

// TemplatePresentation is the TemplatePresentation schema.
type TemplatePresentation struct {
	Key  portal.PresentationKey `json:"key"`
	Name string                 `json:"name"`
}

func newWorkflowRef(w *apportal.WorkflowRefView) *StatusWorkflowRef {
	if w == nil {
		return nil
	}
	statuses := make([]OrderStatus, 0, len(w.Statuses))
	for _, s := range w.Statuses {
		statuses = append(statuses, OrderStatus{Key: string(s.Key), Label: s.Label, ClientLabel: s.ClientLabel, Phase: string(s.Phase)})
	}
	return &StatusWorkflowRef{ID: w.ID.String(), Version: w.Version, Name: w.Name, Statuses: statuses}
}

// NewTemplate maps a template.
func NewTemplate(t apportal.TemplateView) Template {
	out := Template{
		Key: t.Key, Name: t.Name, Words: NewStoreWords(t.Words), Categories: append([]string{}, t.Categories...),
		SuggestedWorkflow: newWorkflowRef(t.SuggestedWorkflow),
	}
	if t.Field != nil {
		out.Field = &TemplateField{Name: t.Field.Name, Values: append([]string{}, t.Field.Values...)}
	}
	for _, p := range t.Presentations {
		out.Presentations = append(out.Presentations, TemplatePresentation{Key: p.Key, Name: p.Name})
	}
	return out
}

// NewTemplateList maps the templates.
func NewTemplateList(in []apportal.TemplateView) List[Template] { return NewList(in, NewTemplate) }

// TemplateApplied is the TemplateApplied schema.
type TemplateApplied struct {
	Storefront        Storefront         `json:"storefront"`
	SuggestedWorkflow *StatusWorkflowRef `json:"suggestedWorkflow,omitempty"`
	PresentationReset bool               `json:"presentationReset,omitempty"`
}

// NewTemplateApplied maps the answer of "Usar este modelo".
func (u StoreOrigins) NewTemplateApplied(v apportal.TemplateApplied) TemplateApplied {
	return TemplateApplied{
		Storefront: u.NewStorefront(v.Storefront), SuggestedWorkflow: newWorkflowRef(v.SuggestedWorkflow),
		PresentationReset: v.PresentationReset,
	}
}

// NewPortalUpload maps the signed upload of a logo or cover.
func NewPortalUpload(t apportal.UploadTicket) PhotoUpload {
	headers := t.Headers
	if headers == nil {
		headers = map[string]string{}
	}
	return PhotoUpload{Key: t.Key, UploadURL: t.URL, Method: t.Method, Headers: headers, ExpiresAt: t.ExpiresAt.UTC()}
}

// UseTemplateRequest is PUT /admin/portal/template.
type UseTemplateRequest struct {
	Key     *string `json:"key"`
	Version *int    `json:"version"`
}

// Input returns the use case's input, or a ValidationError.
func (r UseTemplateRequest) Input() (apportal.UseTemplateInput, error) {
	var f fields
	raw := need(&f, r.Key, "key")
	in := apportal.UseTemplateInput{Version: needVersion(&f, r.Version)}
	if r.Key != nil {
		key, err := portal.ParseTemplateKey(raw)
		if err != nil {
			f.add("key", "Escolha um modelo da lista.")
		}
		in.Key = key
	}
	return in, f.err()
}

// PortalLookRequest is PUT /admin/portal/look. Every key but the colour and
// the version is tri-state: absent keeps the stored value, null clears it, a
// value sets it (ADR 0036, How it is saved; ADR 0037, API). They stay raw so
// a value of the wrong type is a field error and each decodes strictly.
type PortalLookRequest struct {
	Colour          *string                   `json:"colour"`
	PresentationKey Optional[json.RawMessage] `json:"presentationKey"`
	Hero            Optional[json.RawMessage] `json:"hero"`
	Theme           Optional[json.RawMessage] `json:"theme"`
	Header          Optional[json.RawMessage] `json:"header"`
	Strip           Optional[json.RawMessage] `json:"strip"`
	Footer          Optional[json.RawMessage] `json:"footer"`
	Version         *int                      `json:"version"`
}

// HeroRequest is the StoreHeroRequest schema. The text rules, the button's
// targets and the focal and shade ranges are the domain's.
type HeroRequest struct {
	Title      string             `json:"title"`
	Text       string             `json:"text"`
	CTA        string             `json:"cta"`
	FocalPoint *FocalPointRequest `json:"focalPoint"`
	Label      string             `json:"label"`
	Shade      *int               `json:"shade"`
	Panel      bool               `json:"panel"`
}

// FocalPointRequest is the CoverFocalPoint schema as a request: both axes
// are required.
type FocalPointRequest struct {
	X *int `json:"x"`
	Y *int `json:"y"`
}

const (
	msgPresentationShape = "Escolha um estilo da lista."
	msgHeroShape         = "Informe a capa com título, texto, botão e ponto da foto."
	msgThemeShape        = "Informe a combinação e as treze cores."
	msgHeaderShape       = "Informe o cabeçalho com a marca, os links e o carrinho."
	msgStripShape        = "Informe a faixa com os itens."
	msgFooterShape       = "Informe o rodapé com as partes e as redes."
	msgDisplayShape      = "Informe o destaque e o que mostrar dos preços."
)

// Input returns the use case's input, or a ValidationError.
func (r PortalLookRequest) Input() (apportal.LookInput, error) {
	var f fields
	raw := need(&f, r.Colour, "colour")
	in := apportal.LookInput{Version: needVersion(&f, r.Version)}
	if r.Colour != nil {
		c, err := portal.ParseColour(raw)
		if err != nil {
			f.add("colour", "Escolha uma das cores da lista.")
		}
		in.Colour = c
	}
	in.Presentation = r.presentation(&f)
	in.Hero = r.hero(&f)
	in.Theme = strictDoc(&f, r.Theme, "theme", msgThemeShape, themeInput)
	in.Header = strictDoc(&f, r.Header, "header", msgHeaderShape, HeaderRequest.input)
	in.Strip = strictDoc(&f, r.Strip, "strip", msgStripShape, StripRequest.input)
	in.Footer = strictDoc(&f, r.Footer, "footer", msgFooterShape, FooterRequest.input)
	return in, f.err()
}

// themeInput converts a theme request. An empty preset would make the zero
// Theme, which clears: here it is a missing field, never a way to clear.
func themeInput(t StoreTheme, f *fields) portal.Theme {
	if t.Preset == "" {
		f.add("theme.preset", "Escolha uma combinação da lista.")
	}
	return t.domain()
}

// presentation returns the style to set: nil when the key is absent, a
// pointer to Padrão (the empty key) for null or an empty string.
func (r PortalLookRequest) presentation(f *fields) *portal.PresentationKey {
	if !r.PresentationKey.Set {
		return nil
	}
	var key portal.PresentationKey
	if !r.PresentationKey.Null {
		var s string
		if err := json.Unmarshal(r.PresentationKey.Value, &s); err != nil {
			f.add("presentationKey", msgPresentationShape)
			return nil
		}
		parsed, err := portal.ParsePresentationKey(s)
		if err != nil {
			f.add("presentationKey", msgPresentationShape)
			return nil
		}
		key = parsed
	}
	return &key
}

// hero returns the hero to set: nil when the key is absent, a pointer to the
// zero Hero for null.
func (r PortalLookRequest) hero(f *fields) *portal.Hero {
	if !r.Hero.Set {
		return nil
	}
	var out portal.Hero
	if r.Hero.Null {
		return &out
	}
	var h HeroRequest
	dec := json.NewDecoder(bytes.NewReader(r.Hero.Value))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&h); err != nil {
		f.add("hero", msgHeroShape)
		return nil
	}
	out = portal.Hero{Title: h.Title, Text: h.Text, CTA: portal.CTATarget(h.CTA), Label: h.Label, Shade: h.Shade, Panel: h.Panel}
	if h.FocalPoint != nil {
		if out.Focal = h.FocalPoint.point(f, "hero.focalPoint"); out.Focal == nil {
			return nil
		}
	}
	return &out
}

// StoreSectionsRequest is the StoreSections schema as a request: every
// switch is required.
type StoreSectionsRequest struct {
	Kits     *bool `json:"kits"`
	Build    *bool `json:"build"`
	Tracking *bool `json:"tracking"`
}

// PortalSectionsRequest is PUT /admin/portal/sections. CatalogDisplay is
// tri-state, as the look's settings: absent keeps, null returns to the
// defaults (ADR 0037).
type PortalSectionsRequest struct {
	Sections          *StoreSectionsRequest     `json:"sections"`
	FilterAttributeID Optional[string]          `json:"filterAttributeId"`
	CatalogDisplay    Optional[json.RawMessage] `json:"catalogDisplay"`
	Version           *int                      `json:"version"`
}

// Input returns the use case's input, or a ValidationError.
func (r PortalSectionsRequest) Input() (apportal.SectionsInput, error) {
	var f fields
	in := apportal.SectionsInput{Version: needVersion(&f, r.Version)}
	if s := r.Sections; s == nil {
		f.add("sections", msgRequired)
	} else {
		in.Sections = portal.Sections{
			Kits: need(&f, s.Kits, "sections.kits"), Build: need(&f, s.Build, "sections.build"),
			Tracking: need(&f, s.Tracking, "sections.tracking"),
		}
	}
	needKey(&f, r.FilterAttributeID, "filterAttributeId")
	if raw, ok := nullable(r.FilterAttributeID); ok {
		in.Filter = parseID[shared.AttributeID](&f, raw, "filterAttributeId")
	}
	in.CatalogDisplay = strictDoc(&f, r.CatalogDisplay, "catalogDisplay", msgDisplayShape, CatalogDisplayRequest.input)
	return in, f.err()
}

// StoreInfoRequest is the StoreInfo schema as a request.
type StoreInfoRequest struct {
	Description   string           `json:"description"`
	Hours         string           `json:"hours"`
	PickupAddress string           `json:"pickupAddress"`
	Extra         []StoreInfoField `json:"extra"`
}

// PortalInfoRequest is PUT /admin/portal/info.
type PortalInfoRequest struct {
	Info    *StoreInfoRequest `json:"info"`
	Version *int              `json:"version"`
}

// Input returns the use case's input, or a ValidationError. The text rules
// (lengths, control characters, at most five fields) are the domain's.
func (r PortalInfoRequest) Input() (apportal.InfoInput, error) {
	var f fields
	in := apportal.InfoInput{Version: needVersion(&f, r.Version)}
	if i := r.Info; i == nil {
		f.add("info", msgRequired)
	} else {
		in.Info = portal.Info{Description: i.Description, Hours: i.Hours, PickupAddress: i.PickupAddress}
		for _, e := range needList(&f, i.Extra, "info.extra") {
			in.Info.Extra = append(in.Info.Extra, portal.InfoField{Title: e.Title, Text: e.Text})
		}
	}
	return in, f.err()
}

// PixRequest is the Pix schema as a request; the key is normalized and
// checked by the domain.
type PixRequest struct {
	Kind     string `json:"kind"`
	Key      string `json:"key"`
	Receiver string `json:"receiver"`
}

// PortalPixRequest is PUT /admin/portal/pix. A null pix removes the key.
type PortalPixRequest struct {
	Pix     Optional[json.RawMessage] `json:"pix"`
	Version *int                      `json:"version"`
}

// Input returns the use case's input, or a ValidationError.
func (r PortalPixRequest) Input() (apportal.PixInput, error) {
	var f fields
	in := apportal.PixInput{Version: needVersion(&f, r.Version)}
	needKey(&f, r.Pix, "pix")
	if raw, ok := nullable(r.Pix); ok {
		var p PixRequest
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil {
			f.add("pix", "Informe o tipo e a chave.")
		}
		in.Pix = &apportal.PixFields{Kind: p.Kind, Key: p.Key, Receiver: p.Receiver}
	}
	return in, f.err()
}

// PortalPhotoUploadRequest is POST /admin/portal/photo-uploads.
type PortalPhotoUploadRequest struct {
	Slot        *string `json:"slot"`
	ContentType *string `json:"contentType"`
}

// Input returns the slot and the upload request, or a ValidationError.
func (r PortalPhotoUploadRequest) Input() (PortalUpload, error) {
	var f fields
	slot := need(&f, r.Slot, "slot")
	out := PortalUpload{Request: apportal.UploadRequest{ContentType: need(&f, r.ContentType, "contentType")}}
	if r.Slot != nil {
		s, err := portal.ParsePhotoSlot(slot)
		if err != nil {
			f.add("slot", "Use logo, cover ou footer.")
		}
		out.Slot = s
	}
	return out, f.err()
}

// PortalUpload is a parsed photo upload request.
type PortalUpload struct {
	Slot    portal.PhotoSlot
	Request apportal.UploadRequest
}

// PortalPhotoRequest is PUT /admin/portal/photos/{slot}. A null key removes
// the photo.
type PortalPhotoRequest struct {
	Key     Optional[string] `json:"key"`
	Version *int             `json:"version"`
}

// Input returns the use case's input for slot, or a ValidationError.
func (r PortalPhotoRequest) Input(slot portal.PhotoSlot) (apportal.PhotoInput, error) {
	var f fields
	in := apportal.PhotoInput{Slot: slot, Version: needVersion(&f, r.Version)}
	needKey(&f, r.Key, "key")
	if key, ok := nullable(r.Key); ok {
		in.Key = &key
	}
	return in, f.err()
}
