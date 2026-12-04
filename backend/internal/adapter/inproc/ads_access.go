package inproc

import (
	"context"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AdsAccess implements appads.StaffAccess for the Meta login's callback,
// which has no session (ADR 0043). It reads the same standing as
// ShippingAccess: the store is not suspended, the user exists, and the user
// is a member with a role. The caller then asks Access.Allows for
// ads:connect.
type AdsAccess struct{ standings standingReader }

var _ appads.StaffAccess = (*AdsAccess)(nil)

// NewAdsAccess returns the callback's access port.
func NewAdsAccess(t ShippingTenants, m ShippingMembers, u ShippingUsers) *AdsAccess {
	return &AdsAccess{standings: standingReader{tenants: t, members: m, users: u}}
}

// AccessIn reads the user's standing in the store. A store, user or
// membership that is not there is simply not active or not a member, never
// an error; any other failure is returned, so the callback fails closed.
func (a *AdsAccess) AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (appads.Access, error) {
	st, err := a.standings.read(ctx, tenant, user)
	if err != nil {
		return appads.Access{}, err
	}
	return appads.Access{Role: st.role, StoreActive: st.storeActive, UserActive: st.userActive, Member: st.member}, nil
}
