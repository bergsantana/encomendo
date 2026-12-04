package redis

import (
	"context"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// metaOAuthPrefix starts every Meta OAuth state key: g:ott:meta-oauth:{hash
// in hex}. Global for the same reason as the Melhor Envio states: the
// callback knows no store until it has read the state. The key holds the
// hash of the state, never the state (ADR 0043).
const metaOAuthPrefix = "g:ott:meta-oauth:"

// MetaOAuthStates holds a started "Conectar a Meta" until its callback. It
// implements appads.OAuthStates and fails closed, as OAuthStates does.
type MetaOAuthStates struct{ keeper oauthKeeper }

var _ appads.OAuthStates = (*MetaOAuthStates)(nil)

// NewMetaOAuthStates returns the store on c.
func NewMetaOAuthStates(c *Client) *MetaOAuthStates {
	return &MetaOAuthStates{keeper: oauthKeeper{rdb: c.rdb, prefix: metaOAuthPrefix}}
}

// Put stores the state under hash for ttl, replacing an earlier one. It
// returns an error for a ttl not over zero or a state with no store or user,
// and one matching shared.ErrUnavailable when Redis fails.
func (o *MetaOAuthStates) Put(ctx context.Context, hash shared.SecretHash, s appads.OAuthState, ttl time.Duration) error {
	return o.keeper.put(ctx, hash, oauthRecord{tenant: s.Tenant, user: s.User, binding: s.Binding, issuedAt: s.IssuedAt}, ttl)
}

// Take returns the state under hash and deletes it in one command (GETDEL).
// An expired or unknown state is false with no error; Redis failing is an
// error matching shared.ErrUnavailable, never "not found".
func (o *MetaOAuthStates) Take(ctx context.Context, hash shared.SecretHash) (appads.OAuthState, bool, error) {
	r, found, err := o.keeper.take(ctx, hash)
	if err != nil || !found {
		return appads.OAuthState{}, false, err
	}
	return appads.OAuthState{Tenant: r.tenant, User: r.user, Binding: r.binding, IssuedAt: r.issuedAt}, true, nil
}
