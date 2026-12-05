package middleware

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PlanFeatures says whether a store's plan includes a feature now, in the
// caller's staff scope (inproc.PlanFeatures over app/billing). Every
// feature is included while billing is off; none while the store is
// unpaid.
type PlanFeatures interface {
	Includes(ctx context.Context, tenant shared.TenantID, f billing.Feature) (bool, error)
}

// PlanFeature returns the middleware of a route group whose feature only
// some plans include (Anúncios, Interessados, Campanhas): a store whose
// plan lacks f gets 403 plan_feature_unavailable before any handler runs
// (ADR 0049 section 9, the router's layer). The use cases check the plan
// again; this layer keeps a whole group away. It runs after authn and
// ActiveStore, which put the caller and its store in the context: a request
// with no store selected is 403 tenant_required, and a plan that cannot be
// read fails the request, never passes it.
//
// The routes that must work whatever the plan stay out of the groups it
// wraps: getLeadsToday answers no entry, and the aceites ("Parar de
// enviar", whatsapp-news) are LGPD's.
func PlanFeature(plans PlanFeatures, f billing.Feature, log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := inPlan(r.Context(), plans, f); err != nil {
				respond.Error(w, r, log, err)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// inPlan returns nil when the caller's store's plan includes f, and the
// error to answer otherwise.
func inPlan(ctx context.Context, plans PlanFeatures, f billing.Feature) error {
	p, err := authz.RequireUser(ctx)
	if err != nil {
		return err
	}
	if !p.HasTenant() {
		return authz.ErrTenantRequired
	}
	in, err := plans.Includes(ctx, p.TenantID(), f)
	if err != nil {
		return err
	}
	if !in {
		return billing.ErrFeatureNotInPlan
	}
	return nil
}
