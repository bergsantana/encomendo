package billing_test

import (
	"reflect"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func change(t testing.TB, s *billing.Subscription, to billing.PlanRef, invs []*billing.Invoice, on string) (billing.Outcome, error) {
	t.Helper()
	return s.ChangePlan(cat(t), billing.ChangeInput{To: to, Invoices: invs, InvoiceID: testkit.NextID(), By: dono, Now: at(t, on)})
}

// paidMarch is a Básico mensal subscription with April 2027 ([04-01,
// 05-01), 30 days) paid.
func paidApril(t testing.TB, plan billing.PlanRef) (*billing.Subscription, []*billing.Invoice) {
	t.Helper()
	s := active(t, plan, "2027-04-01", "2027-05-01")
	return s, []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, plan, "2027-04-01", "2027-05-01", "2027-04-01")}
}

func TestChangePlan_UpgradeAtOnceWithProration(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	pv, err := s.PreviewChange(cat(t), profissionalMensal, invs, at(t, "2027-04-11"))
	if err != nil {
		t.Fatal(err)
	}
	// ADR 0049's example: day 10 of 30, 6000 × 20 ÷ 30 = R$ 40,00.
	if pv.Effective != billing.EffectiveNow || pv.EffectiveOn.String() != "2027-04-11" || pv.Amount.Cents() != 4_000 ||
		pv.Waived || pv.Reissues || pv.To.FeeBasisPoints != 70 || pv.RemovesFeatures != nil ||
		pv.DaysLeft != 20 || pv.Until.String() != "2027-05-01" {
		t.Errorf("preview = %+v", pv)
	}
	out := must(t)(change(t, s, profissionalMensal, invs, "2027-04-11"))
	if s.Plan() != profissionalMensal {
		t.Errorf("plan %v, want Profissional mensal at once", s.Plan())
	}
	inv := out.Issued
	if inv == nil || inv.Kind() != billing.InvoiceProration || inv.Amount().Cents() != 4_000 || inv.Due().String() != "2027-04-11" ||
		inv.PeriodStart().String() != "2027-04-11" || inv.PeriodEnd().String() != "2027-05-01" || inv.Plan() != profissionalMensal {
		t.Errorf("proration invoice = %+v", inv)
	}
	wantEvents(t, out, "billing.invoice_issued", "billing.plan_changed", "billing.subscription_changed")
	if e := event[billing.PlanChanged](t, out); e.From != basicoMensal || e.To != profissionalMensal || e.By != dono {
		t.Errorf("PlanChanged = %+v", e)
	}
	_, err = change(t, s, avancadoMensal, append(invs, inv), "2027-04-12")
	wantErr(t, err, billing.ErrProrationOpen)
	_, err = s.RequestCancel(append(invs, inv), dono, at(t, "2027-04-12"))
	wantErr(t, err, billing.ErrProrationOpen)
}

func TestChangePlan_UpgradeWaivedBelowTheMinimum(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, profissionalMensal)
	out := must(t)(change(t, s, avancadoMensal, invs, "2027-04-30"))
	if out.Issued != nil || s.Plan() != avancadoMensal {
		t.Errorf("issued %v, plan %v; want no invoice and Avançado at once", out.Issued, s.Plan())
	}
	pv, err := billing.Prorate(billing.ProrationInput{From: price(t, profissionalMensal), To: price(t, avancadoMensal), DaysLeft: 1, DaysInPeriod: 30})
	if err != nil || !pv.Waived {
		t.Errorf("1 of 30 days of R$ 110,00 is not waived: %+v %v", pv, err)
	}
}

func TestChangePlan_UpgradeWithTheNextPeriodPrepaid(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	invs = append(invs, invoice(t, s, billing.InvoiceRenewal, basicoMensal, "2027-05-01", "2027-06-01", "2027-04-25"))
	out := must(t)(change(t, s, profissionalMensal, invs, "2027-04-26"))
	// 6000 × 5 ÷ 30 = 1000, plus the whole 6000 for May.
	if out.Issued.Amount().Cents() != 7_000 || out.Issued.PeriodEnd().String() != "2027-06-01" {
		t.Errorf("proration %v until %s, want R$ 70,00 until June", out.Issued.Amount(), out.Issued.PeriodEnd())
	}
}

func TestChangePlan_AtThePeriodsEnd(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		from, to billing.PlanRef
		prepaid  bool
		on       string
		removes  []billing.Feature
	}{
		{"a downgrade", avancadoMensal, profissionalMensal, false, "2027-05-01", nil},
		{"to Básico", profissionalMensal, basicoMensal, false, "2027-05-01", billing.AllFeatures()},
		{"a cycle change, even up", basicoMensal, avancadoAnual, false, "2027-05-01", nil},
		{"with the next period prepaid", avancadoMensal, basicoMensal, true, "2027-06-01", billing.AllFeatures()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			s, invs := paidApril(t, c.from)
			if c.prepaid {
				invs = append(invs, invoice(t, s, billing.InvoiceRenewal, c.from, "2027-05-01", "2027-06-01", "2027-04-25"))
			}
			pv, err := s.PreviewChange(cat(t), c.to, invs, at(t, "2027-04-26"))
			if err != nil {
				t.Fatal(err)
			}
			if pv.Effective != billing.EffectivePeriodEnd || pv.EffectiveOn.String() != c.on || !pv.Amount.IsZero() ||
				!reflect.DeepEqual(pv.RemovesFeatures, c.removes) {
				t.Errorf("preview = %+v", pv)
			}
			out := must(t)(change(t, s, c.to, invs, "2027-04-26"))
			pending, ok := s.PendingChange()
			if !ok || pending.Plan != c.to || pending.EffectiveOn.String() != c.on || s.Plan() != c.from || out.Issued != nil {
				t.Errorf("pending %+v (%v), plan %v", pending, ok, s.Plan())
			}
			wantEvents(t, out, "billing.subscription_changed")
			_, err = change(t, s, c.to, invs, "2027-04-27")
			wantErr(t, err, billing.ErrPlanUnchanged)
			if out := must(t)(s.CancelChange()); !out.Changed() {
				t.Error("CancelChange changed nothing")
			}
			if _, ok := s.PendingChange(); ok {
				t.Error("the change is still pending after CancelChange")
			}
			if out := must(t)(s.CancelChange()); out.Changed() {
				t.Error("a second CancelChange changed something")
			}
		})
	}
}

func TestChangePlan_AnUnpaidPeriodChangesAtOnce(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		state billing.State
		on    string
	}{
		{"active, the invoice due today", billing.StateActive, "2027-04-01"},
		{"past due", billing.StatePastDue, "2027-04-03"},
		{"suspended", billing.StateSuspended, "2027-04-20"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			r := billing.SubscriptionRecord{
				State: c.state, Plan: avancadoMensal, PeriodStart: day(t, "2027-04-01"), PeriodEnd: day(t, "2027-05-01"),
			}
			if c.state == billing.StatePastDue {
				r.GraceEndsOn = day(t, "2027-04-09")
			}
			if c.state == billing.StateSuspended {
				r.GraceEndsOn, r.SuspendedAt = day(t, "2027-04-09"), at(t, "2027-04-09")
			}
			s := restore(t, r)
			invs := []*billing.Invoice{invoice(t, s, billing.InvoiceRenewal, avancadoMensal, "2027-04-01", "2027-05-01", "")}
			pv, err := s.PreviewChange(cat(t), basicoAnual, invs, at(t, c.on))
			if err != nil {
				t.Fatal(err)
			}
			if pv.Effective != billing.EffectiveNow || !pv.Reissues || pv.Amount.Cents() != 50_000 || pv.EffectiveOn.String() != c.on ||
				pv.DaysLeft != 0 || !pv.Until.IsZero() {
				t.Errorf("preview = %+v", pv)
			}
			out := must(t)(change(t, s, basicoAnual, invs, c.on))
			if s.Plan() != basicoAnual || s.PeriodEnd().String() != "2028-04-01" || out.Issued != nil || s.State() != c.state {
				t.Errorf("plan %v until %s, issued %v, state %s", s.Plan(), s.PeriodEnd(), out.Issued, s.State())
			}
			wantEvents(t, out, "billing.plan_changed", "billing.features_removed", "billing.subscription_changed")
		})
	}
}

func TestChangePlan_DuringTheTrialIsPending(t *testing.T) {
	t.Parallel()

	s := trialing(t, "2026-12-01")
	pv, err := s.PreviewChange(cat(t), basicoAnual, nil, at(t, "2026-12-05"))
	if err != nil || pv.Effective != billing.EffectiveTrialEnd || pv.EffectiveOn.String() != "2026-12-15" ||
		!reflect.DeepEqual(pv.RemovesFeatures, billing.AllFeatures()) {
		t.Errorf("preview = %+v, %v", pv, err)
	}
	must(t)(change(t, s, basicoAnual, nil, "2026-12-05"))
	if s.Plan() != profissionalMensal || s.State() != billing.StateTrialing {
		t.Errorf("the trial changed: %v %s", s.Plan(), s.State())
	}
	_, err = change(t, s, basicoAnual, nil, "2026-12-06")
	wantErr(t, err, billing.ErrPlanUnchanged)
	must(t)(change(t, s, avancadoMensal, nil, "2026-12-06"))
	if p, _ := s.PendingChange(); p.Plan != avancadoMensal {
		t.Errorf("pending %v, want the last choice", p.Plan)
	}
	_, err = change(t, newSub(t), basicoAnual, nil, "2026-12-06")
	wantErr(t, err, billing.ErrTrialNotStarted)
}

func TestChangePlan_Refusals(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, basicoMensal)
	_, err := change(t, s, basicoMensal, invs, "2027-04-10")
	wantErr(t, err, billing.ErrPlanUnchanged)
	_, err = change(t, s, billing.PlanRef{Key: billing.PlanAvancado, Cycle: billing.CycleMonthly, Version: 2}, invs, "2027-04-10")
	wantErr(t, err, billing.ErrPlanNotFound)
	_, err = change(t, s, billing.PlanRef{Key: "ouro", Cycle: billing.CycleMonthly, Version: 1}, invs, "2027-04-10")
	wantErr(t, err, billing.ErrPlanNotFound)

	bare := active(t, basicoMensal, "2027-04-01", "2027-05-01")
	plain, err := billing.RestoreSubscription(billing.SubscriptionRecord{
		Tenant: tenantID, ID: testkit.NextID(), State: billing.StateActive, Plan: basicoMensal,
		PeriodStart: bare.PeriodStart(), PeriodEnd: bare.PeriodEnd(), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = change(t, plain, avancadoMensal, []*billing.Invoice{invoice(t, plain, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "2027-04-01")}, "2027-04-10")
	wantErr(t, err, billing.ErrDetailsRequired)

	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	_, err = change(t, s, avancadoMensal, invs, "2027-04-11")
	wantErr(t, err, billing.ErrCancelPending)
	tr := trialing(t, "2026-12-01")
	must(t)(tr.RequestCancel(nil, dono, at(t, "2026-12-02")))
	_, err = change(t, tr, avancadoMensal, nil, "2026-12-03")
	wantErr(t, err, billing.ErrCancelPending)
}

func TestChangePlan_ReactivationAfterACancel(t *testing.T) {
	t.Parallel()

	s, invs := paidApril(t, profissionalMensal)
	must(t)(s.RequestCancel(invs, dono, at(t, "2027-04-10")))
	must(t)(s.Advance(cat(t), invs, testkit.NextID(), at(t, "2027-05-01")))
	if s.State() != billing.StateCancelled {
		t.Fatalf("state %s, want cancelled", s.State())
	}
	if _, err := s.CancelChange(); err == nil {
		t.Error("CancelChange on a cancelled subscription")
	}
	pv, err := s.PreviewChange(cat(t), basicoMensal, invs, at(t, "2027-06-10"))
	if err != nil || pv.Effective != billing.EffectiveNow || pv.Amount.Cents() != 5_000 {
		t.Errorf("preview = %+v, %v", pv, err)
	}
	out := must(t)(change(t, s, basicoMensal, invs, "2027-06-10"))
	inv := out.Issued
	if inv == nil || inv.Kind() != billing.InvoiceReactivation || inv.Due().String() != "2027-06-10" || inv.Amount().Cents() != 5_000 ||
		inv.PeriodStart().String() != "2027-06-10" || inv.PeriodEnd().String() != "2027-07-10" {
		t.Fatalf("reactivation invoice = %+v", inv)
	}
	wantEvents(t, out, "billing.invoice_issued", "billing.subscription_changed")
	invs = append(invs, inv)
	_, err = change(t, s, basicoMensal, invs, "2027-06-10")
	wantErr(t, err, billing.ErrPlanUnchanged)
	again := must(t)(change(t, s, avancadoMensal, invs, "2027-06-11"))
	if again.Issued != nil {
		t.Error("a second reactivation invoice while one is open; the worker re-issues it")
	}
	if p, _ := s.PendingChange(); p.Plan != avancadoMensal {
		t.Errorf("pending %v", p.Plan)
	}
}
