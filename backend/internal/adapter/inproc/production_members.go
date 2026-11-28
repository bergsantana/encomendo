package inproc

import (
	"context"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TenancyTeam is what ProductionMembers needs of app/tenancy:
// *apptenancy.Service.Team.
type TenancyTeam interface {
	Team(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) ([]apptenancy.TeamMember, error)
}

// ProductionMembers implements appproduction.Members over the store's team:
// tenancy answers who is a member of the caller's store and with which
// role. Who may be a job's responsável is app/production's rule.
type ProductionMembers struct{ team TenancyTeam }

var _ appproduction.Members = (*ProductionMembers)(nil)

// NewProductionMembers returns the adapter over team.
func NewProductionMembers(team TenancyTeam) *ProductionMembers { return &ProductionMembers{team: team} }

// Names implements appproduction.Members.
func (a *ProductionMembers) Names(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error) {
	members, err := a.team.Team(ctx, tenant, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[shared.UserID]string, len(members))
	for _, m := range members {
		out[m.User] = m.Name
	}
	return out, nil
}

// Role implements appproduction.Members.
func (a *ProductionMembers) Role(ctx context.Context, tenant shared.TenantID, user shared.UserID) (shared.Role, bool, error) {
	members, err := a.team.Team(ctx, tenant, []shared.UserID{user})
	if err != nil {
		return "", false, err
	}
	for _, m := range members {
		if m.User == user {
			return m.Role, true, nil
		}
	}
	return "", false, nil
}
