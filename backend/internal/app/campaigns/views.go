package campaigns

import (
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Actor is a staff member by id and name.
type Actor struct {
	ID   shared.UserID
	Name string
}

// SignupStart is what the admin opens Meta's Embedded Signup with
// (docs/api/openapi.yaml, WhatsAppSignup). Nothing secret.
type SignupStart struct {
	AppID      string
	ConfigID   string
	APIVersion string
	State      string
	// Coexistence asks Meta to offer the WhatsApp Business app onboarding
	// (featureType whatsapp_business_app_onboarding).
	Coexistence        bool
	SessionInfoVersion string
}

// SignupInput is what Meta's popup answered (CompleteWhatsAppSignupRequest).
type SignupInput struct {
	State         string
	Code          string
	WABAID        string
	PhoneNumberID string
}

// AccountState is the WhatsAppAccount's state: none, connected or
// needs_reconnect.
type AccountState string

// AccountNone is a store that never connected, or disconnected.
const AccountNone AccountState = "none"

// AccountView is Configurações › Anúncios › "WhatsApp para campanhas"
// (docs/api/openapi.yaml, WhatsAppAccount). Never a token. With AccountNone
// only CostPerMessage is set.
type AccountView struct {
	State          AccountState
	Info           campaigns.NumberInfo
	Coexistence    bool
	CostPerMessage shared.Money
	ConnectedAt    time.Time
	CheckedAt      time.Time
}

// ButtonInput is a new template's button.
type ButtonInput struct {
	Label  string
	Target ads.Target
}

// NewTemplateInput is "Novo modelo".
type NewTemplateInput struct {
	Key    appshared.IdempotencyKey
	Name   string
	Body   string
	Button *ButtonInput
}

// TemplateView is a modelo de mensagem (docs/api/openapi.yaml,
// MessageTemplate). Staff data.
type TemplateView struct {
	ID              shared.ID
	Name            string
	MetaName        string
	Body            string
	Footer          string
	Preview         string
	UsesName        bool
	Button          *campaigns.Button
	Status          campaigns.TemplateStatus
	RejectionReason string
	OtherAccount    bool
	CreatedBy       *Actor
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// PreviewInput is the audience the campaign form counts, with the template
// picked, if any.
type PreviewInput struct {
	Audience campaigns.Audience
	Template shared.ID
}

// PreviewView is an audience's count and cost now (docs/api/openapi.yaml,
// AudiencePreview).
type PreviewView struct {
	Count          campaigns.Count
	CostPerMessage shared.Money
	EstimatedCost  shared.Money
	// MessagingLimit is 0 for no limit or no account (null in the API).
	MessagingLimit int
	SendingDays    int
}

// CampaignInput is "Nova campanha".
type CampaignInput struct {
	Name     string
	Template shared.ID
	Audience campaigns.Audience
}

// UpdateInput changes a draft at its version.
type UpdateInput struct {
	ID shared.ID
	CampaignInput
	Version int
}

// SendInput is "Enviar campanha": the recipients confirmed, at the
// campaign's version, under an Idempotency-Key.
type SendInput struct {
	ID       shared.ID
	Key      appshared.IdempotencyKey
	Version  int
	Expected int
}

// CancelInput is "Cancelar envio" at the campaign's version.
type CancelInput struct {
	ID      shared.ID
	Version int
}

// TemplateRef is a campaign's template, with its preview.
type TemplateRef struct {
	ID      shared.ID
	Name    string
	Status  campaigns.TemplateStatus
	Preview string
}

// Failures are why messages failed, by kind.
type Failures struct {
	NotOnWhatsApp, StoppedOffers, MetaLimit, Other int
}

// ResultsView is a started campaign's counts (docs/api/openapi.yaml,
// CampaignResults): never who.
type ResultsView struct {
	Count          campaigns.Count
	Waiting        int
	Sent           int
	Delivered      int
	Read           int
	Failed         int
	NotSent        int
	Stops          int
	CostPerMessage shared.Money
	EstimatedCost  shared.Money
	Failures       Failures
	UpdatedAt      time.Time
}

// CampaignView is one Campanha de WhatsApp (docs/api/openapi.yaml,
// Campaign and CampaignSummary). A draft carries Preview, a started one
// Results. Staff data, never on the store page (rule 7).
type CampaignView struct {
	ID         shared.ID
	Name       string
	Status     campaigns.CampaignStatus
	Template   TemplateRef
	Audience   campaigns.Audience
	Preview    *PreviewView
	Results    *ResultsView
	Issue      campaigns.Issue
	NextSendAt time.Time
	// WaitReason says why it waits for NextSendAt (window, daily_limit).
	WaitReason campaigns.WaitReason
	// SentSoFar is, while sending, how many messages were handed to Meta
	// ("Enviando: {n} de {total}").
	SentSoFar    int
	CancelReason campaigns.CancelReason
	CreatedBy    *Actor
	StartedBy    *Actor
	CancelledBy  *Actor
	StartedAt    time.Time
	FinishedAt   time.Time
	CreatedAt    time.Time
	Version      int
}

// OrderRef is a store page order by id and number.
type OrderRef struct {
	ID     shared.OrderID
	Number int
}

// ConsentView is one aceite of a history (docs/api/openapi.yaml,
// NewsConsent).
type ConsentView struct {
	Source      campaigns.ConsentSource
	GivenAt     time.Time
	GivenBy     *Actor
	Order       *OrderRef
	Lead        shared.ID
	ClosedAt    time.Time
	CloseSource campaigns.CloseSource
	ClosedBy    *Actor
}

// NewsView is "Novidades pelo WhatsApp" of one number (NewsConsentState).
type NewsView struct {
	Subscribed bool
	History    []ConsentView
}
