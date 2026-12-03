package postgres

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errArchivedInsert is what Insert returns for an archived aggregate:
// catalog.NewItem and catalog.NewKit never produce one, and archiving is an
// Update. It matches no sentinel.
var errArchivedInsert = errors.New("postgres: an archived row cannot be inserted")

// Items implements appcatalog.Items on items, supplier_items, item_costs,
// item_attribute_values and customization_options. Reads that rebuild whole
// items and every write need a staff scope (a tenant and a user), because
// supplier_items and item_costs are staff-only; see appcatalog.Items.
type Items struct{}

// NewItems returns the items repository.
func NewItems() *Items { return &Items{} }

// Insert stores a new item with its supplier links, in-house cost, field
// values, options and ready days, in the caller's transaction. Photos are
// never written here. Errors are those of appcatalog.Items.
func (*Items) Insert(ctx context.Context, it *catalog.Item) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	if !hasStaff(ctx) {
		return fmt.Errorf("insert item %v: %w", it.ID(), errStaffScope)
	}
	if it.Archived() {
		return fmt.Errorf("insert item %v: %w", it.ID(), errArchivedInsert)
	}
	rows, err := models.ItemFromDomain(it)
	if err != nil {
		return err
	}
	if err := db.Create(&rows.Item).Error; err != nil {
		return wrap("insert item", err)
	}
	return writeItemChildren(db, rows)
}

// Update stores the item while the stored version is still it.Version(),
// and the next version, and replaces its children. Photos are untouched.
// Errors are those of appcatalog.Items.
func (*Items) Update(ctx context.Context, it *catalog.Item) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	if !hasStaff(ctx) {
		return fmt.Errorf("update item %v: %w", it.ID(), errStaffScope)
	}
	rows, err := models.ItemFromDomain(it)
	if err != nil {
		return err
	}
	m := rows.Item
	set := map[string]any{
		"name": m.Name, "description": m.Description, "category_id": m.CategoryID,
		"sourcing_mode": m.SourcingMode, "price_cents": m.PriceCents, "price_on_request": m.PriceOnRequest,
		"production_days": m.ProductionDays,
		"ready_days":      m.ReadyDays, "published": m.Published, "asks_deposit": m.AsksDeposit,
		// An item that stays archived keeps the date it was archived.
		"archived_at": gorm.Expr("CASE WHEN ? THEN COALESCE(archived_at, now()) END", it.Archived()),
		"version":     it.Version() + 1, "updated_at": gorm.Expr("now()"),
	}
	maps.Copy(set, m.Package())
	res := db.Model(&models.Item{}).
		Where("tenant_id = ? AND id = ? AND version = ?", m.TenantID, m.ID, it.Version()).Updates(set)
	if res.Error != nil {
		return wrap("update item", res.Error)
	}
	if res.RowsAffected == 0 {
		return missingOrStale(db, "items", it.TenantID(), m.ID, catalog.ErrItemNotFound)
	}
	if err := deleteItemChildren(db, m.TenantID, m.ID); err != nil {
		return err
	}
	return writeItemChildren(db, rows)
}

// deleteItemChildren drops the rows an item's save replaces. The tables
// grant DELETE for this (0008_catalog, 0009_suppliers).
func deleteItemChildren(db *gorm.DB, tenant, item string) error {
	for _, table := range []any{&models.SupplierItem{}, &models.ItemCost{}, &models.ItemAttributeValue{}, &models.Option{}} {
		if err := db.Where("tenant_id = ? AND item_id = ?", tenant, item).Delete(table).Error; err != nil {
			return wrap(fmt.Sprintf("replace the rows of %T", table), err)
		}
	}
	return nil
}

// writeItemChildren inserts the rows that hang on an item. The supplier
// links go first, so a supplier of another store fails on its own foreign
// key.
func writeItemChildren(db *gorm.DB, rows models.ItemRows) error {
	if len(rows.Links) > 0 {
		if err := db.Create(&rows.Links).Error; err != nil {
			return wrap("insert supplier items", err)
		}
	}
	if rows.Cost != nil {
		if err := db.Create(rows.Cost).Error; err != nil {
			return wrap("insert item cost", err)
		}
	}
	if len(rows.Values) > 0 {
		values := make([]models.ItemAttributeValue, 0, len(rows.Values))
		for _, v := range rows.Values {
			values = append(values, models.ItemAttributeValue{TenantID: rows.Item.TenantID, ItemID: rows.Item.ID, ValueID: v})
		}
		if err := db.Create(&values).Error; err != nil {
			return wrap("insert item attribute values", err)
		}
	}
	if len(rows.Options) > 0 {
		if err := db.Create(&rows.Options).Error; err != nil {
			return wrap("insert customization options", err)
		}
	}
	return nil
}

// ByID returns the whole item, or catalog.ErrItemNotFound. In a scope with
// no user it finds nothing, but in the worker's system scope of tenant: a
// store page order the system releases takes its sourcing from the catalog
// (ADR 0039), as the team's first save does (ADR 0033).
func (*Items) ByID(ctx context.Context, tenant shared.TenantID, id shared.ItemID) (*catalog.Item, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if !hasStaff(ctx) && !systemScopeOf(ctx, tenant) {
		return nil, catalog.ErrItemNotFound
	}
	var m models.Item
	err = db.Where("tenant_id = ? AND id = ?", tenant.String(), id.String()).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, catalog.ErrItemNotFound
	}
	if err != nil {
		return nil, wrap("read item", err)
	}
	items, err := loadItems(db, tenant, []models.Item{m})
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

// loadItems rebuilds the items of rows, in their order, with a query per
// child table for the whole page. Call it in a staff scope, or in the
// system scope of the items' store (ByID), only.
func loadItems(db *gorm.DB, tenant shared.TenantID, rows []models.Item) ([]*catalog.Item, error) {
	if len(rows) == 0 {
		return []*catalog.Item{}, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	rowsOf := make(map[string]*models.ItemRows, len(rows))
	for _, r := range rows {
		rowsOf[r.ID] = &models.ItemRows{Item: r}
	}
	if err := attachStaffRows(db, tenant, ids, rowsOf); err != nil {
		return nil, err
	}
	if err := attachPublicRows(db, tenant, ids, rowsOf); err != nil {
		return nil, err
	}
	out := make([]*catalog.Item, 0, len(rows))
	for _, r := range rows {
		it, err := rowsOf[r.ID].ToDomain()
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, nil
}

// attachStaffRows reads the supplier links and in-house costs of the items.
func attachStaffRows(db *gorm.DB, tenant shared.TenantID, ids []string, rowsOf map[string]*models.ItemRows) error {
	var (
		links []models.SupplierItem
		costs []models.ItemCost
	)
	if err := db.Where("tenant_id = ? AND item_id IN ?", tenant.String(), ids).Order("role").Find(&links).Error; err != nil {
		return wrap("read supplier items", err)
	}
	if err := db.Where("tenant_id = ? AND item_id IN ?", tenant.String(), ids).Find(&costs).Error; err != nil {
		return wrap("read item costs", err)
	}
	for _, l := range links {
		rowsOf[l.ItemID].Links = append(rowsOf[l.ItemID].Links, l)
	}
	for _, c := range costs {
		rowsOf[c.ItemID].Cost = &c
	}
	return nil
}

// attachPublicRows reads the options, field values and photos of the items.
func attachPublicRows(db *gorm.DB, tenant shared.TenantID, ids []string, rowsOf map[string]*models.ItemRows) error {
	var options []models.Option
	if err := db.Where("tenant_id = ? AND item_id IN ?", tenant.String(), ids).Order("position, id").Find(&options).Error; err != nil {
		return wrap("read customization options", err)
	}
	values, err := valuesOf(db, itemOwners, tenant.String(), ids)
	if err != nil {
		return err
	}
	photos, err := photosOfOwners(db, itemOwners, tenant.String(), ids)
	if err != nil {
		return err
	}
	for id, r := range rowsOf {
		r.Values, r.Photos = values[id], photos[id]
	}
	for _, o := range options {
		rowsOf[o.ItemID].Options = append(rowsOf[o.ItemID].Options, o)
	}
	return nil
}

// factsRow is one item with the cost columns of its main supplier and of
// item_costs; the cost columns are null when the scope cannot read them.
type factsRow struct {
	ID             string
	Name           string
	Published      bool
	PriceCents     *int64
	PriceOnRequest bool
	Currency       string
	ReadyDays      int
	Archived       bool
	SourcingMode   string
	AsksDeposit    bool
	MainCents      *int64
	MainCurrency   *string
	OwnCents       *int64
	OwnCurrency    *string
	// The item's "Peso e medidas" (ADR 0038): the four columns, all null
	// or all set.
	PackageWeightG  *int
	PackageHeightCm *int
	PackageWidthCm  *int
	PackageLengthCm *int
}

// ByIDs returns the facts of the items that exist, archived ones included.
// The cost comes from the staff-only tables, so it is nil in a scope with no
// user; nothing fails there.
func (*Items) ByIDs(ctx context.Context, tenant shared.TenantID, ids []shared.ItemID) ([]appcatalog.ItemFacts, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []appcatalog.ItemFacts{}, nil
	}
	var rows []factsRow
	err = db.Table("items AS i").
		Select(`i.id::text AS id, i.name, i.published, i.price_cents, i.price_on_request, i.currency, i.ready_days,
			i.archived_at IS NOT NULL AS archived, i.sourcing_mode, i.asks_deposit,
			i.package_weight_g, i.package_height_cm, i.package_width_cm, i.package_length_cm,
			m.cost_cents AS main_cents, m.currency AS main_currency,
			c.cost_cents AS own_cents, c.currency AS own_currency`).
		Joins("LEFT JOIN supplier_items m ON m.tenant_id = i.tenant_id AND m.item_id = i.id AND m.role = 'main'").
		Joins("LEFT JOIN item_costs c ON c.tenant_id = i.tenant_id AND c.item_id = i.id").
		Where("i.tenant_id = ? AND i.id IN ?", tenant.String(), idStrings(ids)).Scan(&rows).Error
	if err != nil {
		return nil, wrap("read item facts", err)
	}
	return factsOf(rows)
}

// PublicFacts returns the facts of the items that exist, archived ones
// included, from the items table alone: it never reads supplier_items or
// item_costs, so no scope, a staff preview included, gets a cost from it. The
// store page reads kit facts through it (ADR 0024).
func (*Items) PublicFacts(ctx context.Context, tenant shared.TenantID, ids []shared.ItemID) ([]appcatalog.ItemFacts, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return []appcatalog.ItemFacts{}, nil
	}
	var rows []factsRow
	err = db.Table("items AS i").
		Select(`i.id::text AS id, i.name, i.published, i.price_cents, i.price_on_request, i.currency, i.ready_days,
			i.archived_at IS NOT NULL AS archived, i.sourcing_mode, i.asks_deposit,
			i.package_weight_g, i.package_height_cm, i.package_width_cm, i.package_length_cm`).
		Where("i.tenant_id = ? AND i.id IN ?", tenant.String(), idStrings(ids)).Scan(&rows).Error
	if err != nil {
		return nil, wrap("read public item facts", err)
	}
	facts, err := factsOf(rows)
	if err != nil {
		return nil, err
	}
	return withOptions(db, tenant, rows, facts)
}

// withOptions fills the Options of facts, which factsOf built from rows in
// the same order, with one read of customization_options for all of them.
func withOptions(db *gorm.DB, tenant shared.TenantID, rows []factsRow, facts []appcatalog.ItemFacts) ([]appcatalog.ItemFacts, error) {
	if len(rows) == 0 {
		return facts, nil
	}
	ids := make([]string, 0, len(rows))
	currency := make(map[string]string, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		currency[r.ID] = r.Currency
	}
	var stored []models.Option
	if err := db.Where("tenant_id = ? AND item_id IN ?", tenant.String(), ids).Order("position, id").Find(&stored).Error; err != nil {
		return nil, wrap("read customization options", err)
	}
	byItem := map[string][]catalog.CustomizationOption{}
	for _, o := range stored {
		in, err := o.ToInput(currency[o.ItemID])
		if err != nil {
			return nil, err
		}
		opt, err := catalog.NewOption(in)
		if err != nil {
			return nil, fmt.Errorf("stored option %v: %w: %s", in.ID, catalog.ErrInvalidOption, err.Error())
		}
		byItem[o.ItemID] = append(byItem[o.ItemID], opt)
	}
	for i := range facts {
		facts[i].Options = byItem[rows[i].ID]
	}
	return facts, nil
}

func idStrings(ids []shared.ItemID) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, id.String())
	}
	return out
}

func factsOf(rows []factsRow) ([]appcatalog.ItemFacts, error) {
	out := make([]appcatalog.ItemFacts, 0, len(rows))
	for _, r := range rows {
		f, err := r.toFacts()
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, nil
}

func (r factsRow) toFacts() (appcatalog.ItemFacts, error) {
	id, err := shared.ParseID(r.ID)
	if err != nil {
		return appcatalog.ItemFacts{}, fmt.Errorf("stored id: %w", err)
	}
	price, err := models.StoredPrice(r.PriceCents, r.Currency)
	if err != nil {
		return appcatalog.ItemFacts{}, err
	}
	cents, currency := r.MainCents, r.MainCurrency
	if r.SourcingMode == string(catalog.ModeInHouse) {
		cents, currency = r.OwnCents, r.OwnCurrency
	}
	pkg, err := models.StoredPackage(r.PackageWeightG, r.PackageHeightCm, r.PackageWidthCm, r.PackageLengthCm)
	if err != nil {
		return appcatalog.ItemFacts{}, fmt.Errorf("stored package of item %s: %w", r.ID, err)
	}
	facts := catalog.ItemFacts{
		Price: price, PriceOnRequest: r.PriceOnRequest, ReadyDays: r.ReadyDays, Archived: r.Archived, AsksDeposit: r.AsksDeposit,
		Package: pkg,
	}
	if cents != nil && currency != nil {
		cost, err := shared.NewMoney(*cents, *currency)
		if err != nil {
			return appcatalog.ItemFacts{}, err
		}
		facts.Cost = &cost
	}
	return appcatalog.ItemFacts{
		ID: shared.ItemID(id), Name: r.Name, Published: r.Published, SourcingMode: catalog.SourcingMode(r.SourcingMode), Facts: facts,
	}, nil
}

// List returns one page of the store's items by name in pt-BR order
// (encomendo_ptbr), then id. In a scope with no user it is empty.
func (*Items) List(ctx context.Context, tenant shared.TenantID, filter appcatalog.ItemFilter, page shared.PageRequest) (shared.Page[*catalog.Item], error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.Page[*catalog.Item]{}, err
	}
	if !hasStaff(ctx) {
		return shared.Page[*catalog.Item]{Items: []*catalog.Item{}}, nil
	}
	rows, next, err := namePageRows(db, namePage{
		table: "items", tenant: tenant, req: page,
		narrow: func(q *gorm.DB) *gorm.DB { return narrowItems(q, filter) },
	}, func(m models.Item) string { return m.ID })
	if err != nil {
		return shared.Page[*catalog.Item]{}, err
	}
	items, err := loadItems(db, tenant, rows)
	if err != nil {
		return shared.Page[*catalog.Item]{}, err
	}
	return shared.Page[*catalog.Item]{Items: items, NextCursor: next}, nil
}

func narrowItems(q *gorm.DB, f appcatalog.ItemFilter) *gorm.DB {
	if f.Query != "" {
		q = q.Where("name ILIKE ?", containsPattern(f.Query))
	}
	if !f.Category.IsZero() {
		q = q.Where("category_id = ?", f.Category.String())
	}
	if !f.IncludeArchived {
		q = q.Where("archived_at IS NULL")
	}
	return q
}

// ActiveKitsHolding returns the kits that are not archived and hold the item
// as a member or as an alternative, by name in pt-BR order (encomendo_ptbr),
// then id, each once (ADR 0027).
func (*Items) ActiveKitsHolding(ctx context.Context, tenant shared.TenantID, id shared.ItemID) ([]appcatalog.Reference, error) {
	return kitsHolding(ctx, tenant, id, false)
}

// KitsHolding is ActiveKitsHolding with archived kits too (ADR 0037).
func (*Items) KitsHolding(ctx context.Context, tenant shared.TenantID, id shared.ItemID) ([]appcatalog.Reference, error) {
	return kitsHolding(ctx, tenant, id, true)
}

func kitsHolding(ctx context.Context, tenant shared.TenantID, id shared.ItemID, archivedToo bool) ([]appcatalog.Reference, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Kit
	q := db.Select("id", "name").Where("tenant_id = ?", tenant.String())
	if !archivedToo {
		q = q.Where("archived_at IS NULL")
	}
	err = q.Where(`(EXISTS (SELECT 1 FROM kit_items ki WHERE ki.tenant_id = kits.tenant_id AND ki.kit_id = kits.id AND ki.item_id = ?)
			OR EXISTS (SELECT 1 FROM kit_item_alternatives ka WHERE ka.tenant_id = kits.tenant_id AND ka.kit_id = kits.id AND ka.alternative_item_id = ?))`,
		id.String(), id.String()).
		Order("name COLLATE encomendo_ptbr, id").Find(&rows).Error
	if err != nil {
		return nil, wrap("read kits holding an item", err)
	}
	out := make([]appcatalog.Reference, 0, len(rows))
	for _, k := range rows {
		kid, err := shared.ParseID(k.ID)
		if err != nil {
			return nil, fmt.Errorf("stored id: %w", err)
		}
		out = append(out, appcatalog.Reference{ID: kid, Name: k.Name})
	}
	return out, nil
}

// Published returns the published items that are not archived, by
// name in pt-BR order (encomendo_ptbr), then id, in any scope of the store.
// It reads only items, item_attribute_values and customization_options,
// never a staff-only table (ADR 0025).
func (*Items) Published(ctx context.Context, tenant shared.TenantID) ([]appcatalog.PublishedItem, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []models.Item
	err = db.Where("tenant_id = ? AND published AND archived_at IS NULL", tenant.String()).
		Order("name COLLATE encomendo_ptbr, id").Find(&rows).Error
	if err != nil {
		return nil, wrap("read published items", err)
	}
	parts, err := loadPublishedRows(db, tenant, rows)
	if err != nil {
		return nil, err
	}
	out := make([]appcatalog.PublishedItem, 0, len(rows))
	for i, p := range parts {
		r := rows[i]
		out = append(out, appcatalog.PublishedItem{
			ID: p.ID, Name: r.Name, Description: r.Description, Category: p.Category, Price: p.Price,
			PriceOnRequest: r.PriceOnRequest, ReadyDays: r.ReadyDays, AttributeValues: p.Values, Options: p.Options, Photos: p.Photos,
		})
	}
	return out, nil
}

// loadPublishedRows reads the public children of the item rows and rebuilds
// what the store page shows of each, in the order of rows.
func loadPublishedRows(db *gorm.DB, tenant shared.TenantID, rows []models.Item) ([]models.PublishedItemParts, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	var options []models.Option
	if err := db.Where("tenant_id = ? AND item_id IN ?", tenant.String(), ids).Order("position, id").Find(&options).Error; err != nil {
		return nil, wrap("read customization options", err)
	}
	values, err := valuesOf(db, itemOwners, tenant.String(), ids)
	if err != nil {
		return nil, err
	}
	photos, err := photosOfOwners(db, itemOwners, tenant.String(), ids)
	if err != nil {
		return nil, err
	}
	optionsOf := map[string][]models.Option{}
	for _, o := range options {
		optionsOf[o.ItemID] = append(optionsOf[o.ItemID], o)
	}
	out := make([]models.PublishedItemParts, 0, len(rows))
	for _, r := range rows {
		p, err := models.PublishedItemRows{Item: r, Values: values[r.ID], Options: optionsOf[r.ID], Photos: photos[r.ID]}.ToDomain()
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
