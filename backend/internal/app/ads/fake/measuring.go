package fake

import (
	"context"
	"slices"
	"sync"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MeasuringReads is an appads.MeasuringReads in memory: it answers the store
// page scope only, as the store functions of 0038 do.
type MeasuringReads struct {
	mu       sync.Mutex
	measures map[shared.TenantID]bool
	ads      map[adKey]bool
	// Reads counts StoreMeasures calls, to see the cache work.
	Reads int
}

var _ appads.MeasuringReads = (*MeasuringReads)(nil)

// NewMeasuringReads returns a store that measures nothing and has no ads.
func NewMeasuringReads() *MeasuringReads {
	return &MeasuringReads{measures: map[shared.TenantID]bool{}, ads: map[adKey]bool{}}
}

// SetMeasures says whether tenant measures its ads.
func (m *MeasuringReads) SetMeasures(tenant shared.TenantID, on bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.measures[tenant] = on
}

// AddAd makes id one of tenant's ads.
func (m *MeasuringReads) AddAd(tenant shared.TenantID, id shared.ID) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ads[adKey{tenant, id}] = true
}

func storeTenant(ctx context.Context) (shared.TenantID, error) {
	sc := appshared.ScopeFrom(ctx)
	if !sc.Store || sc.TenantID.IsZero() {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, nil
}

// StoreMeasures implements appads.MeasuringReads.
func (m *MeasuringReads) StoreMeasures(ctx context.Context) (bool, error) {
	tenant, err := storeTenant(ctx)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Reads++
	return m.measures[tenant], nil
}

// StoreAdExists implements appads.MeasuringReads.
func (m *MeasuringReads) StoreAdExists(ctx context.Context, id shared.ID) (bool, error) {
	tenant, err := storeTenant(ctx)
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ads[adKey{tenant, id}], nil
}

// QueuedConversion is one row of the fake queue. The click id and phone
// stand for the order's source: ClearClickIDs clears them on every row of
// the order, as the real source is one row per order.
type QueuedConversion struct {
	appads.PendingConversion
	Tenant    shared.TenantID
	SentAt    time.Time
	DroppedAt time.Time
	// ClickExpires, Cancelled and Stopped stand for the order's source and
	// state: when its click id and phone go, whether the order is
	// cancelled, and whether "Parar a medição" was made.
	ClickExpires time.Time
	Cancelled    bool
	Stopped      bool
}

// ConversionQueue is an appads.ConversionQueue in memory, for a store's
// system scope inside a fake transaction.
type ConversionQueue struct {
	mu   sync.Mutex
	rows []*QueuedConversion
}

var _ appads.ConversionQueue = (*ConversionQueue)(nil)

// NewConversionQueue returns an empty queue.
func NewConversionQueue() *ConversionQueue { return &ConversionQueue{} }

// Add queues c for tenant.
func (q *ConversionQueue) Add(tenant shared.TenantID, c appads.PendingConversion) *QueuedConversion {
	q.mu.Lock()
	defer q.mu.Unlock()
	row := &QueuedConversion{PendingConversion: c, Tenant: tenant}
	q.rows = append(q.rows, row)
	return row
}

// Rows returns a copy of tenant's rows, for assertions.
func (q *ConversionQueue) Rows(tenant shared.TenantID) []QueuedConversion {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []QueuedConversion
	for _, r := range q.rows {
		if r.Tenant == tenant {
			out = append(out, *r)
		}
	}
	return out
}

func systemTenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if !sc.System || sc.Store || sc.TenantID.IsZero() {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, nil
}

func pending(r *QueuedConversion) bool { return r.SentAt.IsZero() && r.DroppedAt.IsZero() }

// Pending implements appads.ConversionQueue.
func (q *ConversionQueue) Pending(ctx context.Context, limit int) ([]appads.PendingConversion, error) {
	tenant, err := systemTenant(ctx)
	if err != nil {
		return nil, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []appads.PendingConversion
	for _, r := range q.rows {
		if r.Tenant == tenant && pending(r) && !r.Stopped {
			out = append(out, r.PendingConversion)
		}
	}
	// Oldest first, then the limit, as the real query orders before LIMIT.
	slices.SortStableFunc(out, func(a, b appads.PendingConversion) int { return a.At.Compare(b.At) })
	return out[:min(limit, len(out))], nil
}

func (q *ConversionQueue) mark(ctx context.Context, ids []shared.ID, at time.Time, sent bool) error {
	tenant, err := systemTenant(ctx)
	if err != nil {
		return err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, r := range q.rows {
		if r.Tenant != tenant || !pending(r) || !slices.Contains(ids, r.ID) {
			continue
		}
		if sent {
			r.SentAt = at
		} else {
			r.DroppedAt = at
		}
		r.UserAgent, r.IP = "", ""
	}
	return nil
}

// MarkSent implements appads.ConversionQueue.
func (q *ConversionQueue) MarkSent(ctx context.Context, ids []shared.ID, at time.Time) error {
	return q.mark(ctx, ids, at, true)
}

// Drop implements appads.ConversionQueue.
func (q *ConversionQueue) Drop(ctx context.Context, ids []shared.ID, at time.Time) error {
	return q.mark(ctx, ids, at, false)
}

// DropBefore implements appads.ConversionQueue.
func (q *ConversionQueue) DropBefore(ctx context.Context, before, at time.Time) (int64, error) {
	tenant, err := systemTenant(ctx)
	if err != nil {
		return 0, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	var n int64
	for _, r := range q.rows {
		if r.Tenant == tenant && pending(r) && r.At.Before(before) {
			r.DroppedAt, r.UserAgent, r.IP = at, "", ""
			n++
		}
	}
	return n, nil
}

// ClearClickIDs implements appads.ConversionQueue as the real adapter does:
// an order's click id and phone go at their expiry, once the order is
// cancelled, or once its Pagamento was sent. It counts orders.
func (q *ConversionQueue) ClearClickIDs(ctx context.Context, now time.Time) (int64, error) {
	tenant, err := systemTenant(ctx)
	if err != nil {
		return 0, err
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	paid := map[shared.OrderID]bool{}
	for _, r := range q.rows {
		if r.Tenant == tenant && r.Kind == order.ConversionPayment && !r.SentAt.IsZero() {
			paid[r.Order] = true
		}
	}
	clear := map[shared.OrderID]bool{}
	for _, r := range q.rows {
		if r.Tenant == tenant && (r.FBC != "" || r.Phone != "") && (!now.Before(r.ClickExpires) || r.Cancelled || paid[r.Order]) {
			clear[r.Order] = true
		}
	}
	for _, r := range q.rows {
		if r.Tenant == tenant && clear[r.Order] {
			r.FBC, r.Phone = "", ""
		}
	}
	return int64(len(clear)), nil
}
