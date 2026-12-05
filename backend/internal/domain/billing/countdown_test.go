package billing_test

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

func TestTrialDaysLeft_CountsTheStoresDays(t *testing.T) {
	t.Parallel()

	s := trialing(t, "2026-12-01") // ends 2026-12-15
	for _, c := range []struct {
		now  time.Time
		want int
	}{
		{at(t, "2026-12-01"), 14},
		{at(t, "2026-12-12"), 3},
		{at(t, "2026-12-15"), 0},
		{at(t, "2026-12-17"), 0},
		// 01:30 UTC on the 14th is still the 13th in Brazil.
		{time.Date(2026, 12, 14, 1, 30, 0, 0, time.UTC), 2},
	} {
		if got, ok := s.TrialDaysLeft(c.now); !ok || got != c.want {
			t.Errorf("TrialDaysLeft(%s) = %d, %v; want %d", c.now, got, ok, c.want)
		}
	}
	if _, ok := newSub(t).TrialDaysLeft(at(t, "2026-12-01")); ok {
		t.Error("a trial not started has days left")
	}
	if _, ok := active(t, basicoMensal, "2027-04-01", "2027-05-01").TrialDaysLeft(at(t, "2027-04-02")); ok {
		t.Error("an active subscription has trial days left")
	}
}

func TestCancelDaysLeft_OnlyWhilePending(t *testing.T) {
	t.Parallel()

	s := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	invs := []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "2027-04-01")}
	if _, ok := s.CancelDaysLeft(at(t, "2027-04-20")); ok {
		t.Error("days left with no cancel")
	}
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-20")))
	if got, ok := s.CancelDaysLeft(at(t, "2027-04-24")); !ok || got != 7 {
		t.Errorf("CancelDaysLeft = %d, %v; want 7 to 2027-05-01", got, ok)
	}

	gone := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	open := []*billing.Invoice{invoice(t, gone, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")}
	must(t)(gone.RequestCancel(open, dono, at(t, "2027-04-01")))
	if _, ok := gone.CancelDaysLeft(at(t, "2027-04-01")); ok || gone.State() != billing.StateCancelled {
		t.Errorf("a cancel in effect still counts down (%s)", gone.State())
	}
}

func TestSuspendedOnAndOverdueOn(t *testing.T) {
	t.Parallel()

	pastDue := restore(t, billing.SubscriptionRecord{
		State: billing.StatePastDue, Plan: avancadoMensal, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
		GraceEndsOn: day(t, "2027-04-09"),
	})
	invs := []*billing.Invoice{invoice(t, pastDue, billing.InvoiceRenewal, avancadoMensal, "2027-04-01", "2027-05-01", "")}
	if got := pastDue.OverdueOn(invs, at(t, "2027-04-03")); got.String() != "2027-04-01" {
		t.Errorf("OverdueOn = %s, want the invoice's due date", got)
	}
	if !pastDue.SuspendedOn().IsZero() {
		t.Error("a past due subscription has a suspension day")
	}

	// Suspended at 23:30 in Brazil on 2027-04-09, which is the 10th in UTC.
	suspended := restore(t, billing.SubscriptionRecord{
		State: billing.StateSuspended, Plan: avancadoMensal, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
		GraceEndsOn: day(t, "2027-04-09"), SuspendedAt: time.Date(2027, 4, 10, 2, 30, 0, 0, time.UTC),
	})
	if got := suspended.SuspendedOn(); got.String() != "2027-04-09" {
		t.Errorf("SuspendedOn = %s, want the day in Brazil", got)
	}
	invs = []*billing.Invoice{invoice(t, suspended, billing.InvoiceRenewal, avancadoMensal, "2027-04-01", "2027-05-01", "")}
	if got := suspended.OverdueOn(invs, at(t, "2027-04-20")); got.String() != "2027-04-01" {
		t.Errorf("OverdueOn while suspended = %s", got)
	}

	onTime := active(t, avancadoMensal, "2027-04-01", "2027-05-01")
	due := []*billing.Invoice{invoice(t, onTime, billing.InvoiceRenewal, avancadoMensal, "2027-04-01", "2027-05-01", "")}
	if got := onTime.OverdueOn(due, at(t, "2027-04-01")); !got.IsZero() {
		t.Errorf("an active subscription is overdue since %s", got)
	}
}

func TestInvoice_Overdue(t *testing.T) {
	t.Parallel()

	s := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	open := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
	if open.Overdue(at(t, "2027-04-01")) || !open.Overdue(at(t, "2027-04-02")) {
		t.Error("an open invoice is overdue from the day after its due date")
	}
	paid := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "2027-04-01")
	if paid.Overdue(at(t, "2027-06-01")) {
		t.Error("a paid invoice is overdue")
	}
}

func TestCatalogue_YearlySaving(t *testing.T) {
	t.Parallel()

	c := cat(t)
	want := map[billing.PlanRef]int64{
		basicoAnual: 10_000, profissionalAnual: 52_000, avancadoAnual: 84_000,
		basicoMensal: 0, profissionalMensal: 0, avancadoMensal: 0,
	}
	for ref, cents := range want {
		p, err := c.Price(ref)
		if err != nil {
			t.Fatal(err)
		}
		if got := c.YearlySaving(p); got.Cents() != cents || got.Currency() != "BRL" {
			t.Errorf("YearlySaving(%v) = %v, want %d cents", ref, got, cents)
		}
	}
}
