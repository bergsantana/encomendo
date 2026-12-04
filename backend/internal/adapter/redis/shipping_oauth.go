package redis

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// shippingOAuthPrefix starts every OAuth state key: g:ott:shipping-oauth:{hash
// in hex}. The key is global, like the Google nonce's: the callback knows no
// store until it has read the state, so the key cannot carry one. The value
// carries the tenant and the user, and the key holds the hash of the state,
// never the state itself (ADR 0038, amendment A5).
const shippingOAuthPrefix = "g:ott:shipping-oauth:"

// oauthStateTimeout bounds each call, so a hung Redis fails a connection
// quickly instead of holding the request for the socket timeout.
const oauthStateTimeout = 2 * time.Second

// OAuthStates holds a started Melhor Envio connection until its callback. It
// implements appshipping.OAuthStates and fails closed like OneTimeTokens: a
// state that can't be stored fails the start, and one that can't be taken is
// never taken for granted, so a Redis outage refuses a connection instead of
// letting a state serve twice.
type OAuthStates struct{ keeper oauthKeeper }

var _ appshipping.OAuthStates = (*OAuthStates)(nil)

// NewOAuthStates returns the store on c.
func NewOAuthStates(c *Client) *OAuthStates {
	return &OAuthStates{keeper: oauthKeeper{rdb: c.rdb, prefix: shippingOAuthPrefix}}
}

// storedOAuthState is the JSON a state is kept as: ids and times, nothing
// secret (the binding is a hash).
type storedOAuthState struct {
	Tenant   string `json:"tenant"`
	User     string `json:"user"`
	Binding  string `json:"binding"`
	IssuedAt int64  `json:"issuedAt"` // Unix microseconds
}

// oauthKeeper keeps OAuth states under one prefix: g:ott:{context}-oauth:
// and the hash of the state in hex.
type oauthKeeper struct {
	rdb    *goredis.Client
	prefix string
}

func (k oauthKeeper) key(hash shared.SecretHash) string {
	return k.prefix + hex.EncodeToString(hash[:])
}

// Put stores the state under hash for ttl, replacing an earlier one. It
// returns an error for a ttl not over zero or a state with no store or user,
// and one matching shared.ErrUnavailable when Redis fails.
func (o *OAuthStates) Put(ctx context.Context, hash shared.SecretHash, s appshipping.OAuthState, ttl time.Duration) error {
	return o.keeper.put(ctx, hash, oauthRecord{tenant: s.Tenant, user: s.User, binding: s.Binding, issuedAt: s.IssuedAt}, ttl)
}

// Take returns the state under hash and deletes it in one command (GETDEL),
// so of concurrent callbacks one at most gets it. An expired or unknown
// state is false with no error. Redis failing returns an error matching
// shared.ErrUnavailable, never "not found". A stored value that does not
// decode is an error too: the state is gone and the connection fails.
func (o *OAuthStates) Take(ctx context.Context, hash shared.SecretHash) (appshipping.OAuthState, bool, error) {
	r, found, err := o.keeper.take(ctx, hash)
	if err != nil || !found {
		return appshipping.OAuthState{}, false, err
	}
	return appshipping.OAuthState{Tenant: r.tenant, User: r.user, Binding: r.binding, IssuedAt: r.issuedAt}, true, nil
}

// oauthRecord is a decoded state, the same for every context that keeps one.
type oauthRecord struct {
	tenant   shared.TenantID
	user     shared.UserID
	binding  shared.SecretHash
	issuedAt time.Time
}

func decodeOAuthRecord(raw []byte) (oauthRecord, error) {
	var in storedOAuthState
	if err := json.Unmarshal(raw, &in); err != nil {
		return oauthRecord{}, errors.New("the stored state is not JSON")
	}
	tenant, err := shared.ParseTenantID(in.Tenant)
	if err != nil {
		return oauthRecord{}, errors.New("the stored state has no valid store")
	}
	user, err := shared.ParseUserID(in.User)
	if err != nil {
		return oauthRecord{}, errors.New("the stored state has no valid user")
	}
	binding, err := hex.DecodeString(in.Binding)
	if err != nil || len(binding) != len(shared.SecretHash{}) {
		return oauthRecord{}, errors.New("the stored state has no valid binding")
	}
	r := oauthRecord{tenant: tenant, user: user, issuedAt: time.UnixMicro(in.IssuedAt).UTC()}
	copy(r.binding[:], binding)
	return r, nil
}

// put stores r under the hash for ttl; see OAuthStates.Put.
func (k oauthKeeper) put(ctx context.Context, hash shared.SecretHash, r oauthRecord, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("redis: an OAuth state needs a ttl over zero")
	}
	if r.tenant.IsZero() || r.user.IsZero() {
		return errors.New("redis: an OAuth state needs a store and a user")
	}
	raw, err := json.Marshal(storedOAuthState{
		Tenant: r.tenant.String(), User: r.user.String(), Binding: hex.EncodeToString(r.binding[:]), IssuedAt: r.issuedAt.UnixMicro(),
	})
	if err != nil {
		return fmt.Errorf("encode OAuth state: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, oauthStateTimeout)
	defer cancel()
	if err := k.rdb.Set(ctx, k.key(hash), raw, ttl).Err(); err != nil {
		return fmt.Errorf("store OAuth state: %w: %w", shared.ErrUnavailable, err)
	}
	return nil
}

// take gets and deletes the state under the hash; see OAuthStates.Take.
func (k oauthKeeper) take(ctx context.Context, hash shared.SecretHash) (oauthRecord, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, oauthStateTimeout)
	defer cancel()
	raw, err := k.rdb.GetDel(ctx, k.key(hash)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return oauthRecord{}, false, nil
	}
	if err != nil {
		return oauthRecord{}, false, fmt.Errorf("take OAuth state: %w: %w", shared.ErrUnavailable, err)
	}
	r, err := decodeOAuthRecord(raw)
	if err != nil {
		return oauthRecord{}, false, fmt.Errorf("take OAuth state: %w", err)
	}
	return r, true, nil
}
