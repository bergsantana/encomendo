package billing_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

var (
	basicoMensal       = billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 1}
	basicoAnual        = billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleYearly, Version: 1}
	profissionalMensal = billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleMonthly, Version: 1}
	profissionalAnual  = billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleYearly, Version: 1}
	avancadoMensal     = billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleMonthly, Version: 1}
	avancadoAnual      = billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleYearly, Version: 1}
)

// world is the billing services over fakes, on a store made on 2027-01-02,
// with billing live since 2027-02-01 and the clock at 10:00 in Brazil on
// 2027-03-10.
type world struct {
	t      *testing.T
	clock  *sharedfake.Clock
	ids    *sharedfake.IDs
	tx     *sharedfake.TxManager
	events *sharedfake.Events
	store  *fake.Store
	asaas  *fake.Provider
	cat    *billing.Catalogue
	svc    *appbilling.Service
	sys    *appbilling.System
	rates  charge.Rates
	tenant shared.TenantID

	owner, admin, staff, viewer, system shared.Principal
}

func newWorld(t *testing.T) *world { return newWorldWith(t, true) }

func newWorldWith(t *testing.T, enabled bool) *world {
	t.Helper()
	clock := sharedfake.NewClock(at(t, "2027-03-10"))
	ids := sharedfake.NewIDs(clock)
	w := &world{
		t: t, clock: clock, ids: ids, tx: sharedfake.NewTxManager(), events: sharedfake.NewEvents(),
		asaas: fake.NewProvider(), cat: testkit.BillingCatalogue(t), rates: tableRates(t), tenant: shared.TenantID(ids.NewID()),
	}
	w.store = fake.NewStore(w.cat)
	w.store.AddStore(w.tenant, at(t, "2027-01-02"))
	d := appbilling.Deps{
		Repo: w.store, Provider: w.asaas, Idempotency: sharedfake.NewIdempotency(clock), Tx: w.tx, Clock: clock, IDs: ids,
		Events: w.events, FallbackRates: w.rates, Enabled: enabled, Inbox: w.store, Parse: parseBody,
		LiveSince: day(t, "2027-02-01"), Webhook: appbilling.WebhookInput{URL: "https://api.encomendo.test/api/v1/webhooks/asaas-billing", Email: "ops@encomendo.test"},
	}
	var err error
	if w.svc, err = appbilling.NewService(d); err != nil {
		t.Fatal(err)
	}
	if w.sys, err = appbilling.NewSystem(d); err != nil {
		t.Fatal(err)
	}
	w.owner, w.admin, w.staff, w.viewer = w.principal(shared.RoleOwner), w.principal(shared.RoleAdmin), w.principal(shared.RoleStaff), w.principal(shared.RoleViewer)
	if w.system, err = shared.NewSystemPrincipal(w.tenant); err != nil {
		t.Fatal(err)
	}
	return w
}

// parseBody is the webhook parser of the tests: a body is "payment:{id}",
// "other", or anything else, which is no event.
func parseBody(body []byte) (appbilling.WebhookEvent, error) {
	s := string(body)
	switch {
	case s == "other":
		return appbilling.WebhookEvent{}, nil
	case len(s) > 8 && s[:8] == "payment:":
		return appbilling.WebhookEvent{Kind: appbilling.WebhookPayment, PaymentID: s[8:]}, nil
	}
	return appbilling.WebhookEvent{}, errors.New("no event")
}

func (w *world) principal(role shared.Role) shared.Principal {
	p, err := shared.NewBackofficePrincipal(shared.UserID(w.ids.NewID()), w.tenant, role)
	if err != nil {
		w.t.Fatal(err)
	}
	return p
}

func (w *world) as(p shared.Principal) context.Context {
	return authz.WithPrincipal(context.Background(), p)
}

func (w *world) sysCtx() context.Context { return w.as(w.system) }

// key is an Idempotency-Key of the owner's request.
func key(k string) appshared.IdempotencyKey {
	return appshared.IdempotencyKey{Key: k, RequestHash: sha256.Sum256([]byte(k))}
}

func day(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// at is 10:00 in Brazil's time on day s.
func at(t testing.TB, s string) time.Time {
	t.Helper()
	return billing.StartOf(day(t, s)).Add(10 * time.Hour)
}

func tableRates(t testing.TB) charge.Rates {
	t.Helper()
	r, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (w *world) price(ref billing.PlanRef) shared.Money {
	w.t.Helper()
	p, err := w.cat.Price(ref)
	if err != nil {
		w.t.Fatal(err)
	}
	return p.Price
}

// customer registers the store's customer at the fake Asaas.
func (w *world) customer() string {
	w.t.Helper()
	doc, err := customer.ParseDocument("document", "cpf", "529.982.247-25")
	if err != nil {
		w.t.Fatal(err)
	}
	id, err := w.asaas.CreateCustomer(context.Background(), appbilling.CustomerInput{Name: "Alta RPM", Document: doc, Email: "dono@altarpm.example"})
	if err != nil {
		w.t.Fatal(err)
	}
	return id
}

// subscription stores a subscription built from r, with the store's
// tenant, an id, version 1 and, unless r says otherwise, the Dados de
// cobrança and a customer at the fake Asaas.
func (w *world) subscription(r billing.SubscriptionRecord, invoices ...*billing.Invoice) *billing.Subscription {
	w.t.Helper()
	r.Tenant, r.Version = w.tenant, 1
	if r.ID.IsZero() {
		r.ID = w.ids.NewID()
	}
	if r.Details.IsZero() && r.State != billing.StateTrialing {
		r.Details = billing.MaskedDetails{Name: "Alta RPM", Email: "dono@altarpm.example", Document: "***.982.247-**"}
		r.Terms = billing.Terms{Version: 1, By: w.owner.UserID(), At: at(w.t, "2027-02-01")}
		r.AsaasCustomer = w.customer()
	}
	s, err := billing.RestoreSubscription(r)
	if err != nil {
		w.t.Fatal(err)
	}
	w.store.Seed(s, s.NextActionAt(invoices), invoices...)
	return s
}

// invoice builds an invoice of s for [start, end), due on start; paid on
// paidOn when set.
func (w *world) invoice(s *billing.Subscription, kind billing.InvoiceKind, plan billing.PlanRef, start, end, paidOn string) *billing.Invoice {
	w.t.Helper()
	return w.invoiceFor(s.ID(), kind, plan, start, end, paidOn)
}

// activePaid stores an active subscription on plan for [start, end) whose
// period's invoice is paid, and returns it with that invoice.
func (w *world) activePaid(plan billing.PlanRef, start, end string) (*billing.Subscription, *billing.Invoice) {
	w.t.Helper()
	id := w.ids.NewID()
	inv := w.invoiceFor(id, billing.InvoiceRenewal, plan, start, end, start)
	s := w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateActive, Plan: plan, TrialEndsOn: day(w.t, "2027-01-16"),
		PeriodStart: day(w.t, start), PeriodEnd: day(w.t, end),
	}, inv)
	return s, inv
}

// invoiceFor is invoice for a subscription id not stored yet.
func (w *world) invoiceFor(sub shared.ID, kind billing.InvoiceKind, plan billing.PlanRef, start, end, paidOn string) *billing.Invoice {
	w.t.Helper()
	r := billing.InvoiceRecord{
		Tenant: w.tenant, ID: w.ids.NewID(), Subscription: sub, Kind: kind, Plan: plan, PeriodStart: day(w.t, start),
		PeriodEnd: day(w.t, end), Amount: w.price(plan), Due: day(w.t, start), State: billing.InvoiceStateOpen,
		IssuedAt: at(w.t, start).Add(-7 * 24 * time.Hour), Version: 1,
	}
	if paidOn != "" {
		r.State, r.PaidAt = billing.InvoiceStatePaid, at(w.t, paidOn)
	}
	inv, err := billing.RestoreInvoice(r)
	if err != nil {
		w.t.Fatal(err)
	}
	return inv
}

// sub returns the stored subscription.
func (w *world) sub() billing.SubscriptionRecord {
	w.t.Helper()
	r, _, ok := w.store.SubscriptionOf(w.tenant)
	if !ok {
		w.t.Fatal("no subscription stored")
	}
	return r
}

// next returns the stored next action.
func (w *world) next() time.Time {
	w.t.Helper()
	_, n, _ := w.store.SubscriptionOf(w.tenant)
	return n
}

// invoicesOf returns the stored invoices of kind, oldest issued first.
func (w *world) invoicesOf(kind billing.InvoiceKind) []billing.InvoiceRecord {
	var out []billing.InvoiceRecord
	for _, r := range w.store.InvoicesOf(w.tenant) {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

func (w *world) invoiceRec(id shared.ID) billing.InvoiceRecord {
	w.t.Helper()
	for _, r := range w.store.InvoicesOf(w.tenant) {
		if r.ID == id {
			return r
		}
	}
	w.t.Fatalf("invoice %s not stored", id)
	return billing.InvoiceRecord{}
}

func (w *world) payments() []billing.PaymentRecord { return w.store.PaymentsOf(w.tenant) }

// names returns the names of the events published so far.
func (w *world) names() []string { return w.events.Names() }

func (w *world) wantEvents(want ...string) {
	w.t.Helper()
	got := w.names()
	for _, n := range want {
		if !slices.Contains(got, n) {
			w.t.Errorf("events = %v, want %s among them", got, n)
		}
	}
}

func wantErr(t testing.TB, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func wantField(t testing.TB, err error, field string) {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want a ValidationError on %s", err, field)
	}
	for _, f := range ve.Fields {
		if f.Field == field {
			return
		}
	}
	t.Fatalf("err = %v, want a field error on %s", err, field)
}

// scopes returns whether a WithinTx ran in the store's system scope.
func (w *world) ranAsSystem() bool {
	for _, s := range w.tx.Scopes() {
		if s.System && s.TenantID == w.tenant {
			return true
		}
	}
	return false
}
