package fake

import (
	"context"
	"fmt"
	"sync"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Catalog is an appads.Catalog over a map of targets.
type Catalog struct {
	mu      sync.Mutex
	targets map[shared.ID]appads.TargetFacts
	fail    error
}

var _ appads.Catalog = (*Catalog)(nil)

// NewCatalog returns a catalog with no item or kit.
func NewCatalog() *Catalog { return &Catalog{targets: map[shared.ID]appads.TargetFacts{}} }

// Put sets the facts of the item or kit id.
func (c *Catalog) Put(id shared.ID, f appads.TargetFacts) {
	c.mu.Lock()
	c.targets[id] = f
	c.mu.Unlock()
}

// FailWith makes Targets fail with err; nil heals it.
func (c *Catalog) FailWith(err error) { c.mu.Lock(); c.fail = err; c.mu.Unlock() }

// Targets implements appads.Catalog.
func (c *Catalog) Targets(_ context.Context, targets []ads.Target) (map[shared.ID]appads.TargetFacts, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fail != nil {
		return nil, c.fail
	}
	out := map[shared.ID]appads.TargetFacts{}
	for _, t := range targets {
		if f, ok := c.targets[t.ID]; ok && (t.Kind == ads.TargetItem || t.Kind == ads.TargetKit) {
			out[t.ID] = f
		}
	}
	return out, nil
}

// Store is an appads.Store with settable facts.
type Store struct {
	mu       sync.Mutex
	facts    appads.StoreFacts
	city, uf string
}

var _ appads.Store = (*Store)(nil)

// NewStore returns a published store "loja" in São Paulo's zone with a
// cover photo, a WhatsApp number and no city.
func NewStore() *Store {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		loc = time.FixedZone("BRT", -3*3600)
	}
	return &Store{facts: appads.StoreFacts{
		Published: true, Slug: "loja", Location: loc, Cover: &appads.PhotoFile{ID: shared.PhotoID{0xc0}, Key: "t/x/portal/cover/c0"},
		WhatsApp: "5511999998888",
	}}
}

// Edit changes the facts.
func (s *Store) Edit(f func(*appads.StoreFacts)) { s.mu.Lock(); f(&s.facts); s.mu.Unlock() }

// SetCity sets the city of the Endereço de envio.
func (s *Store) SetCity(city, uf string) { s.mu.Lock(); s.city, s.uf = city, uf; s.mu.Unlock() }

// Facts implements appads.Store.
func (s *Store) Facts(context.Context) (appads.StoreFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.facts, nil
}

// Location implements appads.Store.
func (s *Store) Location(context.Context) (*time.Location, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.facts.Location, nil
}

// City implements appads.Store.
func (s *Store) City(context.Context) (string, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.city, s.uf, nil
}

// Photos is an appads.Photos over a map of keys to bytes.
type Photos struct {
	mu    sync.Mutex
	files map[string][]byte
}

var _ appads.Photos = (*Photos)(nil)

// NewPhotos returns storage with no object.
func NewPhotos() *Photos { return &Photos{files: map[string][]byte{}} }

// Put stores data under key.
func (p *Photos) Put(key string, data []byte) { p.mu.Lock(); p.files[key] = data; p.mu.Unlock() }

// Read implements appads.Photos.
func (p *Photos) Read(_ context.Context, key string) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	data, ok := p.files[key]
	if !ok {
		return nil, fmt.Errorf("fake photos: no object %q: %w", key, shared.ErrNotFound)
	}
	return data, nil
}

// SignGet implements appads.Photos.
func (p *Photos) SignGet(_ context.Context, key string, ttl time.Duration) (string, time.Time, error) {
	return "https://storage.test/" + key, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC).Add(ttl), nil
}

// Names is an appads.Names over a map.
type Names map[shared.UserID]string

var _ appads.Names = Names(nil)

// Members implements appads.Names.
func (n Names) Members(_ context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if name, ok := n[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}
