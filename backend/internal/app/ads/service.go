package ads

import (
	"context"
	"fmt"
	"strings"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// OAuthStateTTL is how long a started connection waits for its callback.
const OAuthStateTTL = 10 * time.Minute

// tokenSlot names the store's Meta token in the vault's bind, so a
// ciphertext of another kind of secret, or of another store, never opens as
// it.
const tokenSlot = "meta-access"

// TokenBind returns the bind a Vault seals and opens a store's Meta token
// with: the tenant id bytes, then the slot name.
func TokenBind(tenant shared.TenantID) []byte {
	return append(append([]byte{}, tenant[:]...), tokenSlot...)
}

// Deps are the Service's ports. Every one is required but the five Meta
// ports, which are nil when META_ENABLED is off: then every use case is
// ErrMetaOff.
type Deps struct {
	Connector Connector
	Publisher Publisher
	Reporter  Reporter
	Locator   Locator
	Leads     LeadReader
	// Conversions sends the measured orders' events (ADR 0043, phase 4);
	// nil with META_ENABLED off, like the other Meta ports. Queue is the
	// store's queued events, needed only where they are sent (cmd/worker).
	Conversions Conversions
	Queue       ConversionQueue
	// TestEventCode is META_TEST_EVENT_CODE, sent with every event in
	// development only, so they show in Meta's test tool.
	TestEventCode string

	// Plan says whether the store's plan includes Anúncios (ADR 0049
	// section 9): every staff use case asks it right after authorizing.
	Plan        PlanFeatures
	Vault       Vault
	Connections Connections
	Settings    Settings
	OAuth       OAuthStates
	Access      StaffAccess
	Ads         Ads
	Catalog     Catalog
	Store       Store
	Photos      Photos
	Names       Names
	Idempotency appshared.Idempotency
	Cache       appshared.Cache
	Secrets     appshared.SecretGenerator
	IDs         appshared.IDGenerator
	Tx          appshared.TxManager
	Clock       appshared.Clock
	// StoreTemplate is the origin of a store's page with {slug}
	// (STORE_ORIGIN_TEMPLATE): a traffic ad links there, and a lead form's
	// links point there. It is empty only in cmd/worker, which never sends
	// an ad; a send without it fails (errNoStoreOrigin).
	StoreTemplate string
}

// Service implements the ads context's use cases: "Conectar a Meta" (phase
// 1) and Anúncios (phase 2), with ForSystem for the worker (ADR 0043).
type Service struct{ d Deps }

var (
	_ UseCases  = (*Service)(nil)
	_ ForSystem = (*Service)(nil)
)

// UseCases is what the ads handlers call. Each use case checks its own
// permission: ads:read to read, ads:manage to change ads, ads:connect to
// connect.
type UseCases interface {
	// Connection reads the store's Meta connection (ads:read). It never
	// carries a token.
	Connection(ctx context.Context) (ConnectionView, error)
	// StartConnect begins Facebook Login for Business (ads:connect).
	StartConnect(ctx context.Context) (ConnectStart, error)
	// CompleteConnect finishes the login. It has no principal: the state
	// decides, and sets its own scope (ADR 0009).
	CompleteConnect(ctx context.Context, in CallbackInput) (CallbackOutcome, error)
	// Assets lists what the token reaches, live (ads:connect).
	Assets(ctx context.Context) (AssetsView, error)
	// Choose keeps the Dono's picks (ads:connect).
	Choose(ctx context.Context, in ChooseInput) (ConnectionView, error)
	// Disconnect revokes and forgets the token (ads:connect).
	Disconnect(ctx context.Context) error

	// MinimumBudget reads Meta's minimum and the planned total (ads:manage).
	MinimumBudget(ctx context.Context, in BudgetQuery) (MinimumBudgetView, error)
	// Cities searches Meta's cities, or answers the store's own (ads:manage).
	Cities(ctx context.Context, query string) ([]City, error)
	// List reads "Anúncios" (ads:read).
	List(ctx context.Context, f ListFilter, page shared.PageRequest) (shared.Page[AdSummary], error)
	// Get reads one ad with its results by day (ads:read).
	Get(ctx context.Context, id shared.ID, p Period) (AdView, error)
	// Create is "Novo anúncio" (ads:manage).
	Create(ctx context.Context, in NewAdInput) (AdView, error)
	// Submit is "Enviar para a Meta" (ads:manage).
	Submit(ctx context.Context, in ActionInput) (AdView, error)
	// Discard is "Excluir rascunho" (ads:manage).
	Discard(ctx context.Context, in ActionInput) error
	// Pause, Resume and End are "Pausar", "Retomar" and "Encerrar"
	// (ads:manage).
	Pause(ctx context.Context, in ActionInput) (AdView, error)
	Resume(ctx context.Context, in ActionInput) (AdView, error)
	End(ctx context.Context, in ActionInput) (AdView, error)
	// ChangeBudget is "Mudar orçamento" (ads:manage).
	ChangeBudget(ctx context.Context, in BudgetInput) (AdView, error)

	// Settings reads Configurações › Anúncios › "Privacidade" (ads:read).
	Settings(ctx context.Context) (SettingsView, error)
	// SaveSettings saves the store's own privacy link (ads:connect).
	SaveSettings(ctx context.Context, in SettingsInput) (SettingsView, error)
}

// ForSystem is what the worker runs, in a store's system scope.
type ForSystem interface {
	// Poll reads the store's ads from Meta and applies what changed.
	Poll(ctx context.Context) (PollResult, error)
	// FetchLead reads one form contact back from Meta for Interessados.
	FetchLead(ctx context.Context, leadgenID string) (MetaLead, error)
	// PauseForPlan pauses at Meta the store's ads that run, when its plan
	// no longer includes Anúncios or it became unpaid (ADR 0049, C13).
	PauseForPlan(ctx context.Context, cause ads.PauseCause) (PauseResult, error)
}

// NewService returns the service, or an error naming a missing dependency.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Plan", d.Plan == nil}, {"Vault", d.Vault == nil}, {"Connections", d.Connections == nil}, {"Settings", d.Settings == nil}, {"OAuth", d.OAuth == nil},
		{"Access", d.Access == nil}, {"Ads", d.Ads == nil}, {"Catalog", d.Catalog == nil}, {"Store", d.Store == nil},
		{"Photos", d.Photos == nil}, {"Names", d.Names == nil}, {"Idempotency", d.Idempotency == nil},
		{"Cache", d.Cache == nil}, {"Secrets", d.Secrets == nil}, {"IDs", d.IDs == nil}, {"Tx", d.Tx == nil},
		{"Clock", d.Clock == nil}, {"StoreTemplate", d.StoreTemplate != "" && strings.Count(d.StoreTemplate, "{slug}") != 1},
	} {
		if dep.missing {
			return nil, fmt.Errorf("ads service: %s is required", dep.name)
		}
	}
	if (d.Connector == nil) != (d.Publisher == nil) || (d.Publisher == nil) != (d.Reporter == nil) ||
		(d.Reporter == nil) != (d.Locator == nil) || (d.Locator == nil) != (d.Leads == nil) {
		return nil, fmt.Errorf("ads service: the Meta ports are all set or all nil")
	}
	return &Service{d: d}, nil
}

// seal seals the store's token under the vault's current key.
func (s *Service) seal(tenant shared.TenantID, token Secret) (ads.Sealed, error) {
	ct, keyID, err := s.d.Vault.Seal([]byte(token.Reveal()), TokenBind(tenant))
	if err != nil {
		return ads.Sealed{}, fmt.Errorf("seal the Meta token: %w", err)
	}
	return ads.Sealed{Ciphertext: ct, KeyID: keyID}, nil
}

// open opens the store's sealed token. Call it right before the Connector
// call that needs it and let the Secret go.
func (s *Service) open(tenant shared.TenantID, sealed ads.Sealed) (Secret, error) {
	plain, err := s.d.Vault.Open(sealed.Ciphertext, sealed.KeyID, TokenBind(tenant))
	if err != nil {
		return Secret{}, fmt.Errorf("open the Meta token: %w", err)
	}
	return NewSecret(string(plain)), nil
}
