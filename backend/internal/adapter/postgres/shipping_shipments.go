package postgres

import (
	"context"
	"fmt"
	"slices"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// eventOrder sorts events as the domain keeps them: by time, then by the
// order of the kinds (shipping.EventKind's rank, cancelled first).
const eventOrder = `occurred_at, CASE kind WHEN 'posted' THEN 1 WHEN 'out_for_delivery' THEN 2
	WHEN 'delivered' THEN 3 WHEN 'undelivered' THEN 3 ELSE 0 END`

// ShippingShipments implements appshipping.Shipments on shipments and
// shipment_events (0030). A shipment's events are its applied rows: pending
// ones wait for the worker (ShippingEvents) and are not history yet.
type ShippingShipments struct{ ids appshared.IDGenerator }

var _ appshipping.Shipments = (*ShippingShipments)(nil)

// NewShippingShipments returns the shipment repository; ids names the events
// a shipment's save stores.
func NewShippingShipments(ids appshared.IDGenerator) *ShippingShipments {
	return &ShippingShipments{ids: ids}
}

// load reads the shipments q selects, each with its applied events.
func load(db *gorm.DB, tenant shared.TenantID, q *gorm.DB) ([]*shipping.Shipment, error) {
	var rows []models.Shipment
	if err := q.Select(models.ShipmentColumns).Scan(&rows).Error; err != nil {
		return nil, wrap("read the shipments", err)
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	events, err := appliedEvents(db, tenant, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*shipping.Shipment, len(rows))
	for i, r := range rows {
		rec, err := r.ToRecord(events[r.ID])
		if err != nil {
			return nil, fmt.Errorf("stored shipment is invalid: %s", err.Error())
		}
		if out[i], err = shipping.RestoreShipment(rec); err != nil {
			return nil, fmt.Errorf("stored shipment is invalid: %s", err.Error())
		}
	}
	return out, nil
}

// appliedEvents reads the applied events of the shipments, by shipment id.
func appliedEvents(db *gorm.DB, tenant shared.TenantID, shipmentIDs []string) (map[string][]shipping.TrackingEvent, error) {
	out := map[string][]shipping.TrackingEvent{}
	if len(shipmentIDs) == 0 {
		return out, nil
	}
	var rows []models.ShipmentEvent
	err := db.Table("shipment_events").Select(models.ShipmentEventColumns).
		Where("tenant_id = ? AND shipment_id IN ? AND applied_at IS NOT NULL", tenant.String(), shipmentIDs).
		Order(eventOrder).Scan(&rows).Error
	if err != nil {
		return nil, wrap("read the applied tracking events", err)
	}
	for _, r := range rows {
		_, e, err := r.ToDomain()
		if err != nil {
			return nil, err
		}
		out[r.ShipmentID] = append(out[r.ShipmentID], e)
	}
	return out, nil
}

func (*ShippingShipments) list(ctx context.Context, doing string, where func(*gorm.DB) *gorm.DB) ([]*shipping.Shipment, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return nil, err
	}
	out, err := load(db, tenant, where(db.Table("shipments").Where("tenant_id = ?", tenant.String())))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", doing, err)
	}
	return out, nil
}

// ByOrder implements appshipping.Shipments.
func (r *ShippingShipments) ByOrder(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error) {
	return r.list(ctx, "list the order's shipments", func(q *gorm.DB) *gorm.DB {
		return q.Where("order_id = ?", order.String()).Order("created_at, volume, id")
	})
}

// LiveLabels implements appshipping.Shipments.
func (r *ShippingShipments) LiveLabels(ctx context.Context, order shared.OrderID) ([]*shipping.Shipment, error) {
	return r.list(ctx, "list the order's live labels", func(q *gorm.DB) *gorm.DB {
		return q.Where("order_id = ? AND kind = 'label' AND state <> 'cancelled'", order.String()).Order("volume, id")
	})
}

// Open implements appshipping.Shipments: the generated and posted labels the
// poll follows.
func (r *ShippingShipments) Open(ctx context.Context) ([]*shipping.Shipment, error) {
	return r.list(ctx, "list the open labels", func(q *gorm.DB) *gorm.DB {
		return q.Where("kind = 'label' AND state IN ('generated', 'posted')").Order("created_at, volume, id")
	})
}

// ByID implements appshipping.Shipments.
func (r *ShippingShipments) ByID(ctx context.Context, id shared.ShipmentID) (*shipping.Shipment, error) {
	list, err := r.list(ctx, "read the shipment", func(q *gorm.DB) *gorm.DB { return q.Where("id = ?", id.String()) })
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("shipment %s: %w", id, shared.ErrNotFound)
	}
	return list[0], nil
}

// Insert implements appshipping.Shipments. A second live label of the same
// order and volume is shipping.ErrShipmentBusy (the partial unique index), an
// id already used shared.ErrConflict.
func (*ShippingShipments) Insert(ctx context.Context, s *shipping.Shipment) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	if err := storeOwned(s.Tenant(), tenant, "shipment"); err != nil {
		return err
	}
	row := models.ShipmentFromRecord(s.Record())
	return wrap("insert the shipment", db.Create(&row).Error)
}

// Update implements appshipping.Shipments: the stored version must be the
// shipment's, and rises by one. Events the shipment holds that the store
// lacks (matched by kind and time) are stored as applied; only the worker's
// system scope may store one (0030: staff write no event), so a staff save
// of a shipment whose events are all stored writes none.
func (r *ShippingShipments) Update(ctx context.Context, s *shipping.Shipment) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	if err := storeOwned(s.Tenant(), tenant, "shipment"); err != nil {
		return err
	}
	rec := s.Record()
	row := models.ShipmentFromRecord(rec)
	res := db.Table("shipments").Where("tenant_id = ? AND id = ? AND version = ?", tenant.String(), row.ID, rec.Version).Updates(row.Update(rec.Version + 1))
	ok, err := affected(res, "update the shipment")
	if err != nil {
		return err
	}
	if !ok {
		return missingOrStale(db, "shipments", tenant, row.ID, fmt.Errorf("shipment %s: %w", s.ID(), shared.ErrNotFound))
	}
	return r.storeNewEvents(db, tenant, s.ID(), rec.Events)
}

// storedEventKey is what makes a tracking event the same one: its kind and
// time, within a shipment.
type storedEventKey struct {
	Kind       string    `gorm:"column:kind"`
	OccurredAt time.Time `gorm:"column:occurred_at"`
}

// storeNewEvents inserts the events the table does not have for the
// shipment, applied now.
func (r *ShippingShipments) storeNewEvents(db *gorm.DB, tenant shared.TenantID, ship shared.ShipmentID, events []shipping.TrackingEvent) error {
	if len(events) == 0 {
		return nil
	}
	var have []storedEventKey
	err := db.Table("shipment_events").Select("kind, occurred_at").
		Where("tenant_id = ? AND shipment_id = ?", tenant.String(), ship.String()).Scan(&have).Error
	if err != nil {
		return wrap("read the stored tracking events", err)
	}
	for _, e := range events {
		at := e.At.UTC().Truncate(time.Microsecond)
		if slices.ContainsFunc(have, func(h storedEventKey) bool { return h.Kind == string(e.Kind) && h.OccurredAt.Equal(at) }) {
			continue
		}
		m := models.ShipmentEventFromDomain(tenant, r.ids.NewID(), ship, e)
		err := db.Exec(`INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source, tracking_code, applied_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, now())`,
			m.TenantID, m.ID, m.ShipmentID, m.Kind, m.OccurredAt, m.Source, m.TrackingCode).Error
		if err != nil {
			return wrap("store a tracking event", err)
		}
	}
	return nil
}

// Delete implements appshipping.Shipments: a typed shipment only. A label is
// shipping.ErrNotTyped, another store's shipment shared.ErrNotFound.
func (*ShippingShipments) Delete(ctx context.Context, id shared.ShipmentID) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	var kinds []string
	err = db.Table("shipments").Where("tenant_id = ? AND id = ?", tenant.String(), id.String()).Pluck("kind", &kinds).Error
	if err != nil {
		return wrap("read the shipment", err)
	}
	if len(kinds) == 0 {
		return fmt.Errorf("shipment %s: %w", id, shared.ErrNotFound)
	}
	if kinds[0] != string(shipping.ShipmentTyped) {
		return shipping.ErrNotTyped
	}
	res := db.Exec(`DELETE FROM shipments WHERE tenant_id = ? AND id = ? AND kind = 'typed'`, tenant.String(), id.String())
	if _, err := affected(res, "delete the shipment"); err != nil {
		return err
	}
	return nil
}

// ShippingEvents implements appshipping.Events on shipment_events (0030).
// Webhook events arrive through ShippingWebhooks; the poll adds its own with
// Add. Writes need the worker's system scope (the table's policies).
type ShippingEvents struct{ ids appshared.IDGenerator }

var _ appshipping.Events = (*ShippingEvents)(nil)

// NewShippingEvents returns the pending events repository.
func NewShippingEvents(ids appshared.IDGenerator) *ShippingEvents { return &ShippingEvents{ids: ids} }

// Pending implements appshipping.Events: events not yet applied, by the time
// they happened, so a posting is applied before the delivery after it. A
// limit of zero or less is no limit.
func (*ShippingEvents) Pending(ctx context.Context, limit int) ([]appshipping.PendingEvent, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return nil, err
	}
	q := db.Table("shipment_events").Select(models.ShipmentEventColumns).
		Where("tenant_id = ? AND applied_at IS NULL", tenant.String()).Order("occurred_at, received_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []models.ShipmentEvent
	if err := q.Scan(&rows).Error; err != nil {
		return nil, wrap("read the pending tracking events", err)
	}
	out := make([]appshipping.PendingEvent, len(rows))
	for i, row := range rows {
		ship, e, err := row.ToDomain()
		if err != nil {
			return nil, err
		}
		id, err := shared.ParseID(row.ID)
		if err != nil {
			return nil, fmt.Errorf("stored event id: %w", err)
		}
		out[i] = appshipping.PendingEvent{ID: id, Shipment: ship, Event: e}
	}
	return out, nil
}

// Add implements appshipping.Events: a polled event, pending, once per
// shipment, kind and time (the table's unique key), whoever stored the same
// one before. A shipment of another store, or none, is shared.ErrNotFound.
func (r *ShippingEvents) Add(ctx context.Context, ship shared.ShipmentID, e shipping.TrackingEvent) (bool, error) {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return false, err
	}
	var n int64
	err = db.Table("shipments").Where("tenant_id = ? AND id = ?", tenant.String(), ship.String()).Count(&n).Error
	if err != nil {
		return false, wrap("read the shipment", err)
	}
	if n == 0 {
		return false, fmt.Errorf("shipment %s: %w", ship, shared.ErrNotFound)
	}
	m := models.ShipmentEventFromDomain(tenant, r.ids.NewID(), ship, e)
	res := db.Exec(`INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source, tracking_code)
		VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, shipment_id, kind, occurred_at) DO NOTHING`,
		m.TenantID, m.ID, m.ShipmentID, m.Kind, m.OccurredAt, m.Source, m.TrackingCode)
	return affected(res, "store a polled tracking event")
}

// MarkApplied implements appshipping.Events. Closing an event already closed
// is no error; an id that is not the store's is shared.ErrNotFound, and then
// the whole call fails with it (the caller's transaction rolls back).
func (*ShippingEvents) MarkApplied(ctx context.Context, ids []shared.ID, at time.Time) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	text := eventIDStrings(ids)
	if len(text) == 0 {
		return nil
	}
	err = db.Exec(`UPDATE shipment_events SET applied_at = ? WHERE tenant_id = ? AND id IN ? AND applied_at IS NULL`,
		at.UTC(), tenant.String(), text).Error
	if err != nil {
		return wrap("close the tracking events", err)
	}
	var n int64
	if err := db.Table("shipment_events").Where("tenant_id = ? AND id IN ?", tenant.String(), text).Count(&n).Error; err != nil {
		return wrap("check the tracking events", err)
	}
	if int(n) != len(text) {
		return fmt.Errorf("tracking event: %w", shared.ErrNotFound)
	}
	return nil
}

// Drop implements appshipping.Events: it deletes pending events only (the
// table's policy refuses an applied one to everyone). An id that is gone,
// applied or another store's is shared.ErrNotFound.
func (*ShippingEvents) Drop(ctx context.Context, ids []shared.ID) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	text := eventIDStrings(ids)
	if len(text) == 0 {
		return nil
	}
	res := db.Exec(`DELETE FROM shipment_events WHERE tenant_id = ? AND id IN ? AND applied_at IS NULL`, tenant.String(), text)
	if res.Error != nil {
		return wrap("drop the tracking events", res.Error)
	}
	if int(res.RowsAffected) != len(text) {
		return fmt.Errorf("pending tracking event: %w", shared.ErrNotFound)
	}
	return nil
}

// LockApply implements appshipping.Events with a transaction-scoped advisory
// lock on the scope's store, keyed apart from the other advisory locks
// (client_identity_repo.go, photo_repo.go) by its literal prefix. Under READ
// COMMITTED each later statement of the transaction takes a new snapshot, so
// what the caller reads after the lock includes what the run that held it
// committed.
func (*ShippingEvents) LockApply(ctx context.Context) error {
	db, tenant, err := shippingScope(ctx)
	if err != nil {
		return err
	}
	return wrap("lock the store's tracking events",
		db.Exec("SELECT pg_advisory_xact_lock(hashtextextended('shipping_apply:' || ?, 0))", tenant.String()).Error)
}

// eventIDStrings returns the distinct ids as text.
func eventIDStrings(ids []shared.ID) []string {
	seen := make(map[shared.ID]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id.String())
		}
	}
	return out
}
