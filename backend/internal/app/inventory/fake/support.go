package fake

import (
	"context"
	"slices"
	"sync"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Catalog is an in-memory appinventory.Catalog.
type Catalog struct {
	mu    sync.Mutex
	items map[shared.ItemID]appinventory.CatalogItem
	fail  error
}

var _ appinventory.Catalog = (*Catalog)(nil)

// NewCatalog returns a catalog with no item.
func NewCatalog() *Catalog {
	return &Catalog{items: map[shared.ItemID]appinventory.CatalogItem{}}
}

// Put stores an item, replacing the one with its id: a test changes an
// item's options or origin the way an edit in Catálogo would.
func (c *Catalog) Put(item appinventory.CatalogItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[item.ID] = item
}

// Remove forgets the item with id, as a catalog that lost it would.
func (c *Catalog) Remove(id shared.ItemID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.items, id)
}

// Fail makes every later call return err; nil heals it.
func (c *Catalog) Fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fail = err
}

// Items implements appinventory.Catalog. It refuses a call outside a
// transaction, as the inproc adapter over the catalog repository would.
func (c *Catalog) Items(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]appinventory.CatalogItem, error) {
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail != nil {
		return nil, c.fail
	}
	out := map[shared.ItemID]appinventory.CatalogItem{}
	for _, id := range ids {
		if item, ok := c.items[id]; ok {
			item.Options = slices.Clone(item.Options)
			out[id] = item
		}
	}
	return out, nil
}

// Store is an appinventory.Store with a switchable "Usar Estoque"; its day
// follows the clock in its time zone.
type Store struct {
	mu      sync.Mutex
	enabled bool
	loc     *time.Location
	clock   appshared.Clock
}

var _ appinventory.Store = (*Store)(nil)

// NewStore returns a store with Estoque on, whose day is the clock's in loc.
func NewStore(loc *time.Location, clock appshared.Clock) *Store {
	return &Store{enabled: true, loc: loc, clock: clock}
}

// SetStockEnabled turns "Usar Estoque" on or off.
func (s *Store) SetStockEnabled(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = on
}

// StockEnabled implements appinventory.Store.
func (s *Store) StockEnabled(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled, nil
}

// Today implements appinventory.Store.
func (s *Store) Today(context.Context) (shared.CivilDate, error) {
	return shared.DateOf(s.clock.Now(), s.loc), nil
}

// Location implements appinventory.Store.
func (s *Store) Location(context.Context) (*time.Location, error) { return s.loc, nil }
