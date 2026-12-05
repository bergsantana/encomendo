package billing_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// dueToday stores an active subscription on plan whose first period
// starts today, 2027-03-10, its first invoice open and due today.
func (w *world) dueToday(plan billing.PlanRef) (*billing.Subscription, *billing.Invoice) {
	w.t.Helper()
	id := w.ids.NewID()
	end := plan.Cycle.End(day(w.t, "2027-03-10")).String()
	first := w.invoiceFor(id, billing.InvoiceFirst, plan, "2027-03-10", end, "")
	s := w.subscription(billing.SubscriptionRecord{
		ID: id, State: billing.StateActive, Plan: plan, TrialEndsOn: day(w.t, "2027-03-10"),
		PeriodStart: day(w.t, "2027-03-10"), PeriodEnd: day(w.t, end),
	}, first)
	return s, first
}

func (w *world) pay(inv *billing.Invoice, mode appbilling.PayMode, n int, k string) (appbilling.PayView, error) {
	return w.svc.Pay(w.as(w.owner), appbilling.PayRequest{Invoice: inv.ID(), Mode: mode, Installments: n, Key: key(k)})
}

func (w *world) creates() int {
	n := 0
	for _, c := range w.asaas.Calls() {
		if c == "CreatePayment" {
			n++
		}
	}
	return n
}

// "Pagar": the row is made as creating, Asaas is asked with its id as the
// reference, and its answer is recorded in the system scope; the worker is
// asked to look in 15 minutes.
func TestPay_OneOff(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	s, inv := w.dueToday(profissionalMensal)
	before := w.next()
	v := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p1"))
	ps := w.payments()
	if len(ps) != 1 || ps[0].State != billing.PaymentPending || ps[0].Source != billing.PaymentOneOff || ps[0].Asaas.InvoiceURL != v.InvoiceURL {
		t.Fatalf("payments = %+v, view %+v", ps, v)
	}
	at, ok := w.asaas.Payment(ps[0].Asaas.PaymentID)
	if !ok || at.ExternalReference != ps[0].ID.String() || at.AmountCents != 11000 || at.CustomerID != s.AsaasCustomer() ||
		at.DueDate != day(t, "2027-03-10") {
		t.Errorf("Asaas payment = %+v", at)
	}
	if v.Total.Cents() != 11000 || !v.Surcharge.IsZero() {
		t.Errorf("view = %+v", v)
	}
	if !w.ranAsSystem() {
		t.Error("Asaas's answer was not recorded in the system scope (0045: only the system updates a payment)")
	}
	if want := w.clock.Now().Add(15 * time.Minute); !w.next().Equal(want) || !want.Before(before) {
		t.Errorf("next action = %v (was %v), want %v", w.next(), before, want)
	}

	again := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p2"))
	replay := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p1"))
	if again.InvoiceURL != v.InvoiceURL || replay.InvoiceURL != v.InvoiceURL || w.creates() != 1 || len(w.payments()) != 1 {
		t.Errorf("the pending payment was not reused: %d creates, %d rows", w.creates(), len(w.payments()))
	}
}

// 12x is re-priced on the server from the rates, with the "Acréscimo do
// cartão" the Dono pays (Q2): R$ 800,00 in 12x is R$ 808,34.
func TestPay_CardInstallments(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalAnual)
	v := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 12, "p1"))
	if v.Total.Cents() != 80834 || v.Surcharge.Cents() != 834 {
		t.Fatalf("view = %+v", v)
	}
	ps := w.payments()
	at, _ := w.asaas.Payment(ps[0].Asaas.PaymentID)
	if at.AmountCents != 80834 || at.InstallmentID == "" || ps[0].Asaas.InstallmentID != at.InstallmentID || ps[0].Installments != 12 {
		t.Errorf("Asaas payment %+v, row %+v", at, ps[0])
	}
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 6, "p2"))
	if w.creates() != 2 {
		t.Errorf("another count reused the 12x payment: %d creates", w.creates())
	}
	_, err := w.pay(inv, appbilling.PayCardInstallments, 13, "p3")
	wantField(t, err, "installments")
	_, err = w.pay(inv, "pix", 1, "p4")
	wantField(t, err, "mode")
}

func TestPay_Refusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, monthly := w.dueToday(profissionalMensal)
	_, err := w.pay(monthly, appbilling.PayCardInstallments, 3, "p1")
	wantField(t, err, "installments")
	_, err = w.svc.Pay(w.as(w.owner), appbilling.PayRequest{Invoice: monthly.ID(), Mode: appbilling.PayAny})
	wantErr(t, err, appbilling.ErrIdempotencyKeyRequired)
	_, err = w.svc.Pay(w.as(w.owner), appbilling.PayRequest{Invoice: w.ids.NewID(), Mode: appbilling.PayAny, Key: key("p2")})
	wantErr(t, err, appbilling.ErrInvoiceNotFound)
	if w.creates() != 0 {
		t.Error("Asaas was asked for a refused payment")
	}

	trial := newWorld(t)
	trial.trialSub()
	_, err = trial.svc.Pay(trial.as(trial.owner), appbilling.PayRequest{Invoice: trial.ids.NewID(), Mode: appbilling.PayAny, Key: key("k")})
	wantErr(t, err, billing.ErrDetailsRequired)

	w.asaas.Fail("CreatePayment", &appbilling.RefusedError{Reasons: []string{"Valor inválido"}})
	_, err = w.pay(monthly, appbilling.PayAny, 0, "p3")
	wantErr(t, err, appbilling.ErrProviderRefused)
	if ps := w.payments(); len(ps) != 1 || ps[0].State != billing.PaymentCancelled {
		t.Errorf("a refused payment's row = %+v, want cancelled", ps)
	}
}

// A creating row whose answer was lost is settled by its reference: by a
// retry with the same key, or by the worker 15 minutes later; a payment
// Asaas never made is cancelled.
func TestPay_CreatingIsReconciled(t *testing.T) {
	t.Parallel()
	t.Run("the retry finds it", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		s, inv := w.dueToday(profissionalMensal)
		w.asaas.Fail("CreatePayment", appbilling.ErrProviderUnavailable)
		_, err := w.pay(inv, appbilling.PayAny, 0, "p1")
		wantErr(t, err, appbilling.ErrProviderUnavailable)
		row := w.payments()[0]
		if row.State != billing.PaymentCreating {
			t.Fatalf("row = %+v, want creating", row)
		}
		w.asaas.Fail("CreatePayment", nil)
		made := must[appbilling.ProviderPayment](t)(w.asaas.CreatePayment(context.Background(), appbilling.PaymentInput{
			CustomerID: s.AsaasCustomer(), ExternalReference: row.ID.String(), AmountCents: 11000, Installments: 1,
		})) // Asaas made it; the answer was lost
		v := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p1"))
		if v.InvoiceURL != made.InvoiceURL || w.creates() != 2 { // the failed call and the one Asaas made
			t.Errorf("view %+v, %d creates: the retry made another payment", v, w.creates())
		}
		if got := w.payments()[0]; got.State != billing.PaymentPending || got.Asaas.PaymentID != made.ID {
			t.Errorf("row = %+v", got)
		}
	})
	t.Run("the worker finds it", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		s, inv := w.dueToday(profissionalMensal)
		w.asaas.Fail("CreatePayment", appbilling.ErrProviderUnavailable)
		_, _ = w.pay(inv, appbilling.PayAny, 0, "p1")
		w.asaas.Fail("CreatePayment", nil)
		row := w.payments()[0]
		made := must[appbilling.ProviderPayment](t)(w.asaas.CreatePayment(context.Background(), appbilling.PaymentInput{
			CustomerID: s.AsaasCustomer(), ExternalReference: row.ID.String(), AmountCents: 11000, Installments: 1,
		}))
		w.clock.Advance(10 * time.Minute)
		run := must[appbilling.AdvanceRun](t)(w.sys.Advance(w.sysCtx(), w.tenant))
		if run.Settled != 0 || w.payments()[0].State != billing.PaymentCreating {
			t.Fatalf("settled a creating row before 15 minutes: %+v", run)
		}
		w.clock.Advance(6 * time.Minute)
		run = must[appbilling.AdvanceRun](t)(w.sys.Advance(w.sysCtx(), w.tenant))
		if got := w.payments()[0]; run.Settled != 1 || got.State != billing.PaymentPending || got.Asaas.PaymentID != made.ID {
			t.Errorf("run %+v, row %+v", run, got)
		}
	})
	t.Run("never made", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t)
		_, inv := w.dueToday(profissionalMensal)
		w.asaas.Fail("CreatePayment", appbilling.ErrProviderUnavailable)
		_, _ = w.pay(inv, appbilling.PayAny, 0, "p1")
		w.clock.Advance(16 * time.Minute)
		must[appbilling.AdvanceRun](t)(w.sys.Advance(w.sysCtx(), w.tenant))
		if got := w.payments()[0]; got.State != billing.PaymentCancelled {
			t.Errorf("row = %+v, want cancelled", got)
		}
		w.asaas.Fail("CreatePayment", nil)
		v := must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p2"))
		if v.InvoiceURL == "" || len(w.payments()) != 2 {
			t.Errorf("a new Pay after the cancel: %+v, rows %d", v, len(w.payments()))
		}
		_, err := w.pay(inv, appbilling.PayAny, 0, "p1")
		if !errors.Is(err, billing.ErrInvoiceNotOpen) {
			t.Errorf("replaying the cancelled payment's key: err = %v", err)
		}
	})
}

// The worker keeps coming every 15 minutes while a recent payment is
// unsettled, and goes back to the dated steps once it is.
func TestAdvance_SchedulesTheReadBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalMensal)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayAny, 0, "p1"))
	w.clock.Advance(20 * time.Minute)
	must[appbilling.AdvanceRun](t)(w.sys.Advance(w.sysCtx(), w.tenant))
	if want := w.clock.Now().Add(15 * time.Minute); !w.next().Equal(want) {
		t.Errorf("next = %v, want %v while the payment is pending", w.next(), want)
	}
	w.asaas.Pay(w.payments()[0].Asaas.PaymentID, billing.MethodPix, w.clock.Now())
	w.clock.Advance(15 * time.Minute)
	must[appbilling.AdvanceRun](t)(w.sys.Advance(w.sysCtx(), w.tenant))
	if got := w.invoiceRec(inv.ID()); got.State != billing.InvoiceStatePaid {
		t.Errorf("invoice = %+v, want paid by the read-back", got)
	}
	if want := billing.StartOf(day(t, "2027-04-03")); !w.next().Equal(want) {
		t.Errorf("next = %v, want the renewal's day %v", w.next(), want)
	}
	if !slices.Contains(w.names(), "billing.invoice_paid") {
		t.Errorf("events = %v", w.names())
	}
}
