package middleware

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// StoreChecker refuses a request whose selected store may not be used
// (apptenancy.Service.CheckStore): tenancy.ErrTenantSuspended for a
// suspended one; tenancy.ErrUnpaidOwner for the Dono of an unpaid one and
// tenancy.ErrTenantUnpaid for anyone else in it; any other error when the
// status cannot be read.
type StoreChecker interface {
	CheckStore(ctx context.Context) error
}

// ActiveStore returns the middleware that refuses every request whose
// selected store is suspended (403 tenant_suspended, ADR 0022) or unpaid
// (403 tenant_unpaid, ADR 0049 section 8), the Dono's included, at once:
// the status is read on every request, uncached. It runs after authn,
// which puts the caller in the context. A status that cannot be read fails
// the request, never passes it.
func ActiveStore(checker StoreChecker, log *slog.Logger) Middleware {
	return activeStore(checker, log, false)
}

// ActiveStoreWhileUnpaid is ActiveStore for the routes that work while the
// store is unpaid (the router's worksWhileUnpaid: Configurações › Plano and
// Minha conta): it lets the Dono of an unpaid store through
// (tenancy.ErrUnpaidOwner), so they can pay, and refuses everything else
// as ActiveStore does, every other role in an unpaid store included.
func ActiveStoreWhileUnpaid(checker StoreChecker, log *slog.Logger) Middleware {
	return activeStore(checker, log, true)
}

func activeStore(checker StoreChecker, log *slog.Logger, ownerWhileUnpaid bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			err := checker.CheckStore(r.Context())
			if err != nil && (!ownerWhileUnpaid || !errors.Is(err, tenancy.ErrUnpaidOwner)) {
				respond.Error(w, r, log, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
