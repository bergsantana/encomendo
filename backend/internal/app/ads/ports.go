package ads

import (
	"context"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Secret is a text that must never be printed or logged: a Meta access
// token. Every format verb, slog and encoders show "[redacted]"; Reveal
// returns the text for the one call that needs it.
type Secret struct{ text string }

// NewSecret wraps text as a Secret.
func NewSecret(text string) Secret { return Secret{text: text} }

// Reveal returns the secret text. Call it only where it is sent to Meta or
// sealed by a vault.
func (s Secret) Reveal() string { return s.text }

// IsZero reports whether the secret is empty.
func (s Secret) IsZero() bool { return s.text == "" }

// String hides the secret from %s and %v.
func (Secret) String() string { return shared.Redacted }

// GoString hides the secret from %#v.
func (Secret) GoString() string { return "ads.Secret(" + shared.Redacted + ")" }

// LogValue hides the secret from slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(shared.Redacted) }

// MarshalText hides the secret from encoding/json and every text encoder.
func (Secret) MarshalText() ([]byte, error) { return []byte(shared.Redacted), nil }

// Login is what Facebook Login for Business gives back for an authorization
// code: the token of the store's Business Integration System User and the id
// of the store's own Meta business (client_business_id).
type Login struct {
	Access     Secret
	BusinessID string
	// ExpiresIn is zero for a token that does not expire.
	ExpiresIn time.Duration
}

// City is one answer of Meta's targeting search: Key goes in ads.Area.
type City struct {
	Key    string
	Name   string
	Region string
}

// Connector is the Dono's connection to Meta (Graph: oauth/access_token, me,
// me/accounts, me/adaccounts, act_{id}/adspixels, {page}/subscribed_apps,
// me/permissions). Errors match ErrMetaUnavailable (timeout, connection,
// 5xx), ErrMetaBusy (the business-use-case limit), ErrMetaUnauthorized (the
// token is refused or lacks a permission) or a *RefusedError; none carries a
// token. Reads may be retried by the adapter; writes never are.
type Connector interface {
	// AuthorizeURL returns the Facebook Login for Business dialog the Dono is
	// sent to, carrying state. It makes no call.
	AuthorizeURL(state string) string
	// ExchangeCode trades the login's authorization code for the store's
	// token and reads the store's business id (client_business_id).
	ExchangeCode(ctx context.Context, code string) (Login, error)
	// ListPages returns the Pages the token manages.
	ListPages(ctx context.Context, access Secret) ([]ads.Asset, error)
	// ListAdAccounts returns the ad accounts the token reaches, each with
	// its currency.
	ListAdAccounts(ctx context.Context, access Secret) ([]ads.AdAccount, error)
	// ListDatasets returns the datasets of one ad account.
	ListDatasets(ctx context.Context, access Secret, adAccountID string) ([]ads.Asset, error)
	// PageAccess returns the Page's own token, read with the business
	// token: Meta subscribes a Page's webhooks only with the Page's token.
	PageAccess(ctx context.Context, access Secret, pageID string) (Secret, error)
	// SubscribePage subscribes the app to the Page's leadgen field
	// (POST /{page}/subscribed_apps) with the Page's token, so form
	// contacts reach Interessados. Subscribing twice is no error.
	SubscribePage(ctx context.Context, pageAccess Secret, pageID string) error
	// Revoke asks Meta to drop the token ("Desconectar"). Ads already
	// running stay in Meta.
	Revoke(ctx context.Context, access Secret) error
}

// Step names the four creates of the ad chain, plus the lead form.
type Step string

// The steps an IdempotencyKey is made for.
const (
	StepCampaign Step = "campaign"
	StepAdSet    Step = "adset"
	StepCreative Step = "creative"
	StepAd       Step = "ad"
	StepLeadForm Step = "leadform"
)

// IdempotencyKey is sent as X-Client-Idempotent-Key, so a retry of a create
// after a lost answer returns the object the first try made.
type IdempotencyKey string

// NewKey returns the key of one step of one ad: the ad's own row id and the
// step, so it is the same on every retry and never shared between ads.
func NewKey(id shared.ID, s Step) IdempotencyKey {
	return IdempotencyKey(id.String() + ":" + string(s))
}

// Facts are what the adapter needs to write the bodies and the domain does
// not hold: where the ad lives at Meta and the store's own page and photo.
type Facts struct {
	PageID      string
	AdAccountID string
	// LinkURL is the address of the item's, kit's or store's page, with the
	// utm_* parameters already on it. Meta adds fbclid itself.
	LinkURL string
	// ImageHash comes from UploadImage.
	ImageHash string
	// Headline is the short title under the photo; optional.
	Headline string
	// WelcomeText is the first message of a WhatsApp ad's conversation.
	WelcomeText string
	// LeadFormID comes from CreateLeadForm; used by lead form ads only.
	LeadFormID string
	// Location is the store's time zone, to turn the schedule's dates into
	// instants.
	Location *time.Location
}

// CreateInput is one create of the chain. Parents holds the ids of the
// objects made before it: the campaign for the ad set, the ad set and the
// creative for the ad.
type CreateInput struct {
	Ad      *ads.Ad
	Facts   Facts
	Parents ads.MetaRefs
	Key     IdempotencyKey
}

// Image is a photo to upload once per ad: the stored object's bytes as they
// are. The adapter sniffs the type and sends a WebP photo as JPEG, which
// Meta takes everywhere (ADR 0043, phase 2).
type Image struct {
	Name string
	Data []byte
}

// LeadForm is the Meta form of a lead form ad. The questions are fixed: name
// and phone, the email when AsksEmail is set, and the opt-in question,
// never pre-checked, when AsksOptIn is set (ADR 0043).
type LeadForm struct {
	Name        string
	PrivacyURL  string
	ThankYouURL string
	AsksEmail   bool
	AsksOptIn   bool
	OptInText   string
}

// RunState is the configured status of a campaign, ad set or ad at Meta.
type RunState string

// The states SetStatus switches to, and the ones AdState may also read.
const (
	RunActive RunState = "ACTIVE"
	RunPaused RunState = "PAUSED"
	// RunArchived is "Encerrar": the campaign can never spend again, and its
	// results stay readable.
	RunArchived RunState = "ARCHIVED"
	// RunDeleted is a campaign deleted in Meta's Ads Manager; read only.
	RunDeleted RunState = "DELETED"
)

// ReviewState is Meta's review of an ad.
type ReviewState string

// The review states.
const (
	ReviewPending  ReviewState = "pending"
	ReviewApproved ReviewState = "approved"
	ReviewRejected ReviewState = "rejected"
)

// AdState is what the worker reads of one ad at Meta: its review (with
// Meta's reason when rejected, asked in Portuguese), the configured status
// of its campaign, which the store switches, and why the ad account does not
// deliver, if it does not.
type AdState struct {
	Review ReviewState
	// Reason is Meta's review feedback, set with ReviewRejected.
	Reason string
	// Campaign is ACTIVE, PAUSED, ARCHIVED or DELETED. An ad, ad set or
	// campaign Meta no longer knows reads as RunDeleted.
	Campaign RunState
	Issue    ads.Issue
}

// Publisher creates and runs the ad chain (Graph: act_{id}/campaigns,
// adsets, adcreatives, ads, adimages, minimum_budgets, {page}/leadgen_forms).
// Every create returns Meta's id of the new object and carries its
// IdempotencyKey, so a retry, now or in a later send of the same draft,
// returns the object the first try made. Errors are the port's: see
// Connector, plus ErrBudgetLimitAtMeta.
type Publisher interface {
	// MinimumBudget returns the smallest daily budget the ad account
	// accepts, in BRL. It is read live, never hard-coded.
	MinimumBudget(ctx context.Context, access Secret, adAccountID string) (shared.Money, error)
	// UploadImage uploads a photo and returns its image hash.
	UploadImage(ctx context.Context, access Secret, adAccountID string, img Image) (string, error)
	// CreateLeadForm creates the form on the Page and returns its id.
	CreateLeadForm(ctx context.Context, access Secret, pageID string, form LeadForm, key IdempotencyKey) (string, error)
	// CreateCampaign, CreateAdSet, CreateCreative and CreateAd make the
	// chain, always PAUSED, with special_ad_categories empty.
	CreateCampaign(ctx context.Context, access Secret, in CreateInput) (string, error)
	CreateAdSet(ctx context.Context, access Secret, in CreateInput) (string, error)
	CreateCreative(ctx context.Context, access Secret, in CreateInput) (string, error)
	CreateAd(ctx context.Context, access Secret, in CreateInput) (string, error)
	// SetStatus switches a campaign, ad set or ad to ACTIVE, PAUSED or
	// ARCHIVED by Meta's id. Switching to the state it is in is no error.
	SetStatus(ctx context.Context, access Secret, metaID string, state RunState) error
	// SetDailyBudget changes the ad set's budget. Meta allows 4 changes per
	// hour, which ads.Ad.ChangeBudget already counts; a change made in Ads
	// Manager can still use them up, and then this is ErrBudgetLimitAtMeta.
	SetDailyBudget(ctx context.Context, access Secret, adSetID string, b ads.Budget) error
	// Delete deletes a PAUSED object a draft's failed send made. An object
	// Meta no longer knows is no error.
	Delete(ctx context.Context, access Secret, metaID string) error
	// AdState reads the ad's review, its campaign's status and the ad
	// account's delivery issue.
	AdState(ctx context.Context, access Secret, adAccountID string, refs ads.MetaRefs) (AdState, error)
}

// Reporter reads the numbers of an ad (Graph: {ad}/insights).
type Reporter interface {
	// Insights returns one row per day with delivery, from through to
	// (both included) at the ad account's days, oldest first.
	Insights(ctx context.Context, access Secret, metaAdID string, from, to shared.CivilDate) ([]ads.Results, error)
	// Lifetime returns the ad's whole-life totals, with Meta's own count of
	// unique people (HasReach set).
	Lifetime(ctx context.Context, access Secret, metaAdID string) (ads.Totals, error)
}

// Locator searches Meta's cities for the region picker
// (Graph: search?type=adgeolocation, Brazil only).
type Locator interface {
	// SearchCities returns at most limit cities of Brazil whose name starts
	// with query, best match first.
	SearchCities(ctx context.Context, access Secret, query string, limit int) ([]City, error)
}

// LeadField is one answer of a lead form as Meta returns it (field_data):
// Name is the question's key and Values the answers, usually one.
type LeadField struct {
	Name   string
	Values []string
}

// MetaLead is a lead as Meta holds it: who sent which form of which ad, and
// what they typed.
type MetaLead struct {
	FormID    string
	MetaAdID  string
	CreatedAt time.Time
	Fields    []LeadField
	// OptIn is the answer to the opt-in checkbox ("Quero receber novidades
	// da loja pelo WhatsApp"), nil when the form had none.
	OptIn *bool
}

// LeadReader reads a lead back from Meta (Graph: GET /{leadgen_id} with the
// Page's own token, which it reads with access). A lead Meta no longer holds
// is an error matching shared.ErrNotFound; the other errors are the
// Connector's.
type LeadReader interface {
	FetchLead(ctx context.Context, access Secret, pageID, leadgenID string) (MetaLead, error)
}

// Graph is every Meta call the ads context makes. adapter/meta implements
// it; use cases depend on the smaller interfaces.
type Graph interface {
	Connector
	Publisher
	Reporter
	Locator
	LeadReader
}

// ActionSource is where Meta is told an event happened.
type ActionSource string

// The action sources Encomendo sends (ADR 0043, phase 4).
const (
	// ActionWebsite is an event of the store page ("Purchase"): it carries
	// the client's user agent, IP and the page's address.
	ActionWebsite ActionSource = "website"
	// ActionSystem is an event Encomendo's server saw ("Pagamento"): no
	// user agent, IP or address.
	ActionSystem ActionSource = "system_generated"
)

// ConversionEvent is one thing that happened on an order of a store whose
// visitor said "Aceitar" to measuring. Email, Phone, IP and UserAgent are the
// raw values: the adapter hashes what Meta wants hashed. The CPF or CNPJ is
// never a field here.
type ConversionEvent struct {
	// Name is Meta's event name, "Purchase" for an order placed and the
	// custom "Pagamento" for its first payment.
	Name string
	// Source is ActionWebsite or ActionSystem; empty reads as ActionWebsite.
	Source ActionSource
	At     time.Time
	// EventID is the order's id plus the event, for Meta's deduplication.
	EventID   string
	SourceURL string
	UserAgent string
	IP        string
	Email     string
	// Phone is digits with or without the country code.
	Phone string
	// FBC is the fb.1.{ms}.{fbclid} cookie value, sent as is.
	FBC   string
	Value shared.Money
}

// Conversions sends events to Meta's Conversions API
// (POST /{dataset}/events). Only events of orders that carry the visitor's
// consent are ever passed to it.
type Conversions interface {
	// SendEvents sends the batch for datasetID. testEventCode is set only
	// in development, so events show in Meta's test tool and not in reports.
	SendEvents(ctx context.Context, access Secret, datasetID string, events []ConversionEvent, testEventCode string) error
}

// Vault seals tokens at rest: adapter/secretbox.Box with META_TOKEN_KEYS.
// bind is TokenBind(tenant), so a ciphertext copied to another store never
// opens. Seal uses the current key and returns its id; Open accepts any key
// the ring still holds.
type Vault interface {
	Seal(plain, bind []byte) (ciphertext []byte, keyID string, err error)
	Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error)
}

// Connections keeps the store's Meta connection (meta_connections). Only
// staff and system scopes reach it, never the store page; any other scope,
// or a call outside a transaction, is an error.
type Connections interface {
	// Get returns the connection and whether the store has one.
	Get(ctx context.Context) (*ads.Connection, bool, error)
	// Save inserts a connection at version 0 (new, from ads.Connect) as
	// version 1, and updates a stored one at the version it was read at,
	// raising it by one. A new one when the store has a row, or a stored one
	// whose row changed or is gone (a "Desconectar" meanwhile), is
	// shared.ErrVersionConflict. A Page another store already picked is
	// ErrPageTaken.
	Save(ctx context.Context, c *ads.Connection) error
	// Delete removes the connection; nothing to remove is not an error.
	Delete(ctx context.Context) error
}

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

// StaffAccess reads a user's standing in a store for the OAuth callback,
// which has no session: adapter/inproc over app/tenancy and app/identity,
// run in the scope the callback sets (ADR 0009).
type StaffAccess interface {
	AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (Access, error)
}

// Access is what the authn middleware checks on every request, read afresh:
// the store is active (not suspended or unpaid), the user exists and the
// user's membership in the store exists, with its role.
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
