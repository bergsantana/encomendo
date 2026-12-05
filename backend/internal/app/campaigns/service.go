package campaigns

import (
	"context"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SignupTTL is how long a started Embedded Signup waits for its completion.
const SignupTTL = 10 * time.Minute

// tokenSlot names the store's WhatsApp token in the vault's bind, so a
// ciphertext of another kind of secret, or of another store, never opens as
// it.
const tokenSlot = "whatsapp-access"

// TokenBind returns the bind a Vault seals and opens a store's WhatsApp token
// with: the tenant id bytes, then the slot name.
func TokenBind(tenant shared.TenantID) []byte {
	return append(append([]byte{}, tenant[:]...), tokenSlot...)
}

// Config is what the server's settings give the campaigns context.
type Config struct {
	// AppID is META_APP_ID and ConfigID META_WHATSAPP_CONFIG_ID, the Facebook
	// Login for Business configuration of Embedded Signup; APIVersion is
	// META_API_VERSION.
	AppID      string
	ConfigID   string
	APIVersion string
	// Coexistence is META_WHATSAPP_COEXISTENCE: offer the WhatsApp Business
	// app onboarding in Embedded Signup.
	Coexistence bool
	// Rate is WHATSAPP_MARKETING_RATE_CENTS in BRL: the estimate per
	// delivered marketing message.
	Rate shared.Money
	// StoreTemplate is the origin of a store's page with {slug}
	// (STORE_ORIGIN_TEMPLATE), where a template's button leads. Empty only in
	// cmd/worker, which makes no template.
	StoreTemplate string
}

// Deps are the Service's ports. WhatsApp is nil when campaigns are not
// served (META_ENABLED off or META_WHATSAPP_CONFIG_ID empty): then every
// use case of UseCases is ErrCampaignsOff and the store page never asks,
// while the aceites the order and leads contexts write, and the worker's
// erasure, still work. Events, Recipients' sender side and Inbox are
// needed only where they run.
type Deps struct {
	WhatsApp WhatsApp
	Config   Config

	// Plan says whether the store's plan includes Campanhas (ADR 0049
	// section 9): every staff use case asks it right after authorizing, and
	// so does the send. StorePlan answers the store page the same.
	Plan        PlanFeatures
	StorePlan   StorePlan
	Vault       Vault
	States      SignupStates
	Access      StaffAccess
	Accounts    Accounts
	Consents    Consents
	Templates   TemplateStore
	Campaigns   CampaignStore
	Recipients  Recipients
	Audience    AudienceReader
	Events      Events
	Asking      Asking
	Store       Store
	Catalog     Catalog
	People      People
	Names       Names
	Idempotency appshared.Idempotency
	Cache       appshared.Cache
	Secrets     appshared.SecretGenerator
	IDs         appshared.IDGenerator
	Tx          appshared.TxManager
	Clock       appshared.Clock
}

// Service implements the campaigns context's use cases (ADR 0043, phase 5).
type Service struct{ d Deps }

var (
	_ UseCases      = (*Service)(nil)
	_ ForStorefront = (*Service)(nil)
	_ ForLeads      = (*Service)(nil)
	_ ForSystem     = (*Service)(nil)
)

// UseCases is what the campaigns handlers call. Each checks its own
// permission: ads:connect connects and disconnects the WhatsApp; ads:manage
// writes templates, counts audiences and sends or cancels campaigns; ads:read
// reads them; order:read and order:write read and change the aceites.
type UseCases interface {
	// StartSignup begins "Conectar o WhatsApp" (ads:connect).
	StartSignup(ctx context.Context) (SignupStart, error)
	// CompleteSignup finishes it with what Meta's popup answered
	// (ads:connect, read again before saving).
	CompleteSignup(ctx context.Context, in SignupInput) (AccountView, error)
	// Account reads the store's WhatsApp account (ads:read).
	Account(ctx context.Context) (AccountView, error)
	// Disconnect forgets the token and cancels a sending campaign
	// (ads:connect).
	Disconnect(ctx context.Context) error

	// Templates lists "Modelos de mensagem" (ads:read).
	Templates(ctx context.Context) ([]TemplateView, error)
	// CreateTemplate is "Novo modelo" (ads:manage).
	CreateTemplate(ctx context.Context, in NewTemplateInput) (TemplateView, error)
	// DeleteTemplate is "Excluir" (ads:manage).
	DeleteTemplate(ctx context.Context, id shared.ID) error

	// Campaigns lists "Campanhas de WhatsApp" (ads:read).
	Campaigns(ctx context.Context, status string, page shared.PageRequest) (shared.Page[CampaignView], error)
	// Preview counts an audience now (ads:manage).
	Preview(ctx context.Context, in PreviewInput) (PreviewView, error)
	// CreateCampaign saves a draft (ads:manage).
	CreateCampaign(ctx context.Context, in CampaignInput) (CampaignView, error)
	// Campaign reads one campaign (ads:read).
	Campaign(ctx context.Context, id shared.ID) (CampaignView, error)
	// UpdateCampaign changes a draft (ads:manage).
	UpdateCampaign(ctx context.Context, in UpdateInput) (CampaignView, error)
	// DeleteCampaign is "Excluir rascunho" (ads:manage).
	DeleteCampaign(ctx context.Context, id shared.ID) error
	// SendCampaign is "Enviar campanha" (ads:manage).
	SendCampaign(ctx context.Context, in SendInput) (CampaignView, error)
	// CancelCampaign is "Cancelar envio" (ads:manage).
	CancelCampaign(ctx context.Context, in CancelInput) (CampaignView, error)

	// CustomerNews reads a customer's aceite (order:read).
	CustomerNews(ctx context.Context, id shared.CustomerID) (NewsView, error)
	// SetCustomerNews marks or stops it (order:write).
	SetCustomerNews(ctx context.Context, id shared.CustomerID, subscribed bool) (NewsView, error)
	// LeadNews reads an Interessado's aceite (order:read).
	LeadNews(ctx context.Context, id shared.ID) (NewsView, error)
	// SetLeadNews marks or stops it (order:write).
	SetLeadNews(ctx context.Context, id shared.ID, subscribed bool) (NewsView, error)
}

// ForStorefront is what the store page and its order placing use, in a
// store page scope.
type ForStorefront interface {
	// Asks says whether Finalizar shows the box (StorePage.asksWhatsappNews),
	// cached with the store page.
	Asks(ctx context.Context) (bool, error)
	// AsksNow is Asks read from Postgres, for placing an order.
	AsksNow(ctx context.Context) (bool, error)
	// OpenFromOrder opens the finalizar aceite of a new store page order, in
	// the caller's transaction.
	OpenFromOrder(ctx context.Context, in OrderConsent) error
}

// OrderConsent is a checked box at Finalizar: the order just placed, its
// number and the WhatsApp the client typed.
type OrderConsent struct {
	Order  shared.OrderID
	Number int
	Phone  string
	At     time.Time
}

// ForLeads is what the leads context uses, in its own scope and
// transaction.
type ForLeads interface {
	// OpenFromLeadForm opens the lead_form aceite of a form whose opt-in
	// was yes.
	OpenFromLeadForm(ctx context.Context, phone string, lead shared.ID, at time.Time) error
	// CloseErased closes the open aceite of an erased Interessado's number.
	CloseErased(ctx context.Context, phone string, by shared.UserID, at time.Time) error
}

// ForSystem is what the worker runs, in a store's system scope.
type ForSystem interface {
	// ApplyEvents applies the store's stored WhatsApp events.
	ApplyEvents(ctx context.Context) (ApplyResult, error)
	// SendDue sends the store's sending campaign as far as now allows.
	SendDue(ctx context.Context) (SendResult, error)
	// RefreshAccount reads the store's WhatsApp account from Meta again.
	RefreshAccount(ctx context.Context) error
	// EraseRecipients erases the numbers and first names of the campaigns
	// that ended RecipientsKeptFor ago.
	EraseRecipients(ctx context.Context) (int64, error)
	// CancelStalled cancels the store's sending campaign that made no
	// progress for campaigns.StalledAfter, and reports whether it did.
	CancelStalled(ctx context.Context) (bool, error)
	// CancelForPlan cancels the store's sending campaign when its plan no
	// longer includes Campanhas or it became unpaid (ADR 0049, C13).
	CancelForPlan(ctx context.Context, reason campaigns.CancelReason) (bool, error)
}

// NewService returns the service, or an error naming a missing dependency.
// Events is needed by the worker only; WhatsApp, States, Access, Catalog,
// People, Names, Idempotency and Secrets may be nil where only the aceites
// and the worker run (ForLeads, ForSystem without WhatsApp).
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Plan", d.Plan == nil}, {"StorePlan", d.StorePlan == nil}, {"Vault", d.Vault == nil}, {"Accounts", d.Accounts == nil}, {"Consents", d.Consents == nil},
		{"Templates", d.Templates == nil}, {"Campaigns", d.Campaigns == nil}, {"Recipients", d.Recipients == nil},
		{"Audience", d.Audience == nil}, {"Store", d.Store == nil}, {"Cache", d.Cache == nil}, {"IDs", d.IDs == nil},
		{"Tx", d.Tx == nil}, {"Clock", d.Clock == nil},
		{"Config.Rate", d.Config.Rate.Cents() <= 0 || d.Config.Rate.Currency() != "BRL"},
	} {
		if dep.missing {
			return nil, fmt.Errorf("campaigns service: %s is required", dep.name)
		}
	}
	if d.WhatsApp != nil {
		for _, dep := range []struct {
			name    string
			missing bool
		}{
			{"States", d.States == nil}, {"Access", d.Access == nil}, {"Catalog", d.Catalog == nil},
			{"People", d.People == nil}, {"Names", d.Names == nil}, {"Idempotency", d.Idempotency == nil},
			{"Secrets", d.Secrets == nil}, {"Config.ConfigID", d.Config.ConfigID == ""},
		} {
			if dep.missing {
				return nil, fmt.Errorf("campaigns service: %s is required with WhatsApp", dep.name)
			}
		}
	}
	return &Service{d: d}, nil
}

// seal seals the store's token under the vault's current key.
func (s *Service) seal(tenant shared.TenantID, token Secret) (ads.Sealed, error) {
	ct, keyID, err := s.d.Vault.Seal([]byte(token.Reveal()), TokenBind(tenant))
	if err != nil {
		return ads.Sealed{}, fmt.Errorf("seal the WhatsApp token: %w", err)
	}
	return ads.Sealed{Ciphertext: ct, KeyID: keyID}, nil
}

// open opens the store's sealed token. Call it right before the call that
// needs it and let the Secret go.
func (s *Service) open(tenant shared.TenantID, sealed ads.Sealed) (Secret, error) {
	plain, err := s.d.Vault.Open(sealed.Ciphertext, sealed.KeyID, TokenBind(tenant))
	if err != nil {
		return Secret{}, fmt.Errorf("open the WhatsApp token: %w", err)
	}
	return NewSecret(string(plain)), nil
}

// ApplyResult counts what one ApplyEvents did.
type ApplyResult struct {
	Applied, Failed, Waiting int
}

// SendResult counts what one SendDue did.
type SendResult struct {
	Sent, Failed, Skipped int
	// Held is the issue or wait that stopped this round, if any.
	Held string
}
