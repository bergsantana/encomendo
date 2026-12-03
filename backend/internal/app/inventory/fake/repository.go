package fake

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type itemRow struct {
	rec inventory.StockItemRecord
}

type reservationRow struct {
	rec inventory.ReservationRecord
	seq int // the order reservations were made in
}

// Repository is an in-memory appinventory.Repository. Like adapter/postgres
// it refuses calls outside a fake transaction, shows rows only in a scope of
// their store with a staff user, keeps one stock item per catalog item and
// choice key and one active reservation per order item, raises a stock
// item's version with its movements, checks versions, and a failed
// transaction undoes its writes. It does not lock: LockLevels is Levels.
type Repository struct {
	mu        sync.Mutex
	items     map[shared.StockItemID]itemRow
	moves     []inventory.MovementRecord
	res       map[shared.ReservationID]reservationRow
	nextSeq   int
	names     map[shared.TenantID]map[shared.UserID]string
	fail      error
	lockLogs  [][]shared.StockItemID
	waiting   func(ctx context.Context)
	hidden    map[shared.ItemID]bool // not on the store page
	storeAsks []StoreAsk
}

var _ appinventory.Repository = (*Repository)(nil)

// NewRepository returns an empty repository.
func NewRepository() *Repository {
	return &Repository{
		items: map[shared.StockItemID]itemRow{}, res: map[shared.ReservationID]reservationRow{},
		names: map[shared.TenantID]map[shared.UserID]string{}, hidden: map[shared.ItemID]bool{},
	}
}

// NameUser makes id a member of tenant named name, for StaffNames.
func (r *Repository) NameUser(tenant shared.TenantID, id shared.UserID, name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.names[tenant] == nil {
		r.names[tenant] = map[shared.UserID]string{}
	}
	r.names[tenant][id] = name
}

// Fail makes every later call return err; nil heals it.
func (r *Repository) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = err
}

// Locks returns the ids of every LockLevels call so far, oldest first, as
// they were asked, so a test can check the lock order.
func (r *Repository) Locks() [][]shared.StockItemID {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([][]shared.StockItemID, len(r.lockLogs))
	for i, l := range r.lockLogs {
		out[i] = slices.Clone(l)
	}
	return out
}

// WhileLockWaits makes the next LockLevels call run fn first, as a
// concurrent transaction that commits while the lock waits would. fn runs
// once, with the caller's context.
func (r *Repository) WhileLockWaits(fn func(ctx context.Context)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.waiting = fn
}

// enter checks the call and returns with r.mu held on success.
func (r *Repository) enter(ctx context.Context, tenant shared.TenantID) error {
	return r.enterAs(ctx, tenant, false)
}

// enterHold is enter for the hold path's reads and reservation writes,
// which the store's own system scope may make too (0029, ADR 0039).
func (r *Repository) enterHold(ctx context.Context, tenant shared.TenantID) error {
	return r.enterAs(ctx, tenant, true)
}

func (r *Repository) enterAs(ctx context.Context, tenant shared.TenantID, system bool) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	r.mu.Lock()
	if r.fail != nil {
		r.mu.Unlock()
		return r.fail
	}
	scope := appshared.ScopeFrom(ctx)
	if scope.TenantID != tenant || (scope.UserID.IsZero() && (!system || !scope.System)) {
		r.mu.Unlock()
		return errors.New("fake: new row violates row-level security policy")
	}
	return nil
}

// snapshot registers the undoing of every write that follows in ctx's
// transaction. The caller holds the lock.
func (r *Repository) snapshot(ctx context.Context) {
	items, moves, res, seq := maps.Clone(r.items), slices.Clone(r.moves), maps.Clone(r.res), r.nextSeq
	sharedfake.OnRollback(ctx, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.items, r.moves, r.res, r.nextSeq = items, moves, res, seq
	})
}

func restoreItem(row itemRow) (*inventory.StockItem, error) {
	si, err := inventory.Restore(row.rec)
	if err != nil {
		return nil, fmt.Errorf("fake: restore stock item: %w", err)
	}
	return si, nil
}

// StockItem implements appinventory.Repository.
func (r *Repository) StockItem(ctx context.Context, tenant shared.TenantID, id shared.StockItemID) (*inventory.StockItem, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	row, ok := r.items[id]
	if !ok || row.rec.Tenant != tenant {
		return nil, inventory.ErrStockItemNotFound
	}
	return restoreItem(row)
}

// StockItemOf implements appinventory.Repository.
func (r *Repository) StockItemOf(ctx context.Context, tenant shared.TenantID, item shared.ItemID, key inventory.ChoiceKey) (*inventory.StockItem, error) {
	if err := r.enterHold(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	for _, row := range r.items {
		if row.rec.Tenant == tenant && row.rec.Item == item && row.rec.Key == key {
			return restoreItem(row)
		}
	}
	return nil, inventory.ErrStockItemNotFound
}

// StockItems implements appinventory.Repository.
func (r *Repository) StockItems(ctx context.Context, tenant shared.TenantID) ([]*inventory.StockItem, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	var rows []itemRow
	for _, row := range r.items {
		if row.rec.Tenant == tenant {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b itemRow) int {
		return cmp.Or(strings.Compare(a.rec.Item.String(), b.rec.Item.String()), strings.Compare(string(a.rec.Key), string(b.rec.Key)))
	})
	out := make([]*inventory.StockItem, len(rows))
	for i, row := range rows {
		si, err := restoreItem(row)
		if err != nil {
			return nil, err
		}
		out[i] = si
	}
	return out, nil
}

// StockItemsByID implements appinventory.Repository.
func (r *Repository) StockItemsByID(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) ([]*inventory.StockItem, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	var out []*inventory.StockItem
	seen := map[shared.StockItemID]bool{}
	for _, id := range ids {
		row, ok := r.items[id]
		if !ok || row.rec.Tenant != tenant || seen[id] {
			continue
		}
		seen[id] = true
		si, err := restoreItem(row)
		if err != nil {
			return nil, err
		}
		out = append(out, si)
	}
	return out, nil
}

// InsertStockItem implements appinventory.Repository.
func (r *Repository) InsertStockItem(ctx context.Context, s *inventory.StockItem) error {
	rec := s.Record()
	if err := r.enter(ctx, rec.Tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	for _, row := range r.items {
		same := row.rec.Tenant == rec.Tenant && row.rec.Item == rec.Item && row.rec.Key == rec.Key
		if row.rec.ID == rec.ID || same {
			return fmt.Errorf("fake: stock item %s: %w", rec.ID, appinventory.ErrStockItemTaken)
		}
	}
	r.snapshot(ctx)
	r.items[rec.ID] = itemRow{rec: rec}
	return nil
}

// UpdateStockItem implements appinventory.Repository.
func (r *Repository) UpdateStockItem(ctx context.Context, s *inventory.StockItem) error {
	rec := s.Record()
	if err := r.enter(ctx, rec.Tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	row, ok := r.items[rec.ID]
	if !ok || row.rec.Tenant != rec.Tenant {
		return inventory.ErrStockItemNotFound
	}
	if row.rec.Version != rec.Version {
		return shared.ErrVersionConflict
	}
	r.snapshot(ctx)
	row.rec.Minimum = rec.Minimum
	row.rec.Version++
	r.items[rec.ID] = row
	return nil
}

// levelsLocked sums the movements and active reservations of ids. The
// caller holds the lock.
func (r *Repository) levelsLocked(tenant shared.TenantID, ids []shared.StockItemID) map[shared.StockItemID]inventory.Level {
	out := map[shared.StockItemID]inventory.Level{}
	for _, id := range ids {
		if row, ok := r.items[id]; ok && row.rec.Tenant == tenant {
			out[id] = inventory.Level{}
		}
	}
	for _, m := range r.moves {
		if l, ok := out[m.StockItem]; ok && m.Tenant == tenant {
			l.OnHand += m.Quantity
			out[m.StockItem] = l
		}
	}
	for _, row := range r.res {
		if l, ok := out[row.rec.StockItem]; ok && row.rec.Tenant == tenant && row.rec.State == inventory.ReservationActive {
			l.Reserved += row.rec.Quantity
			out[row.rec.StockItem] = l
		}
	}
	return out
}

// StoreAvailable implements appinventory.Repository as store_stock_available
// does: a store page scope of the store, a quantity of 1 to 99 (22023
// otherwise), and false for an item HideFromStore hid (unpublished,
// archived or of another origin; the fake keeps no catalog). Estoque is the
// service's to check.
func (r *Repository) StoreAvailable(ctx context.Context, item shared.ItemID, key inventory.ChoiceKey, quantity int) (bool, error) {
	scope := appshared.ScopeFrom(ctx)
	if !scope.Store || scope.Validate() != nil {
		return false, errors.New("fake: store_stock_available runs only in a store page scope (42501)")
	}
	if !sharedfake.InTx(ctx) {
		return false, appshared.ErrNoTransaction
	}
	if quantity < 1 || quantity > 99 {
		return false, fmt.Errorf("fake: store_stock_available quantity %d (22023)", quantity)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fail != nil {
		return false, r.fail
	}
	r.storeAsks = append(r.storeAsks, StoreAsk{Item: item, Key: key, Quantity: quantity})
	if r.hidden[item] {
		return false, nil
	}
	for id, row := range r.items {
		if row.rec.Tenant == scope.TenantID && row.rec.Item == item && row.rec.Key == key {
			return r.levelsLocked(scope.TenantID, []shared.StockItemID{id})[id].Available() >= quantity, nil
		}
	}
	return false, nil
}

// StoreAsk is one StoreAvailable call, for assertions.
type StoreAsk struct {
	Item     shared.ItemID
	Key      inventory.ChoiceKey
	Quantity int
}

// StoreAsks returns every StoreAvailable call so far, oldest first.
func (r *Repository) StoreAsks() []StoreAsk {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.storeAsks)
}

// HideFromStore makes StoreAvailable answer false for item, as
// store_stock_available does for an item that is not published, archived
// or not of origin Estoque.
func (r *Repository) HideFromStore(item shared.ItemID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hidden[item] = true
}

// Levels implements appinventory.Repository.
func (r *Repository) Levels(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) (map[shared.StockItemID]inventory.Level, error) {
	if err := r.enterHold(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	return r.levelsLocked(tenant, ids), nil
}

// LockLevels implements appinventory.Repository. The fake locks nothing; it
// records the ids asked, for Locks.
func (r *Repository) LockLevels(ctx context.Context, tenant shared.TenantID, ids []shared.StockItemID) (map[shared.StockItemID]inventory.Level, error) {
	r.mu.Lock()
	wait := r.waiting
	r.waiting = nil
	r.mu.Unlock()
	if wait != nil {
		wait(ctx)
	}
	if err := r.enterHold(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	r.lockLogs = append(r.lockLogs, slices.Clone(ids))
	return r.levelsLocked(tenant, ids), nil
}

// InsertMovements implements appinventory.Repository. The store's own
// system scope may store consumptions written by no one, and nothing else
// (0030: the carrier's hand-over consumes the stock it holds).
func (r *Repository) InsertMovements(ctx context.Context, tenant shared.TenantID, ms []inventory.Movement) error {
	if err := r.enterAs(ctx, tenant, systemConsumptions(ms)); err != nil {
		return err
	}
	defer r.mu.Unlock()
	recs := make([]inventory.MovementRecord, len(ms))
	touched := map[shared.StockItemID]bool{}
	for i, m := range ms {
		recs[i] = m.Record()
		if err := r.checkMovement(tenant, recs[i], recs[:i]); err != nil {
			return err
		}
		touched[recs[i].StockItem] = true
	}
	r.snapshot(ctx)
	r.moves = append(r.moves, recs...)
	for id := range touched {
		row := r.items[id]
		row.rec.Version++
		r.items[id] = row
	}
	return nil
}

// systemConsumptions reports whether every movement of ms is a consumption
// with no staff author, the only movement the system scope may store.
func systemConsumptions(ms []inventory.Movement) bool {
	return !slices.ContainsFunc(ms, func(m inventory.Movement) bool {
		return m.Kind() != inventory.MoveConsumption || !m.Record().By.IsZero()
	})
}

// checkMovement refuses a movement of another store, of an unknown stock
// item, or whose id is taken, in the store or in the same call. The caller
// holds the lock.
func (r *Repository) checkMovement(tenant shared.TenantID, rec inventory.MovementRecord, sameCall []inventory.MovementRecord) error {
	if rec.Tenant != tenant {
		return fmt.Errorf("fake: movement %s is not of store %s: %w", rec.ID, tenant, shared.ErrInvalid)
	}
	if row, ok := r.items[rec.StockItem]; !ok || row.rec.Tenant != tenant {
		return fmt.Errorf("fake: movement %s: %w", rec.ID, inventory.ErrStockItemNotFound)
	}
	taken := func(m inventory.MovementRecord) bool { return m.ID == rec.ID }
	if slices.ContainsFunc(r.moves, taken) || slices.ContainsFunc(sameCall, taken) {
		return fmt.Errorf("fake: movement %s taken: %w", rec.ID, shared.ErrConflict)
	}
	return nil
}

// Movements implements appinventory.Repository.
func (r *Repository) Movements(ctx context.Context, tenant shared.TenantID, id shared.StockItemID, p shared.PageRequest) (shared.Page[inventory.Movement], error) {
	if err := r.enter(ctx, tenant); err != nil {
		return shared.Page[inventory.Movement]{}, err
	}
	defer r.mu.Unlock()
	after, err := parseCursor(p.Cursor())
	if err != nil {
		return shared.Page[inventory.Movement]{}, err
	}
	var recs []inventory.MovementRecord
	for _, m := range r.moves {
		if m.Tenant == tenant && m.StockItem == id {
			recs = append(recs, m)
		}
	}
	slices.SortFunc(recs, func(a, b inventory.MovementRecord) int {
		return cmp.Or(b.At.Compare(a.At), strings.Compare(b.ID.String(), a.ID.String()))
	})
	if after != nil {
		recs = slices.DeleteFunc(recs, func(m inventory.MovementRecord) bool { return !before(m, *after) })
	}
	page := shared.Page[inventory.Movement]{}
	if len(recs) > p.Limit() {
		recs = recs[:p.Limit()]
		last := recs[len(recs)-1]
		page.NextCursor = strconv.FormatInt(last.At.UnixMicro(), 10) + "," + last.ID.String()
	}
	for _, rec := range recs {
		m, err := inventory.RestoreMovement(rec)
		if err != nil {
			return shared.Page[inventory.Movement]{}, fmt.Errorf("fake: restore movement: %w", err)
		}
		page.Items = append(page.Items, m)
	}
	return page, nil
}

// cursor is the position of the last movement of a page.
type cursor struct {
	at time.Time
	id string
}

// before reports whether m sorts after c in the newest-first order, so it
// belongs to a later page.
func before(m inventory.MovementRecord, c cursor) bool {
	return cmp.Or(c.at.Compare(m.At), strings.Compare(c.id, m.ID.String())) > 0
}

func parseCursor(s string) (*cursor, error) {
	if s == "" {
		return nil, nil
	}
	bad := shared.NewValidationError(shared.FieldError{Field: "cursor", Message: "Cursor inválido."})
	micros, id, ok := strings.Cut(s, ",")
	if !ok {
		return nil, bad
	}
	n, err := strconv.ParseInt(micros, 10, 64)
	if err != nil {
		return nil, bad
	}
	if _, err := shared.ParseID(id); err != nil {
		return nil, bad
	}
	return &cursor{at: time.UnixMicro(n).UTC(), id: id}, nil
}

// MovementsOfCount implements appinventory.Repository.
func (r *Repository) MovementsOfCount(ctx context.Context, tenant shared.TenantID, count shared.ID) ([]inventory.Movement, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	var out []inventory.Movement
	for _, rec := range r.moves {
		if rec.Tenant != tenant || rec.Count != count || count.IsZero() {
			continue
		}
		m, err := inventory.RestoreMovement(rec)
		if err != nil {
			return nil, fmt.Errorf("fake: restore movement: %w", err)
		}
		out = append(out, m)
	}
	return out, nil
}

// reservationsWhere returns the active reservations of tenant that keep
// returns true for, in the order they were made. The caller holds the lock.
func (r *Repository) reservationsWhere(tenant shared.TenantID, keep func(inventory.ReservationRecord) bool) ([]*inventory.Reservation, error) {
	var rows []reservationRow
	for _, row := range r.res {
		if row.rec.Tenant == tenant && row.rec.State == inventory.ReservationActive && keep(row.rec) {
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b reservationRow) int { return cmp.Compare(a.seq, b.seq) })
	out := make([]*inventory.Reservation, len(rows))
	for i, row := range rows {
		res, err := inventory.RestoreReservation(row.rec)
		if err != nil {
			return nil, fmt.Errorf("fake: restore reservation: %w", err)
		}
		out[i] = res
	}
	return out, nil
}

// ActiveReservationsOfOrder implements appinventory.Repository.
func (r *Repository) ActiveReservationsOfOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*inventory.Reservation, error) {
	if err := r.enterHold(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	return r.reservationsWhere(tenant, func(rec inventory.ReservationRecord) bool { return rec.Order == order })
}

// ActiveReservationsOfItems implements appinventory.Repository.
func (r *Repository) ActiveReservationsOfItems(ctx context.Context, tenant shared.TenantID, items []shared.OrderItemID) ([]*inventory.Reservation, error) {
	if err := r.enterHold(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	return r.reservationsWhere(tenant, func(rec inventory.ReservationRecord) bool { return slices.Contains(items, rec.OrderItem) })
}

// InsertReservation implements appinventory.Repository.
func (r *Repository) InsertReservation(ctx context.Context, res *inventory.Reservation) error {
	rec := res.Record()
	if err := r.enterHold(ctx, rec.Tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	if row, ok := r.items[rec.StockItem]; !ok || row.rec.Tenant != rec.Tenant {
		return fmt.Errorf("fake: reservation %s: %w", rec.ID, inventory.ErrStockItemNotFound)
	}
	for _, have := range r.res {
		switch {
		case have.rec.ID == rec.ID:
			return fmt.Errorf("fake: reservation %s taken: %w", rec.ID, shared.ErrConflict)
		case have.rec.Tenant == rec.Tenant && have.rec.OrderItem == rec.OrderItem &&
			have.rec.State == inventory.ReservationActive && rec.State == inventory.ReservationActive:
			return fmt.Errorf("fake: order item %s: %w", rec.OrderItem, appinventory.ErrReservationTaken)
		}
	}
	r.snapshot(ctx)
	r.nextSeq++
	r.res[rec.ID] = reservationRow{rec: rec, seq: r.nextSeq}
	return nil
}

// UpdateReservation implements appinventory.Repository.
func (r *Repository) UpdateReservation(ctx context.Context, res *inventory.Reservation) error {
	rec := res.Record()
	if err := r.enterHold(ctx, rec.Tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	row, ok := r.res[rec.ID]
	if !ok || row.rec.Tenant != rec.Tenant {
		return fmt.Errorf("fake: reservation %s: %w", rec.ID, shared.ErrNotFound)
	}
	if row.rec.State != inventory.ReservationActive {
		return inventory.ErrReservationClosed
	}
	r.snapshot(ctx)
	row.rec.State, row.rec.ClosedAt = rec.State, rec.ClosedAt
	r.res[rec.ID] = row
	return nil
}

// StaffNames implements appinventory.Repository.
func (r *Repository) StaffNames(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if name, ok := r.names[tenant][id]; ok {
			out[id] = name
		}
	}
	return out, nil
}
