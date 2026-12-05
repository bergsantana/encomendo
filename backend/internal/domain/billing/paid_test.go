package billing_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func pastDue(t testing.TB, plan billing.PlanRef) *billing.Subscription {
	t.Helper()
	return restore(t, billing.SubscriptionRecord{
		State: billing.StatePastDue, Plan: plan, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
		GraceEndsOn: day(t, "2027-04-09"),
	})
}

func suspended(t testing.TB, plan billing.PlanRef) *billing.Subscription {
	t.Helper()
	return restore(t, billing.SubscriptionRecord{
		State: billing.StateSuspended, Plan: plan, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
		GraceEndsOn: day(t, "2027-04-09"), SuspendedAt: at(t, "2027-04-09"),
	})
}

func TestApplyPaid_PastDueBackToActive(t *testing.T) {
	t.Parallel()

	s := pastDue(t, basicoMensal)
	inv := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
	must(t)(s.ApplyPaid(cat(t), inv, []*billing.Invoice{inv}, at(t, "2027-04-05")))
	if s.State() != billing.StateActive || !s.GraceEndsOn().IsZero() || s.PeriodStart().String() != "2027-04-01" {
		t.Errorf("after paying: %s grace %s from %s; dates never move within the grace", s.State(), s.GraceEndsOn(), s.PeriodStart())
	}
}

func TestApplyPaid_PastDueWithAnotherOverdue(t *testing.T) {
	t.Parallel()

	s := pastDue(t, profissionalMensal)
	proration := invoice(t, s, billing.InvoiceProration, profissionalMensal, "2027-03-28", "2027-04-01", "")
	renewal := invoice(t, s, billing.InvoiceRenewal, profissionalMensal, "2027-04-01", "2027-05-01", "")
	invs := []*billing.Invoice{proration, renewal}
	must(t)(s.ApplyPaid(cat(t), proration, invs, at(t, "2027-04-05")))
	if s.State() != billing.StatePastDue || s.GraceEndsOn().String() != "2027-04-09" {
		t.Errorf("after paying one of two: %s grace %s", s.State(), s.GraceEndsOn())
	}
}

func TestApplyPaid_SuspendedIsReDated(t *testing.T) {
	t.Parallel()

	s := suspended(t, avancadoAnual)
	inv := invoice(t, s, billing.InvoiceRenewal, avancadoAnual, "2027-04-01", "2028-04-01", "")
	out := must(t)(s.ApplyPaid(cat(t), inv, []*billing.Invoice{inv}, at(t, "2027-04-20")))
	if s.State() != billing.StateActive || s.PeriodStart().String() != "2027-04-20" || s.PeriodEnd().String() != "2028-04-20" ||
		!s.SuspendedAt().IsZero() || !s.GraceEndsOn().IsZero() {
		t.Errorf("reactivated: %s [%s, %s)", s.State(), s.PeriodStart(), s.PeriodEnd())
	}
	if inv.PeriodStart().String() != "2027-04-20" || inv.PeriodEnd().String() != "2028-04-20" || inv.Due().String() != "2027-04-01" {
		t.Errorf("invoice re-dated to [%s, %s), due %s", inv.PeriodStart(), inv.PeriodEnd(), inv.Due())
	}
	wantEvents(t, out, "billing.invoice_paid", "billing.store_reactivated", "billing.subscription_changed")
	if len(s.Features(cat(t))) != 3 {
		t.Error("the features did not come back with the plan")
	}
}

func TestApplyPaid_SuspendedProration(t *testing.T) {
	t.Parallel()

	t.Run("the paid period still runs: active, no re-dating", func(t *testing.T) {
		t.Parallel()

		s := suspended(t, profissionalMensal)
		paid := invoice(t, s, billing.InvoiceRenewal, profissionalMensal, "2027-04-01", "2027-05-01", "2027-04-01")
		proration := invoice(t, s, billing.InvoiceProration, profissionalMensal, "2027-04-01", "2027-05-01", "")
		out := must(t)(s.ApplyPaid(cat(t), proration, []*billing.Invoice{paid, proration}, at(t, "2027-04-15")))
		if s.State() != billing.StateActive || s.PeriodStart().String() != "2027-04-01" {
			t.Errorf("%s from %s", s.State(), s.PeriodStart())
		}
		wantEvents(t, out, "billing.invoice_paid", "billing.store_reactivated", "billing.subscription_changed")
	})
	t.Run("the period ended while suspended: a new period to pay", func(t *testing.T) {
		t.Parallel()

		s := suspended(t, profissionalMensal)
		paid := invoice(t, s, billing.InvoiceRenewal, profissionalMensal, "2027-04-01", "2027-05-01", "2027-04-01")
		proration := invoice(t, s, billing.InvoiceProration, profissionalMensal, "2027-04-01", "2027-05-01", "")
		invs := []*billing.Invoice{paid, proration}
		must(t)(s.ApplyPaid(cat(t), proration, invs, at(t, "2027-05-10")))
		if s.State() != billing.StateSuspended || s.PeriodStart().String() != "2027-05-10" || s.PeriodEnd().String() != "2027-06-10" {
			t.Errorf("%s [%s, %s)", s.State(), s.PeriodStart(), s.PeriodEnd())
		}
		out := must(t)(s.Reconcile(cat(t), invs, testkit.NextID(), at(t, "2027-05-10")))
		if out.Issued == nil || out.Issued.Kind() != billing.InvoiceRenewal || out.Issued.Due().String() != "2027-05-10" {
			t.Errorf("Reconcile issued %+v, want the new period's renewal due today", out.Issued)
		}
	})
	t.Run("another invoice still overdue: stays suspended", func(t *testing.T) {
		t.Parallel()

		s := suspended(t, profissionalMensal)
		renewal := invoice(t, s, billing.InvoiceRenewal, profissionalMensal, "2027-04-01", "2027-05-01", "")
		proration := invoice(t, s, billing.InvoiceProration, profissionalMensal, "2027-03-30", "2027-04-01", "")
		must(t)(s.ApplyPaid(cat(t), proration, []*billing.Invoice{renewal, proration}, at(t, "2027-04-15")))
		if s.State() != billing.StateSuspended {
			t.Errorf("state %s", s.State())
		}
	})
}

func TestApplyPaid_ReactivationAfterACancel(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, profissionalMensal)
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-05-01")))
	inv := must(t)(change(t, s, basicoAnual, invs, "2027-06-10")).Issued
	out := must(t)(s.ApplyPaid(cat(t), inv, append(invs, inv), at(t, "2027-06-12")))
	if s.State() != billing.StateActive || s.Plan() != basicoAnual || s.PeriodStart().String() != "2027-06-12" ||
		s.PeriodEnd().String() != "2028-06-12" || s.CancelPending() {
		t.Errorf("reactivated: %s %v [%s, %s)", s.State(), s.Plan(), s.PeriodStart(), s.PeriodEnd())
	}
	if _, ok := s.Cancel(); ok {
		t.Error("the cancel fact survived the reactivation")
	}
	if _, ok := s.PendingChange(); ok {
		t.Error("the reactivation choice survived")
	}
	if inv.PeriodStart().String() != "2027-06-12" {
		t.Errorf("reactivation invoice from %s", inv.PeriodStart())
	}
	wantEvents(t, out, "billing.invoice_paid", "billing.plan_changed", "billing.features_removed", "billing.store_reactivated", "billing.subscription_changed")
	// A chargeback reopens it; paying it again is accepted.
	if err := inv.Reopen(day(t, "2027-07-01")); err != nil {
		t.Fatal(err)
	}
	must(t)(s.ApplyPaid(cat(t), inv, []*billing.Invoice{inv}, at(t, "2027-07-02")))
}

func TestApplyPaid_RefusesWhatNoLongerFits(t *testing.T) {
	t.Parallel()

	tr := trialing(t, "2026-12-01")
	other := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	s, invs := paidApril(t, basicoMensal)
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-05-01")))
	stale := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "")
	act := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	strayReactivation := invoice(t, act, billing.InvoiceReactivation, basicoMensal, "2027-03-10", "2027-04-10", "")
	cases := map[string]struct {
		s   *billing.Subscription
		inv *billing.Invoice
	}{
		"nil":                               {s, nil},
		"during the trial":                  {tr, invoice(t, tr, billing.InvoiceFirst, basicoMensal, "2026-12-15", "2027-01-15", "")},
		"another subscription's":            {s, invoice(t, other, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")},
		"already paid":                      {other, invs[0]},
		"a renewal once cancelled":          {s, stale},
		"a reactivation of no current time": {act, strayReactivation},
	}
	for name, c := range cases {
		if _, err := c.s.ApplyPaid(cat(t), c.inv, nil, at(t, "2027-05-02")); err == nil {
			t.Errorf("%s: accepted", name)
		} else {
			wantErr(t, err, billing.ErrInvoiceNotOpen)
		}
	}
	if stale.State() != billing.InvoiceStateOpen {
		t.Error("a refused invoice changed")
	}
}

func TestApplyPaid_TheNextRenewalPaidMovesAPendingCancel(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	next := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "")
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-26")))
	must(t)(s.ApplyPaid(cat(t), next, append(invs, next), at(t, "2027-04-26")))
	if fact, _ := s.Cancel(); fact.EffectiveOn.String() != "2027-06-01" {
		t.Errorf("the cancel takes effect %s; the paid May must run", fact.EffectiveOn)
	}
}

// TestApplyPaid_RefusesTheStaleInvoiceOfAChangedUnpaidPeriod: a change on an
// unpaid period applies at once and the worker issues the period's invoice
// again (Reissues, C22). The old invoice, at the old plan's price, may
// still be paid before Reconcile voids it: it no longer prices the period,
// so it pays nothing and its payment is refunded (C23). Otherwise R$ 50,00
// of Básico mensal would pay a year of Avançado anual.
func TestApplyPaid_RefusesTheStaleInvoiceOfAChangedUnpaidPeriod(t *testing.T) {
	t.Parallel()

	for name, s := range map[string]*billing.Subscription{
		"active, due today": active(t, basicoMensal, "2027-04-01", "2027-05-01"),
		"past due":          pastDue(t, basicoMensal),
	} {
		old := invoice(t, s, billing.InvoiceFirst, basicoMensal, "2027-04-01", "2027-05-01", "")
		must(t)(s.ChangePlan(cat(t), billing.ChangeInput{
			To: avancadoAnual, Invoices: []*billing.Invoice{old}, InvoiceID: testkit.NextID(), By: dono,
			Now: at(t, "2027-04-03"),
		}))
		if s.Plan() != avancadoAnual || s.PeriodEnd().String() != "2028-04-01" {
			t.Fatalf("%s: the change did not apply at once: %v until %s", name, s.Plan(), s.PeriodEnd())
		}
		if _, err := s.ApplyPaid(cat(t), old, []*billing.Invoice{old}, at(t, "2027-04-03")); err == nil {
			t.Errorf("%s: the stale R$ 50,00 invoice was accepted for a year of Avançado", name)
		} else {
			wantErr(t, err, billing.ErrInvoiceNotOpen)
		}
		if old.State() != billing.InvoiceStateOpen {
			t.Errorf("%s: the refused invoice changed to %s", name, old.State())
		}
		reissued := invoice(t, s, billing.InvoiceFirst, avancadoAnual, "2027-04-01", "2028-04-01", "")
		must(t)(s.ApplyPaid(cat(t), reissued, []*billing.Invoice{reissued}, at(t, "2027-04-03")))
		if s.State() != billing.StateActive {
			t.Errorf("%s: after paying the reissued invoice: %s", name, s.State())
		}
	}
}

// TestPayment_TheStaleInvoicesPaymentIsRefunded walks the worker's steps
// for that payment: Asaas confirms it while the old invoice is still open,
// ApplyPaid refuses the invoice, and the payment is marked for its refund
// (C23).
func TestPayment_TheStaleInvoicesPaymentIsRefunded(t *testing.T) {
	t.Parallel()

	s := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	old := invoice(t, s, billing.InvoiceFirst, basicoMensal, "2027-04-01", "2027-05-01", "")
	p, err := billing.NewPayment(billing.PaymentSpec{
		ID: testkit.NextID(), Invoice: old, Source: billing.PaymentOneOff, Installments: 1, Now: at(t, "2027-04-01"),
	})
	if err != nil {
		t.Fatal(err)
	}
	must(t)(s.ChangePlan(cat(t), billing.ChangeInput{
		To: avancadoAnual, Invoices: []*billing.Invoice{old}, InvoiceID: testkit.NextID(), By: dono, Now: at(t, "2027-04-02"),
	}))
	pays, err := p.Confirm(old, nil, billing.MethodPix, at(t, "2027-04-02"))
	if err != nil || !pays {
		t.Fatalf("Confirm on the still open invoice: %v, %v", pays, err)
	}
	if _, err := s.ApplyPaid(cat(t), old, []*billing.Invoice{old}, at(t, "2027-04-02")); !errors.Is(err, billing.ErrInvoiceNotOpen) {
		t.Fatalf("ApplyPaid of the stale invoice: %v, want ErrInvoiceNotOpen", err)
	}
	if err := p.MarkRefundDue(); err != nil || p.State() != billing.PaymentRefundDue {
		t.Errorf("the payment: %s (%v), want refund_due", p.State(), err)
	}
	if s.Plan() != avancadoAnual || old.State() != billing.InvoiceStateOpen {
		t.Errorf("after the refusal: plan %v, invoice %s", s.Plan(), old.State())
	}
}
