package fake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrWrongScope is what the repository returns for a call from a scope the
// database would not let reach the table. It matches shared.ErrForbidden.
var ErrWrongScope = fmt.Errorf("fake ads store: this scope cannot reach the table: %w", shared.ErrForbidden)

// Connections is an appads.Connections in memory. Like adapter/postgres it
// needs a fake transaction, keeps stores apart by the scope's tenant, shuts
// out the store page, client and empty scopes, raises versions, and undoes a
// failed transaction.
type Connections struct {
	mu    sync.Mutex
	rows  map[shared.TenantID]ads.ConnectionRecord
	fails error
}

var _ appads.Connections = (*Connections)(nil)

// NewConnections returns an empty repository.
func NewConnections() *Connections {
	return &Connections{rows: map[shared.TenantID]ads.ConnectionRecord{}}
}

// FailWith makes every call fail with err; nil heals it.
func (r *Connections) FailWith(err error) { r.mu.Lock(); r.fails = err; r.mu.Unlock() }

// Record returns the stored row of tenant, for assertions.
func (r *Connections) Record(tenant shared.TenantID) (ads.ConnectionRecord, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[tenant]
	return rec, ok
}

// tenant returns the scope's store for a staff or system scope.
func (r *Connections) tenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if sc.Store || sc.TenantID.IsZero() || !sc.ClientAccountID.IsZero() || (sc.UserID.IsZero() && !sc.System) {
		return shared.TenantID{}, ErrWrongScope
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return sc.TenantID, r.fails
}

// Get implements appads.Connections.
func (r *Connections) Get(ctx context.Context) (*ads.Connection, bool, error) {
	tenant, err := r.tenant(ctx)
	if err != nil {
		return nil, false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.rows[tenant]
	if !ok {
		return nil, false, nil
	}
	c, err := ads.RestoreConnection(rec)
	return c, err == nil, err
}

// Save implements appads.Connections.
func (r *Connections) Save(ctx context.Context, c *ads.Connection) error {
	tenant, err := r.tenant(ctx)
	if err != nil {
		return err
	}
	if c.Tenant() != tenant {
		return fmt.Errorf("connection of another store: %w", shared.ErrForbidden)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := c.Record()
	cur, ok := r.rows[tenant]
	switch {
	case rec.Version == 0 && ok, rec.Version > 0 && (!ok || cur.Version != rec.Version):
		return shared.ErrVersionConflict
	case r.pageTaken(tenant, rec.Choice.Page.ID):
		return appads.ErrPageTaken
	}
	rec.Version++
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, tenant)
	r.rows[tenant] = rec
	return nil
}

// pageTaken reports whether another store holds the Page; the caller holds
// mu. The table's unique index sees every store's rows, as this does.
func (r *Connections) pageTaken(tenant shared.TenantID, page string) bool {
	if page == "" {
		return false
	}
	for t, row := range r.rows {
		if t != tenant && row.Choice.Page.ID == page {
			return true
		}
	}
	return false
}

// Delete implements appads.Connections.
func (r *Connections) Delete(ctx context.Context) error {
	tenant, err := r.tenant(ctx)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	sharedfake.KeepOnRollback(ctx, &r.mu, r.rows, tenant)
	delete(r.rows, tenant)
	return nil
}

// Vault is an appads.Vault that "encrypts" by tagging the text with its bind,
// so Open fails for the wrong bind, as secretbox does, and the plaintext
// never appears in what is stored. It seals under "fake-1".
type Vault struct{}

var _ appads.Vault = Vault{}

func vaultPrefix(bind []byte) []byte {
	return append(append([]byte("vault1|"), bind...), '|')
}

// Seal implements appads.Vault.
func (Vault) Seal(plain, bind []byte) ([]byte, string, error) {
	out := vaultPrefix(bind)
	for _, b := range plain {
		out = append(out, b^0x5a)
	}
	return out, "fake-1", nil
}

// Open implements appads.Vault.
func (Vault) Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error) {
	prefix := vaultPrefix(bind)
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

type heldState struct {
	state   appads.OAuthState
	expires time.Time
}

// OAuthStates is an appads.OAuthStates in memory. Entries expire on the
// clock, Take removes the entry it returns, and Down makes every call fail
// closed, as the Redis adapter does.
type OAuthStates struct {
	mu    sync.Mutex
	clock appshared.Clock
	held  map[shared.SecretHash]heldState
	down  error
}

var _ appads.OAuthStates = (*OAuthStates)(nil)

// NewOAuthStates returns an empty store on clock.
func NewOAuthStates(clock appshared.Clock) *OAuthStates {
	return &OAuthStates{clock: clock, held: map[shared.SecretHash]heldState{}}
}

// Down makes every call fail with err (an outage); nil heals it.
func (o *OAuthStates) Down(err error) { o.mu.Lock(); o.down = err; o.mu.Unlock() }

// Put implements appads.OAuthStates.
func (o *OAuthStates) Put(_ context.Context, hash shared.SecretHash, s appads.OAuthState, ttl time.Duration) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down != nil {
		return o.down
	}
	o.held[hash] = heldState{state: s, expires: o.clock.Now().Add(ttl)}
	return nil
}

// Take implements appads.OAuthStates.
func (o *OAuthStates) Take(_ context.Context, hash shared.SecretHash) (appads.OAuthState, bool, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.down != nil {
		return appads.OAuthState{}, false, o.down
	}
	h, ok := o.held[hash]
	delete(o.held, hash)
	if !ok || !o.clock.Now().Before(h.expires) {
		return appads.OAuthState{}, false, nil
	}
	return h.state, true, nil
}

// Len returns how many states are held.
func (o *OAuthStates) Len() int { o.mu.Lock(); defer o.mu.Unlock(); return len(o.held) }

// Access is an appads.StaffAccess over a map of standings, keyed by store
// and user. A missing pair is no standing at all.
type Access struct {
	mu     sync.Mutex
	stands map[[2]string]appads.Access
	fail   error
}

var _ appads.StaffAccess = (*Access)(nil)

// NewAccess returns an empty Access.
func NewAccess() *Access { return &Access{stands: map[[2]string]appads.Access{}} }

// Set sets the standing of user in tenant.
func (a *Access) Set(tenant shared.TenantID, user shared.UserID, s appads.Access) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stands[[2]string{tenant.String(), user.String()}] = s
}

// FailWith makes AccessIn fail with err; nil heals it.
func (a *Access) FailWith(err error) { a.mu.Lock(); a.fail = err; a.mu.Unlock() }

// AccessIn implements appads.StaffAccess.
func (a *Access) AccessIn(_ context.Context, tenant shared.TenantID, user shared.UserID) (appads.Access, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.fail != nil {
		return appads.Access{}, a.fail
	}
	return a.stands[[2]string{tenant.String(), user.String()}], nil
}
