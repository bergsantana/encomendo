package shipping

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Provider is Melhor Envio (adapter/melhorenvio; fake.Provider in tests).
// Every method that takes access acts on one store's own account with that
// store's token. Errors match ErrProviderUnavailable (timeout, connection,
// 5xx, 429), ErrProviderUnauthorized (401: the token is refused),
// ErrInsufficientBalance, ErrProviderRefused (*RefusedError) or
// ErrProviderNotFound; none carries a token. Reads may be retried once by
// the adapter; writes never are.
type Provider interface {
	// AuthorizeURL returns the address the owner is sent to, carrying state.
	AuthorizeURL(state string) string
	// Exchange trades the OAuth code for the first tokens.
	Exchange(ctx context.Context, code string) (Tokens, error)
	// Refresh trades a refresh token for new tokens.
	Refresh(ctx context.Context, refresh Secret) (Tokens, error)
	// Account reads the connected account (GET /me): name and email.
	Account(ctx context.Context, access Secret) (Account, error)
	// Balance reads the account's balance (GET /me/balance).
	Balance(ctx context.Context, access Secret) (shared.Money, error)
	// Calculate quotes the parcels. It returns Melhor Envio options only,
	// each with Packed filled, and is bounded by the caller's timeout.
	Calculate(ctx context.Context, access Secret, in CalcInput) ([]shipping.Option, error)
	// AddToCart puts one label in the account's cart.
	AddToCart(ctx context.Context, access Secret, in CartInput) (CartItem, error)
	// FindInCart looks a cart item up by its tag (the shipment id), so a
	// retry after a lost answer finds what the first try made.
	FindInCart(ctx context.Context, access Secret, tag string) (CartItem, bool, error)
	// RemoveFromCart takes an unpaid label out of the cart.
	RemoveFromCart(ctx context.Context, access Secret, providerOrderID string) error
	// OrderStatus reads one label back: the source of truth for webhook
	// events and for whether a checkout already happened.
	OrderStatus(ctx context.Context, access Secret, providerOrderID string) (ProviderOrder, error)
	// Checkout pays the cart items from the balance.
	Checkout(ctx context.Context, access Secret, ids []string) error
	// Generate makes the paid labels printable.
	Generate(ctx context.Context, access Secret, ids []string) error
	// Print returns the address of the labels' PDF.
	Print(ctx context.Context, access Secret, ids []string) (string, error)
	// Track reads many labels at once, by their ids.
	Track(ctx context.Context, access Secret, ids []string) (map[string]ProviderOrder, error)
	// Cancel cancels a paid or generated label; Melhor Envio returns the
	// money to the balance.
	Cancel(ctx context.Context, access Secret, providerOrderID, reason string) error
}

// Tokens is what an OAuth exchange or a refresh gives.
type Tokens struct {
	Access, Refresh Secret
	AccessExpiresIn time.Duration
}

// Account is the connected Melhor Envio account, shown to the owner only.
type Account struct{ Name, Email string }

// CalcInput is a quote for Melhor Envio: CEPs of 8 digits, the parcels and,
// when Declare is on, each parcel's value as the insurance value. ServiceID
// is empty for every service, or one service id (a label's repack).
type CalcInput struct {
	From, To  string
	Parcels   []shipping.Parcel
	Declare   bool
	ServiceID string
}

// CartInput is one label for the cart. Tag is the shipment id, so the cart
// item can be found again; OrderNumber ("P-0231") is Melhor Envio's tag for
// the store's own screens. With a non-empty InvoiceKey the content is the
// invoice; otherwise a declaração de conteúdo.
type CartInput struct {
	ServiceID   string
	From        shipping.Origin
	To          shipping.Recipient
	Plan        shipping.LabelPlan
	Declare     bool
	InvoiceKey  string
	Tag         string
	OrderNumber string
}

// CartItem is a label in the cart: its Melhor Envio order id, protocol and
// price.
type CartItem struct {
	ID, Protocol string
	Price        shared.Money
}

// ProviderOrder is Melhor Envio's view of one label: its status word
// (pending, released, posted, delivered, canceled, undelivered, expired),
// the tracking code once known and each step's time.
type ProviderOrder struct {
	Status                                                 string
	Tracking                                               string
	PaidAt, GeneratedAt, PostedAt, DeliveredAt, CanceledAt time.Time
}

// Vault seals tokens at rest: adapter/secretbox.Box with SHIPPING_TOKEN_KEYS.
// bind is TokenBind(tenant, slot), so a ciphertext copied to another store or
// slot never opens. Seal uses the current key and returns its id; Open
// accepts any key the ring still holds.
type Vault interface {
	Seal(plain, bind []byte) (ciphertext []byte, keyID string, err error)
	Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error)
}

// SettingsRepo keeps the store's origin, "Declarar o valor dos produtos" and
// Tabela de frete (shipping_settings and shipping_rules).
type SettingsRepo interface {
	// Get returns the store's settings, or shipping.NewSettings when it has
	// saved none.
	Get(ctx context.Context) (*shipping.Settings, error)
	// Save upserts the settings and replaces the rules whole. A version
	// that is not the stored one is shared.ErrVersionConflict; the stored
	// version rises by one. Two first saves of a store at once: one wins,
	// the other is shared.ErrVersionConflict.
	Save(ctx context.Context, s *shipping.Settings) error
	// SaveOrigin saves only the sender and "Declarar o valor dos produtos",
	// as Save does, and leaves the rules and the posting fee as stored, so
	// a sender's save never rewrites (or audits) the Tabela de frete.
	SaveOrigin(ctx context.Context, s *shipping.Settings) error
	// SavePostingFee saves only the "Remuneração por postagem", as Save
	// does, and leaves the sender, the switch and the rules as stored: an
	// Admin's fee save touches nothing else the Admin cannot edit (ADR 0040).
	SavePostingFee(ctx context.Context, s *shipping.Settings) error
}

// Connections keeps the store's Melhor Envio link (shipping_connections).
// Only staff and system scopes reach it, never the store page.
type Connections interface {
	// Get returns the link and whether the store has one.
	Get(ctx context.Context) (*shipping.Connection, bool, error)
	// Save upserts the link with a version lock.
	Save(ctx context.Context, c *shipping.Connection) error
	// Delete removes the link; nothing to remove is not an error.
	Delete(ctx context.Context) error
}

// Shipments keeps the store's shipments (shipments and shipment_events).
type Shipments interface {
	// ByOrder lists every shipment of the order, by creation.
	ByOrder(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error)
	// ByID returns the shipment, or shared.ErrNotFound.
	ByID(ctx context.Context, id shared.ShipmentID) (*shipping.Shipment, error)
	// LiveLabels lists the order's label shipments that are not cancelled,
	// by volume.
	LiveLabels(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error)
	// Open lists the store's label shipments the poll follows: generated or
	// posted.
	Open(ctx context.Context) ([]*shipping.Shipment, error)
	// Insert stores a new shipment. A second live volume of the same order
	// (a concurrent purchase) is shipping.ErrShipmentBusy.
	Insert(ctx context.Context, s *shipping.Shipment) error
	// Update saves the shipment and its new events with a version lock.
	Update(ctx context.Context, s *shipping.Shipment) error
	// Delete removes a typed shipment.
	Delete(ctx context.Context, id shared.ShipmentID) error
}

// Events keeps the tracking events that wait to be applied
// (shipment_events). Webhook events arrive through WebhookInbox; the poll
// adds its own.
type Events interface {
	// Pending lists events not yet applied, oldest first.
	Pending(ctx context.Context, limit int) ([]PendingEvent, error)
	// Add stores a polled event for the shipment; false when the shipment
	// already has one of that kind and time.
	Add(ctx context.Context, shipment shared.ShipmentID, e shipping.TrackingEvent) (bool, error)
	// MarkApplied closes events that were applied: from then on they are
	// part of their shipment's history, which clients read.
	MarkApplied(ctx context.Context, ids []shared.ID, at time.Time) error
	// Drop deletes pending events that Melhor Envio contradicted, so a
	// false "Entregue" never reaches a shipment's history or a client. A
	// later delivery of the same event, once Melhor Envio agrees, is stored
	// again. It needs the grant to delete pending shipment_events.
	Drop(ctx context.Context, ids []shared.ID) error
	// LockApply takes the scope's store tracking lock until the transaction
	// ends: runs that apply the store's events, in any process, record one
	// event at a time, and each reads what the one before it committed.
	LockApply(ctx context.Context) error
}

// PendingEvent is a stored event waiting for the worker.
type PendingEvent struct {
	ID       shared.ID
	Shipment shared.ShipmentID
	Event    shipping.TrackingEvent
}

// StoreSource reads store_shipping_source() in a store page scope: the
// origin CEP, the "Declarar" switch, the "Remuneração por postagem" and, only
// when the connection is connected and unexpired (L2), the sealed access
// token. It is the only way the store page reaches anything of the
// connection.
type StoreSource interface {
	Get(ctx context.Context) (StoreSourceFacts, error)
}

// StoreSourceFacts is what StoreSource returns. Connected is false for a
// store with no connection, a connection that needs reconnecting and one
// whose access token expired: the store page cannot tell them apart.
type StoreSourceFacts struct {
	OriginPostalCode string
	DeclareValue     bool
	// PostingFee is added to the Melhor Envio options; the store page never
	// shows it apart from the price (ADR 0040).
	PostingFee    shipping.PostingFee
	Connected     bool
	Access        shipping.Sealed
	AccessExpires time.Time
}

// OrderFreights reads what the owner's view of an order's shipments needs
// of the order itself (adapter/postgres over orders, in a staff scope): its
// frete and the "Remuneração por postagem" inside it (ADR 0040).
type OrderFreights interface {
	// Freight returns the order's frete and posting fee, and false for an
	// order the scope cannot see.
	Freight(ctx context.Context, order shared.OrderID) (OrderFreight, bool, error)
}

// OrderFreight is an order's frete and the posting fee of its Melhor Envio
// choice: zero without one, or with a table or typed frete.
type OrderFreight struct {
	Freight    shared.Money
	PostingFee shared.Money
}

// StoreRules reads shipping_rules in a store page scope (the fence's
// allow-list).
type StoreRules interface {
	All(ctx context.Context) ([]shipping.Rule, error)
}

// ClientReads reads the client's view of an order's shipments through
// client_order_shipments, in a store page or client area scope.
type ClientReads interface {
	ByOrder(ctx context.Context, order shared.OrderID) ([]ClientShipment, error)
}

// WebhookInbox stores a verified webhook event through
// melhor_envio_webhook_event, in an empty scope (adapter/postgres). The
// HTTP handler calls it directly, as the Asaas webhook calls its inbox; it
// decides nothing.
type WebhookInbox interface {
	Store(ctx context.Context, e shipping.WebhookEvent) (WebhookOutcome, error)
}

// WebhookOutcome is what became of a webhook delivery.
type WebhookOutcome string

// The outcomes of a delivery.
const (
	// WebhookStored: the event is waiting for the worker.
	WebhookStored WebhookOutcome = "stored"
	// WebhookDuplicate: the shipment already had that kind and time.
	WebhookDuplicate WebhookOutcome = "duplicate"
	// WebhookUnknown: no label of ours has that Melhor Envio order id.
	WebhookUnknown WebhookOutcome = "unknown"
)

// OAuthStates holds a started connection for OAuthStateTTL (adapter/redis,
// failing closed: an error is an error, never "not found"). Take removes it
// (GETDEL), so a state serves once.
type OAuthStates interface {
	Put(ctx context.Context, hash shared.SecretHash, s OAuthState, ttl time.Duration) error
	Take(ctx context.Context, hash shared.SecretHash) (OAuthState, bool, error)
}

// OAuthState is what a started connection binds: the store, the user, the
// hash of the browser binding cookie and when it was issued.
type OAuthState struct {
	Tenant   shared.TenantID
	User     shared.UserID
	Binding  shared.SecretHash
	IssuedAt time.Time
}

// ProviderBudget counts the store page's Melhor Envio quotes per store
// (adapter/redis rate limiter, failing open). Once it says no, a store page
// quote is table only, with ProviderBusy.
type ProviderBudget interface {
	Allow(ctx context.Context, tenant shared.TenantID) bool
}

// StaffAccess reads a user's standing in a store for the OAuth callback,
// which has no session: adapter/inproc over app/tenancy and app/identity,
// run in the scope the callback sets (ADR 0009).
type StaffAccess interface {
	AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (Access, error)
}

// Access is what the authn middleware checks on every request, read afresh:
// the store is active (not suspended or unpaid), the user exists and the
// user's membership in the store exists, with its role (security review of the design, M3).
type Access struct {
	Role        shared.Role
	StoreActive bool
	UserActive  bool
	Member      bool
}

// Allows reports whether the user may do perm in the store now: all three
// standings hold and the role grants perm.
func (a Access) Allows(perm identity.Permission) bool {
	return a.StoreActive && a.UserActive && a.Member && identity.Allows(a.Role, perm)
}
