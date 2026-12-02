package portal

import (
	"context"
	"errors"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// UseCases is the driving port of the portal builder (the admin routes under
// /api/v1/admin/portal) and of the niche words every staff screen shows.
type UseCases interface {
	// Storefront returns the settings, or the defaults of a store that
	// never saved its page (portal:write).
	Storefront(ctx context.Context) (StorefrontView, error)
	// Templates lists the niche templates, in their order (portal:write).
	Templates(ctx context.Context) ([]TemplateView, error)
	// UseTemplate is "Usar este modelo" (portal:write).
	UseTemplate(ctx context.Context, in UseTemplateInput) (TemplateApplied, error)
	// SaveLook sets the brand colour (portal:write).
	SaveLook(ctx context.Context, in LookInput) (StorefrontView, error)
	// SaveSections sets the sections and the filter (portal:write).
	SaveSections(ctx context.Context, in SectionsInput) (StorefrontView, error)
	// SaveInfo replaces the information block (portal:write).
	SaveInfo(ctx context.Context, in InfoInput) (StorefrontView, error)
	// SavePix sets or removes the PIX key (portal:write).
	SavePix(ctx context.Context, in PixInput) (StorefrontView, error)
	// RequestPhotoUpload signs the upload of a logo or a cover
	// (portal:write).
	RequestPhotoUpload(ctx context.Context, slot portal.PhotoSlot, in UploadRequest) (UploadTicket, error)
	// SetPhoto confirms an uploaded logo, cover or footer photo, or removes
	// the photo when the key is nil (portal:write).
	SetPhoto(ctx context.Context, in PhotoInput) (StorefrontView, error)
	// Publish opens the page to the public (portal:write).
	Publish(ctx context.Context, version int) (StorefrontView, error)
	// Unpublish takes the page offline (portal:write).
	Unpublish(ctx context.Context, version int) (StorefrontView, error)
	// StoreWords returns the niche words of the store's template, or
	// Genérico's (order:read, every staff role).
	StoreWords(ctx context.Context) (portal.Words, error)
}

// ForStorefront is what the store page reads of the portal (adapter/inproc
// wraps it for app/storefront). It needs only a tenant in the scope, with or
// without a principal, and returns authz.ErrTenantRequired without one and
// appshared.ErrInvalidScope for a scope that mixes a client account with a
// tenant.
type ForStorefront interface {
	// Page returns the store page's settings, cached for 5 minutes under
	// t:{tenant}:portal:page and dropped by every portal write. A store
	// that never saved its page is unpublished, Genérico. It never carries
	// the PIX key.
	Page(ctx context.Context) (PageFacts, error)
	// Pix returns the store's PIX key, the zero key when it has none. It is
	// never cached: a removed key must stop showing at once.
	Pix(ctx context.Context) (portal.PixKey, error)
	// Photo returns the storage key of the store's logo, cover or footer
	// photo with this id, or catalog.ErrPhotoNotFound (matching
	// shared.ErrNotFound). The logo and cover show whether the page is
	// published or not; the footer photo only while the footer shows it.
	Photo(ctx context.Context, id shared.PhotoID) (string, error)
}

// ForClients is what Minhas encomendas reads of the portal (adapter/inproc
// wraps it for app/clientarea).
type ForClients interface {
	// Stores returns the name, slug and logo of each store in ids, for a
	// client account (authz.RequireClient). A store the account has no
	// order with, or that does not exist, is left out.
	Stores(ctx context.Context, ids []shared.TenantID) ([]ClientStore, error)
}

// The driven ports. Every method of Repository runs inside
// TxManager.WithinTx and returns appshared.ErrNoTransaction outside it.

// Repository stores the storefronts and reads the global templates.
type Repository interface {
	// Get returns the store's settings, or portal.NewStorefront(tenant)
	// (the defaults, version 1) when it has no row yet. A row that is not
	// the tenant's is not visible: RLS shows only the scope's own store.
	Get(ctx context.Context, tenant shared.TenantID) (*portal.Storefront, error)
	// Save stores s and returns the version it stored, which is
	// s.Version()+1. A store with no row yet gets one (s is then at
	// version 1); otherwise the row is updated while its version is still
	// s.Version(). A stale version, or a first save that lost a race to
	// another first save, is shared.ErrVersionConflict.
	Save(ctx context.Context, s *portal.Storefront) (version int, err error)
	// Template returns the template, or portal.ErrTemplateNotFound.
	Template(ctx context.Context, key portal.TemplateKey) (portal.Template, error)
	// Templates returns every template, Genérico first, then by name.
	Templates(ctx context.Context) ([]portal.Template, error)
	// Logos returns the logo photo key of each store in tenants that has
	// one, for the client area: a client scope reads only the stores it has
	// an order with.
	Logos(ctx context.Context, tenants []shared.TenantID) (map[shared.TenantID]string, error)
}

// Field is one of the store's item fields, as the filter shows it.
type Field struct {
	ID     shared.AttributeID
	Name   string
	Values []FieldValue
}

// FieldValue is one value of a Field.
type FieldValue struct {
	ID    shared.AttributeValueID
	Label string
}

// Catalog is what the portal needs of the catalog (app/catalog, through
// adapter/inproc). Every call runs in the caller's scope: the staff scope of
// the builder, or the store page's for Field.
type Catalog interface {
	// HasPublished reports whether the store has a published item or kit
	// that is not archived (catalog:read).
	HasPublished(ctx context.Context) (bool, error)
	// EnsureCategories adds the categories of names the store lacks,
	// matching by name ignoring case, and never renames one
	// (catalog:write).
	EnsureCategories(ctx context.Context, names []string) error
	// EnsureField returns the id of the store's item field called name,
	// adding it with values only when the store has none; an existing
	// field is never touched (catalog:write).
	EnsureField(ctx context.Context, name string, values []string) (shared.AttributeID, error)
	// Field returns the store's item field, or an error matching
	// shared.ErrNotFound. It needs only a tenant in the scope.
	Field(ctx context.Context, id shared.AttributeID) (Field, error)
}

// StoreFacts is what the portal reads of the store's own settings.
type StoreFacts struct {
	Slug          string
	Name          string
	WhatsAppPhone string
	// Workflow is the status workflow new orders take.
	Workflow tenancy.WorkflowRef
}

// StoreIdentity is a store's name and slug.
type StoreIdentity struct {
	Tenant shared.TenantID
	Slug   string
	Name   string
}

// Tenancy is what the portal needs of tenancy (app/tenancy, through
// adapter/inproc).
type Tenancy interface {
	// SetNiche stores key as the store's niche (tenants.niche), for the
	// apps that read it. It needs a caller who may change settings: owner
	// or admin.
	SetNiche(ctx context.Context, key portal.TemplateKey) error
	// StoreFacts returns the store of the scope's tenant. It needs only a
	// tenant in the scope, so the store page can call it.
	StoreFacts(ctx context.Context) (StoreFacts, error)
	// Stores returns the identity of each store in ids that the scope may
	// see: a client account sees the stores of its own orders.
	Stores(ctx context.Context, ids []shared.TenantID) ([]StoreIdentity, error)
}

// Workflows reads the status workflow presets (app/workflow, through
// adapter/inproc).
type Workflows interface {
	// Preset returns the latest published version of the preset with this
	// key, or an error matching shared.ErrNotFound.
	Preset(ctx context.Context, key string) (workflow.Workflow, error)
}

// ObjectInfo is what storage knows of an uploaded object.
type ObjectInfo struct {
	// Size is in bytes.
	Size int64
	// ETag names this version of the object, so later reads and the
	// promotion act on the bytes that were checked.
	ETag string
}

// SignedUpload is how an app uploads one object: Method to URL, sending
// exactly Headers, before ExpiresAt.
type SignedUpload struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

// Errors of PhotoStore, as the catalog's: the use cases turn them into the
// contract's answers, so one that leaks is a 500.
var (
	// ErrObjectMissing means storage has no object at the key.
	ErrObjectMissing = errors.New("portal: no object at the key")
	// ErrObjectChanged means the object at the key was replaced after it
	// was checked.
	ErrObjectChanged = errors.New("portal: object changed since it was checked")
)

// PhotoStore is the object store of the logo and the cover, with the shape
// of the catalog's (ADR 0028): uploads land in a staging area and a
// confirmed one is promoted to the photo's own place. Keys are
// portal.PortalPhotoKey values in both places. Every failure of the store
// but those named matches shared.ErrUnavailable.
type PhotoStore interface {
	// SignGet returns a URL that reads the recorded photo at key until
	// expiresAt, ttl from now.
	SignGet(ctx context.Context, key string, ttl time.Duration) (url string, expiresAt time.Time, err error)
	// PresignPut signs an upload of one object of contentType to key's
	// staging place, valid for ttl.
	PresignPut(ctx context.Context, key, contentType string, ttl time.Duration) (SignedUpload, error)
	// Stat returns the staged upload at key, or ErrObjectMissing.
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	// Head returns up to n leading bytes of the staged upload at key while
	// it is still the version etag names; ErrObjectMissing or
	// ErrObjectChanged otherwise.
	Head(ctx context.Context, key, etag string, n int) ([]byte, error)
	// DeleteUpload removes the staged upload at key; a missing one is no
	// error.
	DeleteUpload(ctx context.Context, key string) error
	// Promote copies the staged upload at key, at version etag, to the
	// photo's place, stored as contentType; ErrObjectMissing or
	// ErrObjectChanged as Head. Promoting the same upload again is
	// harmless.
	Promote(ctx context.Context, key, etag, contentType string) error
	// Delete removes the recorded photo's object at key; a missing one is
	// no error.
	Delete(ctx context.Context, key string) error
	// ReportOrphan tells the store that the object promoted to key has no
	// row: the transaction that recorded it failed after Promote.
	ReportOrphan(ctx context.Context, key string)
}
