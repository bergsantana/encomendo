package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	billingfake "github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The Dono's CPF in the billing tests: valid check digits, never in an
// answer or a log line whole.
const billingCPF = "529.982.247-25"

// billingFixture is the billing handlers over the real billing use cases
// and their fakes, so a role gets the use case's own 403 and Asaas's
// failures the use case's own problem. The store is the tenant of the
// other handler tests; the clock is 10:00 in Brazil on 2027-03-10.
type billingFixture struct {
	t     *testing.T
	ids   *sharedfake.IDs
	store *billingfake.Store
	asaas *billingfake.Provider
	cat   *billing.Catalogue
	h     *handler.Billing
	logs  *strings.Builder
}

func newBillingFixture(t *testing.T, enabled bool) *billingFixture {
	t.Helper()
	clock := sharedfake.NewClock(billing.StartOf(bday(t, "2027-03-10")).Add(10 * time.Hour))
	f := &billingFixture{
		t: t, ids: sharedfake.NewIDs(clock), asaas: billingfake.NewProvider(), cat: testkit.BillingCatalogue(t), logs: &strings.Builder{},
	}
	f.store = billingfake.NewStore(f.cat)
	f.store.AddStore(tenantID, billing.StartOf(bday(t, "2027-01-02")))
	rates, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := appbilling.NewService(appbilling.Deps{
		Repo: f.store, Provider: f.asaas, Idempotency: sharedfake.NewIdempotency(clock), Tx: sharedfake.NewTxManager(),
		Clock: clock, IDs: f.ids, Events: sharedfake.NewEvents(), FallbackRates: rates, Enabled: enabled,
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewJSONHandler(f.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	if f.h, err = handler.NewBilling(handler.BillingDeps{UseCases: svc, Log: log}); err != nil {
		t.Fatal(err)
	}
	return f
}

func bday(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// routes are the billing routes, as the router mounts them.
func (f *billingFixture) routes() map[string]http.HandlerFunc {
	const base = "/api/v1/admin/billing"
	b := f.h
	return map[string]http.HandlerFunc{
		"GET /api/v1/admin/plan": b.Plan, "GET " + base: b.Get, "PUT " + base + "/details": b.SetDetails,
		"POST " + base + "/plan-change/preview": b.PreviewChange, "PUT " + base + "/plan": b.ChangePlan,
		"DELETE " + base + "/plan-change": b.CancelChange, "POST " + base + "/cancel": b.RequestCancel,
		"DELETE " + base + "/cancel": b.WithdrawCancel, "GET " + base + "/invoices": b.ListInvoices,
		"GET " + base + "/invoices/{invoiceId}/installments": b.InstallmentLines,
		"POST " + base + "/invoices/{invoiceId}/pay":         b.Pay,
	}
}

// as sends a request as a member with role, with an Idempotency-Key unless
// key is "", and checks the answer against the contract.
func (f *billingFixture) as(role shared.Role, method, path, body, key string) *httptest.ResponseRecorder {
	f.t.Helper()
	h := map[string]string{}
	if key != "" {
		h["Idempotency-Key"] = key
	}
	return serveWith(f.t, f.routes(), puRequest{caller: staffIn(f.t, role), method: method, path: path, body: body, headers: h})
}

func (f *billingFixture) owner(method, path, body, key string) *httptest.ResponseRecorder {
	f.t.Helper()
	return f.as(shared.RoleOwner, method, path, body, key)
}

// trialing stores a subscription on its trial, Profissional mensal, ending
// on 2027-03-20, with no Dados de cobrança.
func (f *billingFixture) trialing() {
	f.t.Helper()
	s, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: tenantID, ID: f.ids.NewID(), Version: 1, State: billing.StateTrialing,
		Plan: billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleMonthly, Version: 1}, TrialEndsOn: bday(f.t, "2027-03-20"),
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store.Seed(s, time.Time{})
}

// yearlyDue stores an active Profissional anual subscription whose first
// invoice is due today, with the Dados de cobrança at the fake Asaas, and
// returns that invoice's id.
func (f *billingFixture) yearlyDue() shared.ID {
	f.t.Helper()
	_, inv := f.yearly()
	return inv.ID()
}

// yearly is yearlyDue, returning the subscription and the invoice.
func (f *billingFixture) yearly() (*billing.Subscription, *billing.Invoice) {
	f.t.Helper()
	plan := billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleYearly, Version: 1}
	price, err := f.cat.Price(plan)
	if err != nil {
		f.t.Fatal(err)
	}
	sub, start, end := f.ids.NewID(), bday(f.t, "2027-03-10"), bday(f.t, "2028-03-10")
	inv, err := billing.RestoreInvoice(billing.InvoiceRecord{
		Tenant: tenantID, ID: f.ids.NewID(), Subscription: sub, Kind: billing.InvoiceFirst, Plan: plan, PeriodStart: start,
		PeriodEnd: end, Amount: price.Price, Due: start, State: billing.InvoiceStateOpen, IssuedAt: billing.StartOf(start), Version: 1,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	customer, err := f.asaas.CreateCustomer(context.Background(), appbilling.CustomerInput{Name: "Alta RPM", Email: "dono@altarpm.example"})
	if err != nil {
		f.t.Fatal(err)
	}
	s, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: tenantID, ID: sub, Version: 1, State: billing.StateActive, Plan: plan, TrialEndsOn: start, PeriodStart: start, PeriodEnd: end,
		Details: billing.MaskedDetails{Name: "Alta RPM", Email: "dono@altarpm.example", Document: "***.982.247-**"},
		Terms:   billing.Terms{Version: 1, By: userID, At: billing.StartOf(start)}, AsaasCustomer: customer,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store.Seed(s, s.NextActionAt([]*billing.Invoice{inv}), inv)
	return s, inv
}

func billingBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("answer %d is not JSON: %s", rec.Code, rec.Body.String())
	}
	return out
}

func billingCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p respond.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("answer %d is not a problem: %s", rec.Code, rec.Body.String())
	}
	return p.Code
}

const detailsBody = `{"name":"Alta RPM Ltda","document":{"kind":"cpf","value":"` + billingCPF + `"},"email":"dono@altarpm.example","acceptedTerms":true}`

// The Dono's way through Configurações › Plano during the trial: the plan
// every role reads, the Dados de cobrança, a plan chosen for the trial's
// end and withdrawn, a cancel asked and withdrawn. Each answer fits the
// contract, and the CPF never comes back whole.
func TestBilling_TrialFlow(t *testing.T) {
	t.Parallel()
	f := newBillingFixture(t, true)
	f.trialing()

	rec := f.as(shared.RoleViewer, "GET", "/api/v1/admin/plan", "", "")
	if got := billingBody(t, rec); rec.Code != 200 || got["state"] != "trialing" || got["trialEndsAt"] != "2027-03-20" || got["plan"] != "profissional" {
		t.Fatalf("plan: %d %v", rec.Code, got)
	}
	rec = f.owner("GET", "/api/v1/admin/billing", "", "")
	got := billingBody(t, rec)
	if plans, _ := got["plans"].([]any); rec.Code != 200 || len(plans) != 6 || got["details"] != nil {
		t.Fatalf("billing: %d %v", rec.Code, got)
	}

	rec = f.owner("PUT", "/api/v1/admin/billing/plan", `{"plan":"basico","cycle":"monthly","version":1}`, "k-early")
	if rec.Code != http.StatusConflict || billingCode(t, rec) != "billing_details_required" {
		t.Errorf("a plan before the details: %d %s", rec.Code, rec.Body.String())
	}

	rec = f.owner("PUT", "/api/v1/admin/billing/details", detailsBody, "k-details")
	got = billingBody(t, rec)
	if d, _ := got["details"].(map[string]any); rec.Code != 200 || d == nil || d["document"] == "" || got["termsAccepted"] == float64(0) {
		t.Fatalf("details: %d %v", rec.Code, got)
	}
	if strings.Contains(rec.Body.String(), "52998224725") || strings.Contains(rec.Body.String(), billingCPF) ||
		strings.Contains(f.logs.String(), "982.247") {
		t.Errorf("the whole CPF came back or was logged: %s", rec.Body.String())
	}

	rec = f.owner("POST", "/api/v1/admin/billing/plan-change/preview", `{"plan":"basico","cycle":"monthly","version":1}`, "")
	if got = billingBody(t, rec); rec.Code != 200 || got["effective"] != "trial_end" || got["removesFeatures"] == nil {
		t.Fatalf("preview: %d %v", rec.Code, got)
	}
	rec = f.owner("PUT", "/api/v1/admin/billing/plan", `{"plan":"basico","cycle":"monthly","version":1}`, "k-plan")
	got = billingBody(t, rec)
	if p, _ := got["pendingChange"].(map[string]any); rec.Code != 200 || p == nil || p["plan"] != "basico" {
		t.Fatalf("change: %d %v", rec.Code, got)
	}
	version := strconv.Itoa(int(got["version"].(float64)))
	rec = f.owner("DELETE", "/api/v1/admin/billing/plan-change?version="+version, "", "")
	if got = billingBody(t, rec); rec.Code != 200 || got["pendingChange"] != nil {
		t.Fatalf("keep the plan: %d %v", rec.Code, got)
	}

	version = strconv.Itoa(int(got["version"].(float64)))
	rec = f.owner("POST", "/api/v1/admin/billing/cancel", `{"version":`+version+`}`, "")
	if got = billingBody(t, rec); rec.Code != 200 || got["cancelOn"] != "2027-03-20" {
		t.Fatalf("cancel: %d %v", rec.Code, got)
	}
	version = strconv.Itoa(int(got["version"].(float64)))
	rec = f.owner("DELETE", "/api/v1/admin/billing/cancel?version="+version, "", "")
	if got = billingBody(t, rec); rec.Code != 200 || got["cancelOn"] != nil {
		t.Fatalf("keep the subscription: %d %v", rec.Code, got)
	}

	rec = f.owner("GET", "/api/v1/admin/billing/invoices?limit=10", "", "")
	if got = billingBody(t, rec); rec.Code != 200 || got["items"] == nil {
		t.Fatalf("invoices: %d %v", rec.Code, got)
	}
}

// A yearly invoice: its 12x lines with the "Acréscimo do cartão", and
// "Pagar" in full or in 12x, priced on the server.
func TestBilling_PayAYearlyInvoice(t *testing.T) {
	t.Parallel()
	f := newBillingFixture(t, true)
	inv := f.yearlyDue().String()
	base := "/api/v1/admin/billing/invoices/" + inv

	rec := f.owner("GET", base+"/installments", "", "")
	got := billingBody(t, rec)
	items, _ := got["items"].([]any)
	if rec.Code != 200 || len(items) != 12 {
		t.Fatalf("lines: %d %v", rec.Code, got)
	}
	if last := items[11].(map[string]any); last["totalCents"] != float64(80834) || last["surchargeCents"] != float64(834) {
		t.Errorf("12x = %v, want R$ 808,34 with R$ 8,34 of acréscimo", last)
	}

	rec = f.owner("POST", base+"/pay", `{"mode":"card_installments","installments":12}`, "k-12x")
	if got = billingBody(t, rec); rec.Code != 200 || got["totalCents"] != float64(80834) || got["invoiceUrl"] == "" {
		t.Fatalf("pay 12x: %d %v", rec.Code, got)
	}
	rec = f.owner("POST", base+"/pay", `{"mode":"any"}`, "k-any")
	if got = billingBody(t, rec); rec.Code != 200 || got["totalCents"] != float64(80000) || got["surchargeCents"] != float64(0) {
		t.Fatalf("pay: %d %v", rec.Code, got)
	}
}

// The refusals reach the Dono with the codes of ADR 0049 section 13.
func TestBilling_Refusals(t *testing.T) {
	t.Parallel()
	f := newBillingFixture(t, true)
	inv := f.yearlyDue().String()
	pay := "/api/v1/admin/billing/invoices/" + inv + "/pay"
	for _, c := range []struct {
		name, method, path, body, key string
		status                        int
		code                          string
	}{
		{"pay without a key", "POST", pay, `{"mode":"any"}`, "", 400, "idempotency_key_required"},
		{"details without a key", "PUT", "/api/v1/admin/billing/details", detailsBody, "", 400, "idempotency_key_required"},
		{"12x without a count", "POST", pay, `{"mode":"card_installments"}`, "k1", 400, "invalid"},
		{"13x", "POST", pay, `{"mode":"card_installments","installments":13}`, "k2", 400, "invalid"},
		{"an amount sent", "POST", pay, `{"mode":"any","amountCents":1}`, "k3", 400, "invalid"},
		{"an unknown plan", "POST", "/api/v1/admin/billing/plan-change/preview", `{"plan":"ouro","cycle":"monthly","version":1}`, "", 400, "invalid"},
		{"no version", "DELETE", "/api/v1/admin/billing/cancel", "", "", 400, "invalid"},
		{"a bad cursor limit", "GET", "/api/v1/admin/billing/invoices?limit=0", "", "", 400, "invalid"},
		{"the same plan", "PUT", "/api/v1/admin/billing/plan", `{"plan":"profissional","cycle":"yearly","version":1}`, "k4", 409, "plan_unchanged"},
		{"an old catalogue version", "POST", "/api/v1/admin/billing/plan-change/preview", `{"plan":"avancado","cycle":"yearly","version":9}`, "", 404, "not_found"},
		{"an invoice of no one", "GET", "/api/v1/admin/billing/invoices/01936d1e-8b5a-7c2e-9f3a-0000000000ff/installments", "", "", 404, "not_found"},
		{"a stale version", "POST", "/api/v1/admin/billing/cancel", `{"version":7}`, "", 409, "version_conflict"},
	} {
		rec := f.owner(c.method, c.path, c.body, c.key)
		if rec.Code != c.status || billingCode(t, rec) != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}
	f.asaas.Fail("CreatePayment", appbilling.ErrProviderUnavailable)
	if rec := f.owner("POST", pay, `{"mode":"any"}`, "k-down"); rec.Code != 503 || billingCode(t, rec) != "provider_unavailable" {
		t.Errorf("Asaas down: %d %s", rec.Code, rec.Body.String())
	}
}

// Configurações › Plano is the Dono's (billing:manage); the plan alone is
// every role's (settings:read).
func TestBilling_RolesAndSwitch(t *testing.T) {
	t.Parallel()
	f := newBillingFixture(t, true)
	f.trialing()
	for _, role := range []shared.Role{shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		if rec := f.as(role, "GET", "/api/v1/admin/billing", "", ""); rec.Code != 403 || billingCode(t, rec) != "forbidden" {
			t.Errorf("billing as %s: %d", role, rec.Code)
		}
		if rec := f.as(role, "GET", "/api/v1/admin/plan", "", ""); rec.Code != 200 {
			t.Errorf("plan as %s: %d", role, rec.Code)
		}
	}
	off := newBillingFixture(t, false)
	off.trialing()
	for _, path := range []string{"/api/v1/admin/plan", "/api/v1/admin/billing"} {
		if rec := off.owner("GET", path, "", ""); rec.Code != 404 || billingCode(t, rec) != "not_found" {
			t.Errorf("%s with billing off: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

func TestNewBilling_NeedsItsDependencies(t *testing.T) {
	t.Parallel()
	if _, err := handler.NewBilling(handler.BillingDeps{}); err == nil {
		t.Error("NewBilling accepted no use cases")
	}
	if !errors.Is(appbilling.ErrBillingOff, shared.ErrNotFound) {
		t.Error("billing off must read as not found")
	}
}

// The days, dates and amounts the web shows come in the answers, so it
// works out none (CLAUDE.md): the trial's countdown, the yearly savings,
// an upgrade's days, a suspended store's dates and a change that reissues
// its invoice, and an invoice paid in installments.
func TestBilling_TheFieldsTheWebShows(t *testing.T) {
	t.Parallel()

	t.Run("the trial and the cards", func(t *testing.T) {
		t.Parallel()
		f := newBillingFixture(t, true)
		f.trialing()
		got := billingBody(t, f.as(shared.RoleStaff, "GET", "/api/v1/admin/plan", "", ""))
		if got["trialDaysLeft"] != float64(10) || got["firstInvoiceOn"] != "2027-03-20" || got["unpaid"] != false {
			t.Errorf("plan = %v", got)
		}
		savings := map[string]any{}
		for _, p := range billingBody(t, f.owner("GET", "/api/v1/admin/billing", "", ""))["plans"].([]any) {
			offer := p.(map[string]any)
			savings[offer["plan"].(string)+"/"+offer["cycle"].(string)] = offer["yearlySavingCents"]
		}
		want := map[string]any{
			"basico/yearly": float64(10_000), "profissional/yearly": float64(52_000), "avancado/yearly": float64(84_000),
			"basico/monthly": nil, "profissional/monthly": nil, "avancado/monthly": nil,
		}
		for k, v := range want {
			if savings[k] != v {
				t.Errorf("%s saves %v, want %v", k, savings[k], v)
			}
		}
	})
	t.Run("suspended", func(t *testing.T) {
		t.Parallel()
		f := newBillingFixture(t, true)
		f.suspended()
		got := billingBody(t, f.owner("GET", "/api/v1/admin/billing", "", ""))
		inv, _ := got["openInvoices"].([]any)
		if got["suspendedOn"] != "2027-03-09" || got["overdueOn"] != "2027-03-01" || got["unpaid"] != true ||
			len(inv) != 1 || inv[0].(map[string]any)["overdue"] != true {
			t.Errorf("billing = %v", got)
		}
		rec := f.owner("POST", "/api/v1/admin/billing/plan-change/preview", `{"plan":"basico","cycle":"monthly","version":1}`, "")
		if got = billingBody(t, rec); rec.Code != 200 || got["reissues"] != true || got["chargeCents"] != float64(5_000) || got["daysLeft"] != nil {
			t.Errorf("preview: %d %v", rec.Code, got)
		}
		rec = f.owner("PUT", "/api/v1/admin/billing/plan", `{"plan":"basico","cycle":"monthly","version":1}`, "k-suspended")
		if got = billingBody(t, rec); rec.Code != 200 || got["plan"] != "basico" || got["state"] != "suspended" {
			t.Errorf("change: %d %v", rec.Code, got)
		}
	})
	t.Run("an upgrade's days", func(t *testing.T) {
		t.Parallel()
		f := newBillingFixture(t, true)
		f.payInstallments(12, 834)
		rec := f.owner("POST", "/api/v1/admin/billing/plan-change/preview", `{"plan":"avancado","cycle":"yearly","version":1}`, "")
		if got := billingBody(t, rec); rec.Code != 200 || got["reissues"] != false || got["daysLeft"] != float64(366) || got["until"] != "2028-03-10" {
			t.Errorf("preview: %d %v", rec.Code, got)
		}
		page := billingBody(t, f.owner("GET", "/api/v1/admin/billing/invoices", "", ""))
		item := page["items"].([]any)[0].(map[string]any)
		if item["installments"] != float64(12) || item["surchargeCents"] != float64(834) || item["overdue"] != false || item["paidOn"] != "2027-03-10" {
			t.Errorf("invoice = %v", item)
		}
	})
}

// suspended stores a Profissional mensal subscription suspended on
// 2027-03-09 for its March invoice, due 2027-03-01 and still open.
func (f *billingFixture) suspended() {
	f.t.Helper()
	plan := billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleMonthly, Version: 1}
	price, err := f.cat.Price(plan)
	if err != nil {
		f.t.Fatal(err)
	}
	sub, start, end := f.ids.NewID(), bday(f.t, "2027-03-01"), bday(f.t, "2027-04-01")
	inv, err := billing.RestoreInvoice(billing.InvoiceRecord{
		Tenant: tenantID, ID: f.ids.NewID(), Subscription: sub, Kind: billing.InvoiceRenewal, Plan: plan, PeriodStart: start,
		PeriodEnd: end, Amount: price.Price, Due: start, State: billing.InvoiceStateOpen, IssuedAt: billing.StartOf(start), Version: 1,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	s, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: tenantID, ID: sub, Version: 1, State: billing.StateSuspended, Plan: plan, TrialEndsOn: bday(f.t, "2027-01-16"),
		PeriodStart: start, PeriodEnd: end, GraceEndsOn: bday(f.t, "2027-03-09"), SuspendedAt: billing.StartOf(bday(f.t, "2027-03-09")).Add(10 * time.Hour),
		Details: billing.MaskedDetails{Name: "Alta RPM", Email: "dono@altarpm.example", Document: "***.982.247-**"},
		Terms:   billing.Terms{Version: 2, By: userID, At: billing.StartOf(start)}, AsaasCustomer: "cus_1",
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store.Seed(s, s.NextActionAt([]*billing.Invoice{inv}), inv)
}

// payInstallments stores yearly's subscription with its first invoice
// paid today by a confirmed card payment in n installments, with surcharge
// cents of "Acréscimo do cartão".
func (f *billingFixture) payInstallments(n int, surcharge int64) {
	f.t.Helper()
	sub, open := f.yearly()
	paidAt := billing.StartOf(open.Due()).Add(11 * time.Hour)
	inv, err := billing.RestoreInvoice(billing.InvoiceRecord{
		Tenant: tenantID, ID: open.ID(), Subscription: sub.ID(), Kind: open.Kind(), Plan: open.Plan(), PeriodStart: open.PeriodStart(),
		PeriodEnd: open.PeriodEnd(), Amount: open.Amount(), Due: open.Due(), State: billing.InvoiceStatePaid, PaidAt: paidAt,
		IssuedAt: open.IssuedAt(), Version: 2,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store.Seed(sub, sub.NextActionAt([]*billing.Invoice{inv}), inv)
	p, err := billing.RestorePayment(billing.PaymentRecord{
		Tenant: tenantID, ID: f.ids.NewID(), Invoice: inv.ID(), Source: billing.PaymentInstallments, Installments: n, Amount: inv.Amount(),
		Surcharge: testkit.BRL(f.t, surcharge), State: billing.PaymentConfirmed, Method: billing.MethodCard,
		Asaas:     billing.AsaasRef{PaymentID: "pay_1", InstallmentID: "ins_1", InvoiceURL: "https://asaas.test/i"},
		CreatedAt: paidAt, ConfirmedAt: paidAt, Version: 1,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	f.store.SeedPayment(p)
}
