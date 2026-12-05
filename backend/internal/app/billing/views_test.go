package billing_test

import (
	"testing"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The days and dates Plano and the banners name come from the view, on the
// billing calendar, so the web counts none (the clock is 2027-03-10).
func TestPlan_TheCountdownsAndDates(t *testing.T) {
	t.Parallel()

	t.Run("the trial", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.subscription(billing.SubscriptionRecord{State: billing.StateTrialing, Plan: profissionalMensal, TrialEndsOn: day(t, "2027-03-20")})
		v := must[appbilling.PlanView](t)(w.svc.Plan(w.as(w.viewer)))
		if v.TrialDaysLeft == nil || *v.TrialDaysLeft != 10 || v.FirstInvoiceOn != day(t, "2027-03-20") || v.CancelDaysLeft != nil ||
			!v.SuspendedOn.IsZero() || !v.OverdueOn.IsZero() || v.Unpaid {
			t.Errorf("Plan = %+v, want 10 days of trial left and nothing else", v)
		}
	})
	t.Run("past due", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		id := w.ids.NewID()
		open := w.invoiceFor(id, billing.InvoiceRenewal, basicoMensal, "2027-03-05", "2027-04-05", "")
		w.subscription(billing.SubscriptionRecord{
			ID: id, State: billing.StatePastDue, Plan: basicoMensal, TrialEndsOn: day(t, "2027-01-16"),
			PeriodStart: day(t, "2027-03-05"), PeriodEnd: day(t, "2027-04-05"), GraceEndsOn: day(t, "2027-03-13"),
		}, open)
		v := must[appbilling.PlanView](t)(w.svc.Plan(w.as(w.staff)))
		if v.OverdueOn != day(t, "2027-03-05") || v.TrialDaysLeft != nil || !v.SuspendedOn.IsZero() {
			t.Errorf("Plan = %+v, want overdue since 2027-03-05", v)
		}
	})
	t.Run("suspended", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.suspended()
		v := must[appbilling.View](t)(w.svc.Billing(w.as(w.owner)))
		if v.SuspendedOn != day(t, "2027-03-09") || v.OverdueOn != day(t, "2027-03-01") || len(v.OpenInvoices) != 1 ||
			!v.OpenInvoices[0].Overdue || !v.Unpaid {
			t.Errorf("Billing = %+v, want suspended since 2027-03-09 for the invoice due 2027-03-01", v)
		}
	})
	t.Run("a cancel marked", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
		v := must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
		if v.CancelDaysLeft == nil || *v.CancelDaysLeft != 22 {
			t.Errorf("CancelDaysLeft = %v, want 22 to 2027-04-01", v.CancelDaysLeft)
		}
	})
}

// "Economize R$ …" is the backend's: twelve months less the yearly price.
func TestBilling_YearlySavings(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
	v := must[appbilling.View](t)(w.svc.Billing(w.as(w.owner)))
	want := map[billing.PlanRef]int64{
		basicoMensal: 0, basicoAnual: 10_000, profissionalMensal: 0, profissionalAnual: 52_000, avancadoMensal: 0, avancadoAnual: 84_000,
	}
	for _, p := range v.Plans {
		if p.YearlySaving.Cents() != want[p.Plan] {
			t.Errorf("%v saves %v, want %d cents", p.Plan, p.YearlySaving, want[p.Plan])
		}
	}
}

// Faturas says how an invoice paid in installments was paid, with its
// "Acréscimo do cartão", from the confirmed payment; and which open one is
// overdue.
func TestListInvoices_InstallmentsAndOverdue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	id := w.ids.NewID()
	byCard := w.invoiceFor(id, billing.InvoiceFirst, profissionalAnual, "2026-03-01", "2027-03-01", "2026-03-01")
	inFull := w.invoiceFor(id, billing.InvoiceRenewal, profissionalAnual, "2027-03-01", "2028-03-01", "2027-03-01")
	w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateActive, Plan: profissionalAnual, TrialEndsOn: day(t, "2026-03-01"),
		PeriodStart: day(t, "2027-03-01"), PeriodEnd: day(t, "2028-03-01"),
	}, byCard, inFull)
	w.paid(byCard, billing.PaymentInstallments, 12, 834)
	w.paid(inFull, billing.PaymentOneOff, 1, 0)

	page := must[appbilling.InvoicePage](t)(w.svc.ListInvoices(w.as(w.owner), "", 10))
	got := map[shared.ID]appbilling.InvoiceView{}
	for _, v := range page.Items {
		got[v.ID] = v
	}
	if v := got[byCard.ID()]; v.Installments != 12 || v.Surcharge.Cents() != 834 || v.Overdue || v.PaidOn != day(t, "2026-03-01") {
		t.Errorf("paid in 12x = %+v", v)
	}
	if v := got[inFull.ID()]; v.Installments != 0 || !v.Surcharge.IsZero() {
		t.Errorf("paid in full = %+v, want no installments", v)
	}
}

// A suspended store may choose a plan, as a cancelled one does: the change
// applies at once and the worker issues the unpaid period's invoice again
// at that plan (ADR 0049 section 3), so paying it reactivates the store.
func TestChangePlan_WhileSuspended(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.suspended()
	pv := must[appbilling.ChangePreviewView](t)(w.svc.PreviewChange(w.as(w.owner), basicoMensal))
	if pv.Effective != billing.EffectiveNow || !pv.Reissues || pv.Charge.Cents() != 5_000 || pv.DaysLeft != 0 || !pv.Until.IsZero() {
		t.Errorf("preview = %+v, want the invoice issued again at R$ 50,00", pv)
	}
	v := must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: basicoMensal, Key: key("k-suspended")}))
	if v.Plan != basicoMensal || v.State != billing.StateSuspended {
		t.Errorf("view = %+v", v)
	}
	w.wantEvents("billing.plan_changed", "billing.features_removed", "billing.subscription_changed")
}

// An upgrade's preview names the days its proration prices.
func TestPreviewChange_TheUpgradesDays(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.activePaid(basicoMensal, "2027-03-01", "2027-04-01")
	pv := must[appbilling.ChangePreviewView](t)(w.svc.PreviewChange(w.as(w.owner), profissionalMensal))
	if pv.Reissues || pv.DaysLeft != 22 || pv.Until != day(t, "2027-04-01") {
		t.Errorf("preview = %+v, want 22 days to 2027-04-01", pv)
	}
}

// suspended stores a Profissional mensal subscription suspended on
// 2027-03-09 for the March invoice, due 2027-03-01 and still open.
func (w *world) suspended() {
	w.t.Helper()
	id := w.ids.NewID()
	open := w.invoiceFor(id, billing.InvoiceRenewal, profissionalMensal, "2027-03-01", "2027-04-01", "")
	w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateSuspended, Plan: profissionalMensal, TrialEndsOn: day(w.t, "2027-01-16"),
		PeriodStart: day(w.t, "2027-03-01"), PeriodEnd: day(w.t, "2027-04-01"), SuspendedAt: at(w.t, "2027-03-09"),
	}, open)
}

// paid stores the confirmed payment that paid inv, in n installments with
// surcharge cents of "Acréscimo do cartão".
func (w *world) paid(inv *billing.Invoice, source billing.PaymentSource, n int, surcharge int64) {
	w.t.Helper()
	p, err := billing.RestorePayment(billing.PaymentRecord{
		Tenant: w.tenant, ID: w.ids.NewID(), Invoice: inv.ID(), Source: source, Installments: n, Amount: inv.Amount(),
		Surcharge: testkit.BRL(w.t, surcharge), State: billing.PaymentConfirmed, Method: billing.MethodCard,
		Asaas:     billing.AsaasRef{PaymentID: "pay_" + inv.ID().String(), InvoiceURL: "https://asaas.test/i"},
		CreatedAt: inv.PaidAt(), ConfirmedAt: inv.PaidAt(), Version: 1,
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.store.SeedPayment(p)
}
