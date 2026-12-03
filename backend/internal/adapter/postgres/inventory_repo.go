package postgres

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// oneActiveReservationIndex is the unique index of 0017 that keeps one
// active reservation per order item.
const oneActiveReservationIndex = "stock_reservations_one_active"

// errTenantScope is what a call naming another tenant than the
// transaction's scope returns. RLS would show such a call nothing, which a
// read cannot tell from an empty store, so the repositories refuse it
// before any SQL, as the port says. It matches no sentinel: the caller
// named the wrong store, which is a bug.
var errTenantScope = errors.New("postgres: the call names a tenant other than the transaction's scope")

// beginIn returns the transaction's connection for a call on tenant,
// refusing a scope that has no staff user (every stock and production table
// is staff only, 0017 and 0018) and a scope of another tenant.
func beginIn(ctx context.Context, tenant shared.TenantID) (*gorm.DB, error) {
	db, err := begin(ctx)
	if err != nil {
		return nil, err
	}
	if tenant.IsZero() || txScope(ctx).TenantID != tenant {
		return nil, errTenantScope
	}
	return db, nil
}

// beginHold is beginIn for the hold path's reads and reservation writes,
// which the worker's system scope of tenant makes too when it records an
// online sinal or releases a store page order (0029, ADR 0039): RLS gives
// that scope SELECT on stock items and movements, the lock, and the
// reservations, and nothing else of the stock tables but the consumption
// beginMovements admits.
func beginHold(ctx context.Context, tenant shared.TenantID) (*gorm.DB, error) {
	if !systemScopeOf(ctx, tenant) {
		return beginIn(ctx, tenant)
	}
	return conn(ctx)
}

// beginMovements is beginIn for InsertMovements, which also admits the
// worker's system scope of tenant when every movement is a consumption: an
// order the carrier's post hands over consumes the stock it holds (0030,
// ADR 0038 answer 13). RLS takes from that scope a consumption written by no
// one and the version raise, and no other movement.
func beginMovements(ctx context.Context, tenant shared.TenantID, ms []inventory.Movement) (*gorm.DB, error) {
	other := func(m inventory.Movement) bool { return m.Kind() != inventory.MoveConsumption }
	if !systemScopeOf(ctx, tenant) || slices.ContainsFunc(ms, other) {
		return beginIn(ctx, tenant)
	}
	return conn(ctx)
}

// Inventory implements appinventory.Repository on stock_items,
// stock_movements and stock_reservations (0017). The tables are staff only
// under RLS, and the repository refuses a scope without a staff user, or
// of another store, before any SQL.
//
// Quantities are never stored: a level is the sum of a stock item's
// movements and of its active reservations, read after LockLevels took the
// stock item's row lock (docs/plans/m6-code-design.md, section 2.1).
type Inventory struct{}

var _ appinventory.Repository = (*Inventory)(nil)

// NewInventory returns the inventory repository. It makes no ids: stock
// items, movements and reservations arrive with the ids their use case
// gave them.
func NewInventory() *Inventory { return &Inventory{} }

// wrapStockItem maps the unique violations of stock_items, which are the
// store's key (catalog item and choice key) and the id, to
// appinventory.ErrStockItemTaken.
func wrapStockItem(doing string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%s: %w: %w", doing, appinventory.ErrStockItemTaken, err)
	}
	return wrap(doing, err)
}

func stockItemsFrom(rows []models.StockItem) ([]*inventory.StockItem, error) {
	out := make([]*inventory.StockItem, len(rows))
	for i, r := range rows {
		si, err := r.ToDomain()
		if err != nil {
			return nil, fmt.Errorf("stored stock item %s is invalid: %s", r.ID, err.Error())
		}
		out[i] = si
	}
	return out, nil
}

// readStockItems reads the stock items q selects.
func readStockItems(q *gorm.DB, doing string) ([]*inventory.StockItem, error) {
	var rows []models.StockItem
	if err := q.Select(models.StockItemColumns).Find(&rows).Error; err != nil {
		return nil, wrap(doing, err)
	}
	return stockItemsFrom(rows)
}

// StockItem implements appinventory.Repository.
func (*Inventory) StockItem(ctx context.Context, tenant shared.TenantID, id shared.StockItemID) (*inventory.StockItem, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	got, err := readStockItems(db.Model(&models.StockItem{}).Where("tenant_id = ? AND id = ?", tenant.String(), id.String()), "read stock item")
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, inventory.ErrStockItemNotFound
	}
	return got[0], nil
}

// StockItemOf implements appinventory.Repository.
func (*Inventory) StockItemOf(ctx context.Context, tenant shared.TenantID, item shared.ItemID, key inventory.ChoiceKey) (*inventory.StockItem, error) {
	db, err := beginHold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	got, err := readStockItems(db.Model(&models.StockItem{}).
		Where("tenant_id = ? AND catalog_item_id = ? AND choice_key = ?", tenant.String(), item.String(), string(key)),
		"read stock item of a catalog item")
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, inventory.ErrStockItemNotFound
	}
	return got[0], nil
}

// StockItems implements appinventory.Repository. The choice key sorts by
// bytes, as the domain's keys compare, whatever the database's collation.
func (*Inventory) StockItems(ctx context.Context, tenant shared.TenantID) ([]*inventory.StockItem, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return readStockItems(db.Model(&models.StockItem{}).Where("tenant_id = ?", tenant.String()).
		Order(`catalog_item_id, choice_key COLLATE "C"`), "list stock items")
}

// StockItemsByID implements appinventory.Repository.
func (*Inventory) StockItemsByID(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) ([]*inventory.StockItem, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, nil
	}
	got, err := readStockItems(db.Model(&models.StockItem{}).Where("tenant_id = ? AND id IN ?", tenant.String(), stockKeys(ids)),
		"read stock items")
	if err != nil {
		return nil, err
	}
	byID := make(map[shared.StockItemID]*inventory.StockItem, len(got))
	for _, si := range got {
		byID[si.ID()] = si
	}
	var out []*inventory.StockItem
	for _, id := range ids {
		if si, ok := byID[id]; ok {
			out = append(out, si)
			delete(byID, id) // each once
		}
	}
	return out, nil
}

// stockKeys returns the ids as text, sorted and without repeats, which is
// the order of their bytes.
func stockKeys(ids []shared.StockItemID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// InsertStockItem implements appinventory.Repository.
func (*Inventory) InsertStockItem(ctx context.Context, s *inventory.StockItem) error {
	db, err := beginIn(ctx, s.Tenant())
	if err != nil {
		return err
	}
	m := models.StockItemFromDomain(s)
	return wrapStockItem("insert stock item", db.Model(&models.StockItem{}).Create(m.Insert()).Error)
}

// UpdateStockItem implements appinventory.Repository.
func (*Inventory) UpdateStockItem(ctx context.Context, s *inventory.StockItem) error {
	db, err := beginIn(ctx, s.Tenant())
	if err != nil {
		return err
	}
	res := db.Model(&models.StockItem{}).
		Where("tenant_id = ? AND id = ? AND version = ?", s.Tenant().String(), s.ID().String(), s.Version()).
		Updates(models.StockItemUpdate(s.Minimum(), s.Version()+1))
	ok, err := affected(res, "update stock item")
	if err != nil || ok {
		return err
	}
	return missingOrStale(db, "stock_items", s.Tenant(), s.ID().String(), inventory.ErrStockItemNotFound)
}

// levelsOf sums the movements and the active reservations of the stock
// items among ids that the store has.
func levelsOf(db *gorm.DB, tenant shared.TenantID, ids []string) (map[shared.StockItemID]inventory.Level, error) {
	out := map[shared.StockItemID]inventory.Level{}
	if len(ids) == 0 {
		return out, nil
	}
	var rows []models.LevelRow
	err := db.Table("stock_items s").
		Select(`s.id::text AS id,
			COALESCE((SELECT SUM(m.quantity) FROM stock_movements m
				WHERE m.tenant_id = s.tenant_id AND m.stock_item_id = s.id), 0) AS on_hand,
			COALESCE((SELECT SUM(r.quantity) FROM stock_reservations r
				WHERE r.tenant_id = s.tenant_id AND r.stock_item_id = s.id AND r.state = 'active'), 0) AS reserved`).
		Where("s.tenant_id = ? AND s.id IN ?", tenant.String(), ids).Scan(&rows).Error
	if err != nil {
		return nil, wrap("sum stock levels", err)
	}
	for _, r := range rows {
		id, level, err := r.ToLevel()
		if err != nil {
			return nil, err
		}
		out[id] = level
	}
	return out, nil
}

// Levels implements appinventory.Repository.
func (*Inventory) Levels(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) (map[shared.StockItemID]inventory.Level, error) {
	db, err := beginHold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return levelsOf(db, tenant, stockKeys(ids))
}

// LockLevels implements appinventory.Repository. The rows are locked in id
// order in one statement, and the sums are read by a second one, which
// takes its snapshot after any wait for the lock: a single statement would
// sum with the snapshot it took before waiting, and miss what the holder of
// the lock committed.
func (*Inventory) LockLevels(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) (map[shared.StockItemID]inventory.Level, error) {
	db, err := beginHold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	keys := stockKeys(ids)
	if len(keys) == 0 {
		return map[shared.StockItemID]inventory.Level{}, nil
	}
	var locked []string
	err = db.Clauses(forUpdate).Table("stock_items").Where("tenant_id = ? AND id IN ?", tenant.String(), keys).
		Order("id").Pluck("id::text", &locked).Error
	if err != nil {
		return nil, wrap("lock stock items", err)
	}
	return levelsOf(db, tenant, locked)
}

// InsertMovements implements appinventory.Repository. The stock items are
// checked before anything is written, so a refused call writes nothing even
// in a transaction that goes on; the versions rise after the rows are in.
func (*Inventory) InsertMovements(ctx context.Context, tenant shared.TenantID, ms []inventory.Movement) error {
	db, err := beginMovements(ctx, tenant, ms)
	if err != nil {
		return err
	}
	if len(ms) == 0 {
		return nil
	}
	rows := make([]models.StockMovement, len(ms))
	var items []shared.StockItemID
	for i, m := range ms {
		if m.Record().Tenant != tenant {
			return fmt.Errorf("insert movement %s: not a movement of store %s: %w", m.ID(), tenant, shared.ErrInvalid)
		}
		rows[i] = models.StockMovementFromDomain(m)
		items = append(items, m.StockItem())
	}
	keys := stockKeys(items)
	var n int64
	err = db.Table("stock_items").Where("tenant_id = ? AND id IN ?", tenant.String(), keys).Count(&n).Error
	if err != nil {
		return wrap("check the stock items of the movements", err)
	}
	if int(n) != len(keys) {
		return fmt.Errorf("insert movements: %w", inventory.ErrStockItemNotFound)
	}
	if err := db.Create(&rows).Error; err != nil {
		return wrap("insert movements", err)
	}
	res := db.Table("stock_items").Where("tenant_id = ? AND id IN ?", tenant.String(), keys).
		Updates(map[string]any{"version": gorm.Expr("version + 1"), "updated_at": gorm.Expr("now()")})
	if res.Error != nil {
		return wrap("raise the versions of the stock items", res.Error)
	}
	return nil
}

func movementsFrom(rows []models.StockMovement) ([]inventory.Movement, error) {
	out := make([]inventory.Movement, len(rows))
	for i, r := range rows {
		m, err := r.ToDomain()
		if err != nil {
			return nil, fmt.Errorf("stored movement %s is invalid: %s", r.ID, err.Error())
		}
		out[i] = m
	}
	return out, nil
}

// Movements implements appinventory.Repository. The cursor is the time and
// id of the page's last movement, so a page resumes exactly after it.
func (*Inventory) Movements(ctx context.Context, tenant shared.TenantID, id shared.StockItemID, p shared.PageRequest) (shared.Page[inventory.Movement], error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return shared.Page[inventory.Movement]{}, err
	}
	after, has, err := parseCursor(p.Cursor())
	if err != nil {
		return shared.Page[inventory.Movement]{}, err
	}
	q := db.Model(&models.StockMovement{}).Where("tenant_id = ? AND stock_item_id = ?", tenant.String(), id.String())
	if has {
		q = q.Where("(at, id) < (?, ?)", after.time(), after.id)
	}
	limit := p.Limit()
	var rows []models.StockMovement
	if err := q.Order("at DESC, id DESC").Limit(limit + 1).Find(&rows).Error; err != nil {
		return shared.Page[inventory.Movement]{}, wrap("list movements", err)
	}
	page := shared.Page[inventory.Movement]{}
	if len(rows) > limit {
		rows = rows[:limit]
		page.NextCursor = positionOf(rows[limit-1].At, rows[limit-1].ID).cursor()
	}
	if page.Items, err = movementsFrom(rows); err != nil {
		return shared.Page[inventory.Movement]{}, err
	}
	return page, nil
}

// MovementsOfCount implements appinventory.Repository. A Contagem writes its
// movements in one call, with ids from one ordered generator, so time and id
// give the order they were written in.
func (*Inventory) MovementsOfCount(ctx context.Context, tenant shared.TenantID, count shared.ID) ([]inventory.Movement, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if count.IsZero() {
		return nil, nil
	}
	var rows []models.StockMovement
	err = db.Model(&models.StockMovement{}).Where("tenant_id = ? AND count_id = ?", tenant.String(), count.String()).
		Order("at, id").Find(&rows).Error
	if err != nil {
		return nil, wrap("read the movements of a count", err)
	}
	return movementsFrom(rows)
}

// activeReservations reads the active reservations q selects, in the order
// they were made.
func activeReservations(q *gorm.DB, doing string) ([]*inventory.Reservation, error) {
	var rows []models.StockReservation
	if err := q.Where("state = 'active'").Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, wrap(doing, err)
	}
	out := make([]*inventory.Reservation, len(rows))
	for i, r := range rows {
		res, err := r.ToDomain()
		if err != nil {
			return nil, fmt.Errorf("stored reservation %s is invalid: %s", r.ID, err.Error())
		}
		out[i] = res
	}
	return out, nil
}

// ActiveReservationsOfOrder implements appinventory.Repository.
func (*Inventory) ActiveReservationsOfOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*inventory.Reservation, error) {
	db, err := beginHold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return activeReservations(db.Model(&models.StockReservation{}).
		Where("tenant_id = ? AND order_id = ?", tenant.String(), order.String()), "read the reservations of an order")
}

// ActiveReservationsOfItems implements appinventory.Repository.
func (*Inventory) ActiveReservationsOfItems(ctx context.Context, tenant shared.TenantID, items []shared.OrderItemID) ([]*inventory.Reservation, error) {
	db, err := beginHold(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	keys := make([]string, len(items))
	for i, it := range items {
		keys[i] = it.String()
	}
	return activeReservations(db.Model(&models.StockReservation{}).
		Where("tenant_id = ? AND order_item_id IN ?", tenant.String(), keys), "read the reservations of order items")
}

// InsertReservation implements appinventory.Repository.
func (*Inventory) InsertReservation(ctx context.Context, r *inventory.Reservation) error {
	rec := r.Record()
	db, err := beginHold(ctx, rec.Tenant)
	if err != nil {
		return err
	}
	row := models.StockReservationFromDomain(r)
	err = db.Create(&row).Error
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == oneActiveReservationIndex {
		return fmt.Errorf("insert reservation: %w: %w", appinventory.ErrReservationTaken, err)
	}
	return wrap("insert reservation", err)
}

// UpdateReservation implements appinventory.Repository. Only an active
// reservation closes: the state in the where clause makes two closers race
// safely, and the loser reads inventory.ErrReservationClosed.
func (*Inventory) UpdateReservation(ctx context.Context, r *inventory.Reservation) error {
	rec := r.Record()
	db, err := beginHold(ctx, rec.Tenant)
	if err != nil {
		return err
	}
	res := db.Model(&models.StockReservation{}).
		Where("tenant_id = ? AND id = ? AND state = 'active'", rec.Tenant.String(), rec.ID.String()).
		Updates(models.StockReservationClose(r))
	ok, err := affected(res, "close reservation")
	if err != nil || ok {
		return err
	}
	var n int64
	err = db.Table("stock_reservations").Where("tenant_id = ? AND id = ?", rec.Tenant.String(), rec.ID.String()).Count(&n).Error
	if err != nil {
		return wrap("check reservation after a lost update", err)
	}
	if n == 0 {
		return notFound(fmt.Sprintf("close reservation %s", rec.ID))
	}
	return inventory.ErrReservationClosed
}

// StaffNames implements appinventory.Repository: the names of the members of
// tenant among ids, joined through memberships so another store's users
// never come back, even by a known id.
func (*Inventory) StaffNames(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	out := map[shared.UserID]string{}
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = id.String()
	}
	var rows []struct {
		ID   string
		Name string
	}
	err = db.Table("users u").Select("u.id::text AS id, u.name").
		Joins("JOIN memberships m ON m.user_id = u.id").
		Where("m.tenant_id = ? AND u.id IN ?", tenant.String(), keys).Scan(&rows).Error
	if err != nil {
		return nil, wrap("read staff names", err)
	}
	for _, row := range rows {
		id, err := shared.ParseUserID(row.ID)
		if err != nil {
			return nil, fmt.Errorf("stored user id is invalid: %s", err.Error())
		}
		out[id] = row.Name
	}
	return out, nil
}

// StoreAvailable implements appinventory.Repository through
// store_stock_available, the store page's one stock read: a yes or no, in
// the scope's store only, never a count and never a lock (ADR 0033). A
// quantity out of 1 to 99 is the function's 22023, a bug of the caller.
func (*Inventory) StoreAvailable(ctx context.Context, item shared.ItemID, key inventory.ChoiceKey, quantity int) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	if !hasStore(ctx) {
		return false, errStoreScope
	}
	var ok bool
	err = db.Raw(`SELECT store_stock_available(CAST(? AS uuid), ?, ?)`, item.String(), string(key), quantity).Scan(&ok).Error
	return ok, wrap("ask the store page's stock", err)
}
