package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Catalog is an appportal.Catalog over the categories, fields and
// published rows of each store. Like the real one, HasPublished needs
// catalog:read, EnsureCategories and EnsureField need catalog:write, and
// Field needs only a tenant in the scope; every call sees the store in the
// scope. A write undoes itself when the portal's transaction fails.
type Catalog struct {
	mu         sync.Mutex
	ids        appshared.IDGenerator
	categories map[shared.TenantID][]string
	fields     map[shared.TenantID][]appportal.Field
	published  map[shared.TenantID]bool
	err        error
	calls      []string
}

var _ appportal.Catalog = (*Catalog)(nil)

// NewCatalog returns a catalog with nothing in any store.
func NewCatalog(ids appshared.IDGenerator) *Catalog {
	return &Catalog{
		ids: ids, categories: map[shared.TenantID][]string{},
		fields: map[shared.TenantID][]appportal.Field{}, published: map[shared.TenantID]bool{},
	}
}

// SetPublished says whether tenant has a published item or kit.
func (c *Catalog) SetPublished(tenant shared.TenantID, published bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.published[tenant] = published
}

// AddCategory gives tenant a category.
func (c *Catalog) AddCategory(tenant shared.TenantID, name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.categories[tenant] = append(c.categories[tenant], name)
}

// AddField gives tenant an item field with values, and returns it.
func (c *Catalog) AddField(tenant shared.TenantID, name string, values ...string) appportal.Field {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.addField(tenant, name, values)
}

func (c *Catalog) addField(tenant shared.TenantID, name string, values []string) appportal.Field {
	f := appportal.Field{ID: shared.AttributeID(c.ids.NewID()), Name: name}
	for _, v := range values {
		f.Values = append(f.Values, appportal.FieldValue{ID: shared.AttributeValueID(c.ids.NewID()), Label: v})
	}
	c.fields[tenant] = append(c.fields[tenant], f)
	return f
}

// AddFieldValue adds a value to tenant's field id, as the owner does in the
// catalog.
func (c *Catalog) AddFieldValue(tenant shared.TenantID, id shared.AttributeID, label string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, f := range c.fields[tenant] {
		if f.ID == id {
			f.Values = append(slices.Clone(f.Values), appportal.FieldValue{ID: shared.AttributeValueID(c.ids.NewID()), Label: label})
			c.fields[tenant][i] = f
		}
	}
}

// RemoveField deletes tenant's field id, as the owner does in the catalog.
func (c *Catalog) RemoveField(tenant shared.TenantID, id shared.AttributeID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.fields[tenant] = slices.DeleteFunc(slices.Clone(c.fields[tenant]), func(f appportal.Field) bool { return f.ID == id })
}

// Categories returns tenant's category names, in order.
func (c *Catalog) Categories(tenant shared.TenantID) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.categories[tenant])
}

// Fields returns tenant's fields, in order.
func (c *Catalog) Fields(tenant shared.TenantID) []appportal.Field {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.fields[tenant])
}

// Fail makes every later call return err; nil heals it.
func (c *Catalog) Fail(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.err = err
}

// Calls returns the names of the methods called, in order.
func (c *Catalog) Calls() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.calls)
}

// enter records the call and returns the tenant of the scope; with c.mu
// held on success.
func (c *Catalog) enter(ctx context.Context, method string) (shared.TenantID, error) {
	c.mu.Lock()
	c.calls = append(c.calls, method)
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return shared.TenantID{}, err
	}
	return appshared.ScopeFrom(ctx).TenantID, nil
}

// HasPublished implements appportal.Catalog.
func (c *Catalog) HasPublished(ctx context.Context) (bool, error) {
	by, err := authz.Require(ctx, identity.PermCatalogRead)
	if err != nil {
		return false, err
	}
	if _, err := c.enter(ctx, "HasPublished"); err != nil {
		return false, err
	}
	defer c.mu.Unlock()
	return c.published[by.TenantID()], nil
}

// EnsureCategories implements appportal.Catalog: a name matches an existing
// category ignoring case and surrounding spaces, and nothing is renamed.
func (c *Catalog) EnsureCategories(ctx context.Context, names []string) error {
	by, err := authz.Require(ctx, identity.PermCatalogWrite)
	if err != nil {
		return err
	}
	if _, err := c.enter(ctx, "EnsureCategories"); err != nil {
		return err
	}
	defer c.mu.Unlock()
	tenant := by.TenantID()
	before := slices.Clone(c.categories[tenant])
	for _, name := range names {
		if !slices.ContainsFunc(c.categories[tenant], func(have string) bool { return fold(have) == fold(name) }) {
			c.categories[tenant] = append(c.categories[tenant], strings.TrimSpace(name))
		}
	}
	sharedfake.OnRollback(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.categories[tenant] = before
	})
	return nil
}

// EnsureField implements appportal.Catalog: an existing field, matched by
// name ignoring case, is returned as it is, whatever values are asked.
func (c *Catalog) EnsureField(ctx context.Context, name string, values []string) (shared.AttributeID, error) {
	by, err := authz.Require(ctx, identity.PermCatalogWrite)
	if err != nil {
		return shared.AttributeID{}, err
	}
	if _, err := c.enter(ctx, "EnsureField"); err != nil {
		return shared.AttributeID{}, err
	}
	defer c.mu.Unlock()
	tenant := by.TenantID()
	for _, f := range c.fields[tenant] {
		if fold(f.Name) == fold(name) {
			return f.ID, nil
		}
	}
	before := slices.Clone(c.fields[tenant])
	f := c.addField(tenant, strings.TrimSpace(name), values)
	sharedfake.OnRollback(ctx, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.fields[tenant] = before
	})
	return f.ID, nil
}

// Field implements appportal.Catalog. It needs only a tenant in the scope.
func (c *Catalog) Field(ctx context.Context, id shared.AttributeID) (appportal.Field, error) {
	tenant, err := c.enter(ctx, "Field")
	if err != nil {
		return appportal.Field{}, err
	}
	defer c.mu.Unlock()
	if tenant.IsZero() {
		return appportal.Field{}, authz.ErrTenantRequired
	}
	for _, f := range c.fields[tenant] {
		if f.ID == id {
			f.Values = slices.Clone(f.Values)
			return f, nil
		}
	}
	return appportal.Field{}, fmt.Errorf("field %s: %w", id, catalog.ErrAttributeNotFound)
}

func fold(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
