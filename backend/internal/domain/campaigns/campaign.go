package campaigns

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AudienceKind says who receives a campaign. Whatever the kind, only people
// with an open Consent are in it.
type AudienceKind string

// The audiences (ADR 0043).
const (
	// AudienceAllConsented is everyone with an open consent.
	AudienceAllConsented AudienceKind = "all_consented"
	// AudienceRecentCustomers is customers with an order in the last Days.
	AudienceRecentCustomers AudienceKind = "recent_customers"
	// AudienceLeads is Interessados in one LeadStatus.
	AudienceLeads AudienceKind = "leads"
)

// MaxRecentDays is the longest "last N days" of AudienceRecentCustomers.
const MaxRecentDays = 365

// Audience is who a campaign goes to. Days is used by
// AudienceRecentCustomers and LeadStatus by AudienceLeads; the other fields
// stay at their zero values.
type Audience struct {
	Kind       AudienceKind
	Days       int
	LeadStatus leads.Status
}

// Validate returns ErrInvalidAudience unless the kind is known and carries
// exactly its own parameter: 1 to 365 days for recent customers, a lead
// status for leads, nothing for all consented.
func (a Audience) Validate() error {
	switch a.Kind {
	case AudienceAllConsented:
		if a.Days == 0 && a.LeadStatus == "" {
			return nil
		}
	case AudienceRecentCustomers:
		if a.Days >= 1 && a.Days <= MaxRecentDays && a.LeadStatus == "" {
			return nil
		}
	case AudienceLeads:
		if _, err := leads.ParseStatus(string(a.LeadStatus)); err == nil && a.Days == 0 {
			return nil
		}
	}
	return ErrInvalidAudience
}

// CampaignStatus is where a campaign is: "Rascunho", "Enviando", "Enviada",
// "Cancelada".
type CampaignStatus string

// The campaign statuses. The strings are stored and sent in the API.
const (
	CampaignDraft     CampaignStatus = "draft"
	CampaignSending   CampaignStatus = "sending"
	CampaignSent      CampaignStatus = "sent"
	CampaignCancelled CampaignStatus = "cancelled"
)

// String returns the stored string.
func (s CampaignStatus) String() string { return string(s) }

// CanMoveTo reports whether a campaign may go from s to to in one step.
func (s CampaignStatus) CanMoveTo(to CampaignStatus) bool {
	switch s {
	case CampaignDraft:
		return to == CampaignSending || to == CampaignCancelled
	case CampaignSending:
		return to == CampaignSent || to == CampaignCancelled
	}
	return false
}

// CampaignSpec is what NewCampaign needs.
type CampaignSpec struct {
	TenantID   shared.TenantID
	ID         shared.ID
	Name       string
	TemplateID shared.ID
	Audience   Audience
}

// Campaign is one send of a template to an audience. Fields are unexported;
// the status changes only through its methods, and time comes in as an
// argument.
type Campaign struct {
	tenantID   shared.TenantID
	id         shared.ID
	name       string
	templateID shared.ID
	audience   Audience

	status     CampaignStatus
	recipients int
	startedAt  time.Time
	finishedAt time.Time
	createdAt  time.Time
}

// NewCampaign returns a draft campaign created at now. It returns a
// ValidationError on "name", ErrInvalidAudience for a bad audience, and an
// error that matches shared.ErrInvalid when the tenant, the id or the template
// is missing.
func NewCampaign(spec CampaignSpec, now time.Time) (*Campaign, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() || spec.TemplateID.IsZero() {
		return nil, fieldError("id", "Campanha sem loja, modelo ou identificador.")
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
		return nil, fieldError("name", "Dê um nome à campanha, com até 100 letras.")
	}
	if err := spec.Audience.Validate(); err != nil {
		return nil, err
	}
	return &Campaign{
		tenantID: spec.TenantID, id: spec.ID, name: name, templateID: spec.TemplateID,
		audience: spec.Audience, status: CampaignDraft, createdAt: now,
	}, nil
}

// Start moves a draft to sending, fixing the number of people it goes to at
// that moment. It returns a ValidationError on "recipients" when there is
// nobody to send to, and ErrInvalidTransition unless the campaign is a
// draft.
func (c *Campaign) Start(recipients int, now time.Time) error {
	if !c.status.CanMoveTo(CampaignSending) {
		return ErrInvalidTransition
	}
	if recipients < 1 {
		return fieldError("recipients", "Não há ninguém com aceite para receber esta campanha.")
	}
	c.status, c.recipients, c.startedAt = CampaignSending, recipients, now
	return nil
}

// Complete moves a sending campaign to sent. It returns
// ErrInvalidTransition from any other status.
func (c *Campaign) Complete(now time.Time) error { return c.finish(CampaignSent, now) }

// Cancel moves a draft or sending campaign to cancelled; what was already
// sent stays sent. It returns ErrInvalidTransition from sent or cancelled.
func (c *Campaign) Cancel(now time.Time) error { return c.finish(CampaignCancelled, now) }

func (c *Campaign) finish(to CampaignStatus, now time.Time) error {
	if !c.status.CanMoveTo(to) {
		return ErrInvalidTransition
	}
	c.status, c.finishedAt = to, now
	return nil
}

// TenantID returns the store.
func (c *Campaign) TenantID() shared.TenantID { return c.tenantID }

// ID returns the campaign's id.
func (c *Campaign) ID() shared.ID { return c.id }

// Name returns the store's label for the campaign.
func (c *Campaign) Name() string { return c.name }

// TemplateID returns the template that is sent.
func (c *Campaign) TemplateID() shared.ID { return c.templateID }

// Audience returns who the campaign goes to.
func (c *Campaign) Audience() Audience { return c.audience }

// Status returns where the campaign is.
func (c *Campaign) Status() CampaignStatus { return c.status }

// Recipients returns how many people it was started for, 0 for a draft.
func (c *Campaign) Recipients() int { return c.recipients }

// StartedAt returns when sending began, or the zero time.
func (c *Campaign) StartedAt() time.Time { return c.startedAt }

// FinishedAt returns when it was completed or cancelled, or the zero time.
func (c *Campaign) FinishedAt() time.Time { return c.finishedAt }

// CreatedAt returns when the draft was made.
func (c *Campaign) CreatedAt() time.Time { return c.createdAt }
