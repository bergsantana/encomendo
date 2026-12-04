package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// The Meta callback reads the same standing as Melhor Envio's, and only the
// Dono of an active store may connect (ADR 0043).
func TestAdsAccess_OnlyAnActiveOwnerConnects(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		status tenancy.Status
		role   shared.Role
		want   bool
	}{
		{tenancy.StatusActive, shared.RoleOwner, true},
		{tenancy.StatusActive, shared.RoleAdmin, false},
		{tenancy.StatusSuspended, shared.RoleOwner, false},
	} {
		tn, m, u, tenant, user := accessFixtures(t, tt.status, tt.role)
		got, err := inproc.NewAdsAccess(tn, m, u).AccessIn(context.Background(), tenant, user)
		if err != nil || got.Allows(identity.PermAdsConnect) != tt.want {
			t.Errorf("%s %s: %+v, %v; want allowed %v", tt.status, tt.role, got, err, tt.want)
		}
	}
	tn, m, _, tenant, user := accessFixtures(t, tenancy.StatusActive, shared.RoleOwner)
	got, err := inproc.NewAdsAccess(tn, m, accessUsers{err: errBoom}).AccessIn(context.Background(), tenant, user)
	if !errors.Is(err, errBoom) || got.Allows(identity.PermAdsConnect) {
		t.Errorf("a failing read = %+v, %v; want the error and no access", got, err)
	}
}
