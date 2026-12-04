package ads

import (
	"context"
	"fmt"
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

// Deps are the Service's ports. Every one is required but Connector, which
// is nil when META_ENABLED is off: then every use case is ErrMetaOff.
type Deps struct {
	Connector   Connector
	Vault       Vault
	Connections Connections
	OAuth       OAuthStates
	Access      StaffAccess
	Secrets     appshared.SecretGenerator
	Tx          appshared.TxManager
	Clock       appshared.Clock
}

// Service implements the ads context's use cases. Phase 1: "Conectar a
// Meta" (ADR 0043).
type Service struct{ d Deps }

var _ UseCases = (*Service)(nil)

// UseCases is what the ads handlers call.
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
}

// NewService returns the service, or an error naming a missing dependency.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Vault", d.Vault == nil}, {"Connections", d.Connections == nil}, {"OAuth", d.OAuth == nil},
		{"Access", d.Access == nil}, {"Secrets", d.Secrets == nil}, {"Tx", d.Tx == nil}, {"Clock", d.Clock == nil},
	} {
		if dep.missing {
			return nil, fmt.Errorf("ads service: %s is required", dep.name)
		}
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
