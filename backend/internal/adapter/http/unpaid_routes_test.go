package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// The unpaid-store rules of ADR 0049 section 8 at the router: the Dono of
// an unpaid store reaches Configurações › Plano and Minha conta only;
// every other role reaches nothing in it.

// unpaid is a StoreChecker for an unpaid store, as CheckStore answers the
// caller: tenancy.ErrUnpaidOwner for its Dono, tenancy.ErrTenantUnpaid for
// anyone else. It counts its calls.
type unpaid struct {
	owner bool
	calls *int
}

func (u unpaid) CheckStore(context.Context) error {
	*u.calls++
	if u.owner {
		return tenancy.ErrUnpaidOwner
	}
	return tenancy.ErrTenantUnpaid
}

func TestWorksWhileUnpaid(t *testing.T) {
	t.Parallel()

	for pattern, want := range map[string]bool{
		"GET /api/v1/admin/plan":                                         true,
		"GET /api/v1/admin/billing":                                      true,
		"PUT /api/v1/admin/billing/details":                              true,
		"PUT /api/v1/admin/billing/plan":                                 true,
		"POST /api/v1/admin/billing/plan-change/preview":                 true,
		"DELETE /api/v1/admin/billing/plan-change":                       true,
		"POST /api/v1/admin/billing/cancel":                              true,
		"DELETE /api/v1/admin/billing/cancel":                            true,
		"GET /api/v1/admin/billing/invoices":                             true,
		"GET /api/v1/admin/billing/invoices/{invoiceId}/installments":    true,
		"POST /api/v1/admin/billing/invoices/{invoiceId}/pay":            true,
		"GET /api/v1/admin/membership":                                   true,
		"PUT /api/v1/admin/membership/notifications":                     true,
		"GET /api/v1/admin/settings":                                     false,
		"GET /api/v1/admin/plans":                                        false,
		"GET /api/v1/admin/billingx":                                     false,
		"GET /api/v1/admin/members":                                      false,
		"POST /api/v1/admin/invitations":                                 false,
		"GET /api/v1/admin/payments/account":                             false,
		"GET /api/v1/admin/orders":                                       false,
		"POST /api/v1/admin/tenants":                                     false,
		"GET /api/v1/admin/membership/notifications":                     false,
		"PUT /api/v1/admin/membership":                                   false,
		"GET /api/v1/admin/catalog/items/{itemId}/billing":               false,
		"POST /api/v1/admin/campaigns/whatsapp/account":                  false,
		"GET /api/v1/admin/ads/billing":                                  false,
		"GET /api/v1/admin/audit":                                        false,
		"PUT /api/v1/admin/settings/status-workflow":                     false,
		"DELETE /api/v1/admin/members/{userId}":                          false,
		"GET /api/v1/admin/finance/summary":                              false,
		"GET /api/v1/admin/today":                                        false,
		"GET /api/v1/admin/shipping/settings":                            false,
		"GET /api/v1/admin/leads":                                        false,
		"GET /api/v1/admin/status-workflows":                             false,
		"POST /api/v1/admin/orders/{orderId}/payments":                   false,
		"PUT /api/v1/admin/portal/storefront":                            false,
		"GET /api/v1/admin/purchasing/supplier-orders/{supplierOrderId}": false,
	} {
		if got := worksWhileUnpaid(pattern); got != want {
			t.Errorf("worksWhileUnpaid(%q) = %v, want %v", pattern, got, want)
		}
	}
}

// Of the admin routes, only Configurações › Plano and Minha conta work
// while unpaid, pinned one by one: a new route must not join the list by
// accident, billing's included.
func TestRouter_OnlyPlanAndMinhaContaWorkWhileUnpaid(t *testing.T) {
	t.Parallel()

	all := Handlers{
		Tenancy: &handler.Tenancy{}, Catalog: &handler.Catalog{}, Suppliers: &handler.Suppliers{}, Workflows: &handler.Workflows{},
		Customers: &handler.Customers{}, Orders: &handler.Orders{}, Today: &handler.Today{}, Finance: &handler.Finance{},
		Purchasing: &handler.Purchasing{}, Inventory: &handler.Inventory{}, Production: &handler.Production{}, Portal: &handler.Portal{},
		Shipping: &handler.Shipping{}, Audit: &handler.Audit{}, Membership: &handler.Membership{}, Payments: &handler.Payments{},
		Ads: &handler.Ads{}, Leads: &handler.Leads{}, Campaigns: &handler.Campaigns{}, Billing: &handler.Billing{},
	}
	var got []string
	for pattern := range adminRoutes(all) {
		if worksWhileUnpaid(pattern) {
			got = append(got, pattern)
		}
	}
	slices.Sort(got)
	want := []string{
		"DELETE /api/v1/admin/billing/cancel",
		"DELETE /api/v1/admin/billing/plan-change",
		"GET /api/v1/admin/billing",
		"GET /api/v1/admin/billing/invoices",
		"GET /api/v1/admin/billing/invoices/{invoiceId}/installments",
		"GET /api/v1/admin/membership",
		"GET /api/v1/admin/plan",
		"POST /api/v1/admin/billing/cancel",
		"POST /api/v1/admin/billing/invoices/{invoiceId}/pay",
		"POST /api/v1/admin/billing/plan-change/preview",
		"PUT /api/v1/admin/billing/details",
		"PUT /api/v1/admin/billing/plan",
		"PUT /api/v1/admin/membership/notifications",
	}
	if !slices.Equal(got, want) {
		t.Errorf("routes that work while unpaid = %v, want %v", got, want)
	}
}

// unpaidRouter mounts Minha conta and Atividade with the real authn over
// fakes, behind stores.
func unpaidRouter(t *testing.T, uc *m8Reached, stores middleware.StoreChecker) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	audit, err := handler.NewAudit(handler.AuditDeps{UseCases: uc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	membership, err := handler.NewMembership(handler.MembershipDeps{UseCases: uc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 1), Audit: audit, Membership: membership}, RouterOptions{
		RateLimits: routerLimits(&countingLimiter{}),
		Authn:      middleware.NewAuthn(tokens{}, openDenylist{}, log),
		Stores:     stores,
	})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// The Dono of an unpaid store reaches Minha conta, and nothing else here;
// anyone else in it is refused everywhere, before any use case runs.
func TestRouter_UnpaidStore(t *testing.T) {
	t.Parallel()

	routes := []struct {
		method, path, body string
		whileUnpaid        bool
	}{
		{http.MethodGet, "/api/v1/admin/membership", "", true},
		{http.MethodPut, "/api/v1/admin/membership/notifications", `{"storeOrders":true,"version":1}`, true},
		{http.MethodGet, "/api/v1/admin/audit", "", false},
	}
	for _, rt := range routes {
		for _, owner := range []bool{true, false} {
			uc, checks := &m8Reached{}, 0
			rec := httptest.NewRecorder()
			unpaidRouter(t, uc, unpaid{owner: owner, calls: &checks}).ServeHTTP(rec, m8Request(rt.method, rt.path, "staff", rt.body))
			if checks != 1 {
				t.Errorf("%s %s ran the store check %d times, want once", rt.method, rt.path, checks)
			}
			if owner && rt.whileUnpaid {
				if rec.Code != http.StatusOK || uc.calls != 1 {
					t.Errorf("the Dono on %s %s = %d %s, %d calls; want the use case's 200", rt.method, rt.path, rec.Code, rec.Body.String(), uc.calls)
				}
				continue
			}
			if rec.Code != http.StatusForbidden || uc.calls != 0 || !strings.Contains(rec.Body.String(), `"tenant_unpaid"`) {
				t.Errorf("owner %v on %s %s = %d %s, %d calls; want 403 tenant_unpaid and no use case",
					owner, rt.method, rt.path, rec.Code, rec.Body.String(), uc.calls)
			}
		}
	}
}

// Every admin route that acts in a store, none of which works while unpaid,
// refuses the Dono of an unpaid store with 403 tenant_unpaid before its use
// case runs; creating a store does not need one.
func TestRouter_AdminRoutesRefuseTheDonoOfAnUnpaidStore(t *testing.T) {
	t.Parallel()

	for _, rt := range adminPaths {
		t.Run(rt.method+" "+rt.path, func(t *testing.T) {
			t.Parallel()

			uc, checks := &tenancyReached{}, 0
			rec := httptest.NewRecorder()
			adminRouterWith(t, uc, unpaid{owner: true, calls: &checks}).ServeHTTP(rec, adminRequest(rt.method, rt.path, "staff"))

			if rt.method == "POST" && rt.path == "/api/v1/admin/tenants" {
				if checks != 0 || uc.calls != 1 {
					t.Errorf("creating a store ran %d checks and %d use cases, want none and one", checks, uc.calls)
				}
				return
			}
			if checks != 1 || uc.calls != 0 || rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"tenant_unpaid"`) {
				t.Errorf("answer %d %s after %d checks and %d use cases; want 403 tenant_unpaid and no use case",
					rec.Code, rec.Body.String(), checks, uc.calls)
			}
		})
	}
}
