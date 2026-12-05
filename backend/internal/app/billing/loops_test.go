package billing_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
)

// duplicateRefundDue leaves the invoice paid by a first payment and a
// second one, in 2x on a card, paid as well: the second is refund_due
// because Asaas was down when the system asked for its refund. It returns
// the second payment.
func (w *world) duplicateRefundDue() billing.PaymentRecord {
	w.t.Helper()
	_, inv := w.dueToday(profissionalAnual)
	first := w.paidOnce(inv)
	must[appbilling.PayView](w.t)(w.pay(inv, appbilling.PayCardInstallments, 2, "second"))
	w.deliver(first)
	w.applyEvents()
	second := w.paymentFor(inv, billing.PaymentInstallments)
	w.asaas.Pay(second.Asaas.PaymentID, billing.MethodCard, w.clock.Now())
	w.asaas.Fail("RefundInstallment", appbilling.ErrProviderUnavailable)
	if _, err := w.sys.ApplyPayment(w.sysCtx(), w.tenant, second.Asaas.PaymentID); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		w.t.Fatalf("err = %v", err)
	}
	if got := w.paymentFor(inv, billing.PaymentInstallments); got.State != billing.PaymentRefundDue {
		w.t.Fatalf("payment = %+v, want refund_due", got)
	}
	return second
}

func (w *world) paymentRec(id string) billing.PaymentRecord {
	w.t.Helper()
	for _, p := range w.payments() {
		if p.ID.String() == id {
			return p
		}
	}
	w.t.Fatalf("payment %s not stored", id)
	return billing.PaymentRecord{}
}

// A refund that failed brings the worker back in 15 minutes, however old
// the payment is: the 48 hours of read-backs are for pending payments
// only, and a refund owed is never left for the next dated step (ADR 0049
// section 6, C23).
func TestRefund_AFailedRefundOfAnOldPaymentIsRetriedSoon(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	_, inv := w.dueToday(profissionalAnual)
	first := w.paidOnce(inv)
	must[appbilling.PayView](t)(w.pay(inv, appbilling.PayCardInstallments, 2, "second"))
	w.deliver(first)
	w.applyEvents()
	second := w.paymentFor(inv, billing.PaymentInstallments)

	w.clock.Advance(72 * time.Hour) // the Dono pays the second one three days later
	w.asaas.Pay(second.Asaas.PaymentID, billing.MethodCard, w.clock.Now())
	w.asaas.Fail("RefundInstallment", appbilling.ErrProviderUnavailable)
	if _, err := w.sys.ApplyPayment(w.sysCtx(), w.tenant, second.Asaas.PaymentID); !errors.Is(err, appbilling.ErrProviderUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if want := w.clock.Now().Add(15 * time.Minute); !w.next().Equal(want) {
		t.Fatalf("next = %v, want %v: the refund owed waits for the next dated step", w.next(), want)
	}

	w.clock.Advance(16 * time.Minute)
	if run := w.advance(); len(run.Errors) != 1 {
		t.Fatalf("run = %+v, want the refund failing again", run)
	}
	if want := w.clock.Now().Add(15 * time.Minute); !w.next().Equal(want) {
		t.Fatalf("after a failed retry next = %v, want %v", w.next(), want)
	}

	w.asaas.Fail("RefundInstallment", nil)
	w.clock.Advance(16 * time.Minute)
	if run := w.advance(); run.Settled != 1 || len(run.Errors) != 0 {
		t.Fatalf("run = %+v", run)
	}
	if got := w.paymentRec(second.ID.String()); got.State != billing.PaymentRefunded {
		t.Errorf("payment = %+v, want refunded", got)
	}
	if want := billing.StartOf(day(t, "2028-03-03")); !w.next().Equal(want) {
		t.Errorf("next = %v, want the renewal's day %v", w.next(), want)
	}
}

// A refund Asaas made whose answer was lost: asking again is refused, so
// the worker reads the payment back and records the refund instead of
// asking forever.
func TestRefund_RefusedBecauseAlreadyRefundedIsRecorded(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	second := w.duplicateRefundDue()
	w.asaas.Fail("RefundInstallment", nil)
	if err := w.asaas.RefundInstallment(context.Background(), second.Asaas.InstallmentID); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(16 * time.Minute)
	if run := w.advance(); run.Settled != 1 || len(run.Errors) != 0 {
		t.Fatalf("run = %+v", run)
	}
	if got := w.paymentRec(second.ID.String()); got.State != billing.PaymentRefunded {
		t.Errorf("payment = %+v, want refunded", got)
	}
}

// A refund Asaas refuses for another reason, the payment still paid, stays
// due and is reported.
func TestRefund_RefusedWhileStillPaidStaysDue(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	second := w.duplicateRefundDue()
	w.asaas.Fail("RefundInstallment", &appbilling.RefusedError{Reasons: []string{"Saldo insuficiente."}})
	w.clock.Advance(16 * time.Minute)
	run := w.advance()
	if len(run.Errors) != 1 || !errors.Is(run.Errors[0], appbilling.ErrProviderRefused) {
		t.Fatalf("run = %+v, want the refusal", run)
	}
	if got := w.paymentRec(second.ID.String()); got.State != billing.PaymentRefundDue {
		t.Errorf("payment = %+v, want still refund_due", got)
	}
}

// A suspended store that pays has no dated step, and staff may not set a
// next action from none (0045): Pay asks the worker in the system scope,
// so a lost webhook is still read back and the store comes back.
func TestPay_WhileSuspendedIsReadBackWithoutTheWebhook(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	w.advanceTwice(billing.StepStartTrial, billing.StepEndTrial, billing.StepPastDue, billing.StepSuspend)
	if s := w.sub(); s.State != billing.StateSuspended || !w.next().IsZero() {
		t.Fatalf("setup: %+v, next %v", s, w.next())
	}
	must[appbilling.View](t)(w.svc.SetDetails(w.as(w.owner), detailsRequest("d1")))
	first := w.invoicesOf(billing.InvoiceFirst)[0]
	must[appbilling.PayView](t)(w.svc.Pay(w.as(w.owner), appbilling.PayRequest{Invoice: first.ID, Mode: appbilling.PayAny, Key: key("p1")}))
	if want := w.clock.Now().Add(15 * time.Minute); !w.next().Equal(want) {
		t.Fatalf("next = %v, want %v", w.next(), want)
	}

	w.asaas.Pay(w.payments()[0].Asaas.PaymentID, billing.MethodPix, w.clock.Now())
	w.clock.Advance(16 * time.Minute)
	w.advance()
	if s := w.sub(); s.State != billing.StateActive {
		t.Errorf("after the read-back: %+v, want active", s)
	}
	w.wantEvents("billing.invoice_paid")
}

// A trial that cannot start yet (the store is newer than billing's live
// date, or billing goes live later) is scheduled for its start, so the
// worker stops listing the store every round until then.
func TestAdvance_ATrialNotDueIsScheduledForItsStart(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.store.AddStore(w.tenant, at(t, "2027-03-12"))
	if err := w.sys.CreateSubscription(w.sysCtx(), w.tenant); err != nil {
		t.Fatal(err)
	}
	if run := w.advance(); len(run.Steps) != 0 {
		t.Fatalf("steps = %v before the store's day", run.Steps)
	}
	if want := billing.StartOf(day(t, "2027-03-12")); !w.next().Equal(want) {
		t.Fatalf("next = %v, want the trial's start %v", w.next(), want)
	}
	w.clock.Set(at(t, "2027-03-12"))
	w.advanceTwice(billing.StepStartTrial)
}

// "Pagamento recebido" and the refund's e-mail are about one invoice or
// payment: a relay retry the next day sends nothing again.
func TestNotices_PaidAndRefundedOnceWhateverTheDay(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	box := &mailbox{}
	n := w.notices(box)
	second := w.duplicateRefundDue()
	inv := w.paymentRec(second.ID.String()).Invoice
	for range 2 {
		if err := n.InvoicePaid(w.sysCtx(), billing.InvoicePaid{InvoiceID: inv}); err != nil {
			t.Fatal(err)
		}
		if err := n.PaymentRefunded(w.sysCtx(), appbilling.PaymentRefundDue{Payment: second.ID, Invoice: inv}); err != nil {
			t.Fatal(err)
		}
		w.clock.Advance(24 * time.Hour)
	}
	if len(box.sent) != 4 {
		t.Errorf("sent %v, want each e-mail once to each Dono", box.subjects())
	}
}
