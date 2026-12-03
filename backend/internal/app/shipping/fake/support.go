package fake

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Vault is an appshipping.Vault that "encrypts" by tagging the text with its
// key id and its bind, so Open fails for the wrong bind, as secretbox does,
// and the plaintext never appears in what is stored. It seals under KeyID
// (default "fake-1") and opens a ciphertext sealed under any "fake-" key, so
// a test can rotate by sealing with a new Vault value.
type Vault struct{ KeyID string }

var _ appshipping.Vault = Vault{}

func (v Vault) current() string {
	if v.KeyID == "" {
		return "fake-1"
	}
	return v.KeyID
}

// Seal implements appshipping.Vault.
func (v Vault) Seal(plain, bind []byte) ([]byte, string, error) {
	out := append([]byte("vault1|"), bind...)
	out = append(out, '|')
	for _, b := range plain {
		out = append(out, b^0x5a)
	}
	return out, v.current(), nil
}

// Open implements appshipping.Vault.
func (v Vault) Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error) {
	prefix := append([]byte("vault1|"), bind...)
	prefix = append(prefix, '|')
	if !strings.HasPrefix(keyID, "fake-") || !bytes.HasPrefix(ciphertext, prefix) {
		return nil, errors.New("fake vault: ciphertext cannot be opened")
	}
	body := ciphertext[len(prefix):]
	plain := make([]byte, len(body))
	for i, b := range body {
		plain[i] = b ^ 0x5a
	}
	return plain, nil
}

// OAuthStates is an appshipping.OAuthStates in memory. Entries expire on the
// clock, Take removes the entry it returns, and Down makes every call fail
// closed, as the Redis adapter does.
type OAuthStates struct {
	mu      sync.Mutex
	clock   appshared.Clock
	entries map[shared.SecretHash]oauthEntry
	down    error
}

type oauthEntry struct {
	state   appshipping.OAuthState
	expires time.Time
}

var _ appshipping.OAuthStates = (*OAuthStates)(nil)

// NewOAuthStates returns an empty store whose TTLs run on clock.
func NewOAuthStates(clock appshared.Clock) *OAuthStates {
	return &OAuthStates{clock: clock, entries: map[shared.SecretHash]oauthEntry{}}
}

// Down makes every later call return err; nil heals it.
func (o *OAuthStates) Down(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.down = err
}

// Put implements appshipping.OAuthStates.
func (o *OAuthStates) Put(_ context.Context, hash shared.SecretHash, s appshipping.OAuthState, ttl time.Duration) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down != nil {
		return o.down
	}
	o.entries[hash] = oauthEntry{state: s, expires: o.clock.Now().Add(ttl)}
	return nil
}

// Take implements appshipping.OAuthStates.
func (o *OAuthStates) Take(_ context.Context, hash shared.SecretHash) (appshipping.OAuthState, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down != nil {
		return appshipping.OAuthState{}, false, o.down
	}
	e, ok := o.entries[hash]
	delete(o.entries, hash)
	if !ok || !o.clock.Now().Before(e.expires) {
		return appshipping.OAuthState{}, false, nil
	}
	return e.state, true, nil
}

// Len returns how many states are held, expired ones included.
func (o *OAuthStates) Len() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.entries)
}

// Budget is an appshipping.ProviderBudget that allows Limit calls per store
// and then refuses, until Reset.
type Budget struct {
	mu    sync.Mutex
	limit int
	used  map[shared.TenantID]int
}

var _ appshipping.ProviderBudget = (*Budget)(nil)

// NewBudget returns a budget of limit calls per store.
func NewBudget(limit int) *Budget {
	return &Budget{limit: limit, used: map[shared.TenantID]int{}}
}

// Allow implements appshipping.ProviderBudget.
func (b *Budget) Allow(_ context.Context, tenant shared.TenantID) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used[tenant] >= b.limit {
		return false
	}
	b.used[tenant]++
	return true
}

// Used returns how many calls the store has spent.
func (b *Budget) Used(tenant shared.TenantID) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used[tenant]
}

// Reset gives every store its budget back.
func (b *Budget) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.used = map[shared.TenantID]int{}
}

// Access is an appshipping.StaffAccess over what a test sets with Set.
type Access struct {
	mu      sync.Mutex
	entries map[accessKey]appshipping.Access
}

type accessKey struct {
	tenant shared.TenantID
	user   shared.UserID
}

var _ appshipping.StaffAccess = (*Access)(nil)

// NewAccess returns an Access that knows nobody.
func NewAccess() *Access { return &Access{entries: map[accessKey]appshipping.Access{}} }

// Set records what the user's standing in the store is now.
func (a *Access) Set(tenant shared.TenantID, user shared.UserID, acc appshipping.Access) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.entries[accessKey{tenant, user}] = acc
}

// AccessIn implements appshipping.StaffAccess: a user nobody set is not a
// member of anything. It needs the scope of the callback (that tenant and
// that user), as the adapter does.
func (a *Access) AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (appshipping.Access, error) {
	if sc := appshared.ScopeFrom(ctx); sc.TenantID != tenant || sc.UserID != user {
		return appshipping.Access{}, ErrWrongScope
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.entries[accessKey{tenant, user}], nil
}
