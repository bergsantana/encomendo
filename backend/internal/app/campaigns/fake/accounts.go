package fake

import (
	"context"
	"errors"
	"sync"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Accounts is appcampaigns.Accounts in memory, with the store page's
// appcampaigns.Asking on the same rows. The WhatsApp account and number are
// unique across stores, as in whatsapp_accounts. Inbox, when set, learns
// which store each account belongs to, as meta_whatsapp_event reads it.
type Accounts struct {
	mu   sync.Mutex
	rows map[shared.TenantID]campaigns.AccountRecord
}

var (
	_ appcampaigns.Accounts = (*Accounts)(nil)
	_ appcampaigns.Asking   = (*Accounts)(nil)
)

// NewAccounts returns an empty store of accounts.
func NewAccounts() *Accounts { return &Accounts{rows: map[shared.TenantID]campaigns.AccountRecord{}} }

// Get implements appcampaigns.Accounts.
func (r *Accounts) Get(ctx context.Context) (*campaigns.Account, bool, error) {
	t, err := tenant(ctx)
	if err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	rec, ok := r.rows[t]
	r.mu.Unlock()
	if !ok {
		return nil, false, nil
	}
	a, err := campaigns.RestoreAccount(rec)
	return a, err == nil, err
}

// Save implements appcampaigns.Accounts.
func (r *Accounts) Save(ctx context.Context, a *campaigns.Account) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	if a.TenantID() != t {
		return ErrWrongScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	stored, had := r.rows[t]
	if (a.Version() == 0) == had || (had && stored.Version != a.Version()) {
		return shared.ErrVersionConflict
	}
	rec := a.Record()
	for other, o := range r.rows {
		if other != t && (o.WABAID == rec.WABAID || o.PhoneNumberID == rec.PhoneNumberID) {
			return appcampaigns.ErrNumberTaken
		}
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, t)
	rec.Version = a.Version() + 1
	r.rows[t] = rec
	return nil
}

// Delete implements appcampaigns.Accounts.
func (r *Accounts) Delete(ctx context.Context) error {
	t, err := tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, t)
	delete(r.rows, t)
	return nil
}

// StoreAsks implements appcampaigns.Asking, in a store page scope only.
func (r *Accounts) StoreAsks(ctx context.Context) (bool, error) {
	t, err := storeTenant(ctx)
	if err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.rows[t]
	return ok, nil
}

// StoreOf returns the store whose account is wabaID, for the inbox fake.
func (r *Accounts) StoreOf(wabaID string) (shared.TenantID, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for t, rec := range r.rows {
		if rec.WABAID == wabaID {
			return t, true
		}
	}
	return shared.TenantID{}, false
}

// SignupStates is appcampaigns.SignupStates in memory: Take serves once.
// Fail makes every call fail, as Redis down does (fail closed).
type SignupStates struct {
	mu     sync.Mutex
	states map[shared.SecretHash]appcampaigns.SignupState
	Fail   bool
}

var _ appcampaigns.SignupStates = (*SignupStates)(nil)

// NewSignupStates returns an empty store.
func NewSignupStates() *SignupStates {
	return &SignupStates{states: map[shared.SecretHash]appcampaigns.SignupState{}}
}

// errRedisDown is the fake's Redis failing.
var errRedisDown = errors.Join(errors.New("fake signup states: down"), shared.ErrUnavailable)

// Put implements appcampaigns.SignupStates. The ttl is not enforced: the
// use case checks IssuedAt itself.
func (s *SignupStates) Put(_ context.Context, hash shared.SecretHash, st appcampaigns.SignupState, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Fail {
		return errRedisDown
	}
	if ttl <= 0 || st.Tenant.IsZero() || st.User.IsZero() {
		return errors.New("fake signup states: a state needs a ttl, a store and a user")
	}
	s.states[hash] = st
	return nil
}

// Take implements appcampaigns.SignupStates.
func (s *SignupStates) Take(_ context.Context, hash shared.SecretHash) (appcampaigns.SignupState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Fail {
		return appcampaigns.SignupState{}, false, errRedisDown
	}
	st, ok := s.states[hash]
	delete(s.states, hash)
	return st, ok, nil
}
