package portal

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// Inputs. Each write carries the version it read.

// UseTemplateInput is the body of PUT /admin/portal/template.
type UseTemplateInput struct {
	Key     portal.TemplateKey
	Version int
}

// LookInput is the body of PUT /admin/portal/look. Presentation and Hero are
// optional: nil keeps the stored value, a pointer to the empty key (Padrão)
// or to the zero Hero clears it (ADR 0036, How it is saved).
type LookInput struct {
	Colour       portal.Colour
	Presentation *portal.PresentationKey
	Hero         *portal.Hero
	Version      int
}

// SectionsInput is the body of PUT /admin/portal/sections. A zero Filter
// means no filter.
type SectionsInput struct {
	Sections portal.Sections
	Filter   shared.AttributeID
	Version  int
}

// InfoInput is the body of PUT /admin/portal/info.
type InfoInput struct {
	Info    portal.Info
	Version int
}

// PixFields is a PIX key as the owner typed it, before normalization.
type PixFields struct {
	Kind     string
	Key      string
	Receiver string
}

// PixInput is the body of PUT /admin/portal/pix. A nil Pix removes the key.
type PixInput struct {
	Pix     *PixFields
	Version int
}

// UploadRequest is the body of POST /admin/portal/photo-uploads, without the
// slot, which is its own argument.
type UploadRequest struct {
	ContentType string
}

// UploadTicket is where and how to upload one logo or cover. Key goes back
// in PhotoInput; Method, URL and Headers are the signed request.
type UploadTicket struct {
	Key       string
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// PhotoInput is the body of PUT /admin/portal/photos/{slot}: Key is what
// RequestPhotoUpload gave, or nil to remove the photo.
type PhotoInput struct {
	Slot    portal.PhotoSlot
	Key     *string
	Version int
}

// Views.

// SignedPhoto is a branding photo with a URL signed for the builder.
type SignedPhoto struct {
	URL       string
	ExpiresAt time.Time
}

// TemplateRef names the template in use.
type TemplateRef struct {
	Key  portal.TemplateKey
	Name string
}

// StorefrontView is the builder's view of the settings. Slug is for the
// page's address, which the HTTP layer builds with the platform's domain.
type StorefrontView struct {
	Template TemplateRef
	Colour   portal.Colour
	Logo     *SignedPhoto
	Cover    *SignedPhoto
	Sections portal.Sections
	// Filter is the zero id when the page has no filter.
	Filter      shared.AttributeID
	Info        portal.Info
	Pix         *portal.PixKey
	Published   bool
	PublishedAt *time.Time
	Slug        string
	Version     int
	// Presentation is the style the page is shown with: the empty key is
	// Padrão, and a stored key the registry no longer fits reads as Padrão
	// too. Hero is the stored one, shown to the owner even while the style
	// is Padrão (ADR 0036).
	Presentation portal.PresentationKey
	Hero         portal.Hero
}

// StatusView is one status of a suggested workflow.
type StatusView struct {
	Key         workflow.StatusKey
	Label       string
	ClientLabel string
	Phase       workflow.Phase
}

// WorkflowRefView is a status workflow preset at one version, with its
// statuses, for the settings screen's preview.
type WorkflowRefView struct {
	ID       shared.WorkflowID
	Version  int
	Name     string
	Statuses []StatusView
}

// PresentationView is one store page style of a template.
type PresentationView struct {
	Key  portal.PresentationKey
	Name string
}

// TemplateView is a niche template. SuggestedWorkflow is nil when the
// template suggests none, or its preset is gone. Presentations are the
// styles of the template's family in display order, without Padrão, which
// every template has and the screen lists first; they are empty for a
// template with no family.
type TemplateView struct {
	Key               portal.TemplateKey
	Name              string
	Words             portal.Words
	Categories        []string
	Field             *portal.TemplateField
	SuggestedWorkflow *WorkflowRefView
	Presentations     []PresentationView
}

// TemplateApplied is the answer of UseTemplate: the settings with the
// template in use, and the suggested status list when it differs from the
// store's. CurrentWorkflow is the store's own, for the comparison the
// screen shows. PresentationReset is true when the page had a style and the
// change of niche returned it to Padrão; the saved hero is kept (ADR 0036).
type TemplateApplied struct {
	Storefront        StorefrontView
	SuggestedWorkflow *WorkflowRefView
	CurrentWorkflow   WorkflowRef
	PresentationReset bool
}

// WorkflowRef names the status workflow a store's new orders take.
type WorkflowRef struct {
	ID      shared.WorkflowID
	Version int
	Name    string
}

// PageFilter is the page's "Filtro da página". It is cached with only
// AttributeID and Question; Name and Values come from the catalog on every
// read.
type PageFilter struct {
	AttributeID shared.AttributeID `json:"attributeId"`
	Question    string             `json:"question"`
	Name        string             `json:"name,omitempty"`
	Values      []FieldValue       `json:"values,omitempty"`
}

// FocalPointView is the hero's focal point in the page facts: percent of each
// axis, 0 to 100. The json tags are for the cache and the API.
type FocalPointView struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// PageHero is the "Capa" text of a published, styled page. An empty Title or
// Text means the page shows the store's name or description, an empty CTA
// no button, a nil Focal the centre of the cover (ADR 0036).
type PageHero struct {
	Title string           `json:"title,omitempty"`
	Text  string           `json:"text,omitempty"`
	CTA   portal.CTATarget `json:"cta,omitempty"`
	Focal *FocalPointView  `json:"focalPoint,omitempty"`
}

// PageFacts is what the store page shows of the settings. It has no PIX
// key and no internal setting. An unpublished page ("Loja em preparação")
// has only Published, Name, Words, Colour, the photos and WhatsAppPhone:
// Sections, Filter, Info and Hero stay empty (docs/api/openapi.yaml,
// getStorePage). PresentationKey is set whenever the store's style resolves,
// published or not; Hero only when the page is published and it does. A
// page cached before styles existed has neither and reads as Padrão. The
// json tags are for the cache.
type PageFacts struct {
	Published     bool             `json:"published"`
	Name          string           `json:"name"`
	Words         portal.Words     `json:"words"`
	Colour        portal.Colour    `json:"colour"`
	Logo          *shared.PhotoID  `json:"logo,omitempty"`
	Cover         *shared.PhotoID  `json:"cover,omitempty"`
	Sections      *portal.Sections `json:"sections,omitempty"`
	Filter        *PageFilter      `json:"filter,omitempty"`
	Info          *portal.Info     `json:"info,omitempty"`
	WhatsAppPhone string           `json:"whatsappPhone,omitempty"`
	// PresentationKey is empty for Padrão.
	PresentationKey portal.PresentationKey `json:"presentationKey,omitempty"`
	Hero            *PageHero              `json:"hero,omitempty"`
}

// ClientStore is a store as Minhas encomendas shows it: the name, the slug
// that builds its address, and the logo with a signed URL (nil for none).
type ClientStore struct {
	Tenant shared.TenantID
	Slug   string
	Name   string
	Logo   *SignedPhoto
}
