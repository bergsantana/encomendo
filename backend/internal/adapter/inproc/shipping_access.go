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
// the authn middleware and the team's own checks stand for: the store is
// active (neither suspended nor unpaid), the user exists, and the user is a member with a role. The
// caller then asks Access.Allows for the permission it needs.
type ShippingAccess struct{ standings standingReader }

var _ appshipping.StaffAccess = (*ShippingAccess)(nil)

// NewShippingAccess returns the callback's access port.
func NewShippingAccess(t ShippingTenants, m ShippingMembers, u ShippingUsers) *ShippingAccess {
	return &ShippingAccess{standings: standingReader{tenants: t, members: m, users: u}}
}

// AccessIn reads the user's standing in the store. A store, user or
// membership that is not there is simply not active or not a member, never an
// error; any other failure is returned, so the callback fails closed.
func (a *ShippingAccess) AccessIn(ctx context.Context, tenant shared.TenantID, user shared.UserID) (appshipping.Access, error) {
	st, err := a.standings.read(ctx, tenant, user)
	if err != nil {
		return appshipping.Access{}, err
	}
	return appshipping.Access{Role: st.role, StoreActive: st.storeActive, UserActive: st.userActive, Member: st.member}, nil
}

// standing is a user's standing in a store, as the OAuth callbacks read it.
type standing struct {
	role                            shared.Role
	storeActive, userActive, member bool
}

// standingReader reads a user's standing in a store for the OAuth callbacks
// of Melhor Envio and Meta, which have no session.
type standingReader struct {
	tenants ShippingTenants
	members ShippingMembers
	users   ShippingUsers
}

// read reads, afresh, whether the store is active, whether the user exists,
// and the user's membership in the store. Missing rows are no standing; any
// other failure is an error.
func (r standingReader) read(ctx context.Context, tenant shared.TenantID, user shared.UserID) (standing, error) {
	var out standing
	t, err := r.tenants.TenantByID(ctx, tenant)
	switch {
	case err == nil:
		out.storeActive = t.Active() // neither suspended nor unpaid (ADR 0049 C4)
	case !errors.Is(err, shared.ErrNotFound):
		return standing{}, fmt.Errorf("read store %s: %w", tenant, err)
	}
	m, err := r.members.MembershipOf(ctx, tenant, user)
	switch {
	case err == nil:
		out.role, out.member = m.Role(), true
	case !errors.Is(err, shared.ErrNotFound):
		return standing{}, fmt.Errorf("read membership of %s in %s: %w", user, tenant, err)
	}
	found, err := r.users.UsersByID(ctx, []shared.UserID{user})
	if err != nil {
		return standing{}, fmt.Errorf("read user %s: %w", user, err)
	}
	out.userActive = len(found) > 0
	return out, nil
}
