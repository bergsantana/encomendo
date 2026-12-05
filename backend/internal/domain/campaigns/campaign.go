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
	// AudienceAllConsented is "Todos que aceitaram receber novidades".
	AudienceAllConsented AudienceKind = "all_consented"
	// AudienceRecentCustomers is the customers with an order in the last N
	// days.
	AudienceRecentCustomers AudienceKind = "recent_customers"
	// AudienceLeads is "Interessados" in one status.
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

// Validate returns a ValidationError on audience, audience.days or
// audience.leadStatus, with the contract's message, unless the kind is known
// and carries exactly its own parameter: 1 to 365 days for recent customers,
// a lead status for leads, nothing for all consented. Each error also
// matches ErrInvalidAudience.
func (a Audience) Validate() error {
	switch a.Kind {
	case AudienceAllConsented:
		if a.Days == 0 && a.LeadStatus == "" {
			return nil
		}
	case AudienceRecentCustomers:
		if a.LeadStatus != "" {
			break
		}
		if a.Days < 1 || a.Days > MaxRecentDays {
			return audienceError("audience.days", "Informe de 1 a 365 dias.")
		}
		return nil
	case AudienceLeads:
		if a.Days != 0 {
			break
		}
		if _, err := leads.ParseStatus(string(a.LeadStatus)); err != nil {
			return audienceError("audience.leadStatus", "Escolha o status dos interessados.")
		}
		return nil
	}
	return audienceError("audience", "Escolha quem recebe.")
}

// audienceError is a ValidationError that also matches ErrInvalidAudience.
type audienceErr struct{ v error }

func (e audienceErr) Error() string   { return e.v.Error() }
func (e audienceErr) Unwrap() []error { return []error{e.v, ErrInvalidAudience} }

func audienceError(field, message string) error { return audienceErr{v: fieldError(field, message)} }

// CampaignStatus is where a campaign is: "Rascunho", "Enviando", "Enviada",
// "Cancelada".
type CampaignStatus string

// The statuses of a campaign.
const (
	CampaignDraft     CampaignStatus = "draft"
	CampaignSending   CampaignStatus = "sending"
	CampaignSent      CampaignStatus = "sent"
	CampaignCancelled CampaignStatus = "cancelled"
)

// ParseCampaignStatus returns the status named s, or ErrInvalidTransition's
// sibling ErrInvalidRecord for an unknown one.
func ParseCampaignStatus(s string) (CampaignStatus, error) {
	switch st := CampaignStatus(s); st {
	case CampaignDraft, CampaignSending, CampaignSent, CampaignCancelled:
		return st, nil
	}
	return "", ErrInvalidRecord
}

// String returns the status key.
func (s CampaignStatus) String() string { return string(s) }

// CanMoveTo reports whether a campaign may move from s to to: a draft
// starts sending (a draft is deleted, never cancelled), and a sending one is
// sent or cancelled.
func (s CampaignStatus) CanMoveTo(to CampaignStatus) bool {
	switch s {
	case CampaignDraft:
		return to == CampaignSending
	case CampaignSending:
		return to == CampaignSent || to == CampaignCancelled
	}
	return false
}

// CancelReason is why a campaign was cancelled.
type CancelReason string

// The reasons (docs/api/openapi.yaml, Campaign.cancelReason).
const (
	// CancelStaff is "Cancelar envio" by a member.
	CancelStaff CancelReason = "staff"
	// CancelWhatsAppDisconnected is the WhatsApp disconnected, or another
	// account connected in its place.
	CancelWhatsAppDisconnected CancelReason = "whatsapp_disconnected"
	// CancelTemplateDisabled is Meta disabling the template.
	CancelTemplateDisabled CancelReason = "template_disabled"
	// CancelStalled is the system cancelling a campaign that made no
	// progress for StalledAfter, whatever held it (an issue, a suspended
	// store). It lets the recipients reach their 30-day erasure.
	CancelStalled CancelReason = "stalled"
	// CancelPlan is the system cancelling a campaign because the store's
	// plan no longer includes Campanhas de WhatsApp: a downgrade, or the
	// trial's end on Básico (ADR 0049 section 9, C13).
	CancelPlan CancelReason = "plan"
	// CancelStoreSuspended is the system cancelling a campaign because the
	// store became unpaid: a suspension, or a cancel taking effect (ADR 0049
	// section 9).
	CancelStoreSuspended CancelReason = "store_suspended"
)

// StalledAfter is how long a sending campaign may go without progress, the
// last person sent or the start when none was, before the system cancels it
// (ADR 0043, phase 5). Without it a campaign held for good would keep its
// recipients' numbers for good, because the 30-day erasure counts from the
// end.
const StalledAfter = 30 * 24 * time.Hour

// Issue is what stops a sending campaign until it is fixed; the send goes
// on by itself once it is.
type Issue string

// The issues (docs/api/openapi.yaml, Campaign.issue).
const (
	IssueNone              Issue = ""
	IssueWhatsAppReconnect Issue = "whatsapp_reconnect"
	IssueBilling           Issue = "billing"
	IssueTemplatePaused    Issue = "template_paused"
)

// WaitReason is why a sending campaign waits for its next send.
type WaitReason string

// The reasons (docs/api/openapi.yaml, Campaign.waitReason).
const (
	WaitNone WaitReason = ""
	// WaitWindow is outside 9h to 20h in the store's time zone.
	WaitWindow WaitReason = "window"
	// WaitDailyLimit is Meta's 24-hour messaging limit.
	WaitDailyLimit WaitReason = "daily_limit"
)

// CampaignSpec is a new draft.
type CampaignSpec struct {
	TenantID   shared.TenantID
	ID         shared.ID
	Name       string
	TemplateID shared.ID
	Audience   Audience
	CreatedBy  shared.UserID
}

// StartSpec is what a campaign fixes when it starts: who it reaches, the
// price per message of the moment and the member who sent it.
type StartSpec struct {
	Count Count
	Rate  shared.Money
	By    shared.UserID
}

// Campaign is one Campanha de WhatsApp: a template sent to an audience of
// people with an open aceite, once each (ADR 0043, phase 5).
type Campaign struct {
	tenantID   shared.TenantID
	id         shared.ID
	name       string
	templateID shared.ID
	audience   Audience
	createdBy  shared.UserID

	status       CampaignStatus
	count        Count
	rate         shared.Money
	startedBy    shared.UserID
	cancelledBy  shared.UserID
	cancelReason CancelReason
	issue        Issue
	nextSendAt   time.Time
	waitReason   WaitReason
	startedAt    time.Time
	finishedAt   time.Time
	createdAt    time.Time
	version      int
}

// NewCampaign checks a new draft. It returns a ValidationError on name
// ("Dê um nome à campanha, com até 100 letras."), templateId ("Escolha um
// modelo."), the audience's fields, or id for a missing store, id or author.
func NewCampaign(spec CampaignSpec, now time.Time) (*Campaign, error) {
	if spec.TenantID.IsZero() || spec.ID.IsZero() || spec.CreatedBy.IsZero() {
		return nil, fieldError("id", "Campanha sem loja, identificador ou membro que a criou.")
	}
	name, err := checkCampaign(spec.Name, spec.TemplateID, spec.Audience)
	if err != nil {
		return nil, err
	}
	return &Campaign{
		tenantID: spec.TenantID, id: spec.ID, name: name, templateID: spec.TemplateID, audience: spec.Audience,
		createdBy: spec.CreatedBy, status: CampaignDraft, createdAt: now,
	}, nil
}

func checkCampaign(name string, template shared.ID, a Audience) (string, error) {
	name = strings.TrimSpace(name)
	var errs []error
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) {
		errs = append(errs, fieldError("name", "Dê um nome à campanha, com até 100 letras."))
	}
	if template.IsZero() {
		errs = append(errs, fieldError("templateId", "Escolha um modelo."))
	}
	if err := a.Validate(); err != nil {
		errs = append(errs, err)
	}
	return name, shared.MergeValidation(errs...)
}

// Update changes a draft's name, template and audience, checked as in
// NewCampaign. A campaign that started is ErrInvalidTransition.
func (c *Campaign) Update(name string, template shared.ID, a Audience) error {
	if c.status != CampaignDraft {
		return ErrInvalidTransition
	}
	clean, err := checkCampaign(name, template, a)
	if err != nil {
		return err
	}
	c.name, c.templateID, c.audience = clean, template, a
	return nil
}

// Start moves the draft to sending at now, fixing who it reaches and the
// price per message. It returns ErrInvalidTransition unless it is a draft, a
// ValidationError on audience when nobody is to receive it ("Não há ninguém
// com aceite para receber esta campanha."), and on id for no member or a
// negative price.
func (c *Campaign) Start(spec StartSpec, now time.Time) error {
	if !c.status.CanMoveTo(CampaignSending) {
		return ErrInvalidTransition
	}
	if spec.Count.Recipients() < 1 {
		return fieldError("audience", "Não há ninguém com aceite para receber esta campanha.")
	}
	if spec.By.IsZero() || spec.Rate.IsNegative() || spec.Rate.Currency() == "" {
		return fieldError("id", "O envio não diz quem enviou ou o preço por mensagem.")
	}
	c.status, c.count, c.rate, c.startedBy, c.startedAt = CampaignSending, spec.Count, spec.Rate, spec.By, now
	return nil
}

// Complete marks a sending campaign sent to everyone at now.
func (c *Campaign) Complete(now time.Time) error {
	if !c.status.CanMoveTo(CampaignSent) {
		return ErrInvalidTransition
	}
	c.status, c.finishedAt, c.issue, c.nextSendAt, c.waitReason = CampaignSent, now, IssueNone, time.Time{}, WaitNone
	return nil
}

// Cancel stops a sending campaign at now, for reason. by is the member for
// CancelStaff (required) and zero for the system's reasons. It returns
// ErrInvalidTransition unless it is sending, and a ValidationError for an
// unknown reason or a member that does not match it.
func (c *Campaign) Cancel(reason CancelReason, by shared.UserID, now time.Time) error {
	if !c.status.CanMoveTo(CampaignCancelled) {
		return ErrInvalidTransition
	}
	switch reason {
	case CancelStaff:
		if by.IsZero() {
			return fieldError("cancelledBy", "O cancelamento não diz quem cancelou.")
		}
	case CancelWhatsAppDisconnected, CancelTemplateDisabled, CancelStalled, CancelPlan, CancelStoreSuspended:
		if !by.IsZero() {
			return fieldError("cancelledBy", "O sistema cancela sem um membro.")
		}
	default:
		return fieldError("cancelReason", "Motivo de cancelamento desconhecido.")
	}
	c.status, c.cancelReason, c.cancelledBy, c.finishedAt = CampaignCancelled, reason, by, now
	c.issue, c.nextSendAt, c.waitReason = IssueNone, time.Time{}, WaitNone
	return nil
}

// Stalled reports whether a sending campaign made no progress for more than
// StalledAfter at now. Its progress is lastSent, the time Meta accepted the
// last person of the campaign (zero when none), or the start when that is
// later or nobody was sent. Whatever holds it does not matter: a billing
// issue, a paused template or a suspended store all stall it alike.
func (c *Campaign) Stalled(lastSent, now time.Time) bool {
	if c.status != CampaignSending {
		return false
	}
	progress := c.startedAt
	if lastSent.After(progress) {
		progress = lastSent
	}
	return now.Sub(progress) > StalledAfter
}

// Hold records what stops the send now, or IssueNone once it is fixed, and
// reports whether it changed. Only a sending campaign holds an issue.
func (c *Campaign) Hold(issue Issue) bool {
	if c.status != CampaignSending || c.issue == issue {
		return false
	}
	c.issue = issue
	return true
}

// WaitUntil records the next time the send may go on and why (the next 9h,
// or the end of Meta's 24-hour limit), or a zero time to send now, and
// reports whether it changed. A zero time drops the reason.
func (c *Campaign) WaitUntil(t time.Time, why WaitReason) bool {
	if t.IsZero() {
		why = WaitNone
	}
	if c.status != CampaignSending || (c.nextSendAt.Equal(t) && c.waitReason == why) {
		return false
	}
	c.nextSendAt, c.waitReason = t, why
	return true
}

// TenantID returns the store.
func (c *Campaign) TenantID() shared.TenantID { return c.tenantID }

// ID returns the campaign's id.
func (c *Campaign) ID() shared.ID { return c.id }

// Name returns its name.
func (c *Campaign) Name() string { return c.name }

// TemplateID returns its template.
func (c *Campaign) TemplateID() shared.ID { return c.templateID }

// Audience returns who it goes to.
func (c *Campaign) Audience() Audience { return c.audience }

// CreatedBy returns the member who made the draft.
func (c *Campaign) CreatedBy() shared.UserID { return c.createdBy }

// Status returns where it is.
func (c *Campaign) Status() CampaignStatus { return c.status }

// Count returns who it reached when it started; zero for a draft.
func (c *Campaign) Count() Count { return c.count }

// Recipients returns how many people it is sent to.
func (c *Campaign) Recipients() int { return c.count.Recipients() }

// Rate returns the price per delivered message fixed at the start.
func (c *Campaign) Rate() shared.Money { return c.rate }

// StartedBy returns who sent it.
func (c *Campaign) StartedBy() shared.UserID { return c.startedBy }

// CancelledBy returns who cancelled it, for CancelStaff.
func (c *Campaign) CancelledBy() shared.UserID { return c.cancelledBy }

// CancelReason returns why it was cancelled.
func (c *Campaign) CancelReason() CancelReason { return c.cancelReason }

// Issue returns what stops the send now.
func (c *Campaign) Issue() Issue { return c.issue }

// NextSendAt returns when the send goes on; zero when it may go now.
func (c *Campaign) NextSendAt() time.Time { return c.nextSendAt }

// WaitReason returns why it waits for NextSendAt.
func (c *Campaign) WaitReason() WaitReason { return c.waitReason }

// StartedAt returns when it started.
func (c *Campaign) StartedAt() time.Time { return c.startedAt }

// FinishedAt returns when it was sent to everyone or cancelled.
func (c *Campaign) FinishedAt() time.Time { return c.finishedAt }

// CreatedAt returns when the draft was made.
func (c *Campaign) CreatedAt() time.Time { return c.createdAt }

// Version returns the version for optimistic locking: 0 until stored.
func (c *Campaign) Version() int { return c.version }

// CampaignRecord is the stored form of a Campaign.
type CampaignRecord struct {
	CampaignSpec
	Status       CampaignStatus
	Count        Count
	Rate         shared.Money
	StartedBy    shared.UserID
	CancelledBy  shared.UserID
	CancelReason CancelReason
	Issue        Issue
	NextSendAt   time.Time
	WaitReason   WaitReason
	StartedAt    time.Time
	FinishedAt   time.Time
	CreatedAt    time.Time
	Version      int
}

// Record returns the stored form.
func (c *Campaign) Record() CampaignRecord {
	return CampaignRecord{
		CampaignSpec: CampaignSpec{
			TenantID: c.tenantID, ID: c.id, Name: c.name, TemplateID: c.templateID, Audience: c.audience, CreatedBy: c.createdBy,
		},
		Status: c.status, Count: c.count, Rate: c.rate, StartedBy: c.startedBy, CancelledBy: c.cancelledBy,
		CancelReason: c.cancelReason, Issue: c.issue, NextSendAt: c.nextSendAt, WaitReason: c.waitReason, StartedAt: c.startedAt,
		FinishedAt: c.finishedAt, CreatedAt: c.createdAt, Version: c.version,
	}
}

// RestoreCampaign rebuilds a stored campaign. A record that a draft would
// refuse, an unknown status, a version below 1, or a started campaign with
// no start, is ErrInvalidRecord. The authors may be gone (zero) once stored.
func RestoreCampaign(r CampaignRecord) (*Campaign, error) {
	if r.TenantID.IsZero() || r.ID.IsZero() || r.Version < 1 {
		return nil, ErrInvalidRecord
	}
	if _, err := checkCampaign(r.Name, r.TemplateID, r.Audience); err != nil {
		return nil, ErrInvalidRecord
	}
	if _, err := ParseCampaignStatus(string(r.Status)); err != nil || (r.Status != CampaignDraft && r.StartedAt.IsZero()) {
		return nil, ErrInvalidRecord
	}
	return &Campaign{
		tenantID: r.TenantID, id: r.ID, name: strings.TrimSpace(r.Name), templateID: r.TemplateID, audience: r.Audience,
		createdBy: r.CreatedBy, status: r.Status, count: r.Count, rate: r.Rate, startedBy: r.StartedBy,
		cancelledBy: r.CancelledBy, cancelReason: r.CancelReason, issue: r.Issue, nextSendAt: r.NextSendAt,
		waitReason: r.WaitReason,
		startedAt:  r.StartedAt, finishedAt: r.FinishedAt, createdAt: r.CreatedAt, version: r.Version,
	}, nil
}
