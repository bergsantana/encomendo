package inproc

import (
	"context"
	"errors"
	"fmt"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// The portal's ports onto the catalog, tenancy and workflow contexts. Each
// maps types; the other side authorizes in the caller's scope: the staff
// scope of the page builder, or the store page's for Field. Two lookups
// live here because the other context has no query for them (Stores and
// Preset below) and a new one is not worth a port change.

// CatalogForPortal is what PortalCatalog needs of app/catalog:
// *appcatalog.Service.
type CatalogForPortal interface {
	HasPublished(ctx context.Context) (bool, error)
	EnsureCategories(ctx context.Context, names []string) error
	EnsureField(ctx context.Context, name string, values []string) (shared.AttributeID, error)
	FieldForStore(ctx context.Context, id shared.AttributeID) (appcatalog.StoreAttribute, error)
}

// PortalCatalog implements apportal.Catalog over app/catalog.
type PortalCatalog struct{ catalog CatalogForPortal }

var _ apportal.Catalog = (*PortalCatalog)(nil)

// NewPortalCatalog returns the portal's catalog port.
func NewPortalCatalog(c CatalogForPortal) *PortalCatalog { return &PortalCatalog{catalog: c} }

// HasPublished reports whether the store has a published item or kit
// (catalog:read there).
func (c *PortalCatalog) HasPublished(ctx context.Context) (bool, error) {
	return c.catalog.HasPublished(ctx)
}

// EnsureCategories adds the categories the store lacks (catalog:write there).
func (c *PortalCatalog) EnsureCategories(ctx context.Context, names []string) error {
	return c.catalog.EnsureCategories(ctx, names)
}

// EnsureField returns the id of the store's item field called name, adding
// it only when the store has none (catalog:write there).
func (c *PortalCatalog) EnsureField(ctx context.Context, name string, values []string) (shared.AttributeID, error) {
	return c.catalog.EnsureField(ctx, name, values)
}

// Field returns the store's item field, which needs only a tenant in the
// scope, so the store page's filter can read it.
func (c *PortalCatalog) Field(ctx context.Context, id shared.AttributeID) (apportal.Field, error) {
	a, err := c.catalog.FieldForStore(ctx, id)
	if err != nil {
		return apportal.Field{}, err
	}
	f := apportal.Field{ID: a.ID, Name: a.Name, Values: make([]apportal.FieldValue, 0, len(a.Values))}
	for _, v := range a.Values {
		f.Values = append(f.Values, apportal.FieldValue{ID: v.ID, Label: v.Label})
	}
	return f, nil
}

// TenancyForPortal is what PortalTenancy needs of app/tenancy:
// *apptenancy.Service.
type TenancyForPortal interface {
	SetNiche(ctx context.Context, key portal.TemplateKey) error
	StoreDefaults(ctx context.Context) (apptenancy.StoreDefaultsView, error)
}

// PortalTenancy implements apportal.Tenancy over app/tenancy.
type PortalTenancy struct{ tenancy TenancyForPortal }

var _ apportal.Tenancy = (*PortalTenancy)(nil)

// NewPortalTenancy returns the portal's tenancy port.
func NewPortalTenancy(t TenancyForPortal) *PortalTenancy { return &PortalTenancy{tenancy: t} }

// SetNiche stores key as the store's niche (portal:write there), in the
// caller's transaction.
func (t *PortalTenancy) SetNiche(ctx context.Context, key portal.TemplateKey) error {
	return t.tenancy.SetNiche(ctx, key)
}

// StoreFacts returns the store of the scope's tenant, which needs only a
// tenant in the scope.
func (t *PortalTenancy) StoreFacts(ctx context.Context) (apportal.StoreFacts, error) {
	v, err := t.tenancy.StoreDefaults(ctx)
	if err != nil {
		return apportal.StoreFacts{}, err
	}
	return apportal.StoreFacts{Slug: v.Slug, Name: v.StoreName, WhatsAppPhone: v.WhatsAppPhone, Workflow: v.Workflow}, nil
}

// errClientStores is what Stores answers a client scope: the store of a
// client's order is read from the client_orders view, not from tenants,
// which encomendo_app cannot read in a client scope. Minhas encomendas takes
// the name, slug and logo from the order views (apporder.ClientStore), so
// nothing calls apportal.ForClients today; this is a wiring bug, not a
// domain answer, and is a 500.
var errClientStores = errors.New("inproc: a client scope reads its stores from the client order views, not from tenancy")

// Stores returns the identity of the store in the scope when it is among ids:
// a staff scope or a store page scope sees its own store only. A client
// scope is refused (errClientStores).
func (t *PortalTenancy) Stores(ctx context.Context, ids []shared.TenantID) ([]apportal.StoreIdentity, error) {
	scope := appshared.ScopeFrom(ctx)
	if !scope.ClientAccountID.IsZero() {
		return nil, errClientStores
	}
	tenant := scope.TenantID
	var wanted bool
	for _, id := range ids {
		wanted = wanted || id == tenant
	}
	if tenant.IsZero() || !wanted {
		return []apportal.StoreIdentity{}, nil
	}
	v, err := t.tenancy.StoreDefaults(ctx)
	if err != nil {
		return nil, err
	}
	return []apportal.StoreIdentity{{Tenant: tenant, Slug: v.Slug, Name: v.StoreName}}, nil
}

// PresetSource is what PortalWorkflows needs of app/workflow:
// *appworkflow.Service.
type PresetSource interface {
	Presets(ctx context.Context) ([]appworkflow.View, error)
	Get(ctx context.Context, id shared.WorkflowID, version int) (workflow.Workflow, error)
}

// PortalWorkflows implements apportal.Workflows over app/workflow.
type PortalWorkflows struct{ source PresetSource }

var _ apportal.Workflows = (*PortalWorkflows)(nil)

// NewPortalWorkflows returns the portal's workflow port.
func NewPortalWorkflows(s PresetSource) *PortalWorkflows { return &PortalWorkflows{source: s} }

// Preset returns the latest published version of the preset with this key,
// or an error matching shared.ErrNotFound. It lists the presets (settings:read,
// which every role has, and the cache of app/workflow) and reads the version
// the list names.
func (w *PortalWorkflows) Preset(ctx context.Context, key string) (workflow.Workflow, error) {
	presets, err := w.source.Presets(ctx)
	if err != nil {
		return workflow.Workflow{}, err
	}
	for _, p := range presets {
		if p.Key == key {
			return w.source.Get(ctx, p.ID, p.Version)
		}
	}
	return workflow.Workflow{}, fmt.Errorf("workflow preset %q: %w", key, shared.ErrNotFound)
}
