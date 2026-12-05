package fake

import (
	"context"
	"errors"
	"sync"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Measurements is an in-memory apporder.Measurements with 0038's rules: a
// fake transaction, the scope's store, and a store page scope that may only
// add a store page source with no stop and queue a Purchase, and reads
// nothing. Ad names come from NameAd.
type Measurements struct {
	mu      sync.Mutex
	sources map[orderKey]order.AdSource
	queue   map[orderKey][]QueuedConversion
	names   map[shared.ID]string
}

// QueuedConversion is a queued conversion and whether it was dropped.
type QueuedConversion struct {
	order.Conversion
	Dropped bool
}

var _ apporder.Measurements = (*Measurements)(nil)

// NewMeasurements returns an empty store.
func NewMeasurements() *Measurements {
	return &Measurements{
		sources: map[orderKey]order.AdSource{}, queue: map[orderKey][]QueuedConversion{}, names: map[shared.ID]string{},
	}
}

// NameAd gives the ad id its name, as the ads table holds it.
func (m *Measurements) NameAd(id shared.ID, name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.names[id] = name
}

// SourceOf returns the stored source of tenant's order, for assertions.
func (m *Measurements) SourceOf(tenant shared.TenantID, id shared.OrderID) (order.AdSource, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sources[orderKey{tenant, id}]
	return s, ok
}

// Queued returns the conversions of tenant's order, for assertions.
func (m *Measurements) Queued(tenant shared.TenantID, id shared.OrderID) []QueuedConversion {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]QueuedConversion(nil), m.queue[orderKey{tenant, id}]...)
}

var errMeasureFence = errors.New("fake: a store page scope may only add its new order's measuring")

func scopeTenant(ctx context.Context) (shared.TenantID, bool, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, false, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if sc.TenantID.IsZero() || (!sc.Store && sc.UserID.IsZero() && !sc.System) {
		return shared.TenantID{}, false, errors.New("fake: new row violates row-level security policy")
	}
	return sc.TenantID, sc.Store, nil
}

// AddSource implements apporder.Measurements.
func (m *Measurements) AddSource(ctx context.Context, s order.AdSource) error {
	tenant, store, err := scopeTenant(ctx)
	if err != nil {
		return err
	}
	if store && (s.Via != order.AdViaStorePage || !s.StoppedAt.IsZero()) {
		return errMeasureFence
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	k := orderKey{tenant, s.Order}
	if _, dup := m.sources[k]; dup {
		return shared.ErrConflict
	}
	m.sources[k] = s
	return nil
}

// Enqueue implements apporder.Measurements.
func (m *Measurements) Enqueue(ctx context.Context, c order.Conversion) (bool, error) {
	tenant, store, err := scopeTenant(ctx)
	if err != nil {
		return false, err
	}
	if store && c.Kind != order.ConversionPurchase {
		return false, errMeasureFence
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	k := orderKey{tenant, c.Order}
	if _, ok := m.sources[k]; !ok {
		return false, errors.New("fake: the conversion's order has no source (foreign key)")
	}
	for _, q := range m.queue[k] {
		if q.Kind == c.Kind && store {
			return false, shared.ErrConflict // no ON CONFLICT in a store page scope: the unique key refuses it
		}
		if q.Kind == c.Kind {
			return false, nil
		}
	}
	m.queue[k] = append(m.queue[k], QueuedConversion{Conversion: c})
	return true, nil
}

// Source implements apporder.Measurements.
func (m *Measurements) Source(ctx context.Context, id shared.OrderID) (apporder.SourceRecord, bool, error) {
	tenant, store, err := scopeTenant(ctx)
	if err != nil {
		return apporder.SourceRecord{}, false, err
	}
	if store {
		return apporder.SourceRecord{}, false, errMeasureFence
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sources[orderKey{tenant, id}]
	if !ok {
		return apporder.SourceRecord{}, false, nil
	}
	return apporder.SourceRecord{AdSource: s, AdName: m.names[s.Ad]}, true, nil
}

// Stop implements apporder.Measurements.
func (m *Measurements) Stop(ctx context.Context, s order.AdSource) error {
	tenant, store, err := scopeTenant(ctx)
	if err != nil {
		return err
	}
	if store {
		return errMeasureFence
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	k := orderKey{tenant, s.Order}
	stored, ok := m.sources[k]
	if !ok || !stored.StoppedAt.IsZero() {
		// The real Stop matches only a source not stopped yet.
		return shared.ErrVersionConflict
	}
	m.sources[k] = s
	q := m.queue[k]
	for i := range q {
		if !q[i].Dropped {
			q[i].Dropped, q[i].UserAgent, q[i].IP = true, "", ""
		}
	}
	return nil
}

// Drop implements apporder.Measurements: the order's queued conversions are
// dropped, their user agent and IP erased; the source stays.
func (m *Measurements) Drop(ctx context.Context, id shared.OrderID, _ time.Time) error {
	tenant, store, err := scopeTenant(ctx)
	if err != nil {
		return err
	}
	if store {
		return errMeasureFence
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	q := m.queue[orderKey{tenant, id}]
	for i := range q {
		if !q[i].Dropped {
			q[i].Dropped, q[i].UserAgent, q[i].IP = true, "", ""
		}
	}
	return nil
}

// Measuring is an apporder.AdMeasuring with levers.
type Measuring struct {
	mu       sync.Mutex
	measures bool
	ads      map[shared.ID]bool
}

var _ apporder.AdMeasuring = (*Measuring)(nil)

// NewMeasuring returns a store that measures (on) with the ads given.
func NewMeasuring(on bool, ads ...shared.ID) *Measuring {
	m := &Measuring{measures: on, ads: map[shared.ID]bool{}}
	for _, id := range ads {
		m.ads[id] = true
	}
	return m
}

// MeasuresNow implements apporder.AdMeasuring.
func (m *Measuring) MeasuresNow(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.measures, nil
}

// StoreAd implements apporder.AdMeasuring.
func (m *Measuring) StoreAd(_ context.Context, id shared.ID) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ads[id], nil
}
