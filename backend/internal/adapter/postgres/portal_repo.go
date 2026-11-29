package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Storefronts implements appportal.Repository on storefronts (0020), the
// store's niche in tenants.niche, and the global templates.
//
//   - A store's row is read by every scope of the store (tenant_read: the
//     store page included) and written by staff only; a store with no row
//     yet reads as the defaults, unpublished, Genérico.
//   - The template is the store's niche: Get reads tenants.niche, and Save
//     writes it when the settings name another template, the column
//     tenancy's SetNiche sets in the same "Usar este modelo" transaction.
//     Either way it is one value, never a copy kept in two places.
//   - A client scope reads neither table: Logos answers it from the
//     client_orders view, which shows only the stores of its own orders.
type Storefronts struct{}

var _ appportal.Repository = (*Storefronts)(nil)

// NewStorefronts returns the portal repository.
func NewStorefronts() *Storefronts { return &Storefronts{} }

// Get implements appportal.Repository: the store's row with its niche as
// the template, or the defaults (with the niche, if one was set) when the
// store never saved. A row the scope cannot see reads as the defaults, as
// RLS shows another store neither its row nor its niche; a broken stored
// row is an error that matches no sentinel.
func (*Storefronts) Get(ctx context.Context, tenant shared.TenantID) (*portal.Storefront, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var row struct {
		Niche *string `gorm:"column:niche"`
	}
	if err := db.Raw(`SELECT niche FROM tenants WHERE id = ?`, tenant.String()).Scan(&row).Error; err != nil {
		return nil, wrap("read the store's niche", err)
	}
	niche := row.Niche
	var rows []models.Storefront
	if err := db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error; err != nil {
		return nil, wrap("read the store page settings", err)
	}
	if len(rows) == 0 {
		return defaultStorefront(tenant, niche)
	}
	rec, err := rows[0].ToRecord(niche)
	if err != nil {
		// %s, not %w: a broken stored row is a bug (500), never bad input.
		return nil, fmt.Errorf("stored storefront of %s is invalid: %s", tenant, err.Error())
	}
	return portal.RestoreStorefront(rec)
}

// defaultStorefront is a store's page before its first save: the defaults,
// with the niche when one was set.
func defaultStorefront(tenant shared.TenantID, niche *string) (*portal.Storefront, error) {
	s := portal.NewStorefront(tenant)
	if niche == nil || *niche == string(portal.GenericKey) {
		return s, nil
	}
	return portal.RestoreStorefront(portal.StorefrontRecord{
		Tenant: tenant, Template: portal.TemplateKey(*niche), Colour: s.Colour(), Sections: s.Sections(), Version: s.Version(),
	})
}

// Save implements appportal.Repository: the first save (s at version 1)
// inserts the row at version 2, and loses to a concurrent first save, whose
// row is then at version 2 too; a later one updates the row while its
// version is still s.Version(). Either way the store's niche follows the
// settings' template. It needs a staff scope, as 0020's policies do.
func (*Storefronts) Save(ctx context.Context, s *portal.Storefront) (int, error) {
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	if !hasStaff(ctx) || txScope(ctx).TenantID != s.Tenant() {
		return 0, errStaffScope
	}
	m, err := models.StorefrontFromDomain(s)
	if err != nil {
		return 0, fmt.Errorf("encode storefront of %s: %w", s.Tenant(), err)
	}
	var res *gorm.DB
	if s.Version() == 1 {
		res = firstSave(db, m)
	} else {
		res = db.Model(&models.Storefront{}).Where("tenant_id = ? AND version = ?", m.TenantID, s.Version()).
			Updates(withUpdatedAt(models.StorefrontUpdate(m, m.Version)))
	}
	ok, err := affected(res, "save the store page settings")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, shared.ErrVersionConflict
	}
	err = db.Exec(`UPDATE tenants SET niche = ?, updated_at = now() WHERE id = ? AND coalesce(niche, ?) <> ?`,
		string(s.Template()), m.TenantID, string(portal.GenericKey), string(s.Template())).Error
	if err != nil {
		return 0, wrap("set the store's niche", err)
	}
	return m.Version, nil
}

// firstSave inserts the row at version 2. A row already there counts only
// while it is still at version 1 (made by SQL, never by a save), so a
// concurrent first save that won is a conflict, as the port says.
func firstSave(db *gorm.DB, m models.Storefront) *gorm.DB {
	cols := []string{"colour", "logo_key", "cover_key", "sections", "filter_attribute_id", "info",
		"pix_kind", "pix_value", "pix_receiver", "published_at", "version"}
	return db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "tenant_id"}},
		Where:   clause.Where{Exprs: []clause.Expression{gorm.Expr("storefronts.version = 1")}},
		DoUpdates: append(clause.AssignmentColumns(cols),
			clause.Assignment{Column: clause.Column{Name: "updated_at"}, Value: gorm.Expr("now()")}),
	}).Create(&m)
}

func withUpdatedAt(m map[string]any) map[string]any {
	m["updated_at"] = gorm.Expr("now()")
	return m
}

// templateRow is one row of templates.
type templateRow struct {
	Key  string `gorm:"column:key"`
	Name string `gorm:"column:name"`
	Data []byte `gorm:"column:data"`
}

// Template implements appportal.Repository: the global template with key,
// or portal.ErrTemplateNotFound; a seeded row that does not parse is an
// error that matches no sentinel.
func (*Storefronts) Template(ctx context.Context, key portal.TemplateKey) (portal.Template, error) {
	db, err := conn(ctx)
	if err != nil {
		return portal.Template{}, err
	}
	var rows []templateRow
	if err := db.Raw(`SELECT key, name, data FROM templates WHERE key = ?`, string(key)).Scan(&rows).Error; err != nil {
		return portal.Template{}, wrap("read template", err)
	}
	if len(rows) == 0 {
		return portal.Template{}, fmt.Errorf("template %s: %w", key, portal.ErrTemplateNotFound)
	}
	return parseTemplate(rows[0])
}

// Templates implements appportal.Repository: Genérico first, then by name
// ignoring case, as the fake orders them.
func (*Storefronts) Templates(ctx context.Context) ([]portal.Template, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []templateRow
	if err := db.Raw(`SELECT key, name, data FROM templates`).Scan(&rows).Error; err != nil {
		return nil, wrap("list templates", err)
	}
	out := make([]portal.Template, 0, len(rows))
	for _, r := range rows {
		t, err := parseTemplate(r)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	slices.SortStableFunc(out, func(a, b portal.Template) int {
		ag, bg := a.Key == portal.GenericKey, b.Key == portal.GenericKey
		if ag != bg {
			if ag {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out, nil
}

func parseTemplate(r templateRow) (portal.Template, error) {
	t, err := portal.ParseTemplate(r.Key, r.Name, r.Data)
	if err != nil {
		// %s, not %w: a seeded row that does not parse is a bug (500).
		return portal.Template{}, fmt.Errorf("stored template %s is invalid: %s", r.Key, err.Error())
	}
	return t, nil
}

// Logos implements appportal.Repository: in a client scope from
// client_orders (only the stores of the account's own orders), in any
// other scope from storefronts (only the scope's own store).
func (*Storefronts) Logos(ctx context.Context, tenants []shared.TenantID) (map[shared.TenantID]string, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	out := map[shared.TenantID]string{}
	if len(tenants) == 0 {
		return out, nil
	}
	ids := make([]string, len(tenants))
	for i, t := range tenants {
		ids[i] = t.String()
	}
	query := `SELECT tenant_id::text AS tenant_id, logo_key FROM storefronts WHERE tenant_id IN ? AND logo_key IS NOT NULL`
	if hasClient(ctx) {
		query = `SELECT DISTINCT tenant_id::text AS tenant_id, store_logo_key AS logo_key FROM client_orders
			WHERE tenant_id IN ? AND store_logo_key IS NOT NULL`
	}
	var rows []struct {
		TenantID string `gorm:"column:tenant_id"`
		LogoKey  string `gorm:"column:logo_key"`
	}
	if err := db.Raw(query, ids).Scan(&rows).Error; err != nil {
		return nil, wrap("read the stores' logos", err)
	}
	for _, r := range rows {
		id, err := shared.ParseTenantID(r.TenantID)
		if err != nil {
			return nil, fmt.Errorf("stored tenant id is invalid: %s", err.Error())
		}
		out[id] = r.LogoKey
	}
	return out, nil
}
