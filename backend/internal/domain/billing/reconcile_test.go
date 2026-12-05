package billing_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func reconcile(t testing.TB, s *billing.Subscription, invs []*billing.Invoice, on string) billing.Outcome {
	t.Helper()
	return must(t)(s.Reconcile(cat(t), invs, testkit.NextID(), at(t, on)))
}

func TestReconcile_AnUpgradeReissuesTheOpenRenewal(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	renewal := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "")
	invs = append(invs, renewal)
	proration := must(t)(change(t, s, profissionalMensal, invs, "2027-04-26")).Issued
	invs = append(invs, proration)
	out := reconcile(t, s, invs, "2027-04-26")
	if len(out.Voided) != 1 || out.Voided[0] != renewal || renewal.State() != billing.InvoiceStateVoid || renewal.VoidReason() != billing.VoidReissued {
		t.Fatalf("voided %v, renewal %s (%s)", out.Voided, renewal.State(), renewal.VoidReason())
	}
	if out.Issued == nil || out.Issued.Plan() != profissionalMensal || out.Issued.Amount().Cents() != 11_000 || out.Issued.Due().String() != "2027-05-01" {
		t.Errorf("re-issued %+v", out.Issued)
	}
	if proration.State() != billing.InvoiceStateOpen {
		t.Error("the proration was voided")
	}
	if again := reconcile(t, s, append(invs, out.Issued), "2027-04-26"); again.Changed() {
		t.Errorf("a replay changed something: %+v", again)
	}
}

func TestReconcile_APendingChangeAndItsWithdrawal(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, avancadoMensal)
	renewal := invoice(t, s, billing.InvoiceRenewal, avancadoMensal, "2027-05-01", "2027-06-01", "")
	invs = append(invs, renewal)
	must(t)(change(t, s, basicoMensal, invs, "2027-04-26"))
	out := reconcile(t, s, invs, "2027-04-26")
	if out.Issued == nil || out.Issued.Plan() != basicoMensal || renewal.State() != billing.InvoiceStateVoid {
		t.Fatalf("downgrade: issued %+v", out.Issued)
	}
	invs = append(invs, out.Issued)
	must(t)(s.CancelChange())
	back := reconcile(t, s, invs, "2027-04-27")
	if back.Issued == nil || back.Issued.Plan() != avancadoMensal || len(back.Voided) != 1 {
		t.Errorf("after keeping the plan: issued %+v voided %d", back.Issued, len(back.Voided))
	}
}

func TestReconcile_ACancelVoidsAndAWithdrawalIssues(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	renewal := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "")
	invs = append(invs, renewal)
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-26")))
	out := reconcile(t, s, invs, "2027-04-26")
	if renewal.VoidReason() != billing.VoidCancelled || out.Issued != nil {
		t.Errorf("cancel: renewal %s, issued %v", renewal.VoidReason(), out.Issued)
	}
	must(t)(s.WithdrawCancel(dono, at(t, "2027-04-27")))
	back := reconcile(t, s, invs, "2027-04-27")
	if back.Issued == nil || back.Issued.Kind() != billing.InvoiceRenewal || back.Issued.PeriodStart().String() != "2027-05-01" {
		t.Errorf("withdrawn within 7 days: issued %+v", back.Issued)
	}
}

func TestReconcile_ACancelAtOnceVoidsTheOpenInvoice(t *testing.T) {
	t.Parallel()

	s := pastDue(t, basicoMensal)
	inv := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
	must(t)(s.RequestCancel([]*billing.Invoice{inv}, dono, at(t, "2027-04-04")))
	out := reconcile(t, s, []*billing.Invoice{inv}, "2027-04-04")
	if inv.VoidReason() != billing.VoidCancelled || out.Issued != nil {
		t.Errorf("voided %s, issued %v", inv.VoidReason(), out.Issued)
	}
}

func TestReconcile_AChangeWhileOverdueKeepsTheDueDate(t *testing.T) {
	t.Parallel()

	s := pastDue(t, avancadoMensal)
	inv := invoice(t, s, billing.InvoiceRenewal, avancadoMensal, "2027-04-01", "2027-05-01", "")
	invs := []*billing.Invoice{inv}
	must(t)(change(t, s, basicoMensal, invs, "2027-04-04"))
	out := reconcile(t, s, invs, "2027-04-04")
	if inv.State() != billing.InvoiceStateVoid || out.Issued == nil || out.Issued.Due().String() != "2027-04-01" ||
		out.Issued.Amount().Cents() != 5_000 || out.Issued.Kind() != billing.InvoiceRenewal {
		t.Fatalf("re-issued %+v", out.Issued)
	}
	if s.GraceEndsOn().String() != "2027-04-09" {
		t.Errorf("the grace moved to %s", s.GraceEndsOn())
	}
}

func TestReconcile_TheFirstInvoiceIsReissuedAsFirst(t *testing.T) {
	t.Parallel()

	s := trialing(t, "2026-12-01")
	first := must(t)(s.EndTrial(cat(t), testkit.NextID(), at(t, "2026-12-15"))).Issued
	must(t)(change(t, s, profissionalMensal, []*billing.Invoice{first}, "2026-12-15"))
	out := reconcile(t, s, []*billing.Invoice{first}, "2026-12-15")
	if out.Issued == nil || out.Issued.Kind() != billing.InvoiceFirst || out.Issued.Amount().Cents() != 11_000 {
		t.Errorf("re-issued %+v", out.Issued)
	}
}

func TestReconcile_ReactivationFollowsTheChoice(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, profissionalMensal)
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-05-01")))
	stray := invoice(t, s, billing.InvoiceRenewal, profissionalMensal, "2027-05-01", "2027-06-01", "")
	first := must(t)(change(t, s, basicoMensal, invs, "2027-06-10")).Issued
	invs = append(invs, stray, first)
	must(t)(change(t, s, avancadoAnual, invs, "2027-06-11"))
	out := reconcile(t, s, invs, "2027-06-11")
	if stray.VoidReason() != billing.VoidCancelled || first.VoidReason() != billing.VoidReissued {
		t.Errorf("stray %s, first %s", stray.VoidReason(), first.VoidReason())
	}
	if out.Issued == nil || out.Issued.Kind() != billing.InvoiceReactivation || out.Issued.Plan() != avancadoAnual || out.Issued.Due().String() != "2027-06-11" {
		t.Errorf("re-issued %+v", out.Issued)
	}
}

func TestReconcile_SupersededAndTrialInvoices(t *testing.T) {
	t.Parallel()

	tr := trialing(t, "2026-12-01")
	odd := invoice(t, tr, billing.InvoiceFirst, basicoMensal, "2026-12-15", "2027-01-15", "")
	reconcile(t, tr, []*billing.Invoice{odd}, "2026-12-05")
	if odd.VoidReason() != billing.VoidSuperseded {
		t.Errorf("an invoice during the trial: %s", odd.VoidReason())
	}
	s := suspended(t, basicoMensal)
	current := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
	next := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "")
	old := invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", "")
	reactivation := invoice(t, s, billing.InvoiceReactivation, basicoMensal, "2027-02-01", "2027-03-01", "")
	out := reconcile(t, s, []*billing.Invoice{current, next, old, reactivation}, "2027-04-20")
	if current.State() != billing.InvoiceStateOpen || next.VoidReason() != billing.VoidSuperseded ||
		old.VoidReason() != billing.VoidSuperseded || reactivation.VoidReason() != billing.VoidSuperseded || len(out.Voided) != 3 {
		t.Errorf("suspended: current %s, next %s, old %s, reactivation %s", current.State(), next.VoidReason(), old.VoidReason(), reactivation.VoidReason())
	}
}

// A lost chargeback after an upgrade opens the period's invoice again at
// the plan it was paid at: it still fits, beside the upgrade's proration,
// so the period is not issued again at the new plan's whole price (which
// would charge the upgrade twice), and paying it is accepted.
func TestReconcile_AChargebackAfterAnUpgradeKeepsTheInvoice(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	proration := must(t)(change(t, s, profissionalMensal, invs, "2027-04-10")).Issued
	invs = append(invs, proration)
	april := invs[0]
	if err := april.Reopen(day(t, "2027-04-15")); err != nil {
		t.Fatal(err)
	}
	if out := reconcile(t, s, invs, "2027-04-15"); out.Changed() {
		t.Fatalf("the reopened invoice was voided or re-issued: %+v", out)
	}
	if _, err := s.ApplyPaid(cat(t), april, invs, at(t, "2027-04-16")); err != nil {
		t.Errorf("paying the reopened invoice: %v", err)
	}

	// Without the upgrade's proration the old plan's invoice no longer fits.
	s2, invs2 := paidApril(t, basicoMensal)
	must(t)(change(t, s2, profissionalMensal, invs2, "2027-04-10"))
	if err := invs2[0].Reopen(day(t, "2027-04-15")); err != nil {
		t.Fatal(err)
	}
	if out := reconcile(t, s2, invs2, "2027-04-15"); len(out.Voided) != 1 {
		t.Errorf("with no proration in the ledger: %+v", out)
	}
}
