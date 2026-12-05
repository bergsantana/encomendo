package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// paymentsReached is an appcharge.UseCases that counts the calls that got
// through the router, and refuses each with ErrForbidden.
type paymentsReached struct {
	mu    sync.Mutex
	calls int
}

var _ appcharge.UseCases = (*paymentsReached)(nil)

func (u *paymentsReached) hit() error {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	return shared.ErrForbidden
}

func (u *paymentsReached) OpenAccount(context.Context, appcharge.OpenAccountInput) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) Account(context.Context) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) RefreshAccount(context.Context) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) SetAnticipation(context.Context, bool) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) SetInstallmentCost(context.Context, charge.InstallmentCost) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) SetAnticipationPayer(context.Context, appcharge.AnticipationPayerInput) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) AcceptTerms(context.Context, int) (appcharge.AccountView, error) {
	return appcharge.AccountView{}, u.hit()
}
func (u *paymentsReached) MonthFees(context.Context, int) ([]appcharge.MonthFeeView, error) {
	return nil, u.hit()
}
func (u *paymentsReached) UnlinkAccount(context.Context) error { return u.hit() }
func (u *paymentsReached) CreateCharge(context.Context, appcharge.CreateChargeInput) (appcharge.OrderCharge, error) {
	return appcharge.OrderCharge{}, u.hit()
}
func (u *paymentsReached) CancelCharge(context.Context, shared.ChargeID) (appcharge.OrderCharge, error) {
	return appcharge.OrderCharge{}, u.hit()
}
func (u *paymentsReached) Charges(context.Context, shared.OrderID) ([]appcharge.OrderCharge, error) {
	return nil, u.hit()
}
func (u *paymentsReached) Status(context.Context) (appcharge.StatusView, error) {
	return appcharge.StatusView{}, u.hit()
}
func (u *paymentsReached) ChargeToSend(context.Context, shared.OrderID, shared.ChargeID) (appcharge.OrderCharge, error) {
	return appcharge.OrderCharge{}, u.hit()
}
func (u *paymentsReached) Refund(context.Context, appcharge.RefundRequest) (appcharge.OrderCharge, error) {
	return appcharge.OrderCharge{}, u.hit()
}
func (u *paymentsReached) Attention(context.Context) ([]appcharge.AttentionView, error) {
	return nil, u.hit()
}

// noChargeLinks is a ChargeLinks no route reaches before its use case
// refuses.
type noChargeLinks struct{}

func (noChargeLinks) SendChargeLink(context.Context, shared.OrderID, apporder.ChargeAsk) (apporder.LinkView, error) {
	return apporder.LinkView{}, shared.ErrForbidden
}

// paymentsRouter mounts the admin and store page payment routes with the
// real middleware, or none of them: the router without them is what a
// server with ASAAS_ENABLED off builds.
func paymentsRouter(t *testing.T, uc *paymentsReached, store *storeReached, on bool) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	storePage, err := handler.NewStore(handler.StoreDeps{UseCases: store, Limiter: &countingLimiter{}, Pseudonyms: p, Photos: noSigner{}, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	h := Handlers{Health: handler.NewHealth(log, time.Second), Store: storePage}
	if on {
		if h.Payments, err = handler.NewPayments(handler.PaymentsDeps{UseCases: uc, Links: noChargeLinks{}, Log: log}); err != nil {
			t.Fatal(err)
		}
		if h.StorePayments, err = handler.NewStorePayments(handler.StorePaymentsDeps{UseCases: storePaymentsReached{uc: store}, Log: log}); err != nil {
			t.Fatal(err)
		}
		// Any admin group makes the router mount authn for the admin routes.
	}
	hosts, err := middleware.NewStoreHosts("encomendo.com.br", true, tenancy.NewSlugPolicy("admin", "api"))
	if err != nil {
		t.Fatal(err)
	}
	storefront, err := middleware.NewStorefront(storeResolver{}, hosts, log)
	if err != nil {
		t.Fatal(err)
	}
	ip := ratelimit.NewClientIP(config.DefaultTrustedProxies())
	router, err := NewRouter(log, h, RouterOptions{
		RateLimits:  middleware.NewRateLimits(&countingLimiter{}, ip, p, log),
		Authn:       middleware.NewAuthn(tokens{}, openDenylist{}, log),
		Stores:      activeStores{},
		ClientGuard: middleware.CrossOriginSelf(hosts, log),
		Storefront:  storefront,
	})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

// adminPaymentOperations are the admin routes of online payments.
var adminPaymentOperations = []struct{ method, path, body string }{
	{"GET", "/api/v1/admin/payments/account", ""},
	{"POST", "/api/v1/admin/payments/account", `{"terms":2}`},
	{"DELETE", "/api/v1/admin/payments/account", ""},
	{"POST", "/api/v1/admin/payments/account/refresh", `{}`},
	{"PUT", "/api/v1/admin/payments/account/anticipation", `{"enabled":true}`},
	{"PUT", "/api/v1/admin/payments/account/installment-cost", `{"installmentCost":"store"}`},
	{"PUT", "/api/v1/admin/payments/account/anticipation-payer", `{"payer":"client"}`},
	{"POST", "/api/v1/admin/payments/account/terms", `{"version":1}`},
	{"GET", "/api/v1/admin/payments/fees", ""},
	{"GET", "/api/v1/admin/payments/attention", ""},
	{"GET", "/api/v1/admin/orders/" + sampleID + "/charges", ""},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/charges", `{"kind":"deposit"}`},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/charges/" + sampleID + "/cancel", `{}`},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/charges/" + sampleID + "/tracking-link", `{}`},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/charges/" + sampleID + "/refund", `{"attemptId":"` + sampleID + `"}`},
}

// With ASAAS_ENABLED off the payment routes are not registered: every one,
// admin and store page, answers 404 for a valid caller and reaches nothing
// (ADR 0039 section 12), while the rest of the store page still serves.
func TestRouter_PaymentRoutesAnswer404WithAsaasOff(t *testing.T) {
	t.Parallel()

	for _, op := range adminPaymentOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()

			uc, store := &paymentsReached{}, &storeReached{}
			rec := httptest.NewRecorder()
			r := httptest.NewRequest(op.method, op.path, strings.NewReader(op.body))
			r.Header.Set("Authorization", "Bearer staff")
			r.Header.Set("Idempotency-Key", "k-1")
			paymentsRouter(t, uc, store, false).ServeHTTP(rec, r)
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("answered %d %s, want 404", rec.Code, rec.Body.String())
			}
			if uc.calls != 0 || store.calls != 0 {
				t.Errorf("%d and %d calls reached a use case", uc.calls, store.calls)
			}
		})
	}
	for _, op := range storeOperations[len(storeOperations)-4:] {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()

			uc, store := &paymentsReached{}, &storeReached{}
			rec := httptest.NewRecorder()
			paymentsRouter(t, uc, store, false).ServeHTTP(rec, storeRequest(op, storeHost, originFor(op, storeHost), ""))
			if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("answered %d %s, want 404", rec.Code, rec.Body.String())
			}
			if store.calls != 0 {
				t.Errorf("%d calls reached the store page", store.calls)
			}
		})
	}
	// The store page itself is untouched.
	store := &storeReached{}
	rec := httptest.NewRecorder()
	paymentsRouter(t, &paymentsReached{}, store, false).ServeHTTP(rec, storeRequest(storeOperations[5], storeHost, "", ""))
	if store.calls != 1 {
		t.Errorf("the tracking page answered %d without payments", rec.Code)
	}
}

// With payments on, the admin routes take staff tokens only: no token, a
// forged one and a client's are 401 and reach nothing.
func TestRouter_PaymentRoutesTakeStaffTokensOnly(t *testing.T) {
	t.Parallel()

	for _, op := range adminPaymentOperations {
		for token, wantCalls := range map[string]int{"staff": 1, "client": 0, "forged": 0, "": 0} {
			t.Run(op.method+" "+op.path+" with "+token, func(t *testing.T) {
				t.Parallel()

				uc := &paymentsReached{}
				rec := httptest.NewRecorder()
				r := httptest.NewRequest(op.method, op.path, strings.NewReader(op.body))
				r.Header.Set("Idempotency-Key", "k-1")
				if token != "" {
					r.Header.Set("Authorization", "Bearer "+token)
				}
				paymentsRouter(t, uc, &storeReached{}, true).ServeHTTP(rec, r)
				if uc.calls != wantCalls {
					t.Errorf("%d calls (answer %d %s), want %d", uc.calls, rec.Code, rec.Body.String(), wantCalls)
				}
				if wantCalls == 0 && rec.Code != http.StatusUnauthorized {
					t.Errorf("answered %d, want 401", rec.Code)
				}
			})
		}
	}
}

// The three store page writes of online payments are client writes: they
// need the store's own origin, and a call from elsewhere is refused before
// the budget or the use case, so another site cannot open a payment for a
// visitor.
func TestRouter_PaymentWritesCheckTheirOrigin(t *testing.T) {
	t.Parallel()

	for _, op := range storeOperations[len(storeOperations)-3:] {
		for name, origin := range map[string]string{"none": "", "another store": otherStore, "the admin app": adminOrigin, "conta": contaSelf} {
			t.Run(op.path+" from "+name, func(t *testing.T) {
				t.Parallel()

				store := &storeReached{}
				rec := httptest.NewRecorder()
				paymentsRouter(t, &paymentsReached{}, store, true).ServeHTTP(rec, storeRequest(op, storeHost, origin, ""))
				if rec.Code != http.StatusForbidden || store.calls != 0 {
					t.Errorf("%d, %d calls; want 403 before anything", rec.Code, store.calls)
				}
			})
		}
	}
}

// With ASAAS_ENABLED off the admin payment routes still sit behind authn and
// the suspended-store check, so a caller learns nothing before proving who it
// is: no token is 401 and a suspended store is 403, as for every admin route
// (ADR 0022); only a valid caller of an active store gets the 404.
func TestRouter_PaymentRoutesOffStillAuthenticate(t *testing.T) {
	t.Parallel()

	for _, op := range adminPaymentOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()

			checks := 0
			rec := httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, adminRequest(op.method, op.path, ""))
			if rec.Code != http.StatusUnauthorized || checks != 0 {
				t.Errorf("without a token: %d after %d checks, want 401 before any check", rec.Code, checks)
			}

			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, suspended{calls: &checks}).ServeHTTP(rec, adminRequest(op.method, op.path, "staff"))
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"tenant_suspended"`) {
				t.Errorf("suspended store: %d %s, want 403 tenant_suspended", rec.Code, rec.Body.String())
			}

			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, activeStores{}).ServeHTTP(rec, adminRequest(op.method, op.path, "staff"))
			if rec.Code != http.StatusNotFound {
				t.Errorf("active store: %d %s, want 404", rec.Code, rec.Body.String())
			}
		})
	}
}
