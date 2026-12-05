package campaigns

import (
	"context"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Secret is a text that must never be printed or logged: the store's
// WhatsApp business token. It has the same shape as ads.Secret; see the note
// on leads.Secret.
type Secret struct{ text string }

// NewSecret wraps text as a Secret.
func NewSecret(text string) Secret { return Secret{text: text} }

// Reveal returns the secret text. Call it only where it is sent to Meta.
func (s Secret) Reveal() string { return s.text }

// String hides the secret from %s and %v.
func (Secret) String() string { return shared.Redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return "campaigns.Secret(" + shared.Redacted + ")" }

// LogValue hides the secret from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// MarshalText hides the secret from encoding/json and every text encoder.
func (Secret) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// IsZero reports whether the secret is empty.
func (s Secret) IsZero() bool { return s.text == "" }

// AccountFacts is what Meta says of the store's WhatsApp account and
// number: the number's facts, whether it was onboarded with the WhatsApp
// Business app (coexistence), and whether Meta asks the number to be
// registered for the Cloud API before it sends.
type AccountFacts struct {
	Info          campaigns.NumberInfo
	Coexistence   bool
	NeedsRegister bool
}

// Connector is Embedded Signup's side of Meta (Graph: oauth/access_token,
// debug_token, {waba}/phone_numbers, {phone_number_id}, {phone_number_id}/
// register, {waba}/subscribed_apps). Errors match ErrWhatsAppUnavailable,
// ErrWhatsAppBusy, ErrWhatsAppUnauthorized or a *Refusal; none carries a
// token. Reads may be retried by the adapter; writes never are.
type Connector interface {
	// ExchangeCode trades Embedded Signup's code for the store's Business
	// Integration System User token. A code serves once.
	ExchangeCode(ctx context.Context, code string) (Secret, error)
	// GrantedAccounts returns the WhatsApp Business accounts the token was
	// granted, from debug_token's granular scopes
	// (whatsapp_business_management and whatsapp_business_messaging).
	GrantedAccounts(ctx context.Context, access Secret) ([]string, error)
	// Numbers returns the ids of the WhatsApp Business account's numbers.
	Numbers(ctx context.Context, access Secret, wabaID string) ([]string, error)
	// ReadAccount reads the number and what Meta says of the account's
	// payment method.
	ReadAccount(ctx context.Context, access Secret, wabaID, phoneNumberID string) (AccountFacts, error)
	// Register registers the number for the Cloud API with a two-step PIN
	// (POST /{phone_number_id}/register). Registering twice is no error.
	Register(ctx context.Context, access Secret, phoneNumberID, pin string) error
	// Subscribe subscribes Encomendo's app to the account's webhooks
	// (POST /{waba_id}/subscribed_apps). Subscribing twice is no error.
	Subscribe(ctx context.Context, access Secret, wabaID string) error
	// Unsubscribe removes the subscription (DELETE /{waba_id}/subscribed_apps).
	// An account Meta no longer knows is no error.
	Unsubscribe(ctx context.Context, access Secret, wabaID string) error
}

// TemplateInput is a MARKETING template to create at Meta
// (POST /{waba_id}/message_templates), in campaigns.TemplateLanguage, with
// the fixed footer and, when the body holds {{1}}, Sample as its example.
type TemplateInput struct {
	Name   string
	Body   string
	Footer string
	Sample string
	// ButtonLabel and ButtonURL describe an optional URL button with a fixed
	// address on the store page; both empty for none.
	ButtonLabel string
	ButtonURL   string
}

// MetaTemplate is a template as Meta holds it.
type MetaTemplate struct {
	MetaID string
	Status campaigns.TemplateStatus
	// Reason is Meta's text with rejected, paused or disabled.
	Reason string
}

// MarketingMessage is one send of an approved template to one person.
type MarketingMessage struct {
	// To is the person's number, 55 + DDD + number.
	To           string
	TemplateName string
	// FirstName fills {{1}}; empty when the template does not use it.
	FirstName string
}

// Templates are the store's message templates at Meta
// (Graph: {waba}/message_templates). Errors are the Connector's.
type Templates interface {
	// CreateTemplate submits a template for Meta's review.
	CreateTemplate(ctx context.Context, access Secret, wabaID string, in TemplateInput) (MetaTemplate, error)
	// FindTemplate looks a template up by its Meta name, for a retry after a
	// lost answer: false when Meta has none.
	FindTemplate(ctx context.Context, access Secret, wabaID, name string) (MetaTemplate, bool, error)
	// DeleteTemplate deletes the template by name and id. A template Meta
	// no longer has is no error.
	DeleteTemplate(ctx context.Context, access Secret, wabaID, name, metaID string) error
}

// Sender sends marketing messages through the Marketing Messages API
// (POST /{phone_number_id}/marketing_messages), never the plain Cloud API.
// SendMarketing returns Meta's message id, which the status webhook names.
// Its errors: ErrWhatsAppUnavailable when the answer was lost (the message
// may have gone), ErrWhatsAppBusy when Meta refused for its throughput
// before sending, ErrWhatsAppUnauthorized, a *SendRefusal for the refusals
// the campaign acts on, or a *Refusal for any other.
type Sender interface {
	SendMarketing(ctx context.Context, access Secret, phoneNumberID string, m MarketingMessage) (string, error)
}

// WhatsApp is every Meta call of the campaigns context; adapter/meta
// implements it.
type WhatsApp interface {
	Connector
	Templates
	Sender
}

// Vault seals tokens and the number's PIN at rest: adapter/secretbox.Box
// with META_TOKEN_KEYS. bind is TokenBind(tenant).
type Vault interface {
	Seal(plain, bind []byte) (ciphertext []byte, keyID string, err error)
	Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error)
}

// SignupState is what a started Embedded Signup binds: the store, the user
// and when it was issued.
type SignupState struct {
	Tenant   shared.TenantID
	User     shared.UserID
	IssuedAt time.Time
}

// SignupStates holds a started signup for SignupTTL (adapter/redis, failing
// closed). Take removes it (GETDEL), so a state serves once.
type SignupStates interface {
	Put(ctx context.Context, hash shared.SecretHash, s SignupState, ttl time.Duration) error
	Take(ctx context.Context, hash shared.SecretHash) (SignupState, bool, error)
}

// StaffAccess reads, afresh, whether a user may connect the store's
// WhatsApp now: the store is active, the user and the membership exist and
// the role allows ads:connect (adapter/inproc over app/ads' access).
type StaffAccess interface {
	MayConnect(ctx context.Context, tenant shared.TenantID, user shared.UserID) (bool, error)
}

// Accounts keeps the store's WhatsApp account (whatsapp_accounts). Staff and
// system scopes only, inside a transaction.
type Accounts interface {
	// Get returns the account and whether the store has one.
	Get(ctx context.Context) (*campaigns.Account, bool, error)
	// Save inserts an account at version 0 as version 1, and updates a
	// stored one at the version it was read at, raising it by one. A new one
	// when the store has a row, or a stored one that changed or is gone, is
	// shared.ErrVersionConflict. An account or number another store has is
	// ErrNumberTaken.
	Save(ctx context.Context, a *campaigns.Account) error
	// Delete removes the account; nothing to remove is no error.
	Delete(ctx context.Context) error
}

// Consents keeps the aceites (consents): append-only, at most one open per
// number. Staff and system scopes read and write; a store page scope may
// only Insert its own new order's finalizar aceite.
type Consents interface {
	// Open returns the open aceite of any of phones (a number and its
	// ninth-digit twin), false when none is open.
	Open(ctx context.Context, phones []string) (*campaigns.Consent, bool, error)
	// History returns the aceites of phones, newest first, at most limit.
	History(ctx context.Context, phones []string, limit int) ([]ConsentLine, error)
	// Insert stores a new aceite. One already open for the number is
	// ErrConsentOpen. The order's number is kept for its history line.
	Insert(ctx context.Context, c *campaigns.Consent, orderNumber int) error
	// Close writes the aceite's end, once: one already closed is
	// campaigns.ErrConsentClosed.
	Close(ctx context.Context, c *campaigns.Consent) error
}

// ConsentLine is a stored aceite with the order number its history line
// names.
type ConsentLine struct {
	*campaigns.Consent
	OrderNumber int
}

// TemplateStore keeps the store's templates (message_templates).
type TemplateStore interface {
	// ByID returns the template, deleted or not, or ErrTemplateNotFound.
	ByID(ctx context.Context, id shared.ID) (*campaigns.Template, error)
	// ByMetaID returns the template with Meta's id, deleted or not.
	ByMetaID(ctx context.Context, metaID string) (*campaigns.Template, bool, error)
	// List returns the templates not deleted, newest first.
	List(ctx context.Context) ([]*campaigns.Template, error)
	// Insert stores a new template. A target that is not the store's item
	// or kit is ErrTargetGone.
	Insert(ctx context.Context, t *campaigns.Template) error
	// Update saves the status, reason, Meta id and deletion.
	Update(ctx context.Context, t *campaigns.Template) error
	// InUse returns the draft or sending campaigns that use the template,
	// with their names.
	InUse(ctx context.Context, id shared.ID) ([]Ref, error)
	// Names returns the names of the templates, by id, deleted or not.
	Names(ctx context.Context, ids []shared.ID) (map[shared.ID]*campaigns.Template, error)
}

// Ref is a row with its name.
type Ref struct {
	ID   shared.ID
	Name string
}

// CampaignStore keeps the store's campaigns (campaigns).
type CampaignStore interface {
	// ByID returns the campaign or ErrCampaignNotFound.
	ByID(ctx context.Context, id shared.ID) (*campaigns.Campaign, error)
	// List returns one page, newest first, of the status when set.
	List(ctx context.Context, status campaigns.CampaignStatus, page shared.PageRequest) (shared.Page[*campaigns.Campaign], error)
	// Insert stores a new draft (version 0) as version 1.
	Insert(ctx context.Context, c *campaigns.Campaign) error
	// Update saves the campaign at the version it was read at, raising it
	// by one: shared.ErrVersionConflict when it changed. A second campaign
	// sending in the store is ErrCampaignSending.
	Update(ctx context.Context, c *campaigns.Campaign) error
	// DeleteDraft deletes a draft at its version.
	DeleteDraft(ctx context.Context, id shared.ID, version int) error
	// Sending returns the store's campaign in sending, if any.
	Sending(ctx context.Context) (*campaigns.Campaign, bool, error)
	// SendingWith returns the campaigns in sending that use the template.
	SendingWith(ctx context.Context, template shared.ID) ([]*campaigns.Campaign, error)
}

// Claim is one recipient the sender took.
type Claim struct {
	ID        shared.ID
	Phone     string
	FirstName string
}

// Tally is a started campaign's counts from its recipients.
type Tally struct {
	Queued, Claimed, Sent, Delivered, Read, Failed, NotSent, Stops int
	Failures                                                       map[campaigns.FailureKind]int
	// UpdatedAt is the last status received.
	UpdatedAt time.Time
}

// StatusUpdate is one of Meta's message statuses for a recipient.
type StatusUpdate struct {
	MessageID string
	To        campaigns.RecipientState
	Failure   campaigns.FailureKind
	At        time.Time
}

// Recipients keeps the people of started campaigns (campaign_recipients).
// Never on an answer: the views read counts only.
type Recipients interface {
	// Add stores the campaign's picks, queued.
	Add(ctx context.Context, campaign shared.ID, picks []campaigns.Pick) error
	// Claim moves at most limit queued recipients of the campaign to
	// claimed at now, oldest first, never one claimed before.
	Claim(ctx context.Context, campaign shared.ID, limit int, now time.Time) ([]Claim, error)
	// Release puts a claimed recipient back in the queue: Meta refused the
	// send before taking it.
	Release(ctx context.Context, id shared.ID) error
	// Sent records Meta's message id for a claimed recipient.
	Sent(ctx context.Context, id shared.ID, messageID string, now time.Time) error
	// Fail marks a claimed recipient failed with kind.
	Fail(ctx context.Context, id shared.ID, kind campaigns.FailureKind, now time.Time) error
	// Skip marks a claimed recipient not sent: the aceite closed meanwhile.
	Skip(ctx context.Context, id shared.ID, now time.Time) error
	// CancelQueued marks every queued recipient of the campaign not sent.
	CancelQueued(ctx context.Context, campaign shared.ID, now time.Time) (int64, error)
	// FailStale marks failed (other) the claims made before before: a send
	// whose answer was lost is never tried again.
	FailStale(ctx context.Context, before, now time.Time) (int64, error)
	// Waiting counts the campaign's queued and claimed recipients.
	Waiting(ctx context.Context, campaign shared.ID) (int, error)
	// SentSince counts the store's recipients Meta accepted at or after
	// since, of every campaign, and returns the oldest such time.
	SentSince(ctx context.Context, since time.Time) (int, time.Time, error)
	// LastSent returns when Meta accepted the campaign's most recent person;
	// the zero time when nobody was sent.
	LastSent(ctx context.Context, campaign shared.ID) (time.Time, error)
	// ApplyStatus moves the recipient with Meta's message id, when the move
	// is allowed, and returns its phone; false when no recipient has the id
	// or the move is not allowed (a late or repeated status).
	ApplyStatus(ctx context.Context, u StatusUpdate) (string, bool, error)
	// MarkStops marks the recipients of phones whose message Meta accepted
	// within campaigns.StopWindow before at as having asked to stop.
	MarkStops(ctx context.Context, phones []string, at time.Time) (int64, error)
	// Tallies returns the counts of the campaigns, by id.
	Tallies(ctx context.Context, ids []shared.ID) (map[shared.ID]Tally, error)
	// EraseEnded erases the numbers, first names and message ids of the
	// recipients of campaigns finished before before.
	EraseEnded(ctx context.Context, before, now time.Time) (int64, error)
}

// AudienceReader reads an audience now (one query, used by the preview and
// the send): open aceites joined by number to the store's customers (with
// orders placed in the days, not cancelled, for recent_customers) and to
// its Interessados (in the status, not erased, for leads), one row per
// number, with whether Meta accepted a message of a campaign of the store to
// it at or after restSince.
type AudienceReader interface {
	People(ctx context.Context, a campaigns.Audience, now, restSince time.Time) ([]campaigns.Person, error)
}

// EventKind is a WhatsApp event of Meta's webhook kept in the inbox.
type EventKind string

// The kinds (meta_events, 0039).
const (
	EventMessageStatus  EventKind = "message_status"
	EventTemplateStatus EventKind = "template_status"
	EventStop           EventKind = "stop"
	EventQuality        EventKind = "quality"
)

// Change is one WhatsApp change of Meta's webhook, as the handler read it:
// the WhatsApp Business account it names and, by kind, Meta's ids only.
// From is the sender's number, for a stop only.
type Change struct {
	WABAID string
	Kind   EventKind
	// RefID is Meta's message id (message_status, stop), template id
	// (template_status) or the number's id (quality).
	RefID string
	// Status is the message's status (sent, delivered, read, failed) or the
	// template's event (APPROVED, REJECTED, PAUSED, DISABLED, ...).
	Status    string
	ErrorCode int
	// Reason is Meta's text of a template event.
	Reason     string
	From       string
	OccurredAt time.Time
}

// WebhookOutcome is what became of a change offered to the inbox.
type WebhookOutcome string

// The outcomes.
const (
	WebhookStored    WebhookOutcome = "stored"
	WebhookDuplicate WebhookOutcome = "duplicate"
	// WebhookUnknown is an account no store connected: the change is
	// dropped.
	WebhookUnknown WebhookOutcome = "unknown"
)

// WebhookInbox stores Meta's WhatsApp changes for the store whose connected
// account they name, once each (meta_whatsapp_event, 0039). It runs only in
// an empty scope, before any store is known.
type WebhookInbox interface {
	Store(ctx context.Context, c Change) (WebhookOutcome, error)
}

// Event is a stored WhatsApp change waiting for the worker.
type Event struct {
	ID         shared.ID
	Change     Change
	ReceivedAt time.Time
}

// EventOutcome is how the worker leaves an event.
type EventOutcome string

// The outcomes the worker records.
const (
	EventApplied EventOutcome = "applied"
	EventFailed  EventOutcome = "failed"
)

// Events is the worker's side of the inbox's WhatsApp events, in the
// store's system scope, inside a transaction.
type Events interface {
	// Pending returns at most limit WhatsApp events not applied yet, oldest
	// first.
	Pending(ctx context.Context, limit int) ([]Event, error)
	// Done records the outcome at now, and erases a stop's number.
	Done(ctx context.Context, id shared.ID, outcome EventOutcome, now time.Time) error
}

// StoreFacts is what the campaigns context reads of the store.
type StoreFacts struct {
	Slug      string
	Location  *time.Location
	Published bool
}

// Store reads the store's slug, time zone and whether its page is
// published (adapter/inproc over app/tenancy and app/portal), in any scope
// of the store.
type Store interface {
	Facts(ctx context.Context) (StoreFacts, error)
}

// TargetFacts is what a template's button needs of its item or kit.
type TargetFacts struct {
	Published bool
	Archived  bool
}

// Catalog reads the button targets (adapter/inproc over app/catalog), by
// id; an id that is not the store's is left out.
type Catalog interface {
	Targets(ctx context.Context, targets []ads.Target) (map[shared.ID]TargetFacts, error)
}

// LeadContact is an Interessado's WhatsApp, "" once erased.
type LeadContact struct {
	Phone  string
	Erased bool
}

// People finds the WhatsApp number of a customer or an Interessado of the
// store (adapter/inproc over app/customer and app/leads, order:read).
type People interface {
	// CustomerPhone returns the customer's WhatsApp, or ErrPersonNotFound.
	CustomerPhone(ctx context.Context, id shared.CustomerID) (string, error)
	// Lead returns the Interessado's WhatsApp, or ErrPersonNotFound.
	Lead(ctx context.Context, id shared.ID) (LeadContact, error)
}

// Names reads staff members' names by user id (adapter/inproc.AuditNames).
type Names interface {
	Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)
}

// Asking reads, in a store page scope, whether the store's WhatsApp account
// is connected or needs_reconnect (store_asks_whatsapp_news, 0039): one
// boolean, never anything of the account.
type Asking interface {
	StoreAsks(ctx context.Context) (bool, error)
}
