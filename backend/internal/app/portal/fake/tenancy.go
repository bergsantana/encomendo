package fake

import (
	"context"
	"fmt"
	"slices"
	"sync"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// Tenancy is an appportal.Tenancy over a fixed set of stores. SetNiche needs
// an owner or an admin of the store in the scope, as the real one does;
// StoreFacts needs only a tenant in the scope; Stores shows a client
// account only the stores it was linked to.
type Tenancy struct {
	mu      sync.Mutex
	stores  map[shared.TenantID]appportal.StoreFacts
	niches  map[shared.TenantID]portal.TemplateKey
	clients map[shared.ClientAccountID]map[shared.TenantID]bool
	err     error
	reads   int
}

var _ appportal.Tenancy = (*Tenancy)(nil)

// NewTenancy returns a directory with no stores.
func NewTenancy() *Tenancy {
	return &Tenancy{
		stores:  map[shared.TenantID]appportal.StoreFacts{},
		niches:  map[shared.TenantID]portal.TemplateKey{},
		clients: map[shared.ClientAccountID]map[shared.TenantID]bool{},
	}
}

// AddStore gives tenant its facts.
func (t *Tenancy) AddStore(tenant shared.TenantID, facts appportal.StoreFacts) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stores[tenant] = facts
}

// LinkClient lets client see tenant: the client has an order there.
func (t *Tenancy) LinkClient(client shared.ClientAccountID, tenant shared.TenantID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.clients[client] == nil {
		t.clients[client] = map[shared.TenantID]bool{}
	}
	t.clients[client][tenant] = true
}

// Niche returns the template key stored as tenant's niche, and whether one
// was set.
func (t *Tenancy) Niche(tenant shared.TenantID) (portal.TemplateKey, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	k, ok := t.niches[tenant]
	return k, ok
}

// Fail makes every later call return err; nil heals it.
func (t *Tenancy) Fail(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.err = err
}

// Reads returns how many times StoreFacts was called, for cache tests.
func (t *Tenancy) Reads() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.reads
}

// SetNiche implements appportal.Tenancy.
func (t *Tenancy) SetNiche(ctx context.Context, key portal.TemplateKey) error {
	p, err := authz.RequireUser(ctx)
	if err != nil {
		return err
	}
	if !p.HasTenant() {
		return authz.ErrTenantRequired
	}
	if p.Role() != shared.RoleOwner && p.Role() != shared.RoleAdmin {
		return fmt.Errorf("role %s may not change the store's niche: %w", p.Role(), shared.ErrForbidden)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return t.err
	}
	tenant := p.TenantID()
	prev, had := t.niches[tenant]
	sharedfake.OnRollback(ctx, func() {
		t.mu.Lock()
		defer t.mu.Unlock()
		if had {
			t.niches[tenant] = prev
		} else {
			delete(t.niches, tenant)
		}
	})
	t.niches[tenant] = key
	return nil
}

// StoreFacts implements appportal.Tenancy.
func (t *Tenancy) StoreFacts(ctx context.Context) (appportal.StoreFacts, error) {
	tenant := appshared.ScopeFrom(ctx).TenantID
	if tenant.IsZero() {
		return appportal.StoreFacts{}, authz.ErrTenantRequired
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.reads++
	if t.err != nil {
		return appportal.StoreFacts{}, t.err
	}
	f, ok := t.stores[tenant]
	if !ok {
		return appportal.StoreFacts{}, fmt.Errorf("store %s: %w", tenant, shared.ErrNotFound)
	}
	return f, nil
}

// Stores implements appportal.Tenancy.
func (t *Tenancy) Stores(ctx context.Context, ids []shared.TenantID) ([]appportal.StoreIdentity, error) {
	scope := appshared.ScopeFrom(ctx)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.err != nil {
		return nil, t.err
	}
	var out []appportal.StoreIdentity
	for _, id := range ids {
		f, ok := t.stores[id]
		visible := scope.TenantID == id || t.clients[scope.ClientAccountID][id] && !scope.ClientAccountID.IsZero()
		if ok && visible {
			out = append(out, appportal.StoreIdentity{Tenant: id, Slug: f.Slug, Name: f.Name})
		}
	}
	return out, nil
}

// Workflows is an appportal.Workflows over a fixed set of presets.
type Workflows struct {
	mu      sync.Mutex
	presets []workflow.Workflow
	err     error
}

var _ appportal.Workflows = (*Workflows)(nil)

// NewWorkflows returns a source with no presets.
func NewWorkflows() *Workflows { return &Workflows{} }

// Add gives the source a preset; a later version of the same key replaces
// the earlier.
func (w *Workflows) Add(p workflow.Workflow) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.presets = slices.DeleteFunc(w.presets, func(old workflow.Workflow) bool { return old.Key() == p.Key() })
	w.presets = append(w.presets, p)
}

// Fail makes every later call return err; nil heals it.
func (w *Workflows) Fail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.err = err
}

// Preset implements appportal.Workflows.
func (w *Workflows) Preset(_ context.Context, key string) (workflow.Workflow, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil {
		return workflow.Workflow{}, w.err
	}
	for _, p := range w.presets {
		if p.Key() == key {
			return p, nil
		}
	}
	return workflow.Workflow{}, fmt.Errorf("preset %q: %w", key, shared.ErrNotFound)
}
