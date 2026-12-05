package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DueStore is one active store the worker may check, as encomendo_platform
// reads it (0019): its id, time zone and last check. Nothing else of a
// store is readable to that role.
type DueStore struct {
	Tenant    shared.TenantID
	TimeZone  string
	CheckedOn shared.CivilDate // zero when the store was never checked
}

// PlatformStores lists the stores over a connection as encomendo_platform
// (cmd/worker's PLATFORM_DATABASE_URL), outside any TxManager: the role
// reads no tenant data, so it needs no RLS scope.
type PlatformStores struct{ db *DB }

// NewPlatformStores returns the store list over db, which must be the
// platform role's connection.
func NewPlatformStores(db *DB) *PlatformStores { return &PlatformStores{db: db} }

type dueStoreRow struct {
	ID        string     `gorm:"column:id"`
	TimeZone  string     `gorm:"column:time_zone"`
	CheckedOn *time.Time `gorm:"column:checked_on"`
}

// Active returns every active store, in id order. A suspended store is
// left out: it is refused on every request (ADR 0022), and so is its check.
func (p *PlatformStores) Active(ctx context.Context) ([]DueStore, error) {
	var rows []dueStoreRow
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT t.id, s.time_zone, d.checked_on
		FROM tenants t
		JOIN tenant_settings s ON s.tenant_id = t.id
		LEFT JOIN daily_checks d ON d.tenant_id = t.id
		WHERE t.status = 'active'
		ORDER BY t.id`).Scan(&rows).Error
	if err != nil {
		return nil, wrap("list the stores", err)
	}
	out := make([]DueStore, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseTenantID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored store id: %w", err)
		}
		s := DueStore{Tenant: id, TimeZone: r.TimeZone}
		if r.CheckedOn != nil {
			s.CheckedOn = shared.DateOf(*r.CheckedOn, nil)
		}
		out = append(out, s)
	}
	return out, nil
}

// WithPendingEvents returns the active and unpaid stores that have an
// outbox event due by now, in id order (ADR 0034). The platform role reads
// only the outbox's tenant and state columns (0023): never an event's name
// or payload. A suspended store's events wait until it is active again. An
// unpaid store's run (ADR 0049 C19): the effects of its suspension or
// cancel (pausing its ads, cancelling its campaigns, Reconcile) are events
// of its own, as are those already in flight; every other worker loop
// still skips it.
func (p *PlatformStores) WithPendingEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT o.tenant_id
		FROM outbox_events o
		JOIN tenants t ON t.id = o.tenant_id AND t.status IN ('active', 'unpaid')
		WHERE o.published_at IS NULL AND o.failed_at IS NULL
		  AND (o.next_attempt_at IS NULL OR o.next_attempt_at <= ?)
		ORDER BY o.tenant_id`, now).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with pending events", err)
	}
	out := make([]shared.TenantID, 0, len(ids))
	for _, s := range ids {
		id, err := shared.ParseTenantID(s)
		if err != nil {
			return nil, fmt.Errorf("stored store id: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

// WithDueChargeEvents returns the active and unpaid stores whose Asaas
// webhook inbox has an event neither processed nor given up on that is due
// by now, in id order (ADR 0039 section 5). The platform role reads only the
// inbox's tenant and state columns (0029): never an event's type or body. An
// unpaid store is kept (ADR 0049 C27): a client's Pix or card confirmed
// after the store stopped paying Encomendo is the client's money, and is
// still credited to the order. A suspended store's events wait.
func (p *PlatformStores) WithDueChargeEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error) {
	var ids []string
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT DISTINCT e.tenant_id
		FROM charge_events e
		JOIN tenants t ON t.id = e.tenant_id AND t.status IN ('active', 'unpaid')
		WHERE e.processed_at IS NULL AND e.failed_at IS NULL
		  AND (e.next_attempt_at IS NULL OR e.next_attempt_at <= ?)
		ORDER BY e.tenant_id`, now).Scan(&ids).Error
	if err != nil {
		return nil, wrap("list the stores with webhook events due", err)
	}
	return tenantIDs(ids)
}

// PaymentStore is an active or unpaid store with an Asaas account, as the
// platform role reads it: whether the account is approved, and nothing else
// of it.
type PaymentStore struct {
	Tenant   shared.TenantID
	Approved bool
}

// WithPaymentAccount returns the active and unpaid stores with an Asaas
// account, in id order: the daily refresh reads each one's state, and the
// read-back of lost webhooks and the expiry of Cobranças run for the
// approved ones (ADR 0039 sections 1 and 13). The platform role reads only
// an account's store and state (0029). An unpaid store is kept for its
// clients' payments still in flight (ADR 0049 C27): it takes no new one
// (0046), but a Pix code already shown may still be paid, a lost webhook
// must still be read back, and a refund or a chargeback still reaches the
// order.
func (p *PlatformStores) WithPaymentAccount(ctx context.Context) ([]PaymentStore, error) {
	var rows []struct {
		ID       string `gorm:"column:tenant_id"`
		Approved bool   `gorm:"column:approved"`
	}
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT a.tenant_id, a.state = 'approved' AS approved
		FROM payment_accounts a
		JOIN tenants t ON t.id = a.tenant_id AND t.status IN ('active', 'unpaid')
		ORDER BY a.tenant_id`).Scan(&rows).Error
	if err != nil {
		return nil, wrap("list the stores with a payment account", err)
	}
	out := make([]PaymentStore, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseTenantID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored store id: %w", err)
		}
		out = append(out, PaymentStore{Tenant: id, Approved: r.Approved})
	}
	return out, nil
}

// tenantIDs parses stored store ids.
func tenantIDs(ids []string) ([]shared.TenantID, error) {
	out := make([]shared.TenantID, 0, len(ids))
	for _, s := range ids {
		id, err := shared.ParseTenantID(s)
		if err != nil {
			return nil, fmt.Errorf("stored store id: %w", err)
		}
		out = append(out, id)
	}
	return out, nil
}

// CheckoutStore is a store with an order still awaiting its payment at
// checkout past its deadline (ADR 0046), as the platform role reads it.
// ByAsaas says the store is active or unpaid with an approved account, the
// stores the Asaas jobs list (WithPaymentAccount, ADR 0049 C27): they expire
// its orders, after cancelling their payments at Asaas; any other store's
// are expired by the stores' loop, since nothing can be paid there.
//
// Approved says the account is approved whatever the store's status: a
// suspended store's open payments are still cancelled at Asaas first.
type CheckoutStore struct {
	Tenant            shared.TenantID
	ByAsaas, Approved bool
}

// WithExpiredCheckouts returns, in id order, the stores, suspended ones
// included (a suspended store takes no payment, so its unpaid orders
// expire), with an open order awaiting its checkout payment whose deadline
// is not after now. It reads only the order's checkout columns
// (orders_checkout_awaiting_idx, 0040) and the account's state.
func (p *PlatformStores) WithExpiredCheckouts(ctx context.Context, now time.Time) ([]CheckoutStore, error) {
	var rows []struct {
		ID       string `gorm:"column:tenant_id"`
		ByAsaas  bool   `gorm:"column:by_asaas"`
		Approved bool   `gorm:"column:approved"`
	}
	err := p.db.gorm.WithContext(ctx).Raw(`SELECT o.tenant_id,
			bool_or(coalesce(a.state = 'approved' AND t.status IN ('active', 'unpaid'), false)) AS by_asaas,
			bool_or(coalesce(a.state = 'approved', false)) AS approved
		FROM orders o
		JOIN tenants t ON t.id = o.tenant_id
		LEFT JOIN payment_accounts a ON a.tenant_id = o.tenant_id
		WHERE o.checkout_state = 'awaiting' AND o.cancelled_at IS NULL AND o.checkout_expires_at <= ?
		GROUP BY o.tenant_id ORDER BY o.tenant_id`, now.UTC()).Scan(&rows).Error
	if err != nil {
		return nil, wrap("list the stores with unpaid checkouts", err)
	}
	out := make([]CheckoutStore, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseTenantID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored store id: %w", err)
		}
		out = append(out, CheckoutStore{Tenant: id, ByAsaas: r.ByAsaas, Approved: r.Approved})
	}
	return out, nil
}
