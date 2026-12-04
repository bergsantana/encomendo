package shipping

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The limits and lifetimes of the use cases.
const (
	// DefaultQuoteTimeout bounds one Melhor Envio quote: past it the table
	// options are still offered (ADR 0038).
	DefaultQuoteTimeout = 3 * time.Second
	// QuoteTTL is how long a quote is cached, by store, CEP and cart
	// fingerprint (ADR 0038).
	QuoteTTL = 10 * time.Minute
	// OAuthStateTTL is how long a started connection waits for its callback.
	OAuthStateTTL = 10 * time.Minute
	// LeaseTTL is how long one label purchase or cancel holds its shipments:
	// a second request meanwhile is ErrShipmentBusy.
	LeaseTTL = 2 * time.Minute
	// PollGroup is how many labels one Track call reads.
	PollGroup = 50
	// ApplyBatch is how many pending events one ApplyEvents reads.
	ApplyBatch = 100
	// cancelReason is the reason Melhor Envio is given for a cancelled label.
	cancelReason = "Cancelado pela loja"
)

// Deps are the Service's ports. Every one is required but Provider (nil
// means MELHOR_ENVIO_ENABLED is off) and Cache (nil quotes every time).
type Deps struct {
	Provider    Provider
	Vault       Vault
	Settings    SettingsRepo
	Connections Connections
	Shipments   Shipments
	Events      Events
	StoreSource StoreSource
	StoreRules  StoreRules
	ClientReads ClientReads
	Freights    OrderFreights
	OAuth       OAuthStates
	Budget      ProviderBudget
	Access      StaffAccess
	Secrets     appshared.SecretGenerator
	Tx          appshared.TxManager
	Clock       appshared.Clock
	IDs         appshared.IDGenerator
	Publisher   appshared.EventPublisher
	Cache       appshared.Cache
	// QuoteTimeout bounds a Melhor Envio quote; zero means
	// DefaultQuoteTimeout.
	QuoteTimeout time.Duration
}

// Service implements the staff, order and system use cases of shipping.
type Service struct {
	d Deps
	// applying serializes ApplyEvents per store within this process (the
	// worker applies on one loop while the poll applies what it found on
	// another), so a second run does not ask Melhor Envio to confirm the
	// same events again. It does not reach other processes: there,
	// Events.LockApply, a Postgres advisory transaction lock per store,
	// makes each event's record wait for the run before it. A lock is never
	// removed: there is one per store with Melhor Envio work.
	applyMu  sync.Mutex
	applying map[shared.TenantID]*sync.Mutex
}

// applyLock returns the lock that serializes ApplyEvents for tenant.
func (s *Service) applyLock(tenant shared.TenantID) *sync.Mutex {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	if s.applying == nil {
		s.applying = map[shared.TenantID]*sync.Mutex{}
	}
	if s.applying[tenant] == nil {
		s.applying[tenant] = new(sync.Mutex)
	}
	return s.applying[tenant]
}

var (
	_ UseCases  = (*Service)(nil)
	_ ForOrders = (*Service)(nil)
	_ ForSystem = (*Service)(nil)
)

// UseCases is what the admin's shipping handlers call.
type UseCases interface {
	// Settings reads Configurações › Envio (settings:write).
	Settings(ctx context.Context) (SettingsView, error)
	// SaveSettings saves the origin and "Declarar o valor dos produtos"
	// (settings:write).
	SaveSettings(ctx context.Context, in SaveSettingsInput) (SettingsView, error)
	// PostingFee reads the "Remuneração por postagem" (shipping:fee).
	PostingFee(ctx context.Context) (PostingFeeView, error)
	// SavePostingFee sets the "Remuneração por postagem" (shipping:fee).
	SavePostingFee(ctx context.Context, in SavePostingFeeInput) (PostingFeeView, error)
	// SaveRules replaces the Tabela de frete (settings:write).
	SaveRules(ctx context.Context, in SaveRulesInput) (SettingsView, error)
	// Connection reads the account, its state and its balance
	// (shipping:connect).
	Connection(ctx context.Context) (ConnectionView, error)
	// StartConnect begins the OAuth (shipping:connect).
	StartConnect(ctx context.Context) (ConnectStart, error)
	// CompleteConnect finishes the OAuth. It has no principal: the state
	// decides, and sets its own scope (ADR 0009).
	CompleteConnect(ctx context.Context, in CallbackInput) (CallbackOutcome, error)
	// Disconnect deletes the link (shipping:connect).
	Disconnect(ctx context.Context) error
	// OrderShipments lists an order's shipments (order:read).
	OrderShipments(ctx context.Context, order shared.OrderID) (OrderShipmentsView, error)
	// PrintLabel returns the address of a label's PDF (order:write).
	PrintLabel(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (string, error)
	// CancelLabel cancels a label not yet posted (shipping:buy).
	CancelLabel(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (ShipmentView, error)
	// RemoveTyped removes a typed code, a typo (order:write).
	RemoveTyped(ctx context.Context, order shared.OrderID, id shared.ShipmentID) error
}

// ForOrders is what app/order asks (adapter/inproc/order_shipping.go). Every
// method runs in the caller's context and transaction scope, with its
// principal.
type ForOrders interface {
	// Quote merges the table and Melhor Envio for req (order:write, or the
	// store page).
	Quote(ctx context.Context, req QuoteRequest) (shipping.QuoteResult, error)
	// Option returns the option id of a quote of req: from the cache, or by
	// quoting again; ErrOptionGone when the fresh quote has no such option.
	Option(ctx context.Context, req QuoteRequest, id shipping.OptionID) (shipping.Option, error)
	// RecordTyped stores a typed shipment (order:write).
	RecordTyped(ctx context.Context, in TypedInput) (shipping.ShipmentRecord, error)
	// BuyLabel buys the order's labels (shipping:buy), one shipment per
	// cart item, and resumes a purchase that stopped half way.
	BuyLabel(ctx context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error)
	// Shipment reads one shipment of the order (order:read); another
	// order's shipment is ErrNotFound.
	Shipment(ctx context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error)
	// ClientShipments reads the client view of the order's shipments in a
	// store page or client area scope.
	ClientShipments(ctx context.Context, order shared.OrderID) ([]ClientShipment, error)
	// Tracking reads what the order's shipments say of its trip (order:read;
	// ADR 0041): a code, every live label delivered, one undelivered, a
	// code typed with no label.
	Tracking(ctx context.Context, order shared.OrderID) (shipping.OrderTracking, error)
}

// ForSystem is the worker's, in a store's system scope (authz.RequireSystem).
// Every method opens its own transactions, makes no Provider call inside
// one, and is safe to repeat.
type ForSystem interface {
	// ApplyEvents applies the store's pending tracking events and returns
	// how many it applied (a dropped, contradicted event is not counted).
	ApplyEvents(ctx context.Context, tenant shared.TenantID) (int, error)
	// Poll reads the store's open labels from Melhor Envio, stores the new
	// events and applies them; it returns how many events were new.
	Poll(ctx context.Context, tenant shared.TenantID) (int, error)
	// RefreshDue renews the connection's tokens when they are due.
	RefreshDue(ctx context.Context, tenant shared.TenantID) error
}

// NewService returns a Service over d, or an error naming the first
// dependency that is missing.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Vault", d.Vault == nil}, {"Settings", d.Settings == nil}, {"Connections", d.Connections == nil},
		{"Shipments", d.Shipments == nil}, {"Events", d.Events == nil}, {"StoreSource", d.StoreSource == nil},
		{"StoreRules", d.StoreRules == nil}, {"ClientReads", d.ClientReads == nil}, {"Freights", d.Freights == nil},
		{"OAuth", d.OAuth == nil},
		{"Budget", d.Budget == nil}, {"Access", d.Access == nil}, {"Secrets", d.Secrets == nil},
		{"Tx", d.Tx == nil}, {"Clock", d.Clock == nil}, {"IDs", d.IDs == nil}, {"Publisher", d.Publisher == nil},
	} {
		if dep.missing {
			return nil, fmt.Errorf("shipping service: %s is required", dep.name)
		}
	}
	return &Service{d: d}, nil
}

func (s *Service) quoteTimeout() time.Duration {
	if s.d.QuoteTimeout > 0 {
		return s.d.QuoteTimeout
	}
	return DefaultQuoteTimeout
}

// openToken opens a sealed token for the store. Call it right before the
// Provider call that needs it and let the Secret go.
func (s *Service) openToken(tenant shared.TenantID, sealed shipping.Sealed, slot TokenSlot) (Secret, error) {
	plain, err := s.d.Vault.Open(sealed.Ciphertext, sealed.KeyID, TokenBind(tenant, slot))
	if err != nil {
		return Secret{}, fmt.Errorf("open the %s token: %w", slot, err)
	}
	return NewSecret(string(plain)), nil
}

// seal seals a token for the store under the vault's current key.
func (s *Service) seal(tenant shared.TenantID, token Secret, slot TokenSlot) (shipping.Sealed, error) {
	ct, keyID, err := s.d.Vault.Seal([]byte(token.Reveal()), TokenBind(tenant, slot))
	if err != nil {
		return shipping.Sealed{}, fmt.Errorf("seal the %s token: %w", slot, err)
	}
	return shipping.Sealed{Ciphertext: ct, KeyID: keyID}, nil
}

// quotePrefix is the key under which every cached quote of the store lives,
// so one delete clears them all.
func quotePrefix(tenant shared.TenantID) (appshared.Key, error) {
	return appshared.TenantKey(tenant, "shipping", "quote")
}

// dropQuotes clears the store's cached quotes after a commit that changed
// what a quote depends on. A cache that is down only costs a stale quote of
// at most QuoteTTL, so the error is dropped.
func (s *Service) dropQuotes(ctx context.Context, tenant shared.TenantID) {
	if s.d.Cache == nil {
		return
	}
	if key, err := quotePrefix(tenant); err == nil {
		_ = s.d.Cache.DeleteByPrefix(ctx, key)
	}
}

// summarize reads the connection's standing: none, connected, or
// needs_reconnect (also for an expired access token).
func (s *Service) summarize(c *shipping.Connection, found bool, now time.Time) ConnectionSummary {
	sum := ConnectionSummary{State: StateNone, Enabled: s.d.Provider != nil}
	switch {
	case !found:
	case c.Usable(now):
		sum.State = StateConnected
	default:
		sum.State = StateNeedsReconnect
	}
	return sum
}

// markRefused records that Melhor Envio refused the store's token, in its
// own transaction, so Hoje tells the owner to reconnect. A store page scope
// cannot call it; the worker's daily refresh finds the refusal there.
func (s *Service) markRefused(ctx context.Context) {
	_ = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { // best effort: the caller already fails with ErrReconnect
		c, found, err := s.d.Connections.Get(ctx)
		if err != nil || !found {
			return err
		}
		c.RefreshRefused(s.d.Clock.Now())
		return s.d.Connections.Save(ctx, c)
	})
}

// providerErr turns a refused token into needs_reconnect and ErrReconnect;
// any other error passes through wrapped with what was being done.
func (s *Service) providerErr(ctx context.Context, doing string, err error) error {
	if errors.Is(err, ErrProviderUnauthorized) {
		s.markRefused(ctx)
		return fmt.Errorf("%s: %w", doing, ErrReconnect)
	}
	return fmt.Errorf("%s: %w", doing, err)
}
