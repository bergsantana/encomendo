package tenancy

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrTeamOfOtherStore refuses a Team call for a store other than the
// caller's.
var ErrTeamOfOtherStore = errors.New("tenancy: the team of a store other than the caller's")

// TeamMember is a member of the store as the other contexts read them: who
// they are and their role, nothing else (no email, no join date).
type TeamMember struct {
	User shared.UserID
	Name string
	Role shared.Role
}

// Team returns the members of tenant among ids, in the order of ids and each
// once; a user who is not a member, a former member included, is left out.
// Any staff member of the store may call it, because the people a job or a
// stock movement names are shown to every role that reads them; it is not
// on UseCases, and adapter/inproc wraps it for production. A tenant other
// than the caller's is a wiring bug: it returns ErrTeamOfOtherStore, which
// matches no sentinel, so it answers a 500 instead of a board with no names
// (security review of PR E).
func (s *Service) Team(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) ([]TeamMember, error) {
	by, err := authz.RequireUser(ctx)
	if err != nil {
		return nil, err
	}
	if !by.HasTenant() || by.TenantID() != tenant {
		return nil, ErrTeamOfOtherStore
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var out []TeamMember
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		roles, members, err := s.rolesOf(ctx, tenant, ids)
		if err != nil {
			return err
		}
		users, err := s.users.UsersByID(ctx, members)
		if err != nil {
			return fmt.Errorf("read the team's accounts: %w", err)
		}
		names := make(map[shared.UserID]string, len(users))
		for _, u := range users {
			names[u.ID] = u.Name
		}
		for _, id := range members {
			if name, ok := names[id]; ok { // a member with no account breaks a foreign key: show nobody rather than fail a board
				out = append(out, TeamMember{User: id, Name: name, Role: roles[id]})
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// rolesOf returns the role of each member of tenant among ids, and the
// members in the order of ids, each once; a user who is not a member is
// left out.
func (s *Service) rolesOf(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]shared.Role, []shared.UserID, error) {
	roles := map[shared.UserID]shared.Role{}
	var members []shared.UserID
	for _, id := range ids {
		if _, seen := roles[id]; seen {
			continue
		}
		m, err := s.members.MembershipOf(ctx, tenant, id)
		if errors.Is(err, shared.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("read the membership of %s: %w", id, err)
		}
		roles[id] = m.Role()
		members = append(members, id)
	}
	return roles, members, nil
}
