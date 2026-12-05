package fake

import (
	"context"
	"errors"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrWrongScope is a call outside the scope a port serves: a staff or
// system scope of a store, or for the store page's own calls, its scope.
var ErrWrongScope = errors.New("fake campaigns: the call's scope is not allowed")

// tenant returns the scope's store for a staff or system scope in a
// transaction.
func tenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if sc.Store || sc.TenantID.IsZero() || !sc.ClientAccountID.IsZero() || (sc.UserID.IsZero() && !sc.System) {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, nil
}

// storeTenant returns the scope's store for a store page scope in a
// transaction.
func storeTenant(ctx context.Context) (shared.TenantID, error) {
	if !sharedfake.InTx(ctx) {
		return shared.TenantID{}, appshared.ErrNoTransaction
	}
	sc := appshared.ScopeFrom(ctx)
	if !sc.Store || sc.TenantID.IsZero() {
		return shared.TenantID{}, ErrWrongScope
	}
	return sc.TenantID, nil
}

func hasPhone(phones []string, p string) bool {
	for _, q := range phones {
		if q == p {
			return true
		}
	}
	return false
}
