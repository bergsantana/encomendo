package postgres

import (
	"context"
	"fmt"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConversionQueue implements appads.ConversionQueue on ad_conversions and
// order_ad_sources (0038), in a store's system scope only: the worker's.
type ConversionQueue struct{}

var _ appads.ConversionQueue = (*ConversionQueue)(nil)

// NewConversionQueue returns the queue.
func NewConversionQueue() *ConversionQueue { return &ConversionQueue{} }

// queueScope is a store's system scope.
func queueScope(ctx context.Context) (shared.TenantID, error) {
	s := txScope(ctx)
	if !s.System || s.Store || s.TenantID.IsZero() || !s.UserID.IsZero() || !s.ClientAccountID.IsZero() {
		return shared.TenantID{}, errMeasureScope
	}
	return s.TenantID, nil
}

type pendingRow struct {
	ID         string    `gorm:"column:id"`
	OrderID    string    `gorm:"column:order_id"`
	Kind       string    `gorm:"column:kind"`
	EventAt    time.Time `gorm:"column:event_at"`
	ValueCents int64     `gorm:"column:value_cents"`
	Currency   string    `gorm:"column:currency"`
	SourceURL  *string   `gorm:"column:source_url"`
	UserAgent  *string   `gorm:"column:user_agent"`
	ClientIP   *string   `gorm:"column:client_ip"`
	Email      *string   `gorm:"column:email"`
	Phone      *string   `gorm:"column:phone"`
	FBC        *string   `gorm:"column:fbc"`
}

// Pending implements appads.ConversionQueue. An order placed under "Pagar
// ao fazer o pedido" holds its Purchase until its payment is recorded or the
// owner releases it, and an expired one never sends it (ADR 0046 section
// 8; ExpireCheckout drops it). The contact is what the
// client typed on the store page: the e-mail (the order's placed contact)
// and the WhatsApp the source keeps for 7 days; never the name, the
// document or the address, and never the customers table, which a system
// scope does not read.
func (*ConversionQueue) Pending(ctx context.Context, limit int) ([]appads.PendingConversion, error) {
	tenant, err := queueScope(ctx)
	if err != nil {
		return nil, err
	}
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []pendingRow
	err = db.Raw(`SELECT c.id, c.order_id, c.kind, c.event_at, c.value_cents, c.currency, c.source_url, c.user_agent,
			host(c.client_ip) AS client_ip, o.placed_contact ->> 'email' AS email, s.contact_phone AS phone, s.fbc
		FROM ad_conversions c
		JOIN order_ad_sources s ON s.tenant_id = c.tenant_id AND s.order_id = c.order_id
		JOIN orders o ON o.tenant_id = c.tenant_id AND o.id = c.order_id
		WHERE c.tenant_id = ? AND c.sent_at IS NULL AND c.dropped_at IS NULL AND s.stopped_at IS NULL
		  AND o.checkout_state IS DISTINCT FROM 'awaiting' AND o.checkout_state IS DISTINCT FROM 'expired'
		ORDER BY c.event_at, c.id LIMIT ?`, tenant.String(), limit).Scan(&rows).Error
	if err != nil {
		return nil, wrap("read the queued conversions", err)
	}
	out := make([]appads.PendingConversion, 0, len(rows))
	for _, r := range rows {
		p, err := r.pending()
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func (r pendingRow) pending() (appads.PendingConversion, error) {
	id, err := shared.ParseID(r.ID)
	if err != nil {
		return appads.PendingConversion{}, fmt.Errorf("stored conversion is invalid: %s", err.Error())
	}
	ord, err := shared.ParseOrderID(r.OrderID)
	if err != nil {
		return appads.PendingConversion{}, fmt.Errorf("stored conversion %s is invalid: %s", id, err.Error())
	}
	value, err := shared.NewMoney(r.ValueCents, r.Currency)
	if err != nil {
		return appads.PendingConversion{}, fmt.Errorf("stored conversion %s is invalid: %s", id, err.Error())
	}
	return appads.PendingConversion{
		Conversion: order.Conversion{
			ID: id, Order: ord, Kind: order.ConversionKind(r.Kind), At: r.EventAt, Value: value,
			SourceURL: textOf(r.SourceURL), UserAgent: textOf(r.UserAgent), IP: textOf(r.ClientIP),
		},
		Email: textOf(r.Email), Phone: textOf(r.Phone), FBC: textOf(r.FBC),
	}, nil
}

// MarkSent implements appads.ConversionQueue.
func (q *ConversionQueue) MarkSent(ctx context.Context, ids []shared.ID, at time.Time) error {
	return q.mark(ctx, "sent_at", ids, at)
}

// Drop implements appads.ConversionQueue.
func (q *ConversionQueue) Drop(ctx context.Context, ids []shared.ID, at time.Time) error {
	return q.mark(ctx, "dropped_at", ids, at)
}

// mark sets column (sent_at or dropped_at, never a caller's text) on the
// pending conversions of ids, erasing their user agent and IP.
func (*ConversionQueue) mark(ctx context.Context, column string, ids []shared.ID, at time.Time) error {
	tenant, err := queueScope(ctx)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, id.String())
	}
	err = db.Table("ad_conversions").
		Where("tenant_id = ? AND id IN ? AND sent_at IS NULL AND dropped_at IS NULL", tenant.String(), keys).
		Updates(map[string]any{column: at.UTC(), "user_agent": nil, "client_ip": nil}).Error
	return wrap("mark the conversions", err)
}

// DropBefore implements appads.ConversionQueue.
func (*ConversionQueue) DropBefore(ctx context.Context, before, at time.Time) (int64, error) {
	tenant, err := queueScope(ctx)
	if err != nil {
		return 0, err
	}
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	res := db.Exec(`UPDATE ad_conversions SET dropped_at = ?, user_agent = NULL, client_ip = NULL
		WHERE tenant_id = ? AND sent_at IS NULL AND dropped_at IS NULL AND event_at < ?`,
		at.UTC(), tenant.String(), before.UTC())
	if res.Error != nil {
		return 0, wrap("drop the stale conversions", res.Error)
	}
	return res.RowsAffected, nil
}

// ClearClickIDs implements appads.ConversionQueue: a click id goes at its
// expiry (7 days after the placing), once the order is cancelled, or once
// its "Pagamento" was sent, the last event that could carry it.
func (*ConversionQueue) ClearClickIDs(ctx context.Context, now time.Time) (int64, error) {
	tenant, err := queueScope(ctx)
	if err != nil {
		return 0, err
	}
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	res := db.Exec(`UPDATE order_ad_sources s SET fbc = NULL, contact_phone = NULL, match_expires_at = NULL, updated_at = now()
		WHERE s.tenant_id = ? AND s.match_expires_at IS NOT NULL AND (s.match_expires_at <= ?
			OR EXISTS (SELECT 1 FROM orders o WHERE o.tenant_id = s.tenant_id AND o.id = s.order_id AND o.cancelled_at IS NOT NULL)
			OR EXISTS (SELECT 1 FROM ad_conversions c WHERE c.tenant_id = s.tenant_id AND c.order_id = s.order_id
				AND c.kind = 'payment' AND c.sent_at IS NOT NULL))`, tenant.String(), now.UTC())
	if res.Error != nil {
		return 0, wrap("clear the click ids", res.Error)
	}
	return res.RowsAffected, nil
}

// MeasuringStore is a store with measuring work and whether it is active:
// a suspended store's events are not sent, but what it keeps past its week
// is still swept.
type MeasuringStore struct {
	Tenant shared.TenantID
	Active bool
}

// WithMeasuringWork returns the stores, active or suspended, with a
// conversion to send or drop, or a click id or phone to clear by now (0038,
// as encomendo_platform: when and whether, never a value). A suspended
// store is listed too: nothing personal outlives its week (ADR 0043, phase
// 4).
func (p *PlatformStores) WithMeasuringWork(ctx context.Context, now time.Time) ([]MeasuringStore, error) {
	var rows []struct {
		TenantID string `gorm:"column:tenant_id"`
		Active   bool   `gorm:"column:active"`
	}
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT w.tenant_id, t.status = 'active' AS active FROM (
			SELECT tenant_id FROM ad_conversions WHERE sent_at IS NULL AND dropped_at IS NULL
			UNION SELECT tenant_id FROM order_ad_sources WHERE match_expires_at <= ?) w
		JOIN tenants t ON t.id = w.tenant_id
		ORDER BY w.tenant_id`, now.UTC()).Scan(&rows).Error
	if err != nil {
		return nil, wrap("list the stores with measuring work", err)
	}
	out := make([]MeasuringStore, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseTenantID(r.TenantID)
		if err != nil {
			return nil, fmt.Errorf("listed store %q is invalid: %s", r.TenantID, err.Error())
		}
		out = append(out, MeasuringStore{Tenant: id, Active: r.Active})
	}
	return out, nil
}
