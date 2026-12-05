package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errMeasureScope is a call the measuring tables would refuse the scope:
// only a staff or system scope of a store reads or changes them, and a
// store page scope only adds its new order's source and Purchase (0038).
var errMeasureScope = errors.New("postgres: the measuring tables refuse this scope")

// measureScope returns the transaction and the scope's store; store says
// the scope is the store page's.
func measureScope(ctx context.Context) (db *gorm.DB, tenant shared.TenantID, store bool, err error) {
	db, err = conn(ctx)
	if err != nil {
		return nil, shared.TenantID{}, false, err
	}
	s := txScope(ctx)
	switch {
	case s.TenantID.IsZero() || !s.ClientAccountID.IsZero():
		return nil, shared.TenantID{}, false, errMeasureScope
	case s.Store:
		return db, s.TenantID, true, nil
	case s.UserID.IsZero() && !s.System:
		return nil, shared.TenantID{}, false, errMeasureScope
	}
	return db, s.TenantID, false, nil
}

// Measurements implements apporder.Measurements on order_ad_sources and
// ad_conversions (0038). Every insert carries no RETURNING: the store page
// scope may insert but never read.
type Measurements struct{}

var _ apporder.Measurements = (*Measurements)(nil)

// NewMeasurements returns the repository.
func NewMeasurements() *Measurements { return &Measurements{} }

// AddSource implements apporder.Measurements.
func (*Measurements) AddSource(ctx context.Context, s order.AdSource) error {
	db, tenant, _, err := measureScope(ctx)
	if err != nil {
		return err
	}
	err = db.Exec(`INSERT INTO order_ad_sources (tenant_id, order_id, via, ad_id, consent_at, fbc, contact_phone, match_expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, tenant.String(), s.Order.String(), string(s.Via), idOrNil(s.Ad),
		timeOrNil(s.ConsentAt), nilIfEmpty(s.FBC), nilIfEmpty(s.Phone), timeOrNil(s.MatchExpiresAt)).Error
	return wrap("keep the order's ad source", err)
}

// Enqueue implements apporder.Measurements.
func (*Measurements) Enqueue(ctx context.Context, c order.Conversion) (bool, error) {
	db, tenant, store, err := measureScope(ctx)
	if err != nil {
		return false, err
	}
	// ON CONFLICT makes Postgres check the row against the SELECT policies,
	// which the store page fence refuses; the store page only queues the
	// Purchase of the order it is placing now, which can have none yet.
	onConflict := ` ON CONFLICT (tenant_id, order_id, kind) DO NOTHING`
	if store {
		onConflict = ""
	}
	res := db.Exec(`INSERT INTO ad_conversions
		(tenant_id, id, order_id, kind, event_at, value_cents, currency, source_url, user_agent, client_ip)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?::inet)`+onConflict,
		tenant.String(), c.ID.String(), c.Order.String(), string(c.Kind), c.At.UTC(), c.Value.Cents(), c.Value.Currency(),
		nilIfEmpty(c.SourceURL), nilIfEmpty(c.UserAgent), nilIfEmpty(c.IP))
	return affected(res, "queue the order's conversion")
}

type sourceRow struct {
	Via            string     `gorm:"column:via"`
	AdID           *string    `gorm:"column:ad_id"`
	AdName         *string    `gorm:"column:ad_name"`
	ConsentAt      *time.Time `gorm:"column:consent_at"`
	FBC            *string    `gorm:"column:fbc"`
	Phone          *string    `gorm:"column:contact_phone"`
	MatchExpiresAt *time.Time `gorm:"column:match_expires_at"`
	StoppedAt      *time.Time `gorm:"column:stopped_at"`
	StoppedBy      *string    `gorm:"column:stopped_by"`
}

// Source implements apporder.Measurements, with the ad's name as it is now.
func (*Measurements) Source(ctx context.Context, id shared.OrderID) (apporder.SourceRecord, bool, error) {
	db, tenant, store, err := measureScope(ctx)
	if err != nil {
		return apporder.SourceRecord{}, false, err
	}
	if store {
		return apporder.SourceRecord{}, false, errMeasureScope
	}
	var rows []sourceRow
	err = db.Raw(`SELECT s.via, s.ad_id, a.name AS ad_name, s.consent_at, s.fbc, s.contact_phone, s.match_expires_at, s.stopped_at, s.stopped_by
		FROM order_ad_sources s LEFT JOIN ads a ON a.tenant_id = s.tenant_id AND a.id = s.ad_id
		WHERE s.tenant_id = ? AND s.order_id = ?`, tenant.String(), id.String()).Scan(&rows).Error
	if err != nil {
		return apporder.SourceRecord{}, false, wrap("read the order's ad source", err)
	}
	if len(rows) == 0 {
		return apporder.SourceRecord{}, false, nil
	}
	src, err := rows[0].source(id)
	if err != nil {
		return apporder.SourceRecord{}, false, err
	}
	return apporder.SourceRecord{AdSource: src, AdName: textOf(rows[0].AdName)}, true, nil
}

func (r sourceRow) source(id shared.OrderID) (order.AdSource, error) {
	s := order.AdSource{
		Order: id, Via: order.AdVia(r.Via), ConsentAt: timeOf(r.ConsentAt), FBC: textOf(r.FBC), Phone: textOf(r.Phone),
		MatchExpiresAt: timeOf(r.MatchExpiresAt), StoppedAt: timeOf(r.StoppedAt),
	}
	if r.AdID != nil {
		ad, err := shared.ParseID(*r.AdID)
		if err != nil {
			return order.AdSource{}, fmt.Errorf("stored ad source of order %s is invalid: %s", id, err.Error())
		}
		s.Ad = ad
	}
	if r.StoppedBy != nil {
		by, err := shared.ParseUserID(*r.StoppedBy)
		if err != nil {
			return order.AdSource{}, fmt.Errorf("stored ad source of order %s is invalid: %s", id, err.Error())
		}
		s.StoppedBy = by
	}
	return s, nil
}

// Stop implements apporder.Measurements: the source is stopped once, and the
// order's conversions not yet sent are dropped with their user agent and
// IP.
func (*Measurements) Stop(ctx context.Context, s order.AdSource) error {
	db, tenant, store, err := measureScope(ctx)
	if err != nil {
		return err
	}
	if store || s.StoppedAt.IsZero() || s.StoppedBy.IsZero() {
		return errMeasureScope
	}
	res := db.Exec(`UPDATE order_ad_sources SET ad_id = NULL, fbc = NULL, contact_phone = NULL, match_expires_at = NULL,
		stopped_at = ?, stopped_by = ?, updated_at = now()
		WHERE tenant_id = ? AND order_id = ? AND stopped_at IS NULL`,
		s.StoppedAt.UTC(), s.StoppedBy.String(), tenant.String(), s.Order.String())
	ok, err := affected(res, "stop the order's measuring")
	if err != nil {
		return err
	}
	if !ok {
		return shared.ErrVersionConflict
	}
	return dropConversions(db, tenant, s.Order, s.StoppedAt)
}

// dropConversions drops the order's conversions not yet sent, at at, erasing
// their user agent and IP.
func dropConversions(db *gorm.DB, tenant shared.TenantID, id shared.OrderID, at time.Time) error {
	err := db.Exec(`UPDATE ad_conversions SET dropped_at = ?, user_agent = NULL, client_ip = NULL
		WHERE tenant_id = ? AND order_id = ? AND sent_at IS NULL AND dropped_at IS NULL`,
		at.UTC(), tenant.String(), id.String()).Error
	return wrap("drop the order's conversions", err)
}

// MeasuringReads implements appads.MeasuringReads over the store functions
// store_measures_ads and store_ad_exists (0038), in a store page scope.
type MeasuringReads struct{}

var _ appads.MeasuringReads = (*MeasuringReads)(nil)

// NewMeasuringReads returns the reads.
func NewMeasuringReads() *MeasuringReads { return &MeasuringReads{} }

func storeOnly(ctx context.Context) (*gorm.DB, error) {
	if s := appshared.ScopeFrom(ctx); !s.Store || s.TenantID.IsZero() {
		return nil, errMeasureScope
	}
	return conn(ctx)
}

// StoreMeasures implements appads.MeasuringReads.
func (*MeasuringReads) StoreMeasures(ctx context.Context) (bool, error) {
	db, err := storeOnly(ctx)
	if err != nil {
		return false, err
	}
	var on bool
	if err := db.Raw(`SELECT store_measures_ads()`).Scan(&on).Error; err != nil {
		return false, wrap("read whether the store measures its ads", err)
	}
	return on, nil
}

// StoreAdExists implements appads.MeasuringReads.
func (*MeasuringReads) StoreAdExists(ctx context.Context, id shared.ID) (bool, error) {
	db, err := storeOnly(ctx)
	if err != nil {
		return false, err
	}
	var known bool
	if err := db.Raw(`SELECT store_ad_exists(?)`, id.String()).Scan(&known).Error; err != nil {
		return false, wrap("look the store's ad up", err)
	}
	return known, nil
}

func idOrNil(id shared.ID) any {
	if id.IsZero() {
		return nil
	}
	return id.String()
}

func timeOrNil(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

func timeOf(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// Orders implements appads.Ads: "Pedidos" and "Valor dos pedidos" from
// Encomendo's own orders (order_ad_sources joined to orders), cancelled ones
// left out, each order's total as it is now, the frete included.
func (*Ads) Orders(ctx context.Context, ids []shared.ID, w appads.Window) (map[shared.ID]appads.OrderTotals, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	out := map[shared.ID]appads.OrderTotals{}
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id.String())
	}
	q := db.Table("order_ad_sources s").
		Select("s.ad_id, count(*) AS n, sum(o.subtotal_cents - o.discount_cents + o.freight_cents) AS cents").
		Joins("JOIN orders o ON o.tenant_id = s.tenant_id AND o.id = s.order_id").
		Where("s.tenant_id = ? AND s.ad_id IN ? AND o.cancelled_at IS NULL", tenant.String(), keys)
	if !w.From.IsZero() {
		q = q.Where("o.created_at >= ? AND o.created_at < ?", w.From.UTC(), w.To.UTC())
	}
	var rows []struct {
		AdID  string `gorm:"column:ad_id"`
		N     int64  `gorm:"column:n"`
		Cents int64  `gorm:"column:cents"`
	}
	if err := q.Group("s.ad_id").Scan(&rows).Error; err != nil {
		return nil, wrap("count the ads' orders", err)
	}
	for _, r := range rows {
		id, err := shared.ParseID(r.AdID)
		if err != nil {
			return nil, fmt.Errorf("stored ad source is invalid: %s", err.Error())
		}
		value, err := shared.NewMoney(r.Cents, ads.Currency)
		if err != nil {
			return nil, fmt.Errorf("orders of ad %s: %w", id, err)
		}
		out[id] = appads.OrderTotals{Count: r.N, Value: value}
	}
	return out, nil
}
