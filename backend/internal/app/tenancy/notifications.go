package tenancy

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// errNoNotices means the Service was built without Deps.Notices, a wiring
// bug that must not become a nil dereference in a request.
var errNoNotices = errors.New("tenancy: the service has no MemberNotices port (Deps.Notices)")

// Mine returns the caller's own membership in the selected store, with the
// store's name and the state of "Avisos por e-mail". Any staff role may call
// it: it reads nothing but the caller's own row (authz.RequireUser). It
// returns authz.ErrTenantRequired when no store is selected and
// shared.ErrNotFound when the caller left the store since the token was
// issued.
func (s *Service) Mine(ctx context.Context) (MyMembershipView, error) {
	by, err := authz.RequireUser(ctx)
	if err != nil {
		return MyMembershipView{}, err
	}
	if !by.HasTenant() {
		return MyMembershipView{}, authz.ErrTenantRequired
	}
	var view MyMembershipView
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		view, err = s.mine(ctx, by)
		return err
	})
	return view, err
}

// mine reads the caller's membership and its store inside the transaction.
func (s *Service) mine(ctx context.Context, by shared.Principal) (MyMembershipView, error) {
	m, err := s.members.MembershipOf(ctx, by.TenantID(), by.UserID())
	if err != nil {
		return MyMembershipView{}, fmt.Errorf("read the caller's membership: %w", err)
	}
	t, err := s.tenants.TenantByID(ctx, by.TenantID())
	if err != nil {
		return MyMembershipView{}, fmt.Errorf("read the caller's store: %w", err)
	}
	return MyMembershipView{
		Store: m.TenantID(), StoreName: t.Name().String(), Role: m.Role(),
		NotifyStoreOrders: m.NotifiesStoreOrders(), NotifyNewLeads: m.NotifiesNewLeads(), Version: m.Version(),
	}, nil
}

// SetNotifications turns the caller's own "Avisos por e-mail" on or off, for
// any staff role. It changes only the caller's membership in the selected
// store, never another member's (ADR 0034). in.Version is the version
// Mine returned; a stale one is shared.ErrVersionConflict and nothing
// changes.
func (s *Service) SetNotifications(ctx context.Context, in SetNotificationsInput) (MyMembershipView, error) {
	by, err := authz.RequireUser(ctx)
	if err != nil {
		return MyMembershipView{}, err
	}
	if !by.HasTenant() {
		return MyMembershipView{}, authz.ErrTenantRequired
	}
	if s.notices == nil {
		return MyMembershipView{}, errNoNotices
	}
	// A plain read, not LockMembershipOf: two submits from one member would
	// each hold the share lock and then wait on the other's update. The
	// version predicate of UpdateStoreOrderNotices is the optimistic lock.
	var view MyMembershipView
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		m, err := s.members.MembershipOf(ctx, by.TenantID(), by.UserID())
		if err != nil {
			return fmt.Errorf("read the caller's membership: %w", err)
		}
		if m.Version() != in.Version {
			return shared.ErrVersionConflict
		}
		if err := m.SetStoreOrderNotices(by.UserID(), in.StoreOrders); err != nil {
			return err
		}
		if in.NewLeads != nil {
			if err := m.SetNewLeadNotices(by.UserID(), *in.NewLeads); err != nil {
				return err
			}
		}
		if err := s.notices.UpdateStoreOrderNotices(ctx, m); err != nil {
			return fmt.Errorf("save the email notices switch: %w", err)
		}
		view, err = s.mine(ctx, by)
		return err
	})
	return view, err
}

// Audience is who gets the store page order email, in one store: the
// store's name and the members whose switch is on.
type Audience struct {
	StoreName  string
	Recipients []Recipient
}

// Recipient is one member who gets staff notices. Only the address leaves
// tenancy: the notice names no one.
type Recipient struct{ Email identity.Email }

// Notices answers the order context's question "who gets the store page
// order email?" (adapter/inproc maps it to order's StaffRecipients port).
type Notices struct {
	tenants Tenants
	notices MemberNotices
	users   UserDirectory
	tx      appshared.TxManager
	// members lists the team for OwnerAudience; OwnerAudience returns
	// errNoMembers while it is nil.
	members Members
}

// errNoMembers means Notices were built without Deps.Members, a wiring bug
// that must not become a nil dereference in the worker.
var errNoMembers = errors.New("tenancy notices: no Members port (Deps.Members)")

// ownerPage is how many memberships OwnerAudience reads at a time.
const ownerPage = 100

// NewNotices returns Notices over d's Tenants, Notices, Users and Tx, or an
// error naming the first of them that is missing. d.Members is optional:
// only OwnerAudience reads it.
func NewNotices(d Deps) (*Notices, error) {
	switch {
	case d.Tenants == nil:
		return nil, errors.New("tenancy notices: Tenants is required")
	case d.Notices == nil:
		return nil, errors.New("tenancy notices: Notices is required")
	case d.Users == nil:
		return nil, errors.New("tenancy notices: Users is required")
	case d.Tx == nil:
		return nil, errors.New("tenancy notices: Tx is required")
	}
	return &Notices{tenants: d.Tenants, notices: d.Notices, users: d.Users, tx: d.Tx, members: d.Members}, nil
}

// StoreOrderAudience returns the name of the store of the system scope and
// the members whose "Avisos por e-mail" is on, oldest member first, with
// their names and emails. It is rooted in the store's memberships, so
// someone who left the store is never in it. A member whose stored email
// is no longer valid is left out rather than failing the others' notices.
// Only the platform's worker may call it (authz.RequireSystem), in the
// store it works for.
func (n *Notices) StoreOrderAudience(ctx context.Context) (Audience, error) {
	return n.audience(ctx, n.notices.NotifiedOfStoreOrders)
}

// NewLeadAudience is StoreOrderAudience for the new Interessado e-mail: the
// members whose "Avisar quando chegar um novo interessado" is on (ADR 0043).
// System scope only.
func (n *Notices) NewLeadAudience(ctx context.Context) (Audience, error) {
	return n.audience(ctx, n.notices.NotifiedOfNewLeads)
}

// OwnerAudience is StoreOrderAudience for the e-mails about the store's
// plan and bills (ADR 0049): the store's Donos, whatever their "Avisos por
// e-mail" says, since a bill is not a notice one may turn off. System scope
// only. It returns an error when Notices were built without Deps.Members.
func (n *Notices) OwnerAudience(ctx context.Context) (Audience, error) {
	if n.members == nil {
		return Audience{}, errNoMembers
	}
	return n.audience(ctx, n.owners)
}

// owners lists the store's owners, oldest first, page by page.
func (n *Notices) owners(ctx context.Context, tenant shared.TenantID) ([]*tenancy.Membership, error) {
	var out []*tenancy.Membership
	cursor := ""
	for {
		page, err := shared.NewPageRequest(cursor, ownerPage)
		if err != nil {
			return nil, err
		}
		got, err := n.members.Memberships(ctx, tenant, page)
		if err != nil {
			return nil, err
		}
		for _, m := range got.Items {
			if m.Role() == shared.RoleOwner {
				out = append(out, m)
			}
		}
		if !got.HasMore() {
			return out, nil
		}
		cursor = got.NextCursor
	}
}

// audience reads the store of the system scope and the members list
// returns, with their emails.
func (n *Notices) audience(ctx context.Context, list func(context.Context, shared.TenantID) ([]*tenancy.Membership, error)) (Audience, error) {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return Audience{}, err
	}
	var out Audience
	err = n.tx.WithinTx(ctx, func(ctx context.Context) error {
		t, err := n.tenants.TenantByID(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read the store: %w", err)
		}
		ms, err := list(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("list members who get notices: %w", err)
		}
		out = Audience{StoreName: t.Name().String(), Recipients: []Recipient{}}
		if len(ms) == 0 {
			return nil
		}
		out.Recipients, err = n.recipients(ctx, ms)
		return err
	})
	return out, err
}

// recipients joins memberships with their accounts. A member without an
// account breaks a foreign key, so it is a bug, not a skip.
func (n *Notices) recipients(ctx context.Context, ms []*tenancy.Membership) ([]Recipient, error) {
	ids := make([]shared.UserID, 0, len(ms))
	for _, m := range ms {
		ids = append(ids, m.UserID())
	}
	users, err := n.users.UsersByID(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("read members' accounts: %w", err)
	}
	byID := make(map[shared.UserID]UserSummary, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	out := make([]Recipient, 0, len(ms))
	for _, m := range ms {
		u, ok := byID[m.UserID()]
		if !ok {
			return nil, fmt.Errorf("tenancy: member %v of %v has no account", m.UserID(), m.TenantID())
		}
		email, err := identity.ParseEmail(u.Email)
		if err != nil {
			continue
		}
		out = append(out, Recipient{Email: email})
	}
	return out, nil
}
