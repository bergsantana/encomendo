// Package fake holds an in-memory relay.Store for the relay's tests and
// the port's contract suite.
package fake

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Row is one stored event with its relay state.
type Row struct {
	Tenant      shared.TenantID
	Event       relay.Event
	PublishedAt time.Time
	NextAt      time.Time
	FailedAt    time.Time
	LastError   string
}

// Store is an in-memory relay.Store. Like the Postgres adapter it works only
// inside a fake transaction in a store's system scope, sees only that
// store's events, and undoes a failed transaction's marks.
type Store struct {
	mu   sync.Mutex
	rows map[int64]Row
	next int64
	// Locked holds event ids another transaction holds: ClaimDue skips them.
	locked map[int64]bool
	fail   map[string]error
}

// NewStore returns a store with no event.
func NewStore() *Store {
	return &Store{rows: map[int64]Row{}, locked: map[int64]bool{}, fail: map[string]error{}}
}

// Add stores a pending event of tenant and returns its id.
func (s *Store) Add(tenant shared.TenantID, name string, payload string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	s.rows[s.next] = Row{Tenant: tenant, Event: relay.Event{ID: s.next, Name: name, Payload: []byte(payload)}}
	return s.next
}

// Put stores r as it is, for tests that need a published or failed row.
func (s *Store) Put(r Row) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rows[r.Event.ID] = r
	s.next = max(s.next, r.Event.ID)
}

// Lock marks id as held by another transaction.
func (s *Store) Lock(id int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.locked[id] = true
}

// Fail makes method return err from now on.
func (s *Store) Fail(method string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail[method] = err
}

// Row returns event id's row.
func (s *Store) Row(id int64) (Row, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.rows[id]
	return r, ok
}

// enter checks the transaction, the scope and the fault knobs, and returns
// the scope's store with the lock held.
func (s *Store) enter(ctx context.Context, method string) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if !sc.System || sc.TenantID.IsZero() || sc.Store || !sc.UserID.IsZero() {
		return shared.TenantID{}, fmt.Errorf("relay %s outside a store's system scope: %w", method, shared.ErrForbidden)
	}
	s.mu.Lock()
	if err := s.fail[method]; err != nil {
		s.mu.Unlock()
		return shared.TenantID{}, err
	}
	return sc.TenantID, nil
}

// ClaimDue implements relay.Store.
func (s *Store) ClaimDue(ctx context.Context, now time.Time, limit int, leaseUntil time.Time) ([]relay.Event, error) {
	tenant, err := s.enter(ctx, "ClaimDue")
	if err != nil {
		return nil, err
	}
	defer s.mu.Unlock()
	var out []relay.Event
	for _, r := range s.rows {
		due := r.PublishedAt.IsZero() && r.FailedAt.IsZero() && (r.NextAt.IsZero() || !r.NextAt.After(now))
		if r.Tenant == tenant && due && !s.locked[r.Event.ID] {
			out = append(out, r.Event)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	for i, e := range out {
		sharedfake.KeepOnRollback(ctx, &s.mu, s.rows, e.ID)
		r := s.rows[e.ID]
		r.NextAt = leaseUntil
		r.Event.Attempts++
		s.rows[e.ID] = r
		out[i] = r.Event
	}
	return out, nil
}

// update changes the scope's event id, undone on rollback.
func (s *Store) update(ctx context.Context, method string, id int64, change func(*Row)) error {
	tenant, err := s.enter(ctx, method)
	if err != nil {
		return err
	}
	defer s.mu.Unlock()
	r, ok := s.rows[id]
	if !ok || r.Tenant != tenant {
		return shared.ErrNotFound
	}
	sharedfake.KeepOnRollback(ctx, &s.mu, s.rows, id)
	change(&r)
	s.rows[id] = r
	return nil
}

// MarkPublished implements relay.Store.
func (s *Store) MarkPublished(ctx context.Context, id int64, at time.Time) error {
	return s.update(ctx, "MarkPublished", id, func(r *Row) { r.PublishedAt = at })
}

// MarkRetry implements relay.Store.
func (s *Store) MarkRetry(ctx context.Context, id int64, attempts int, next time.Time, lastError string) error {
	return s.update(ctx, "MarkRetry", id, func(r *Row) {
		r.Event.Attempts, r.NextAt, r.LastError = attempts, next, lastError
	})
}

// MarkFailed implements relay.Store.
func (s *Store) MarkFailed(ctx context.Context, id int64, attempts int, at time.Time, lastError string) error {
	return s.update(ctx, "MarkFailed", id, func(r *Row) {
		r.Event.Attempts, r.FailedAt, r.LastError = attempts, at, lastError
	})
}

// Purge implements relay.Store.
func (s *Store) Purge(ctx context.Context, before time.Time) (int64, error) {
	tenant, err := s.enter(ctx, "Purge")
	if err != nil {
		return 0, err
	}
	defer s.mu.Unlock()
	var n int64
	for id, r := range s.rows {
		if r.Tenant == tenant && !r.PublishedAt.IsZero() && r.PublishedAt.Before(before) {
			sharedfake.KeepOnRollback(ctx, &s.mu, s.rows, id)
			delete(s.rows, id)
			n++
		}
	}
	return n, nil
}

var _ relay.Store = (*Store)(nil)
