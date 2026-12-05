package billing_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

var (
	tenantID = shared.TenantID(testkit.NextID())
	dono     = shared.UserID(testkit.NextID())

	basicoMensal       = billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleMonthly, Version: 1}
	basicoAnual        = billing.PlanRef{Key: billing.PlanBasico, Cycle: billing.CycleYearly, Version: 1}
	profissionalMensal = billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleMonthly, Version: 1}
	profissionalAnual  = billing.PlanRef{Key: billing.PlanProfissional, Cycle: billing.CycleYearly, Version: 1}
	avancadoMensal     = billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleMonthly, Version: 1}
	avancadoAnual      = billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleYearly, Version: 1}
)

// day parses a YYYY-MM-DD date, a billing day.
func day(t testing.TB, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// at returns 10:00 in Brazil's time on day s: a worker round or a request
// on that day.
func at(t testing.TB, s string) time.Time {
	t.Helper()
	return billing.StartOf(day(t, s)).Add(10 * time.Hour)
}

func cat(t testing.TB) *billing.Catalogue { return testkit.BillingCatalogue(t) }

func price(t testing.TB, ref billing.PlanRef) shared.Money {
	t.Helper()
	p, err := cat(t).Price(ref)
	if err != nil {
		t.Fatal(err)
	}
	return p.Price
}

func tableRates(t testing.TB) charge.Rates {
	t.Helper()
	r, err := charge.NewRates([]charge.RateBand{{UpTo: 1, BasisPoints: 299}, {UpTo: 6, BasisPoints: 349}, {UpTo: 12, BasisPoints: 399}}, 49)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func details(t testing.TB) billing.Details {
	t.Helper()
	d, err := billing.ParseDetails(billing.DetailsInput{
		Name: "Alta RPM Ltda", DocumentKind: "cpf", DocumentValue: "529.982.247-25", Email: "dono@altarpm.com.br",
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func terms(t testing.TB) billing.Terms {
	return billing.Terms{Version: 2, By: dono, At: at(t, "2026-12-01")}
}

func withDetails(t testing.TB, s *billing.Subscription) *billing.Subscription {
	t.Helper()
	if err := s.SetDetails(details(t), terms(t)); err != nil {
		t.Fatal(err)
	}
	return s
}

// newSub returns a fresh subscription with its Dados de cobrança.
func newSub(t testing.TB) *billing.Subscription {
	t.Helper()
	s, err := billing.New(tenantID, testkit.NextID(), cat(t))
	if err != nil {
		t.Fatal(err)
	}
	return withDetails(t, s)
}

// trialing returns a subscription whose trial started on start (it ends 14
// days later).
func trialing(t testing.TB, start string) *billing.Subscription {
	t.Helper()
	s := newSub(t)
	if _, err := s.StartTrial(at(t, start), day(t, start), at(t, start)); err != nil {
		t.Fatal(err)
	}
	return s
}

// restore rebuilds a subscription from r, filling the tenant, id, version
// and Dados de cobrança when unset.
func restore(t testing.TB, r billing.SubscriptionRecord) *billing.Subscription {
	t.Helper()
	if r.Tenant.IsZero() {
		r.Tenant = tenantID
	}
	if r.ID.IsZero() {
		r.ID = testkit.NextID()
	}
	if r.Version == 0 {
		r.Version = 1
	}
	if r.Details.IsZero() {
		r.Details, r.Terms = details(t).Masked(), terms(t)
	}
	s, err := billing.RestoreSubscription(r)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// active returns an active subscription on plan for [start, end).
func active(t testing.TB, plan billing.PlanRef, start, end string) *billing.Subscription {
	t.Helper()
	return restore(t, billing.SubscriptionRecord{
		State: billing.StateActive, Plan: plan, TrialEndsOn: day(t, "2026-01-01"),
		PeriodStart: day(t, start), PeriodEnd: day(t, end),
	})
}

// invoice rebuilds an invoice of s; paid when paidOn is set.
func invoice(t testing.TB, s *billing.Subscription, kind billing.InvoiceKind, plan billing.PlanRef, start, end, paidOn string) *billing.Invoice {
	t.Helper()
	r := billing.InvoiceRecord{
		Tenant: s.TenantID(), ID: testkit.NextID(), Subscription: s.ID(), Kind: kind, Plan: plan,
		PeriodStart: day(t, start), PeriodEnd: day(t, end), Amount: price(t, plan), Due: day(t, start),
		State: billing.InvoiceStateOpen, IssuedAt: at(t, start).Add(-7 * 24 * time.Hour), Version: 1,
	}
	if paidOn != "" {
		r.State, r.PaidAt = billing.InvoiceStatePaid, at(t, paidOn)
	}
	inv, err := billing.RestoreInvoice(r)
	if err != nil {
		t.Fatal(err)
	}
	return inv
}

func wantErr(t testing.TB, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

// must returns a function that fails t on err, else returns out:
// must(t)(s.Advance(…)).
func must(t testing.TB) func(billing.Outcome, error) billing.Outcome {
	return func(out billing.Outcome, err error) billing.Outcome {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
}

// names returns the events' names, in order.
func names(out billing.Outcome) []string {
	var n []string
	for _, e := range out.Events {
		n = append(n, e.EventName())
	}
	return n
}

func wantEvents(t testing.TB, out billing.Outcome, want ...string) {
	t.Helper()
	if got := names(out); !reflect.DeepEqual(got, want) && (len(got) != 0 || len(want) != 0) {
		t.Errorf("events = %v, want %v", got, want)
	}
}

// event returns the first event of type E.
func event[E billing.Event](t testing.TB, out billing.Outcome) E {
	t.Helper()
	for _, e := range out.Events {
		if v, ok := e.(E); ok {
			return v
		}
	}
	var zero E
	t.Fatalf("no %T in %v", zero, names(out))
	return zero
}
