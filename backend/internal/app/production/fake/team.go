package fake

import (
	"context"
	"sync"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type member struct {
	name string
	role shared.Role
}

// Members is an in-memory appproduction.Members.
type Members struct {
	mu      sync.Mutex
	members map[shared.TenantID]map[shared.UserID]member
	fail    error
}

var _ appproduction.Members = (*Members)(nil)

// NewMembers returns a team with no member.
func NewMembers() *Members {
	return &Members{members: map[shared.TenantID]map[shared.UserID]member{}}
}

// Add makes user a member of tenant with role, known as name.
func (m *Members) Add(tenant shared.TenantID, user shared.UserID, name string, role shared.Role) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.members[tenant] == nil {
		m.members[tenant] = map[shared.UserID]member{}
	}
	m.members[tenant][user] = member{name: name, role: role}
}

// Fail makes every later call return err; nil heals it.
func (m *Members) Fail(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

// Remove takes user out of tenant's team.
func (m *Members) Remove(tenant shared.TenantID, user shared.UserID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.members[tenant], user)
}

// Names implements appproduction.Members.
func (m *Members) Names(_ context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return nil, m.fail
	}
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if mem, ok := m.members[tenant][id]; ok {
			out[id] = mem.name
		}
	}
	return out, nil
}

// CanProduce implements appproduction.Members.
func (m *Members) CanProduce(_ context.Context, tenant shared.TenantID, user shared.UserID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return false, m.fail
	}
	mem, ok := m.members[tenant][user]
	return ok && identity.Allows(mem.role, identity.PermProductionWrite), nil
}

// Store is an appproduction.Store whose setting a test turns on and off.
type Store struct {
	mu      sync.Mutex
	enabled bool
	fail    error
}

var _ appproduction.Store = (*Store)(nil)

// NewStore returns a store with Produção set to enabled.
func NewStore(enabled bool) *Store { return &Store{enabled: enabled} }

// SetEnabled turns Produção on or off.
func (s *Store) SetEnabled(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enabled = on
}

// Fail makes every later call return err; nil heals it.
func (s *Store) Fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = err
}

// ProductionEnabled implements appproduction.Store.
func (s *Store) ProductionEnabled(context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabled, s.fail
}
