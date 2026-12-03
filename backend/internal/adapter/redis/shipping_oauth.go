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
type OAuthStates struct{ rdb *goredis.Client }

var _ appshipping.OAuthStates = (*OAuthStates)(nil)

// NewOAuthStates returns the store on c.
func NewOAuthStates(c *Client) *OAuthStates { return &OAuthStates{rdb: c.rdb} }

// storedOAuthState is the JSON a state is kept as: ids and times, nothing
// secret (the binding is a hash).
type storedOAuthState struct {
	Tenant   string `json:"tenant"`
	User     string `json:"user"`
	Binding  string `json:"binding"`
	IssuedAt int64  `json:"issuedAt"` // Unix microseconds
}

func oauthStateKey(hash shared.SecretHash) string {
	return shippingOAuthPrefix + hex.EncodeToString(hash[:])
}

// Put stores the state under hash for ttl, replacing an earlier one. It
// returns an error for a ttl not over zero or a state with no store or user,
// and one matching shared.ErrUnavailable when Redis fails.
func (o *OAuthStates) Put(ctx context.Context, hash shared.SecretHash, s appshipping.OAuthState, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("redis: an OAuth state needs a ttl over zero")
	}
	if s.Tenant.IsZero() || s.User.IsZero() {
		return errors.New("redis: an OAuth state needs a store and a user")
	}
	raw, err := json.Marshal(storedOAuthState{
		Tenant: s.Tenant.String(), User: s.User.String(), Binding: hex.EncodeToString(s.Binding[:]), IssuedAt: s.IssuedAt.UnixMicro(),
	})
	if err != nil {
		return fmt.Errorf("encode OAuth state: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, oauthStateTimeout)
	defer cancel()
	if err := o.rdb.Set(ctx, oauthStateKey(hash), raw, ttl).Err(); err != nil {
		return fmt.Errorf("store OAuth state: %w: %w", shared.ErrUnavailable, err)
	}
	return nil
}

// Take returns the state under hash and deletes it in one command (GETDEL),
// so of concurrent callbacks one at most gets it. An expired or unknown
// state is false with no error. Redis failing returns an error matching
// shared.ErrUnavailable, never "not found". A stored value that does not
// decode is an error too: the state is gone and the connection fails.
func (o *OAuthStates) Take(ctx context.Context, hash shared.SecretHash) (appshipping.OAuthState, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, oauthStateTimeout)
	defer cancel()
	raw, err := o.rdb.GetDel(ctx, oauthStateKey(hash)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return appshipping.OAuthState{}, false, nil
	}
	if err != nil {
		return appshipping.OAuthState{}, false, fmt.Errorf("take OAuth state: %w: %w", shared.ErrUnavailable, err)
	}
	s, err := decodeOAuthState(raw)
	if err != nil {
		return appshipping.OAuthState{}, false, fmt.Errorf("take OAuth state: %w", err)
	}
	return s, true, nil
}

func decodeOAuthState(raw []byte) (appshipping.OAuthState, error) {
	var in storedOAuthState
	if err := json.Unmarshal(raw, &in); err != nil {
		return appshipping.OAuthState{}, errors.New("the stored state is not JSON")
	}
	tenant, err := shared.ParseTenantID(in.Tenant)
	if err != nil {
		return appshipping.OAuthState{}, errors.New("the stored state has no valid store")
	}
	user, err := shared.ParseUserID(in.User)
	if err != nil {
		return appshipping.OAuthState{}, errors.New("the stored state has no valid user")
	}
	binding, err := hex.DecodeString(in.Binding)
	if err != nil || len(binding) != len(shared.SecretHash{}) {
		return appshipping.OAuthState{}, errors.New("the stored state has no valid binding")
	}
	s := appshipping.OAuthState{Tenant: tenant, User: user, IssuedAt: time.UnixMicro(in.IssuedAt).UTC()}
	copy(s.Binding[:], binding)
	return s, nil
}
