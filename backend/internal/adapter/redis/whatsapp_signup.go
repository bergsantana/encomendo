package redis

import (
	"context"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// whatsAppSignupPrefix starts every Embedded Signup state key:
// g:ott:whatsapp-signup:{hash in hex}. Global like the Meta OAuth states,
// and it holds the hash of the state, never the state (ADR 0043, phase 5).
const whatsAppSignupPrefix = "g:ott:whatsapp-signup:"

// WhatsAppSignupStates holds a started "Conectar o WhatsApp" until its
// completion. It implements appcampaigns.SignupStates and fails closed: a
// Redis error is an error, never "not found". The completion is an
// authenticated call, so no browser binding is kept (the stored binding is
// zero).
type WhatsAppSignupStates struct{ keeper oauthKeeper }

var _ appcampaigns.SignupStates = (*WhatsAppSignupStates)(nil)

// NewWhatsAppSignupStates returns the store on c.
func NewWhatsAppSignupStates(c *Client) *WhatsAppSignupStates {
	return &WhatsAppSignupStates{keeper: oauthKeeper{rdb: c.rdb, prefix: whatsAppSignupPrefix}}
}

// Put stores the state under hash for ttl, replacing an earlier one. It
// returns an error for a ttl not over zero or a state with no store or user,
// and one matching shared.ErrUnavailable when Redis fails.
func (o *WhatsAppSignupStates) Put(ctx context.Context, hash shared.SecretHash, s appcampaigns.SignupState, ttl time.Duration) error {
	return o.keeper.put(ctx, hash, oauthRecord{tenant: s.Tenant, user: s.User, issuedAt: s.IssuedAt}, ttl)
}

// Take returns the state under hash and deletes it in one command (GETDEL),
// so a state serves once. An expired or unknown state is false with no
// error.
func (o *WhatsAppSignupStates) Take(ctx context.Context, hash shared.SecretHash) (appcampaigns.SignupState, bool, error) {
	r, found, err := o.keeper.take(ctx, hash)
	if err != nil || !found {
		return appcampaigns.SignupState{}, false, err
	}
	return appcampaigns.SignupState{Tenant: r.tenant, User: r.user, IssuedAt: r.issuedAt}, true, nil
}
