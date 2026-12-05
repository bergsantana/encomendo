package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The router's layer of the plan's gating (ADR 0049 section 9): a store
// whose plan lacks the group's feature never reaches its handlers, with
// 403 plan_feature_unavailable; a plan that cannot be read fails the
// request.
func TestPlanFeature(t *testing.T) {
	t.Parallel()
	store := shared.TenantID{0x0a}
	staff := func(tenant shared.TenantID) context.Context {
		role := shared.RoleOwner
		if tenant.IsZero() {
			role = ""
		}
		p, err := shared.NewBackofficePrincipal(shared.UserID{0x01}, tenant, role)
		if err != nil {
			t.Fatal(err)
		}
		return authz.WithPrincipal(context.Background(), p)
	}
	client := func() context.Context {
		p, err := shared.NewClientPrincipal(shared.ClientAccountID{0x02})
		if err != nil {
			t.Fatal(err)
		}
		return authz.WithPrincipal(context.Background(), p)
	}
	for _, tt := range []struct {
		name       string
		ctx        func() context.Context
		plan       func(*billingfake.Plan)
		wantPass   bool
		wantStatus int
		wantCode   string
	}{
		{name: "the plan includes it", ctx: func() context.Context { return staff(store) }, wantPass: true, wantStatus: http.StatusOK},
		{
			name: "another feature went", ctx: func() context.Context { return staff(store) },
			plan:     func(p *billingfake.Plan) { p.Remove(store, billing.FeatureLeads) },
			wantPass: true, wantStatus: http.StatusOK,
		},
		{
			name: "Básico", ctx: func() context.Context { return staff(store) },
			plan:       func(p *billingfake.Plan) { p.Remove(store, billing.FeatureAds) },
			wantStatus: http.StatusForbidden, wantCode: "plan_feature_unavailable",
		},
		{
			name: "the plan cannot be read", ctx: func() context.Context { return staff(store) },
			plan:       func(p *billingfake.Plan) { p.Fail(errors.New("postgres down")) },
			wantStatus: http.StatusInternalServerError, wantCode: respond.CodeInternal,
		},
		{name: "no caller", ctx: context.Background, wantStatus: http.StatusUnauthorized, wantCode: respond.CodeUnauthenticated},
		{
			name: "no store selected", ctx: func() context.Context { return staff(shared.TenantID{}) },
			wantStatus: http.StatusForbidden, wantCode: respond.CodeTenantRequired,
		},
		{name: "a client account", ctx: client, wantStatus: http.StatusForbidden, wantCode: respond.CodeForbidden},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			plan := billingfake.NewPlan()
			if tt.plan != nil {
				tt.plan(plan)
			}
			reached := false
			h := middleware.PlanFeature(plan, billing.FeatureAds, discard())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/ads", nil).WithContext(tt.ctx()))
			if reached != tt.wantPass || rec.Code != tt.wantStatus {
				t.Fatalf("reached %v, answer %d; want %v and %d", reached, rec.Code, tt.wantPass, tt.wantStatus)
			}
			if tt.wantCode != "" {
				if got := problem(t, rec); got.Code != tt.wantCode {
					t.Errorf("code = %s, want %s", got.Code, tt.wantCode)
				}
			}
			if tt.wantCode == "plan_feature_unavailable" && problem(t, rec).Title != "Disponível nos planos Profissional e Avançado." {
				t.Errorf("title = %q", problem(t, rec).Title)
			}
		})
	}
}
