package inproc

import (
	"context"
	"errors"
	"fmt"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// ShippingTenants is what ShippingAccess reads of the stores:
// apptenancy.Tenants.TenantByID.
type ShippingTenants interface {
	TenantByID(ctx context.Context, id shared.TenantID) (*tenancy.Tenant, error)
}

// ShippingMembers is what ShippingAccess reads of the teams:
// apptenancy.Members.MembershipOf.
type ShippingMembers interface {
	MembershipOf(ctx context.Context, tenant shared.TenantID, user shared.UserID) (*tenancy.Membership, error)
}

// ShippingUsers is what ShippingAccess reads of the accounts:
// apptenancy.UserDirectory.UsersByID.
type ShippingUsers interface {
	UsersByID(ctx context.Context, ids []shared.UserID) ([]apptenancy.UserSummary, error)
}

// ShippingAccess implements appshipping.StaffAccess for the Melhor Envio
// callback, which has no session (ADR 0038, amendment A6; security review of
// the design, M3). It re-reads, afresh and in the scope the callback set, what
// the authn middleware and the team's own checks stand for: the store is not
// suspended, the user exists, and the user is a member with a role. The
// caller then asks Access.Allows for the permission it needs.
type ShippingAccess struct {
	tenants ShippingTenants
	members ShippingMembers
	users   ShippingUsers
}

var _ appshipping.StaffAccess = (*ShippingAccess)(nil)

// NewShippingAccess returns the callback's access port.
func NewShippingAccess(t ShippingTenants, m ShippingMembers, u ShippingUsers) *ShippingAccess {
	return &ShippingAccess{tenants: t, members: m, users: u}
}

// AccessIn reads the user's standing in the store. A store, user or
// membership that is not there is simply not active or not a member, never an
// error; any other failure is returned, so the callback fails closed.
func (a *ShippingAccess) AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (appshipping.Access, error) {
	var out appshipping.Access
	t, err := a.tenants.TenantByID(ctx, tenant)
	switch {
	case err == nil:
		out.StoreActive = !t.Suspended()
	case !errors.Is(err, shared.ErrNotFound):
		return appshipping.Access{}, fmt.Errorf("read store %s: %w", tenant, err)
	}
	m, err := a.members.MembershipOf(ctx, tenant, user)
	switch {
	case err == nil:
		out.Role, out.Member = m.Role(), true
	case !errors.Is(err, shared.ErrNotFound):
		return appshipping.Access{}, fmt.Errorf("read membership of %s in %s: %w", user, tenant, err)
	}
	found, err := a.users.UsersByID(ctx, []shared.UserID{user})
	if err != nil {
		return appshipping.Access{}, fmt.Errorf("read user %s: %w", user, err)
	}
	out.UserActive = len(found) > 0
	return out, nil
}
