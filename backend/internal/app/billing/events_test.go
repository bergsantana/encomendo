package billing_test

import (
	"context"
	"slices"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// deliver stores a webhook event for the Asaas payment and returns its id.
func (w *world) deliver(asaasPayment string) shared.ID {
	w.t.Helper()
	id := w.ids.NewID()
	if !w.store.Deliver(w.tenant, id, "evt_"+id.String(), "PAYMENT_RECEIVED", []byte("payment:"+asaasPayment), w.clock.Now()) {
		w.t.Fatal("event not stored")
	}
	return id
}

func (w *world) applyEvents() appbilling.InboxRun {
	w.t.Helper()
	return must[appbilling.InboxRun](w.t)(w.sys.ApplyEvents(w.sysCtx(), w.tenant))
}

// paidOnce makes the Dono pay the invoice by Pix at Asaas and returns the
// Asaas payment's id.
func (w *world) paidOnce(inv *billing.Invoice) string {
	w.t.Helper()
	must[appbilling.PayView](w.t)(w.pay(inv, appbilling.PayAny, 0, "pay-"+inv.ID().String()))
	id := w.paymentFor(inv, billing.PaymentOneOff).Asaas.PaymentID
	w.asaas.Pay(id, billing.MethodPix, w.clock.Now())
	return id
}

func (w *world) paymentFor(inv *billing.Invoice, source billing.PaymentSource) billing.PaymentRecord {
	w.t.Helper()
	for _, p := range w.payments() {
		if p.Invoice == inv.ID() && p.Source == source {
			return p
		}
	}
	w.t.Fatalf("no %s payment of invoice %s", source, inv.ID())
	return billing.PaymentRecord{}
}

// A confirmed payment pays its invoice once; the same word again changes
// nothing.
func TestApplyEvents_Confirmed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalMensal)
	asaasID := w.paidOnce(inv)
	ev := w.deliver(asaasID)
	run := w.applyEvents()
	if run.Processed != 1 || len(run.Errors) != 0 {
		t.Fatalf("run = %+v", run)
	}
	if got := w.invoiceRec(inv.ID()); got.State != billing.InvoiceStatePaid {
		t.Errorf("invoice = %+v", got)
	}
	if p := w.paymentFor(inv, billing.PaymentOneOff); p.State != billing.PaymentConfirmed || p.Method != billing.MethodPix {
		t.Errorf("payment = %+v", p)
	}
	if closed, _, _ := w.store.EventOf(ev); !closed {
		t.Error("the event is still open")
	}
	w.wantEvents("billing.invoice_paid", "billing.subscription_changed")
	events := len(w.names())

	w.deliver(asaasID)
	if run := w.applyEvents(); run.Processed != 1 || len(w.names()) != events {
		t.Errorf("a replay published %v", w.names()[events:])
	}
	out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, asaasID))
	if out != appbilling.OutcomeUnchanged {
		t.Errorf("ApplyPayment again = %s", out)
	}
}

// A second payment of a paid invoice is refunded by the system (C23).
func TestApplyEvents_DuplicateIsRefunded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalAnual)
	first := w.paidOnce(inv)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 3, "card"))
	second := w.paymentFor(inv, billing.PaymentInstallments)
	w.asaas.Pay(second.Asaas.PaymentID, billing.MethodCard, w.clock.Now())

	w.deliver(first)
	w.deliver(second.Asaas.PaymentID)
	if run := w.applyEvents(); run.Processed != 2 || len(run.Errors) != 0 {
		t.Fatalf("run = %+v", run)
	}
	if got := w.paymentFor(inv, billing.PaymentInstallments); got.State != billing.PaymentRefunded {
		t.Errorf("the duplicate = %+v, want refunded", got)
	}
	if at, _ := w.asaas.Payment(second.Asaas.PaymentID); at.Status != appbilling.StatusRefunded {
		t.Errorf("at Asaas = %+v, want refunded", at)
	}
	if !slices.Contains(w.asaas.Calls(), "RefundInstallment") {
		t.Errorf("calls = %v, want the installment refunded", w.asaas.Calls())
	}
	w.wantEvents("billing.payment_refund_due")
}

// A payment confirmed for an invoice voided meanwhile is refunded (C23).
func TestApplyEvents_PaymentOfAVoidInvoiceIsRefunded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s, inv := w.dueToday(profissionalMensal)
	asaasID := w.paidOnce(inv)
	r := w.invoiceRec(inv.ID())
	r.State, r.VoidReason = billing.InvoiceStateVoid, billing.VoidReissued
	void := must[*billing.Invoice](t)(billing.RestoreInvoice(r))
	w.store.Seed(s, time.Time{}, void)

	if out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, asaasID)); out != appbilling.OutcomeRefundDue {
		t.Errorf("outcome = %s", out)
	}
	if p := w.paymentFor(inv, billing.PaymentOneOff); p.State != billing.PaymentRefunded {
		t.Errorf("payment = %+v, want refunded", p)
	}
	if w.sub().State != billing.StateActive {
		t.Errorf("a refunded payment moved the subscription: %+v", w.sub())
	}
}

// A lost chargeback opens the invoice again, due that day; the next day the
// subscription is past due (ADR 0049 section 6).
func TestApplyEvents_Chargeback(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalMensal)
	asaasID := w.paidOnce(inv)
	w.deliver(asaasID)
	w.applyEvents()
	w.clock.Set(at(t, "2027-03-15"))
	w.asaas.ChargeBack(asaasID)
	w.deliver(asaasID)
	if run := w.applyEvents(); run.Processed != 1 {
		t.Fatalf("run = %+v", run)
	}
	got := w.invoiceRec(inv.ID())
	if got.State != billing.InvoiceStateOpen || got.Due != day(t, "2027-03-15") {
		t.Errorf("invoice = %+v, want open again, due today", got)
	}
	if p := w.paymentFor(inv, billing.PaymentOneOff); p.State != billing.PaymentChargedBack {
		t.Errorf("payment = %+v", p)
	}
	w.wantEvents("billing.invoice_charged_back")
	w.clock.Set(at(t, "2027-03-16"))
	run := must[appbilling.AdvanceRun](t)(w.sys.Advance(w.sysCtx(), w.tenant))
	if !slices.Contains(run.Steps, billing.StepPastDue) || w.sub().State != billing.StatePastDue {
		t.Errorf("run %+v, subscription %+v", run, w.sub())
	}
}

func TestApplyEvents_UnknownAndFailures(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s, inv := w.dueToday(profissionalMensal)
	other := w.ids.NewID()
	w.store.Deliver(w.tenant, other, "evt-other", "SUBSCRIPTION_CREATED", []byte("other"), w.clock.Now())
	stranger := must[appbilling.ProviderPayment](t)(w.asaas.CreatePayment(context.Background(), appbilling.PaymentInput{
		CustomerID: s.AsaasCustomer(), AmountCents: 999, Installments: 1,
	}))
	unknown := w.deliver(stranger.ID)
	garbage := w.ids.NewID()
	w.store.Deliver(w.tenant, garbage, "evt-garbage", "PAYMENT_RECEIVED", []byte("{"), w.clock.Now())
	run := w.applyEvents()
	if run.Ignored != 1 || run.Processed != 1 || run.GaveUp != 1 {
		t.Errorf("run = %+v, want the other event ignored, the stranger processed, the garbage given up", run)
	}
	for _, id := range []shared.ID{other, unknown, garbage} {
		if closed, _, _ := w.store.EventOf(id); !closed {
			t.Errorf("event %s still open", id)
		}
	}
	if len(w.payments()) != 0 || w.invoiceRec(inv.ID()).State != billing.InvoiceStateOpen {
		t.Error("an unknown payment changed the store")
	}

	asaasID := w.paidOnce(inv)
	w.asaas.Fail("GetPayment", appbilling.ErrProviderUnavailable)
	ev := w.deliver(asaasID)
	run = w.applyEvents()
	if closed, attempts, _ := w.store.EventOf(ev); run.Postponed != 1 || closed || attempts != 0 {
		t.Errorf("run %+v: an outage closed or counted the event", run)
	}
}

// A payment of another customer is never applied.
func TestApplyPayment_RefusesAnotherCustomersPayment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalMensal)
	asaasID := w.paidOnce(inv)
	at, _ := w.asaas.Payment(asaasID)
	foreign := w.customer()
	w.asaas.Fail("GetPayment", nil)
	stranger := must[appbilling.ProviderPayment](t)(w.asaas.CreatePayment(context.Background(), appbilling.PaymentInput{
		CustomerID: foreign, ExternalReference: at.ExternalReference, AmountCents: 11000, Installments: 1,
	}))
	w.asaas.Pay(stranger.ID, billing.MethodPix, w.clock.Now())
	_, err := w.sys.ApplyPayment(w.sysCtx(), w.tenant, stranger.ID)
	wantErr(t, err, appbilling.ErrPaymentMismatch)
	if w.invoiceRec(inv.ID()).State != billing.InvoiceStateOpen {
		t.Error("another customer's payment paid the invoice")
	}
}

// A payment the store's Asaas subscription generated is taken by the open
// renewal it is due for.
func TestApplyPayment_AdoptsTheSubscriptionsPayment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.clock.Set(at(t, "2027-03-26"))
	id := w.ids.NewID()
	paid := w.invoiceFor(id, billing.InvoiceRenewal, basicoMensal, "2027-03-01", "2027-04-01", "2027-03-01")
	renewal := w.invoiceFor(id, billing.InvoiceRenewal, basicoMensal, "2027-04-01", "2027-05-01", "")
	subID := must[string](t)(w.asaas.CreateSubscription(context.Background(), appbilling.SubscriptionInput{ExternalReference: id.String()}))
	w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateActive, Plan: basicoMensal, TrialEndsOn: day(t, "2027-01-16"),
		PeriodStart: day(t, "2027-03-01"), PeriodEnd: day(t, "2027-04-01"), AsaasSubscription: subID,
	}, paid, renewal)
	generated := w.asaas.Generate(subID, day(t, "2027-04-01"))
	if out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, generated.ID)); out != appbilling.OutcomeUnchanged {
		t.Errorf("a pending generated payment = %s", out)
	}
	p := w.paymentFor(renewal, billing.PaymentSubscription)
	if p.State != billing.PaymentPending || p.Asaas.SubscriptionID != subID {
		t.Fatalf("adopted = %+v", p)
	}
	w.asaas.Pay(generated.ID, billing.MethodBoleto, w.clock.Now())
	if out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, generated.ID)); out != appbilling.OutcomePaid {
		t.Errorf("paid generated payment = %s", out)
	}
	if w.invoiceRec(renewal.ID()).State != billing.InvoiceStatePaid || len(w.payments()) != 1 {
		t.Errorf("renewal %+v, payments %+v", w.invoiceRec(renewal.ID()), w.payments())
	}
	stray := w.asaas.Generate(subID, day(t, "2027-04-01"))
	if out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, stray.ID)); out != appbilling.OutcomeUnknown {
		t.Errorf("a second generated payment = %s", out)
	}
	if at, _ := w.asaas.Payment(stray.ID); at.Status != appbilling.StatusDeleted {
		t.Errorf("the stray generated payment = %+v, want deleted at Asaas", at)
	}
}

// The old invoice of a period whose plan changed while it was unpaid
// (Reissues), paid before Reconcile voided it, pays nothing: it is
// refunded (C23), and the period is issued again at the plan chosen.
func TestApplyPayment_AStaleInvoiceAfterAnUnpaidSwitchIsRefunded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, stale := w.dueToday(basicoMensal)
	must[appbilling.PayView](t)(w.pay(stale, appbilling.PayAny, 0, "p1"))
	v := must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: avancadoMensal, Key: key("switch")}))
	if v.Plan != avancadoMensal || len(v.OpenInvoices) != 1 {
		t.Fatalf("after the switch = %+v", v)
	}
	asaasID := w.paymentFor(stale, billing.PaymentOneOff).Asaas.PaymentID
	w.asaas.Pay(asaasID, billing.MethodPix, w.clock.Now())
	if out := must[appbilling.Outcome](t)(w.sys.ApplyPayment(w.sysCtx(), w.tenant, asaasID)); out != appbilling.OutcomeRefundDue {
		t.Fatalf("outcome = %s, want refund_due", out)
	}
	if p := w.paymentFor(stale, billing.PaymentOneOff); p.State != billing.PaymentRefunded {
		t.Errorf("payment = %+v, want refunded", p)
	}
	if got := w.invoiceRec(stale.ID()); got.State != billing.InvoiceStateOpen {
		t.Errorf("the stale invoice = %+v, want left open for Reconcile", got)
	}
	w.wantEvents("billing.payment_refund_due")
	run := w.reconcile()
	firsts := w.invoicesOf(billing.InvoiceFirst)
	last := firsts[len(firsts)-1]
	if run.Voided != 1 || run.Issued != 1 || last.Plan != avancadoMensal || last.Amount.Cents() != 22000 || last.Due != day(t, "2027-03-10") {
		t.Errorf("reconcile %+v, re-issued %+v", run, last)
	}
}

// A lost chargeback after an upgrade reopens the old invoice, which still
// prices the period: Reconcile issues nothing at the new plan's whole
// price, and paying it again settles the period.
func TestApplyEvents_ChargebackAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(basicoMensal)
	asaasID := w.paidOnce(inv)
	w.deliver(asaasID)
	w.applyEvents()
	w.clock.Set(at(t, "2027-03-12"))
	must[appbilling.View](t)(w.svc.ChangePlan(w.as(w.owner), appbilling.ChangeRequest{To: profissionalMensal, Key: key("up")}))
	w.reconcile()
	w.asaas.ChargeBack(asaasID)
	w.deliver(asaasID)
	w.applyEvents()
	run := w.reconcile()
	if run.Voided != 0 || run.Issued != 0 || w.invoiceRec(inv.ID()).State != billing.InvoiceStateOpen {
		t.Fatalf("reconcile after the chargeback = %+v, invoice %+v", run, w.invoiceRec(inv.ID()))
	}
	again := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "again"))
	if again.Total.Cents() != 5000 {
		t.Errorf("paying again = %+v, want the plan it was paid at", again)
	}
}
