package billing_test

import (
	"context"
	"testing"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

func (w *world) reconcile() appbilling.ReconcileRun {
	w.t.Helper()
	return must[appbilling.ReconcileRun](w.t)(w.sys.Reconcile(w.sysCtx(), w.tenant))
}

// writes counts the calls that change something at Asaas.
func (w *world) writes() int {
	n := 0
	for _, c := range w.asaas.Calls() {
		switch c {
		case "CreateSubscription", "UpdateSubscription", "DeleteSubscription", "CancelPayment", "CancelInstallment",
			"RefundPayment", "RefundInstallment", "CreatePayment", "CreateCustomer", "UpdateCustomer":
			n++
		}
	}
	return n
}

// reconcileTwice runs Reconcile and again: the replay voids, issues and
// writes nothing.
func (w *world) reconcileTwice() appbilling.ReconcileRun {
	w.t.Helper()
	run := w.reconcile()
	writes, invoices := w.writes(), len(w.store.InvoicesOf(w.tenant))
	again := w.reconcile()
	if again.Issued != 0 || again.Voided != 0 || again.Cancelled != 0 || again.Subscription != appbilling.SubscriptionKept ||
		w.writes() != writes || len(w.store.InvoicesOf(w.tenant)) != invoices {
		w.t.Errorf("a replay did %+v, Asaas writes %v", again, w.asaas.Calls())
	}
	return run
}

// activeWithAsaas stores a paid active subscription on plan for
// [03-01, 04-01) with its renewal issued and its Asaas subscription made.
func (w *world) activeWithAsaas(plan billing.PlanRef, renewalPaid bool) (*billing.Subscription, *billing.Invoice) {
	w.t.Helper()
	id := w.ids.NewID()
	paidOn := ""
	if renewalPaid {
		paidOn = "2027-03-26"
	}
	paid := w.invoiceFor(id, billing.InvoiceRenewal, plan, "2027-03-01", "2027-04-01", "2027-03-01")
	renewal := w.invoiceFor(id, billing.InvoiceRenewal, plan, "2027-04-01", "2027-05-01", paidOn)
	asaasSub := must[string](w.t)(w.asaas.CreateSubscription(context.Background(), appbilling.SubscriptionInput{
		ExternalReference: id.String(), Cycle: plan.Cycle, AmountCents: w.price(plan).Cents(), NextDueDate: day(w.t, "2027-04-01"),
	}))
	s := w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateActive, Plan: plan, TrialEndsOn: day(w.t, "2027-01-16"),
		PeriodStart: day(w.t, "2027-03-01"), PeriodEnd: day(w.t, "2027-04-01"), AsaasSubscription: asaasSub,
	}, paid, renewal)
	return s, renewal
}

// An upgrade's unpaid renewal is voided and issued again at the new price,
// and the Asaas subscription's value follows (C22).
func TestReconcile_AnUpgradeReissuesTheRenewal(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.clock.Set(at(t, "2027-03-28"))
	s, renewal := w.activeWithAsaas(basicoMensal, false)
	must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: profissionalMensal, Key: key("up")}))
	run := w.reconcileTwice()
	if run.Voided != 1 || run.Issued != 1 || run.Subscription != appbilling.SubscriptionUpdated {
		t.Errorf("run = %+v", run)
	}
	if got := w.invoiceRec(renewal.ID()); got.State != billing.InvoiceStateVoid || got.VoidReason != billing.VoidReissued {
		t.Errorf("old renewal = %+v", got)
	}
	renewals := w.invoicesOf(billing.InvoiceRenewal)
	last := renewals[len(renewals)-1]
	if last.State != billing.InvoiceStateOpen || last.Plan != profissionalMensal || last.Amount.Cents() != 11000 || last.Due != day(t, "2027-04-01") {
		t.Errorf("new renewal = %+v", last)
	}
	if in, live := w.asaas.Subscription(s.AsaasSubscription()); !live || in.AmountCents != 11000 || in.NextDueDate != day(t, "2027-04-01") {
		t.Errorf("Asaas subscription = %+v (live %v)", in, live)
	}
}

// A cancel deletes the Asaas subscription so it stops renewing, and voids
// the unpaid renewal; keeping the subscription makes both again.
func TestReconcile_CancelAndKeep(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.clock.Set(at(t, "2027-03-28"))
	s, renewal := w.activeWithAsaas(profissionalMensal, false)
	v := must[appbilling.View](t)(w.svc.RequestCancel(w.as(w.owner), 1))
	run := w.reconcileTwice()
	if run.Subscription != appbilling.SubscriptionDeleted || run.Voided != 1 || w.sub().AsaasSubscription != "" {
		t.Fatalf("run = %+v, subscription %+v", run, w.sub())
	}
	if _, live := w.asaas.Subscription(s.AsaasSubscription()); live {
		t.Error("the Asaas subscription still renews")
	}
	if got := w.invoiceRec(renewal.ID()); got.VoidReason != billing.VoidCancelled {
		t.Errorf("renewal = %+v", got)
	}

	v = must[appbilling.View](t)(w.svc.Billing(w.as(w.owner)))
	must[appbilling.View](t)(w.svc.WithdrawCancel(w.as(w.owner), v.Version))
	run = w.reconcileTwice()
	if run.Subscription != appbilling.SubscriptionCreated || run.Issued != 1 || w.sub().AsaasSubscription == "" {
		t.Fatalf("after keeping: run %+v, subscription %+v", run, w.sub())
	}
	in, live := w.asaas.Subscription(w.sub().AsaasSubscription)
	if !live || in.NextDueDate != day(t, "2027-04-01") || in.AmountCents != 11000 || in.Cycle != billing.CycleMonthly ||
		in.ExternalReference != s.ID().String() {
		t.Errorf("Asaas subscription = %+v", in)
	}
}

// The Asaas subscription is made once the first invoice is paid, renewing
// from the period's end; a lost id is found by its reference.
func TestReconcile_MakesTheAsaasSubscriptionOnceThePeriodIsPaid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalMensal)
	if run := w.reconcile(); run.Subscription != appbilling.SubscriptionKept {
		t.Errorf("unpaid: %+v", run)
	}
	asaasID := w.paidOnce(inv)
	w.deliver(asaasID)
	w.applyEvents()
	run := w.reconcileTwice()
	if run.Subscription != appbilling.SubscriptionCreated {
		t.Fatalf("run = %+v", run)
	}
	in, live := w.asaas.Subscription(w.sub().AsaasSubscription)
	if !live || in.NextDueDate != day(t, "2027-04-10") || in.Description != "Encomendo, plano Profissional (mensal)" {
		t.Errorf("Asaas subscription = %+v", in)
	}

	lost := newWorld(t)
	s, inv2 := lost.dueToday(profissionalMensal)
	id := lost.paidOnce(inv2)
	lost.deliver(id)
	lost.applyEvents()
	made := must[string](t)(lost.asaas.CreateSubscription(context.Background(), appbilling.SubscriptionInput{ExternalReference: s.ID().String()}))
	lost.reconcile()
	if lost.sub().AsaasSubscription != made {
		t.Errorf("the lost subscription was not found: %q, calls %v", lost.sub().AsaasSubscription, lost.asaas.Calls())
	}
	n := 0
	for _, c := range lost.asaas.Calls() {
		if c == "CreateSubscription" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("CreateSubscription called %d times, want only the test's", n)
	}
}

// The pending payments of an invoice paid by another are deleted at
// Asaas.
func TestReconcile_CancelsTheOtherPendingPayments(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalAnual)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 12, "card"))
	pix := w.paidOnce(inv)
	w.deliver(pix)
	w.applyEvents()
	run := w.reconcileTwice()
	card := w.paymentFor(inv, billing.PaymentInstallments)
	if run.Cancelled != 1 || card.State != billing.PaymentCancelled {
		t.Errorf("run %+v, card payment %+v", run, card)
	}
	if at, _ := w.asaas.Payment(card.Asaas.PaymentID); at.Status != appbilling.StatusDeleted {
		t.Errorf("at Asaas = %+v", at)
	}
}

// A stray payment paid at Asaas before its webhook was applied can't be
// deleted there: Reconcile applies it instead, and it is refunded (C23).
func TestReconcile_AStrayPaidMeanwhileIsRefunded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalAnual)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 12, "card"))
	pix := w.paidOnce(inv)
	w.deliver(pix)
	w.applyEvents()
	card := w.paymentFor(inv, billing.PaymentInstallments)
	w.asaas.Pay(card.Asaas.PaymentID, billing.MethodCard, w.clock.Now())
	w.reconcile()
	if got := w.paymentFor(inv, billing.PaymentInstallments); got.State != billing.PaymentRefunded {
		t.Errorf("card payment = %+v, want refunded", got)
	}
}
