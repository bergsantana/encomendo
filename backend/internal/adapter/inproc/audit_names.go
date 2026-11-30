package inproc

import (
	"context"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AuditUsers is what AuditNames needs of the account directory:
// *TenancyUsers, which reads identity's Directory.
type AuditUsers interface {
	UsersByID(ctx context.Context, ids []shared.UserID) ([]apptenancy.UserSummary, error)
}

// AuditNames implements appaudit.Names. It reads the names by user id from
// the accounts, not from the store's team, so a member who has left still
// has a name in the log. That is no leak: app/audit asks only for the ids
// that sit on this store's own audit rows, and the answer carries the name
// alone (ADR 0034).
type AuditNames struct{ users AuditUsers }

var _ appaudit.Names = (*AuditNames)(nil)

// NewAuditNames returns the adapter over users.
func NewAuditNames(users AuditUsers) *AuditNames { return &AuditNames{users: users} }

// Members implements appaudit.Names: an id with no account is left out.
func (a *AuditNames) Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	out := make(map[shared.UserID]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	users, err := a.users.UsersByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		if u.Name != "" {
			out[u.ID] = u.Name
		}
	}
	return out, nil
}
