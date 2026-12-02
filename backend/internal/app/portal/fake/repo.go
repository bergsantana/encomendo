package fake

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrRowSecurity is what the fake returns for a write RLS would refuse, as
// Postgres does with SQLSTATE 42501. It matches no sentinel: a use case that
// writes in the wrong scope is a bug and a 500.
var ErrRowSecurity = errors.New("fake: new row violates row-level security policy")

// Repo is an in-memory appportal.Repository. A row is visible only in a
// scope of its own store, and written only with a user in the scope; the
// logos are read by a client account only for the stores it was linked to
// with LinkClient, as the client policy does.
type Repo struct {
	mu        sync.Mutex
	rows      map[shared.TenantID]portal.StorefrontRecord
	templates []portal.Template
	clients   map[shared.ClientAccountID]map[shared.TenantID]bool
	faults    map[string]error
	reads     int
}

var _ appportal.Repository = (*Repo)(nil)

// NewRepo returns an empty repository with no templates.
func NewRepo() *Repo {
	return &Repo{
		rows:    map[shared.TenantID]portal.StorefrontRecord{},
		clients: map[shared.ClientAccountID]map[shared.TenantID]bool{},
		faults:  map[string]error{},
	}
}

// AddTemplate adds a global template, listed after the ones added before.
func (r *Repo) AddTemplate(t portal.Template) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.templates = append(r.templates, t)
}

// LinkClient lets client's scope read the logo of tenant: the client has an
// order there.
func (r *Repo) LinkClient(client shared.ClientAccountID, tenant shared.TenantID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.clients[client] == nil {
		r.clients[client] = map[shared.TenantID]bool{}
	}
	r.clients[client][tenant] = true
}

// Fail makes every later call of method ("Get", "Save", "Template",
// "Templates", "Logos") return err; nil heals it.
func (r *Repo) Fail(method string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.faults[method] = err
}

// Gets returns how many times Get ran, for cache tests.
func (r *Repo) Gets() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reads
}

// PlantLogoKey stores key as tenant's logo past every check, as a broken
// row would hold it, for tests of what readers do with a bad key.
func (r *Repo) PlantLogoKey(tenant shared.TenantID, key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.rows[tenant]
	rec.Tenant, rec.LogoKey = tenant, key
	r.rows[tenant] = rec
}

// PlantPresentation stores key as tenant's raw style past every check, as a
// style the registry has since retired would sit in the row, for tests of
// what readers do with it: Get restores it as it is and Presentation reads
// it as Padrão. Like PlantLogoKey, it needs a row that was saved once.
func (r *Repo) PlantPresentation(tenant shared.TenantID, key portal.PresentationKey) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.rows[tenant]
	rec.Tenant, rec.Presentation = tenant, key
	r.rows[tenant] = rec
}

// Stored returns the row of tenant, for tests that check what was written.
func (r *Repo) Stored(tenant shared.TenantID) (portal.StorefrontRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[tenant]
	if rec.Hero.Focal != nil {
		f := *rec.Hero.Focal // the caller gets its own copy, as Storefront.Hero gives
		rec.Hero.Focal = &f
	}
	return rec, ok
}

// enter checks the transaction and the fault for method and returns the
// scope. On success it returns with r.mu held.
func (r *Repo) enter(ctx context.Context, method string) (appshared.Scope, error) {
	if !sharedfake.InTx(ctx) {
		return appshared.Scope{}, appshared.ErrNoTransaction
	}
	r.mu.Lock()
	if err := r.faults[method]; err != nil {
		r.mu.Unlock()
		return appshared.Scope{}, err
	}
	return appshared.ScopeFrom(ctx), nil
}

// Get implements appportal.Repository.
func (r *Repo) Get(ctx context.Context, tenant shared.TenantID) (*portal.Storefront, error) {
	scope, err := r.enter(ctx, "Get")
	if err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	r.reads++
	rec, ok := r.rows[tenant]
	if !ok || scope.TenantID != tenant {
		return portal.NewStorefront(tenant), nil
	}
	return portal.RestoreStorefront(rec)
}

// Save implements appportal.Repository.
func (r *Repo) Save(ctx context.Context, s *portal.Storefront) (int, error) {
	scope, err := r.enter(ctx, "Save")
	if err != nil {
		return 0, err
	}
	defer r.mu.Unlock()
	if scope.TenantID != s.Tenant() || scope.UserID.IsZero() {
		return 0, ErrRowSecurity
	}
	stored, exists := r.rows[s.Tenant()]
	if exists && stored.Version != s.Version() || !exists && s.Version() != 1 {
		return 0, shared.ErrVersionConflict
	}
	rec := recordOf(s)
	rec.Version = s.Version() + 1
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, s.Tenant())
	r.rows[s.Tenant()] = rec
	return rec.Version, nil
}

func recordOf(s *portal.Storefront) portal.StorefrontRecord {
	rec := portal.StorefrontRecord{
		Tenant: s.Tenant(), Template: s.Template(), Colour: s.Colour(), Sections: s.Sections(),
		Info: s.Info(), Pix: s.Pix(), Version: s.Version(),
		// The stored key, never the effective one: a retired style survives.
		Presentation: s.StoredPresentation(), Hero: s.Hero(), // Hero returns its own Focal copy.
		// Each getter returns its own copy.
		Theme: s.Theme(), Header: s.Header(), Strip: s.Strip(), CatalogDisplay: s.CatalogDisplay(), Footer: s.Footer(),
	}
	rec.LogoKey, _ = s.PhotoKey(portal.SlotLogo)
	rec.CoverKey, _ = s.PhotoKey(portal.SlotCover)
	rec.FooterKey, _ = s.PhotoKey(portal.SlotFooter)
	rec.Filter, _ = s.Filter()
	rec.PublishedAt, _ = s.PublishedAt()
	return rec
}

// Template implements appportal.Repository.
func (r *Repo) Template(ctx context.Context, key portal.TemplateKey) (portal.Template, error) {
	if _, err := r.enter(ctx, "Template"); err != nil {
		return portal.Template{}, err
	}
	defer r.mu.Unlock()
	for _, t := range r.templates {
		if t.Key == key {
			return t, nil
		}
	}
	return portal.Template{}, fmt.Errorf("template %s: %w", key, portal.ErrTemplateNotFound)
}

// Templates implements appportal.Repository: Genérico first, then by name.
func (r *Repo) Templates(ctx context.Context) ([]portal.Template, error) {
	if _, err := r.enter(ctx, "Templates"); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	out := slices.Clone(r.templates)
	slices.SortStableFunc(out, func(a, b portal.Template) int {
		switch {
		case a.Key == portal.GenericKey && b.Key != portal.GenericKey:
			return -1
		case b.Key == portal.GenericKey && a.Key != portal.GenericKey:
			return 1
		}
		return cmp.Or(appshared.ComparePtBR(a.Name, b.Name), strings.Compare(string(a.Key), string(b.Key)))
	})
	return out, nil
}

// Logos implements appportal.Repository: in a client scope only the stores
// the client was linked to, in any other scope the scope's own store.
func (r *Repo) Logos(ctx context.Context, tenants []shared.TenantID) (map[shared.TenantID]string, error) {
	scope, err := r.enter(ctx, "Logos")
	if err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	visible := func(t shared.TenantID) bool {
		if !scope.ClientAccountID.IsZero() {
			return r.clients[scope.ClientAccountID][t]
		}
		return scope.TenantID == t
	}
	out := map[shared.TenantID]string{}
	for _, t := range tenants {
		if rec, ok := r.rows[t]; ok && visible(t) && rec.LogoKey != "" {
			out[t] = rec.LogoKey
		}
	}
	return out, nil
}
