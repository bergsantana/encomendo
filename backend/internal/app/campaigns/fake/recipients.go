package fake

import (
	"context"
	"slices"
	"sync"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Recipient is one stored person of a campaign, as the fake keeps it.
type Recipient struct {
	ID        shared.ID
	Campaign  shared.ID
	Phone     string
	FirstName string
	State     campaigns.RecipientState
	Failure   campaigns.FailureKind
	ClaimedAt time.Time
	SentAt    time.Time
	MessageID string
	StoppedAt time.Time
	UpdatedAt time.Time
	ErasedAt  time.Time
	seq       int
}

// Recipients is appcampaigns.Recipients in memory: one row per number per
// campaign, Meta's message id unique per store, and moves only along
// campaigns.RecipientState.CanMoveTo.
type Recipients struct {
	mu        sync.Mutex
	rows      map[rowKey]Recipient
	seq       int
	ids       appshared.IDGenerator
	campaigns *Campaigns
}

var _ appcampaigns.Recipients = (*Recipients)(nil)

// NewRecipients returns an empty store; EraseEnded reads c's end times.
func NewRecipients(ids appshared.IDGenerator, c *Campaigns) *Recipients {
	return &Recipients{rows: map[rowKey]Recipient{}, ids: ids, campaigns: c}
}

// All returns the store's recipients of campaign, in their order, for tests.
func (r *Recipients) All(t shared.TenantID, campaign shared.ID) []Recipient {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Recipient
	for k, rec := range r.rows {
		if k.tenant == t && rec.Campaign == campaign {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b Recipient) int { return a.seq - b.seq })
	return out
}

// Add implements appcampaigns.Recipients.
func (r *Recipients) Add(ctx context.Context, campaign shared.ID, picks []campaigns.Pick) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range picks {
		for k, rec := range r.rows {
			if k.tenant == t && rec.Campaign == campaign && rec.Phone == p.Phone {
				return shared.ErrConflict
			}
		}
		id := r.ids.NewID()
		k := rowKey{t, id}
		sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
		r.seq++
		r.rows[k] = Recipient{
			ID: id, Campaign: campaign, Phone: p.Phone, FirstName: p.FirstName, State: campaigns.RecipientQueued, seq: r.seq,
		}
	}
	return nil
}

// Claim implements appcampaigns.Recipients.
func (r *Recipients) Claim(ctx context.Context, campaign shared.ID, limit int, now time.Time) ([]appcampaigns.Claim, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	var out []appcampaigns.Claim
	for _, rec := range r.All(t, campaign) {
		if len(out) >= limit {
			break
		}
		if rec.State != campaigns.RecipientQueued {
			continue
		}
		if err := r.move(ctx, t, rec.ID, campaigns.RecipientClaimed, func(x *Recipient) { x.ClaimedAt = now; x.UpdatedAt = now }); err != nil {
			return nil, err
		}
		out = append(out, appcampaigns.Claim{ID: rec.ID, Phone: rec.Phone, FirstName: rec.FirstName})
	}
	return out, nil
}

// move moves one recipient to to, applying set, when the move is allowed.
func (r *Recipients) move(ctx context.Context, t shared.TenantID, id shared.ID, to campaigns.RecipientState, set func(*Recipient)) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := rowKey{t, id}
	rec, ok := r.rows[k]
	if !ok {
		return shared.ErrNotFound
	}
	if !rec.State.CanMoveTo(to) {
		return campaigns.ErrInvalidTransition
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
	rec.State = to
	set(&rec)
	r.rows[k] = rec
	return nil
}

// Release implements appcampaigns.Recipients.
func (r *Recipients) Release(ctx context.Context, id shared.ID) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	return r.move(ctx, t, id, campaigns.RecipientQueued, func(x *Recipient) { x.ClaimedAt = time.Time{} })
}

// Sent implements appcampaigns.Recipients.
func (r *Recipients) Sent(ctx context.Context, id shared.ID, messageID string, now time.Time) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	rec, ok := r.rows[rowKey{t, id}]
	if !ok || rec.State != campaigns.RecipientClaimed {
		r.mu.Unlock()
		return campaigns.ErrInvalidTransition
	}
	for k, other := range r.rows {
		if k.tenant == t && k.id != id && other.MessageID == messageID && messageID != "" {
			r.mu.Unlock()
			return shared.ErrConflict
		}
	}
	r.mu.Unlock()
	return r.move(ctx, t, id, campaigns.RecipientSent, func(x *Recipient) {
		x.MessageID, x.SentAt, x.UpdatedAt = messageID, now, now
	})
}

// Fail implements appcampaigns.Recipients: a claimed recipient only.
func (r *Recipients) Fail(ctx context.Context, id shared.ID, kind campaigns.FailureKind, now time.Time) error {
	if !kind.Valid() {
		return campaigns.ErrInvalidTransition
	}
	return r.fromClaimed(ctx, id, campaigns.RecipientFailed, func(x *Recipient) { x.Failure, x.UpdatedAt = kind, now })
}

// Skip implements appcampaigns.Recipients.
func (r *Recipients) Skip(ctx context.Context, id shared.ID, now time.Time) error {
	return r.fromClaimed(ctx, id, campaigns.RecipientNotSent, func(x *Recipient) { x.UpdatedAt = now })
}

func (r *Recipients) fromClaimed(ctx context.Context, id shared.ID, to campaigns.RecipientState, set func(*Recipient)) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	rec, ok := r.rows[rowKey{t, id}]
	r.mu.Unlock()
	if !ok || rec.State != campaigns.RecipientClaimed {
		return campaigns.ErrInvalidTransition
	}
	return r.move(ctx, t, id, to, set)
}

// CancelQueued implements appcampaigns.Recipients.
func (r *Recipients) CancelQueued(ctx context.Context, campaign shared.ID, now time.Time) (int64, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, rec := range r.All(t, campaign) {
		if rec.State == campaigns.RecipientQueued {
			if err := r.move(ctx, t, rec.ID, campaigns.RecipientNotSent, func(x *Recipient) { x.UpdatedAt = now }); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

// FailStale implements appcampaigns.Recipients.
func (r *Recipients) FailStale(ctx context.Context, before, now time.Time) (int64, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, rec := range r.allOf(t) {
		if rec.State == campaigns.RecipientClaimed && rec.ClaimedAt.Before(before) {
			err := r.move(ctx, t, rec.ID, campaigns.RecipientFailed, func(x *Recipient) {
				x.Failure, x.UpdatedAt = campaigns.FailureOther, now
			})
			if err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

func (r *Recipients) allOf(t shared.TenantID) []Recipient {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Recipient
	for k, rec := range r.rows {
		if k.tenant == t {
			out = append(out, rec)
		}
	}
	slices.SortFunc(out, func(a, b Recipient) int { return a.seq - b.seq })
	return out
}

// Waiting implements appcampaigns.Recipients.
func (r *Recipients) Waiting(ctx context.Context, campaign shared.ID) (int, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, rec := range r.All(t, campaign) {
		if rec.State == campaigns.RecipientQueued || rec.State == campaigns.RecipientClaimed {
			n++
		}
	}
	return n, nil
}

// SentSince implements appcampaigns.Recipients.
func (r *Recipients) SentSince(ctx context.Context, since time.Time) (int, time.Time, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, time.Time{}, err
	}
	var (
		n      int
		oldest time.Time
	)
	for _, rec := range r.allOf(t) {
		if rec.SentAt.IsZero() || rec.SentAt.Before(since) {
			continue
		}
		n++
		if oldest.IsZero() || rec.SentAt.Before(oldest) {
			oldest = rec.SentAt
		}
	}
	return n, oldest, nil
}

// LastSent implements appcampaigns.Recipients.
func (r *Recipients) LastSent(ctx context.Context, campaign shared.ID) (time.Time, error) {
	t, err := tenant(ctx)
	if err != nil {
		return time.Time{}, err
	}
	var last time.Time
	for _, rec := range r.All(t, campaign) {
		if rec.SentAt.After(last) {
			last = rec.SentAt
		}
	}
	return last, nil
}

// ApplyStatus implements appcampaigns.Recipients.
func (r *Recipients) ApplyStatus(ctx context.Context, u appcampaigns.StatusUpdate) (string, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return "", false, err
	}
	if u.MessageID == "" {
		return "", false, nil
	}
	for _, rec := range r.allOf(t) {
		if rec.MessageID != u.MessageID {
			continue
		}
		if !rec.State.CanMoveTo(u.To) || rec.State == campaigns.RecipientQueued || rec.State == campaigns.RecipientClaimed {
			return "", false, nil
		}
		failure := u.Failure
		if u.To == campaigns.RecipientFailed && !failure.Valid() {
			failure = campaigns.FailureOther
		}
		err := r.move(ctx, t, rec.ID, u.To, func(x *Recipient) {
			x.UpdatedAt = u.At
			if u.To == campaigns.RecipientFailed {
				x.Failure = failure
			}
		})
		return rec.Phone, err == nil, err
	}
	return "", false, nil
}

// MarkStops implements appcampaigns.Recipients.
func (r *Recipients) MarkStops(ctx context.Context, phones []string, at time.Time) (int64, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for k, rec := range r.rows {
		if k.tenant != t || !hasPhone(phones, rec.Phone) || rec.SentAt.IsZero() || !rec.StoppedAt.IsZero() ||
			rec.SentAt.After(at) || rec.SentAt.Before(at.Add(-campaigns.StopWindow)) {
			continue
		}
		sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
		rec.StoppedAt = at
		r.rows[k] = rec
		n++
	}
	return n, nil
}

// Tallies implements appcampaigns.Recipients.
func (r *Recipients) Tallies(ctx context.Context, ids []shared.ID) (map[shared.ID]appcampaigns.Tally, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, err
	}
	out := map[shared.ID]appcampaigns.Tally{}
	for _, id := range ids {
		tally := appcampaigns.Tally{Failures: map[campaigns.FailureKind]int{}}
		for _, rec := range r.All(t, id) {
			countState(&tally, rec)
		}
		out[id] = tally
	}
	return out, nil
}

func countState(tally *appcampaigns.Tally, rec Recipient) {
	switch rec.State {
	case campaigns.RecipientQueued:
		tally.Queued++
	case campaigns.RecipientClaimed:
		tally.Claimed++
	case campaigns.RecipientSent:
		tally.Sent++
	case campaigns.RecipientDelivered:
		tally.Delivered++
	case campaigns.RecipientRead:
		tally.Read++
	case campaigns.RecipientFailed:
		tally.Failed++
		tally.Failures[rec.Failure]++
	case campaigns.RecipientNotSent:
		tally.NotSent++
	}
	if !rec.StoppedAt.IsZero() {
		tally.Stops++
	}
	if rec.UpdatedAt.After(tally.UpdatedAt) {
		tally.UpdatedAt = rec.UpdatedAt
	}
}

// EraseEnded implements appcampaigns.Recipients.
func (r *Recipients) EraseEnded(ctx context.Context, before, now time.Time) (int64, error) {
	t, err := tenant(ctx)
	if err != nil {
		return 0, err
	}
	ended := r.campaigns.finishedBefore(t, before)
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for k, rec := range r.rows {
		if k.tenant != t || !ended[rec.Campaign] || !rec.ErasedAt.IsZero() {
			continue
		}
		sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, k)
		rec.Phone, rec.FirstName, rec.MessageID, rec.ErasedAt = "", "", "", now
		r.rows[k] = rec
		n++
	}
	return n, nil
}

// recentPhones returns the store's numbers Meta accepted a message to at or
// after since.
func (r *Recipients) recentPhones(t shared.TenantID, since time.Time) map[string]bool {
	out := map[string]bool{}
	for _, rec := range r.allOf(t) {
		if rec.Phone == "" || rec.SentAt.IsZero() || rec.SentAt.Before(since) {
			continue
		}
		switch rec.State {
		case campaigns.RecipientSent, campaigns.RecipientDelivered, campaigns.RecipientRead:
			out[rec.Phone] = true
		}
	}
	return out
}
