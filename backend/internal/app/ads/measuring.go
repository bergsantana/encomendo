package ads

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The measuring limits (ADR 0043, phase 4).
const (
	// MeasuresTTL is how long the store page's "measures?" answer is
	// cached, like the page itself; every connection change drops it.
	MeasuresTTL = 5 * time.Minute
	// MaxConversionBatch is Meta's limit of events in one request.
	MaxConversionBatch = 1000
)

// MeasuringReads answers the store page in its own scope through the store
// functions of 0038: whether the store measures its Meta ads (the connection
// has its dataset and is connected or needs_reconnect) and whether an id is
// one of the store's ads, in any status. Neither returns anything of the
// connection or the ad.
type MeasuringReads interface {
	StoreMeasures(ctx context.Context) (bool, error)
	StoreAdExists(ctx context.Context, id shared.ID) (bool, error)
}

// PendingConversion is a queued conversion with the contact Meta matches it
// by: the e-mail the client typed (may be empty) and the order's WhatsApp
// number, raw, and the order's click id while kept. The adapter hashes them.
type PendingConversion struct {
	order.Conversion
	Email string
	Phone string
	FBC   string
}

// ConversionQueue keeps the store's queued conversions (ad_conversions) and
// the orders' click ids (order_ad_sources) in a store's system scope, inside
// a transaction. Marking a conversion sent or dropped also erases its user
// agent and IP.
type ConversionQueue interface {
	// Pending returns up to limit conversions neither sent nor dropped,
	// oldest first, each with its order's contact and click id.
	Pending(ctx context.Context, limit int) ([]PendingConversion, error)
	// MarkSent marks the conversions sent at at.
	MarkSent(ctx context.Context, ids []shared.ID, at time.Time) error
	// Drop marks the conversions dropped at at.
	Drop(ctx context.Context, ids []shared.ID, at time.Time) error
	// DropBefore drops, at at, every pending conversion whose event time is
	// before before, and returns how many.
	DropBefore(ctx context.Context, before, at time.Time) (int64, error)
	// ClearClickIDs erases, at now, the click id of every order past its
	// expiry, cancelled, or whose "Pagamento" was sent, and returns how many.
	ClearClickIDs(ctx context.Context, now time.Time) (int64, error)
}

// Measuring answers the store page whether the store measures its Meta ads
// and whether an utm_campaign names one of its ads, and sweeps what the
// measuring keeps past its time. It needs no Meta port, so it is built
// whatever META_ENABLED says: the sweep must run either way.
type Measuring struct {
	reads MeasuringReads
	queue ConversionQueue
	cache appshared.Cache
	tx    appshared.TxManager
	clock appshared.Clock
}

// NewMeasuring returns the measuring use cases; every dependency is
// required.
func NewMeasuring(reads MeasuringReads, queue ConversionQueue, cache appshared.Cache, tx appshared.TxManager, clock appshared.Clock) (*Measuring, error) {
	if reads == nil || queue == nil || cache == nil || tx == nil || clock == nil {
		return nil, errors.New("ads measuring: every dependency is required")
	}
	return &Measuring{reads: reads, queue: queue, cache: cache, tx: tx, clock: clock}, nil
}

// measuresKey is the cached answer's key, under the store page's own
// cached page (t:{tenant}:portal:page), so dropping the page drops it too.
func measuresKey(tenant shared.TenantID) (appshared.Key, error) {
	return appshared.TenantKey(tenant, "portal", "page", "measures-ads")
}

// pageKey is the prefix of the store page's cached page and of measuresKey:
// a connection change drops both, because StorePage.measuresAds follows the
// connection (docs/api/openapi.yaml, getStorePage).
func pageKey(tenant shared.TenantID) (appshared.Key, error) {
	return appshared.TenantKey(tenant, "portal", "page")
}

// Measures reports, in a store page scope, whether the store measures its
// Meta ads, cached for MeasuresTTL. A cache that fails falls back to
// Postgres.
func (m *Measuring) Measures(ctx context.Context) (bool, error) {
	caller, err := authz.RequireStore(ctx)
	if err != nil {
		return false, err
	}
	key, err := measuresKey(caller.Tenant)
	if err != nil {
		return false, err
	}
	var cached bool
	if hit, err := m.cache.Get(ctx, key, &cached); err == nil && hit {
		return cached, nil
	}
	measures, err := m.MeasuresNow(ctx)
	if err != nil {
		return false, err
	}
	_ = m.cache.Set(ctx, key, measures, MeasuresTTL) // a cache that fails only costs a read
	return measures, nil
}

// MeasuresNow is Measures read from Postgres, never the cache: placing an
// order decides on what is true now.
func (m *Measuring) MeasuresNow(ctx context.Context) (bool, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return false, err
	}
	var measures bool
	err := m.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		measures, err = m.reads.StoreMeasures(ctx)
		return err
	})
	if err != nil {
		return false, fmt.Errorf("read whether the store measures its ads: %w", err)
	}
	return measures, nil
}

// StoreAd reports, in a store page scope and the caller's transaction,
// whether id is one of the store's ads, in any status.
func (m *Measuring) StoreAd(ctx context.Context, id shared.ID) (bool, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return false, err
	}
	known, err := m.reads.StoreAdExists(ctx, id)
	if err != nil {
		return false, fmt.Errorf("look the store's ad up: %w", err)
	}
	return known, nil
}

// SweepResult is what one Sweep did.
type SweepResult struct {
	// Dropped are conversions past Meta's 7 days; Cleared click ids erased.
	Dropped, Cleared int64
}

// Sweep runs in a store's system scope, whatever META_ENABLED says: it drops
// the conversions Meta would refuse (more than 7 days old), which erases
// their user agent and IP, and erases the click ids past their time (ADR
// 0043, phase 4).
func (m *Measuring) Sweep(ctx context.Context) (SweepResult, error) {
	if _, err := authz.RequireSystem(ctx); err != nil {
		return SweepResult{}, err
	}
	var out SweepResult
	err := m.tx.WithinTx(ctx, func(ctx context.Context) error {
		now := m.clock.Now()
		var err error
		if out.Dropped, err = m.queue.DropBefore(ctx, now.Add(-order.MeasurementWindow), now); err != nil {
			return err
		}
		out.Cleared, err = m.queue.ClearClickIDs(ctx, now)
		return err
	})
	if err != nil {
		return SweepResult{}, fmt.Errorf("sweep the measuring: %w", err)
	}
	return out, nil
}

// Purge implements the worker's daily purge: Sweep, counted as one number.
func (m *Measuring) Purge(ctx context.Context) (int64, error) {
	r, err := m.Sweep(ctx)
	return r.Dropped + r.Cleared, err
}
