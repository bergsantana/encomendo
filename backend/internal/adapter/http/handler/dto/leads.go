package dto

import (
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// NamedRef is the Reference schema: a row of the store with its name.
type NamedRef struct {
	ID   shared.ID `json:"id"`
	Name string    `json:"name"`
}

func namedRef(r *appleads.Ref) *NamedRef {
	if r == nil {
		return nil
	}
	return &NamedRef{ID: r.ID, Name: r.Name}
}

// LeadSource is the LeadSource schema.
type LeadSource struct {
	Kind string    `json:"kind"`
	Ad   *NamedRef `json:"ad,omitempty"`
}

// LeadSummary is the LeadSummary schema: the person's data are left out
// once erased. Staff data; never on the store page (rule 7).
type LeadSummary struct {
	ID             shared.ID  `json:"id"`
	Status         string     `json:"status"`
	Anonymized     bool       `json:"anonymized"`
	Name           string     `json:"name,omitempty"`
	Phone          string     `json:"phone,omitempty"`
	WhatsAppURL    string     `json:"whatsappUrl,omitempty"`
	Source         LeadSource `json:"source"`
	LastActivityAt time.Time  `json:"lastActivityAt"`
	CreatedAt      time.Time  `json:"createdAt"`
	Version        int        `json:"version"`
}

// NewLeadSummary maps one row of "Interessados".
func NewLeadSummary(v appleads.Summary) LeadSummary {
	return LeadSummary{
		ID: v.ID, Status: string(v.Status), Anonymized: v.Anonymized, Name: v.Name, Phone: v.Phone,
		WhatsAppURL: v.WhatsAppURL, Source: LeadSource{Kind: string(v.Source.Kind), Ad: namedRef(v.Source.Ad)},
		LastActivityAt: v.LastActivityAt.UTC(), CreatedAt: v.CreatedAt.UTC(), Version: v.Version,
	}
}

// LeadAnswer is the LeadAnswer schema.
type LeadAnswer struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// LeadEntry is the LeadEntry schema: only the fields its kind has.
type LeadEntry struct {
	Kind    string       `json:"kind"`
	At      time.Time    `json:"at"`
	By      *Actor       `json:"by,omitempty"`
	Ad      *NamedRef    `json:"ad,omitempty"`
	Answers []LeadAnswer `json:"answers,omitempty"`
	OptIn   *bool        `json:"optIn,omitempty"`
	From    string       `json:"from,omitempty"`
	To      string       `json:"to,omitempty"`
	Order   *OrderRef    `json:"order,omitempty"`
	Text    string       `json:"text,omitempty"`
}

func newLeadEntry(e appleads.EntryView) LeadEntry {
	out := LeadEntry{
		Kind: string(e.Kind), At: e.At.UTC(), Ad: namedRef(e.Ad), OptIn: e.OptIn, From: string(e.From), To: string(e.To),
		Text: e.Text, Order: orderRef(e.Order),
	}
	if e.By != nil {
		out.By = &Actor{ID: e.By.ID, Name: e.By.Name}
	}
	for _, a := range e.Answers {
		out.Answers = append(out.Answers, LeadAnswer(a))
	}
	return out
}

func orderRef(o *appleads.OrderRef) *OrderRef {
	if o == nil {
		return nil
	}
	return &OrderRef{OrderID: o.ID, OrderNumber: o.Number}
}

// Lead is the Lead schema: one Interessado with its newest entries.
type Lead struct {
	LeadSummary
	Email            string            `json:"email,omitempty"`
	Customer         *NamedRef         `json:"customer,omitempty"`
	Order            *OrderRef         `json:"order,omitempty"`
	AnonymizesOn     *shared.CivilDate `json:"anonymizesOn,omitempty"`
	AnonymizedAt     *time.Time        `json:"anonymizedAt,omitempty"`
	Entries          []LeadEntry       `json:"entries"`
	EntriesTruncated bool              `json:"entriesTruncated"`
}

// NewLead maps one Interessado.
func NewLead(v appleads.View) Lead {
	out := Lead{
		LeadSummary: NewLeadSummary(v.Summary), Email: v.Email, Customer: namedRef(v.Customer), Order: orderRef(v.Order),
		AnonymizesOn: v.AnonymizesOn, Entries: make([]LeadEntry, 0, len(v.Entries)), EntriesTruncated: v.EntriesTruncated,
	}
	if v.AnonymizedAt != nil {
		at := v.AnonymizedAt.UTC()
		out.AnonymizedAt = &at
	}
	for _, e := range v.Entries {
		out.Entries = append(out.Entries, newLeadEntry(e))
	}
	return out
}

// LeadsToday is the LeadsToday schema.
type LeadsToday struct {
	NewCount int `json:"newCount"`
}

// NewLeadRequest is the NewLeadRequest schema.
type NewLeadRequest struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Email string `json:"email"`
	Note  string `json:"note"`
}

// Input returns "Novo interessado"'s input; the domain checks the fields.
func (r NewLeadRequest) Input() (appleads.NewInput, error) {
	return appleads.NewInput(r), nil
}

// UpdateLeadRequest is the UpdateLeadRequest schema; a null or empty
// e-mail removes it.
type UpdateLeadRequest struct {
	Name    string  `json:"name"`
	Email   *string `json:"email"`
	Version int     `json:"version"`
}

// Input returns "Corrigir dados"'s input for the lead id.
func (r UpdateLeadRequest) Input(id shared.ID) (appleads.CorrectInput, error) {
	in := appleads.CorrectInput{ID: id, Name: r.Name, Version: r.Version}
	if r.Email != nil {
		in.Email = *r.Email
	}
	return in, nil
}

// LeadStatusRequest is the LeadStatusRequest schema.
type LeadStatusRequest struct {
	Status  string `json:"status"`
	Version int    `json:"version"`
}

// Input returns "Mudar status"'s input; "new" or an unknown status is the
// domain's ValidationError on "status".
func (r LeadStatusRequest) Input(id shared.ID) (appleads.MoveInput, error) {
	return appleads.MoveInput{ID: id, Status: leads.Status(r.Status), Version: r.Version}, nil
}

// LeadNoteRequest is the LeadNoteRequest schema.
type LeadNoteRequest struct {
	Text string `json:"text"`
}

// AdsSettings is the AdsSettings schema.
type AdsSettings struct {
	PrivacyURL               string `json:"privacyUrl,omitempty"`
	PrivacyPageURL           string `json:"privacyPageUrl"`
	FormPrivacyURL           string `json:"formPrivacyUrl"`
	PrivacyPageNeedsWhatsApp bool   `json:"privacyPageNeedsWhatsapp"`
	Version                  int    `json:"version"`
}

// NewAdsSettings maps Configurações › Anúncios, "Privacidade".
func NewAdsSettings(v appads.SettingsView) AdsSettings {
	return AdsSettings{
		PrivacyURL: v.PrivacyURL, PrivacyPageURL: v.PrivacyPageURL, FormPrivacyURL: v.FormPrivacyURL,
		PrivacyPageNeedsWhatsApp: v.PageNeedsWhatsApp, Version: v.Version,
	}
}

// AdsSettingsInput is the AdsSettingsInput schema; a null link removes it.
type AdsSettingsInput struct {
	PrivacyURL *string `json:"privacyUrl"`
	Version    int     `json:"version"`
}

// Input returns "Salvar"'s input; the link is checked by the use case.
func (r AdsSettingsInput) Input() (appads.SettingsInput, error) {
	return appads.SettingsInput{PrivacyURL: r.PrivacyURL, Version: r.Version}, nil
}

// LeadVersionRequest is the VersionRequest schema of "Apagar dados".
type LeadVersionRequest struct {
	Version int `json:"version"`
}

// StorePrivacy is the StorePrivacy schema: only what the notice shows.
type StorePrivacy struct {
	StoreName       string           `json:"storeName"`
	CNPJ            string           `json:"cnpj,omitempty"`
	WhatsApp        string           `json:"whatsapp,omitempty"`
	WhatsAppURL     string           `json:"whatsappUrl,omitempty"`
	Email           string           `json:"email,omitempty"`
	UpdatedOn       shared.CivilDate `json:"updatedOn"`
	RetentionMonths int              `json:"retentionMonths"`
}

// NewStorePrivacy maps the notice's data.
func NewStorePrivacy(v appleads.PrivacyView) StorePrivacy {
	return StorePrivacy{
		StoreName: v.StoreName, CNPJ: v.CNPJ, WhatsApp: v.WhatsApp, WhatsAppURL: v.WhatsAppURL, Email: v.Email,
		UpdatedOn: v.UpdatedOn, RetentionMonths: v.RetentionMonths,
	}
}
