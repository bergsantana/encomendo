package ads

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ListFilter narrows "Anúncios" to one status; the zero value is every ad.
type ListFilter struct{ Status ads.Status }

// Ads keeps the store's ads and their results by day (ads, ad_results,
// 0035). Like Connections it serves only a staff or system scope of a
// store, inside a transaction; the store is always the scope's.
type Ads interface {
	// ByID returns the ad, or ErrAdNotFound.
	ByID(ctx context.Context, id shared.ID) (*ads.Ad, error)
	// List returns one page of the store's ads, newest first.
	List(ctx context.Context, f ListFilter, page shared.PageRequest) (shared.Page[*ads.Ad], error)
	// Insert stores a new ad (version 0) as version 1. A target that is not
	// the store's item or kit is ErrTargetGone.
	Insert(ctx context.Context, a *ads.Ad) error
	// Update saves the ad at the version it was read at and raises it by
	// one; a row that changed or is gone is shared.ErrVersionConflict.
	Update(ctx context.Context, a *ads.Ad) error
	// Delete removes a draft at the version it was read at, with the same
	// conflict as Update.
	Delete(ctx context.Context, a *ads.Ad) error
	// ToPoll returns the ads the worker reads from Meta at now: those in
	// review, active or paused, and those ended less than PollEndedFor ago
	// whose results were last read more than PollEndedEvery ago.
	ToPoll(ctx context.Context, now time.Time) ([]*ads.Ad, error)
	// Days returns the ad's results from through to, oldest first.
	Days(ctx context.Context, id shared.ID, from, to shared.CivilDate) ([]ads.Results, error)
	// SpendOn returns each ad's spend on day; an ad with no row that day is
	// left out.
	SpendOn(ctx context.Context, ids []shared.ID, day shared.CivilDate) (map[shared.ID]shared.Money, error)
	// SaveDays writes the ad's days, replacing a day already stored: Meta
	// revises the last days.
	SaveDays(ctx context.Context, id shared.ID, days []ads.Results, fetchedAt time.Time) error
	// Orders counts, for each ad of ids, the store's orders that came from
	// it (order_ad_sources, either way), cancelled ones left out, with the
	// sum of their totals as they are now, the frete included; only those
	// placed within w when w is not zero. An ad with none is left out.
	Orders(ctx context.Context, ids []shared.ID, w Window) (map[shared.ID]OrderTotals, error)
}

// Window is [From, To): the instants a period's store days span. The zero
// Window is the ads' whole life.
type Window struct{ From, To time.Time }

// OrderTotals are "Pedidos" and "Valor dos pedidos" of one ad, counted from
// Encomendo's own orders, never read from Meta (ADR 0043, phase 4).
type OrderTotals struct {
	Count int64
	Value shared.Money
}

// TargetFacts is an item or kit as an ad needs it, read from the catalog.
type TargetFacts struct {
	Name      string
	Published bool
	Archived  bool
	// Photos are the target's photos with their storage keys, in order.
	Photos []PhotoFile
}

// PhotoFile is a stored photo: its id and the key of its object.
type PhotoFile struct {
	ID  shared.PhotoID
	Key string
}

// Catalog reads the items and kits ads point at (adapter/inproc over
// app/catalog, catalog:read in the caller's staff scope).
type Catalog interface {
	// Targets returns the facts of each item or kit target, by id; a target
	// the store has no row for is left out. Build and page targets are
	// ignored.
	Targets(ctx context.Context, targets []ads.Target) (map[shared.ID]TargetFacts, error)
}

// StoreFacts is what an ad needs of the store besides its catalog: whether
// its page is on the air, its address, its cover photo and its time zone.
type StoreFacts struct {
	Published bool
	Slug      string
	Location  *time.Location
	// Cover is nil when the page has no cover photo.
	Cover *PhotoFile
	// WhatsApp is the store's number (Configurações), "" without one. The
	// privacy notice Encomendo serves shows it (ADR 0043, phase 3).
	WhatsApp string
}

// Store reads the store (adapter/inproc over app/portal, app/tenancy and
// app/shipping).
type Store interface {
	// Facts reads StoreFacts in a staff scope of any role.
	Facts(ctx context.Context) (StoreFacts, error)
	// Location reads the store's time zone in any scope of the store, the
	// worker's included.
	Location(ctx context.Context) (*time.Location, error)
	// City reads the city and UF of Configurações › Envio › Endereço de
	// envio, for a role that may read it (ads:manage is Dono and Admin, who
	// may); both are empty when the store has none.
	City(ctx context.Context) (city, uf string, err error)
}

// Photos reads the stored photos of the catalog and the store page
// (adapter/storage).
type Photos interface {
	// Read returns the object's bytes, at most 10 MB.
	Read(ctx context.Context, key string) ([]byte, error)
	// SignGet returns a URL that reads the object until expiresAt.
	SignGet(ctx context.Context, key string, ttl time.Duration) (url string, expiresAt time.Time, err error)
}

// Names reads staff members' names by user id, for "Criado por"
// (adapter/inproc.AuditNames). An id with no account is left out.
type Names interface {
	Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)
}

// StoredSettings is the store's ads settings row: its own privacy link, ""
// for none, and the row's version, 0 when it was never saved.
type StoredSettings struct {
	PrivacyURL string
	Version    int
}

// Settings keeps the store's ads settings (ads_settings, 0036), apart from
// the Meta connection so connecting and disconnecting never touch them. It
// serves a staff or system scope of a store, inside a transaction.
type Settings interface {
	// Get returns the row, or the zero StoredSettings when the store never
	// saved one.
	Get(ctx context.Context) (StoredSettings, error)
	// Save stores privacyURL ("" for none). Version 0 inserts the row as
	// version 1, and a row already there is shared.ErrVersionConflict;
	// version n updates the row still at n to n+1, and any other row is
	// shared.ErrVersionConflict.
	Save(ctx context.Context, privacyURL string, version int) error
}
