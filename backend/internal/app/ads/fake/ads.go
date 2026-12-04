package fake

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type adKey struct {
	tenant shared.TenantID
	id     shared.ID
}

type dayKey struct {
	ad  adKey
	day shared.CivilDate
}

// Ads is an appads.Ads in memory, with the scope rules of Connections: a
// fake transaction, the scope's store, no store page, client or empty
// scope, versions raised, and a failed transaction undone.
type Ads struct {
	conns   *Connections
	mu      sync.Mutex
	rows    map[adKey]ads.Record
	days    map[dayKey]ads.Results
	targets map[adKey]bool
	orders  map[adKey][]OrderOfAd
}

// OrderOfAd is one order counted for an ad, as order_ad_sources joined to
// orders gives it.
type OrderOfAd struct {
	PlacedAt  time.Time
	Total     shared.Money
	Cancelled bool
}

var _ appads.Ads = (*Ads)(nil)

// NewAds returns an empty repository; conns lends it its scope check.
func NewAds() *Ads {
	return &Ads{conns: NewConnections(), rows: map[adKey]ads.Record{}, days: map[dayKey]ads.Results{}, targets: map[adKey]bool{}, orders: map[adKey][]OrderOfAd{}}
}

// AllowTarget makes id an item or kit of the store, for Insert's check that
// the target is the store's, as ads_target_of_store does.
func (r *Ads) AllowTarget(tenant shared.TenantID, id shared.ID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.targets[adKey{tenant, id}] = true
}

// Record returns the stored row, for assertions.
func (r *Ads) Record(tenant shared.TenantID, id shared.ID) (ads.Record, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[adKey{tenant, id}]
	return rec, ok
}

// Len returns how many ads the store has.
func (r *Ads) Len(tenant shared.TenantID) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := 0
	for k := range r.rows {
		if k.tenant == tenant {
			n++
		}
	}
	return n
}

// ByID implements appads.Ads.
func (r *Ads) ByID(ctx context.Context, id shared.ID) (*ads.Ad, error) {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[adKey{tenant, id}]
	if !ok {
		return nil, appads.ErrAdNotFound
	}
	return ads.Restore(rec)
}

// List implements appads.Ads: newest first; the cursor is the offset.
func (r *Ads) List(ctx context.Context, f appads.ListFilter, page shared.PageRequest) (shared.Page[*ads.Ad], error) {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return shared.Page[*ads.Ad]{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var recs []ads.Record
	for k, rec := range r.rows {
		if k.tenant == tenant && (f.Status == "" || rec.Status == f.Status) {
			recs = append(recs, rec)
		}
	}
	slices.SortFunc(recs, func(a, b ads.Record) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return slices.Compare(b.Spec.ID[:], a.Spec.ID[:])
	})
	from := 0
	if page.Cursor() != "" {
		if from, err = strconv.Atoi(page.Cursor()); err != nil || from < 0 || from > len(recs) {
			return shared.Page[*ads.Ad]{}, shared.NewValidationError(shared.FieldError{Field: "cursor", Message: "Cursor inválido."})
		}
	}
	to := min(from+page.Limit(), len(recs))
	out := shared.Page[*ads.Ad]{Items: []*ads.Ad{}}
	for _, rec := range recs[from:to] {
		a, err := ads.Restore(rec)
		if err != nil {
			return shared.Page[*ads.Ad]{}, err
		}
		out.Items = append(out.Items, a)
	}
	if to < len(recs) {
		out.NextCursor = strconv.Itoa(to)
	}
	return out, nil
}

// Insert implements appads.Ads.
func (r *Ads) Insert(ctx context.Context, a *ads.Ad) error {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return err
	}
	if a.TenantID() != tenant || a.Version() != 0 {
		return fmt.Errorf("fake ads: insert of another store's or a stored ad: %w", shared.ErrForbidden)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if t := a.Target(); (t.Kind == ads.TargetItem || t.Kind == ads.TargetKit) && !r.targets[adKey{tenant, t.ID}] {
		return appads.ErrTargetGone
	}
	k := adKey{tenant, a.ID()}
	if _, ok := r.rows[k]; ok {
		return shared.ErrConflict
	}
	rec := a.Record()
	rec.Version = 1
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	r.rows[k] = rec
	return nil
}

// Update implements appads.Ads.
func (r *Ads) Update(ctx context.Context, a *ads.Ad) error {
	return r.write(ctx, a, func(k adKey, rec ads.Record) { rec.Version++; r.rows[k] = rec })
}

// Delete implements appads.Ads: only a draft.
func (r *Ads) Delete(ctx context.Context, a *ads.Ad) error {
	return r.write(ctx, a, func(k adKey, _ ads.Record) { delete(r.rows, k) }, ads.StatusDraft)
}

func (r *Ads) write(ctx context.Context, a *ads.Ad, apply func(adKey, ads.Record), only ...ads.Status) error {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := adKey{tenant, a.ID()}
	cur, ok := r.rows[k]
	if !ok || cur.Version != a.Version() || (len(only) > 0 && !slices.Contains(only, cur.Status)) {
		return shared.ErrVersionConflict
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	apply(k, a.Record())
	return nil
}

// ToPoll implements appads.Ads.
func (r *Ads) ToPoll(ctx context.Context, now time.Time) ([]*ads.Ad, error) {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*ads.Ad
	for k, rec := range r.rows {
		if k.tenant != tenant || !due(rec, now) {
			continue
		}
		a, err := ads.Restore(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b *ads.Ad) int { return a.CreatedAt().Compare(b.CreatedAt()) })
	return out, nil
}

func due(rec ads.Record, now time.Time) bool {
	switch rec.Status {
	case ads.StatusInReview, ads.StatusActive, ads.StatusPaused:
		return true
	case ads.StatusEnded:
		return now.Sub(rec.EndedAt) < appads.PollEndedFor &&
			(rec.FetchedAt.IsZero() || now.Sub(rec.FetchedAt) >= appads.PollEndedEvery)
	}
	return false
}

// Days implements appads.Ads.
func (r *Ads) Days(ctx context.Context, id shared.ID, from, to shared.CivilDate) ([]ads.Results, error) {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []ads.Results{}
	for d := from; !d.After(to); d = d.AddDays(1) {
		if res, ok := r.days[dayKey{adKey{tenant, id}, d}]; ok {
			out = append(out, res)
		}
	}
	return out, nil
}

// SpendOn implements appads.Ads.
func (r *Ads) SpendOn(ctx context.Context, ids []shared.ID, day shared.CivilDate) (map[shared.ID]shared.Money, error) {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[shared.ID]shared.Money{}
	for _, id := range ids {
		if res, ok := r.days[dayKey{adKey{tenant, id}, day}]; ok {
			out[id] = res.Spend
		}
	}
	return out, nil
}

// SaveDays implements appads.Ads.
func (r *Ads) SaveDays(ctx context.Context, id shared.ID, days []ads.Results, _ time.Time) error {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.rows[adKey{tenant, id}]; !ok {
		return errors.New("fake ads: days of an ad the store does not have")
	}
	for _, d := range days {
		r.days[dayKey{adKey{tenant, id}, d.Day}] = d
	}
	return nil
}

// AddOrder counts o for the ad id of tenant, as an order with that source.
func (r *Ads) AddOrder(tenant shared.TenantID, id shared.ID, o OrderOfAd) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := adKey{tenant, id}
	r.orders[k] = append(r.orders[k], o)
}

// Orders implements appads.Ads.
func (r *Ads) Orders(ctx context.Context, ids []shared.ID, w appads.Window) (map[shared.ID]appads.OrderTotals, error) {
	tenant, err := r.conns.tenant(ctx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[shared.ID]appads.OrderTotals{}
	for _, id := range ids {
		for _, o := range r.orders[adKey{tenant, id}] {
			if o.Cancelled || (!w.From.IsZero() && (o.PlacedAt.Before(w.From) || !o.PlacedAt.Before(w.To))) {
				continue
			}
			t := out[id]
			if t.Value.Currency() == "" {
				t.Value = ads.ZeroTotals().Spend
			}
			if t.Value, err = t.Value.Add(o.Total); err != nil {
				return nil, err
			}
			t.Count++
			out[id] = t
		}
	}
	return out, nil
}
