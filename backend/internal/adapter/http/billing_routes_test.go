package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// everyPlan includes every feature for every store, as billing off does.
type everyPlan struct{}

func (everyPlan) Includes(context.Context, shared.TenantID, billing.Feature) (bool, error) {
	return true, nil
}

// noPlan includes no feature, as Básico or an unpaid store, and counts the
// questions.
type noPlan struct{ asked *int }

func (p noPlan) Includes(context.Context, shared.TenantID, billing.Feature) (bool, error) {
	*p.asked++
	return false, nil
}

const anInvoiceID = "01936d1e-8b5a-7c2e-9f3a-0000000000b1"

// billingOperations are every operation of Configurações › Plano (ADR 0049
// section 13), with a body each use case's decoding accepts.
var billingOperations = []struct{ method, path, body string }{
	{"GET", "/api/v1/admin/plan", ""},
	{"GET", "/api/v1/admin/billing", ""},
	{"PUT", "/api/v1/admin/billing/details", `{"name":"Alta RPM","document":{"kind":"cpf","value":"52998224725"},"email":"d@x.example","acceptedTerms":true}`},
	{"POST", "/api/v1/admin/billing/plan-change/preview", `{"plan":"avancado","cycle":"monthly","version":1}`},
	{"PUT", "/api/v1/admin/billing/plan", `{"plan":"avancado","cycle":"monthly","version":1}`},
	{"DELETE", "/api/v1/admin/billing/plan-change?version=3", ""},
	{"POST", "/api/v1/admin/billing/cancel", `{"version":3}`},
	{"DELETE", "/api/v1/admin/billing/cancel?version=3", ""},
	{"GET", "/api/v1/admin/billing/invoices", ""},
	{"GET", "/api/v1/admin/billing/invoices/" + anInvoiceID + "/installments", ""},
	{"POST", "/api/v1/admin/billing/invoices/" + anInvoiceID + "/pay", `{"mode":"any"}`},
}

// billingReached is the billing use cases, each answering the use case's
// own 403 and counting the call.
type billingReached struct{ n *int }

func (u billingReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u billingReached) Plan(context.Context) (appbilling.PlanView, error) {
	return appbilling.PlanView{}, u.hit()
}
func (u billingReached) Billing(context.Context) (appbilling.View, error) {
	return appbilling.View{}, u.hit()
}
func (u billingReached) SetDetails(context.Context, appbilling.DetailsRequest) (appbilling.View, error) {
	return appbilling.View{}, u.hit()
}
func (u billingReached) PreviewChange(context.Context, billing.PlanRef) (appbilling.ChangePreviewView, error) {
	return appbilling.ChangePreviewView{}, u.hit()
}
func (u billingReached) ChangePlan(context.Context, appbilling.ChangeRequest) (appbilling.View, error) {
	return appbilling.View{}, u.hit()
}
func (u billingReached) CancelChange(context.Context, int) (appbilling.View, error) {
	return appbilling.View{}, u.hit()
}
func (u billingReached) RequestCancel(context.Context, int) (appbilling.View, error) {
	return appbilling.View{}, u.hit()
}
func (u billingReached) WithdrawCancel(context.Context, int) (appbilling.View, error) {
	return appbilling.View{}, u.hit()
}
func (u billingReached) ListInvoices(context.Context, string, int) (appbilling.InvoicePage, error) {
	return appbilling.InvoicePage{}, u.hit()
}
func (u billingReached) InstallmentLines(context.Context, shared.ID) ([]appbilling.InstallmentLineView, error) {
	return nil, u.hit()
}
func (u billingReached) Pay(context.Context, appbilling.PayRequest) (appbilling.PayView, error) {
	return appbilling.PayView{}, u.hit()
}

func billingRequest(method, path, body, token string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "k-1")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// The contract's billing operations are exactly the routes the router
// mounts for them.
func TestRouter_BillingOperationsListEveryRoute(t *testing.T) {
	t.Parallel()
	var listed []string
	for _, op := range billingOperations {
		path, _, _ := strings.Cut(op.path, "?")
		listed = append(listed, op.method+" "+strings.ReplaceAll(path, anInvoiceID, "{invoiceId}"))
	}
	var mounted []string
	for pattern := range billingRoutes(&handler.Billing{}) {
		mounted = append(mounted, pattern)
	}
	slices.Sort(listed)
	slices.Sort(mounted)
	if !slices.Equal(listed, mounted) {
		t.Errorf("billingOperations = %v\nthe router mounts %v", listed, mounted)
	}
}

// With BILLING_ENABLED off the billing routes answer 404, but only after
// authn and the store check, like every admin route (ADR 0049 C16): a
// caller learns that billing is off only after proving who it is.
func TestRouter_BillingRoutesOffStillAuthenticate(t *testing.T) {
	t.Parallel()
	for _, op := range billingOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()
			checks := 0
			rec := httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, ""))
			if rec.Code != http.StatusUnauthorized || checks != 0 {
				t.Errorf("without a token: %d after %d checks, want 401", rec.Code, checks)
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, "staff"))
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"tenant_suspended"`) {
				t.Errorf("suspended store: %d %s", rec.Code, rec.Body.String())
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, activeStores{}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, "staff"))
			if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"not_found"`) {
				t.Errorf("active store: %d %s, want 404", rec.Code, rec.Body.String())
			}
		})
	}
	rec := httptest.NewRecorder()
	adminRouter(t, &tenancyReached{}).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/asaas-billing", strings.NewReader(`{}`)))
	if rec.Code != http.StatusNotFound {
		t.Errorf("the webhook with billing off = %d, want 404", rec.Code)
	}
}

// billingRouter mounts the billing routes over billingReached, behind
// stores.
func billingRouter(t *testing.T, calls *int, stores middleware.StoreChecker, lim *countingLimiter) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	b, err := handler.NewBilling(handler.BillingDeps{UseCases: billingReached{n: calls}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), Billing: b},
		RouterOptions{Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), Stores: stores, RateLimits: routerLimits(lim)})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// With BILLING_ENABLED on every billing route reaches its use case behind
// authn, and the Dono of an unpaid store reaches every one of them (ADR
// 0049 section 8), while anyone else in it is refused before.
func TestRouter_BillingRoutesOnReachTheirUseCases(t *testing.T) {
	t.Parallel()
	for _, op := range billingOperations {
		calls := 0
		rec := httptest.NewRecorder()
		billingRouter(t, &calls, activeStores{}, &countingLimiter{}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, "staff"))
		if rec.Code != http.StatusForbidden || calls != 1 {
			t.Errorf("%s %s: %d %s after %d calls, want the use case's 403", op.method, op.path, rec.Code, rec.Body.String(), calls)
		}
		rec = httptest.NewRecorder()
		billingRouter(t, &calls, activeStores{}, &countingLimiter{}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, ""))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without a token: %d", op.method, op.path, rec.Code)
		}

		checks, before := 0, calls
		rec = httptest.NewRecorder()
		billingRouter(t, &calls, unpaid{owner: true, calls: &checks}, &countingLimiter{}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, "staff"))
		if checks != 1 || calls != before+1 {
			t.Errorf("the Dono of an unpaid store on %s %s: %d after %d checks, %d calls; want the use case", op.method, op.path, rec.Code, checks, calls-before)
		}
		rec = httptest.NewRecorder()
		billingRouter(t, &calls, unpaid{owner: false, calls: &checks}, &countingLimiter{}).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, "staff"))
		if rec.Code != http.StatusForbidden || calls != before+1 || !strings.Contains(rec.Body.String(), `"tenant_unpaid"`) {
			t.Errorf("another role of an unpaid store on %s %s: %d %s", op.method, op.path, rec.Code, rec.Body.String())
		}
	}
}

// "Pagar" has its own per-user rule, billing-pay, besides the admin
// ceiling; no other billing route counts it.
func TestRouter_BillingPayHasItsOwnRule(t *testing.T) {
	t.Parallel()
	for _, op := range billingOperations {
		calls := 0
		lim := &countingLimiter{refuseRule: map[string]bool{"billing-pay": true}}
		rec := httptest.NewRecorder()
		billingRouter(t, &calls, activeStores{}, lim).ServeHTTP(rec, billingRequest(op.method, op.path, op.body, "staff"))
		pay := strings.HasSuffix(op.path, "/pay")
		switch {
		case pay && (rec.Code != http.StatusTooManyRequests || calls != 0):
			t.Errorf("pay past billing-pay: %d after %d calls, want 429", rec.Code, calls)
		case !pay && rec.Code == http.StatusTooManyRequests:
			t.Errorf("%s %s counted billing-pay", op.method, op.path)
		}
	}
}

// gatedRouter mounts Anúncios, Interessados and Campanhas over use cases
// that count their calls, with a plan that includes none of them.
func gatedRouter(t *testing.T, calls, asked *int) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	a, err := handler.NewAds(handler.AdsDeps{UseCases: adsReached{n: calls}, Cookie: handler.NewMetaOAuthCookie(false), Log: log})
	if err != nil {
		t.Fatal(err)
	}
	l, err := handler.NewLeads(leadsReached{n: calls}, log)
	if err != nil {
		t.Fatal(err)
	}
	c, err := handler.NewCampaigns(campaignsReached{n: calls}, log)
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), Ads: a, Leads: l, Campaigns: c},
		RouterOptions{
			Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), Stores: activeStores{}, RateLimits: routerLimits(&countingLimiter{}),
			Plans: noPlan{asked: asked},
		})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// On a plan without the feature, every route of Anúncios, Interessados and
// Campanhas answers 403 plan_feature_unavailable before its use case (ADR
// 0049 section 9), but the exemptions: Hoje's count, "Apagar dados", the
// aceites and the two disconnects reach their use cases without asking.
func TestRouter_PlanGatesAdsLeadsAndCampaigns(t *testing.T) {
	t.Parallel()
	type op struct{ method, path, body string }
	var ops []op
	for _, o := range adminAdsOperations {
		ops = append(ops, op{o.method, o.path, ""})
	}
	for _, o := range adminLeadOperations {
		ops = append(ops, op(o))
	}
	for _, o := range adminCampaignOperations {
		ops = append(ops, op(o))
	}
	exempt := 0
	for _, o := range ops {
		calls, asked := 0, 0
		rec := httptest.NewRecorder()
		gatedRouter(t, &calls, &asked).ServeHTTP(rec, billingRequest(o.method, o.path, o.body, "staff"))
		if isPlanExempt(o.method, o.path) {
			exempt++
			if calls != 1 || asked != 0 {
				t.Errorf("exempt %s %s: %d after %d calls, %d plan reads; want its use case, no plan", o.method, o.path, rec.Code, calls, asked)
			}
			continue
		}
		if rec.Code != http.StatusForbidden || calls != 0 || asked != 1 || !strings.Contains(rec.Body.String(), `"plan_feature_unavailable"`) {
			t.Errorf("%s %s: %d %s after %d calls, %d plan reads; want 403 plan_feature_unavailable", o.method, o.path, rec.Code, rec.Body.String(), calls, asked)
		}
	}
	if exempt != len(planExempt) {
		t.Errorf("%d exempt routes reached, planExempt lists %d", exempt, len(planExempt))
	}
}

// idLike is an id in a request's path.
var idLike = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// isPlanExempt reports whether a request's route is in planExempt.
func isPlanExempt(method, path string) bool {
	path, _, _ = strings.Cut(path, "?")
	for _, pattern := range planExempt {
		m, p, _ := strings.Cut(pattern, " ")
		if m == method && pathParam.ReplaceAllString(p, "x") == idLike.ReplaceAllString(path, "x") {
			return true
		}
	}
	return false
}
