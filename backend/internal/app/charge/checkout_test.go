package charge_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
)

// "Pagar ao fazer o pedido" (ADR 0046): the store page asks the checkout
// amount, staff make no Cobrança, the worker expires the unpaid order after
// cancelling its payments at Asaas, and a payment after the cancel goes
// back by itself.

// checkoutOrder is an order of total cents with no sinal, awaiting its
// payment at checkout until deadline.
func (w *world) checkoutOrder(total int64, deadline time.Time) storeOrder {
	w.t.Helper()
	o := w.newOrder(total, 0)
	w.orders.SetDue(appcharge.OrderDue{
		Order: o.ID, Number: "P-0231", CustomerName: "Maria Souza", Currency: "BRL", BalanceDue: brl(total), Total: brl(total),
		Checkout: &appcharge.DueCheckout{State: order.CheckoutAwaiting, Kind: order.PaymentBalance, Amount: brl(total), ExpiresAt: deadline},
	})
	return o
}

// expire makes the order cancelled by the system's expiry, as the order
// side leaves it.
func (w *world) expire(o storeOrder, total int64, late order.LatePayment) {
	w.orders.SetDue(appcharge.OrderDue{
		Order: o.ID, Number: "P-0231", Currency: "BRL", Total: brl(total), Closed: true, Cancelled: true,
		Checkout: &appcharge.DueCheckout{State: order.CheckoutExpired, Kind: order.PaymentBalance, Amount: brl(total), ExpiresAt: start, Late: late},
	})
}

func TestCheckout_StorePageAsksTheCheckoutAmountUntilTheDeadline(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.checkoutOrder(3500, start.Add(10*time.Minute))
	v, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	if err != nil {
		t.Fatal(err)
	}
	if v.Amount.Cents() != 3500 || !v.ExpiresAt.Equal(start.Add(10*time.Minute)) {
		t.Errorf("Pix %s until %s, want the total until the order's deadline", v.Amount.PtBR(), v.ExpiresAt)
	}
	opts, err := w.svc.Storefront().PaymentOptions(w.page(), o.Token)
	if err != nil || opts.Due == nil || opts.Due.Kind != order.PaymentBalance || opts.Pix == nil || !opts.Pix.ExpiresAt.Equal(start.Add(10*time.Minute)) {
		t.Errorf("options = %+v, %v", opts, err)
	}
	_, err = w.svc.CreateCharge(w.as(w.staff), appcharge.CreateChargeInput{Order: o.ID, Kind: order.PaymentBalance, Key: key("k1")})
	errIs(t, err, order.ErrAwaitingCheckout)
	// Past the deadline, no new payment is opened: the worker cancels the
	// order within minutes.
	w.clock.Advance(10 * time.Minute)
	_, err = w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 1})
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
}

func TestCheckout_ALatePaymentGoesBackByItself(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.checkoutOrder(3500, start.Add(time.Hour))
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.expire(o, 3500, "")
	w.provider.Pay(pay)
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeLateRefunding {
		t.Fatalf("late payment: %+v, %v", res, err)
	}
	if len(w.orders.Recorded()) != 0 || w.provider.Count("RefundPayment") != 1 {
		t.Errorf("recorded %d, refunds asked %d; want no order payment and one refund", len(w.orders.Recorded()), w.provider.Count("RefundPayment"))
	}
	if lates := w.orders.Lates(); len(lates) != 1 || lates[0].State != order.LateRefunding {
		t.Errorf("lates = %+v", lates)
	}
	notes := w.notes(o)
	if len(notes) == 0 || notes[len(notes)-1].Kind != appcharge.NoteRefundRequested || !notes[len(notes)-1].By.IsZero() ||
		notes[len(notes)-1].Attempt != res.Attempt || notes[len(notes)-1].Amount.Cents() != 3500 {
		t.Errorf("notes = %+v, want the system's refund request naming the attempt", notes)
	}
	if att, err := w.svc.Attention(w.as(w.staff)); err != nil || len(att) != 0 {
		t.Errorf("Hoje lists %+v, %v while the system refunds it", att, err)
	}
	// Asaas confirms: the order notes the refund, once.
	res, err = w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeRefunded {
		t.Fatalf("refund confirmed: %+v, %v", res, err)
	}
	lates := w.orders.Lates()
	if len(lates) != 2 || lates[1].State != order.LateRefunded || lates[1].Amount.Cents() != 3500 || lates[1].Method != order.MethodPix {
		t.Errorf("lates = %+v", lates)
	}
	if _, as := w.state(o); as != charge.AttemptRefunded {
		t.Errorf("attempt %s, want refunded", as)
	}
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeUnchanged || w.provider.Count("RefundPayment") != 1 {
		t.Errorf("replay: %+v, %v, %d refunds", res, err, w.provider.Count("RefundPayment"))
	}
}

func TestCheckout_ARefusedRefundIsTheOwnersAndAnOutageRetries(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.checkoutOrder(3500, start.Add(time.Hour))
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.expire(o, 3500, "")
	w.provider.Pay(pay)
	w.provider.FailWith("RefundPayment", appcharge.ErrProviderUnavailable)
	_, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	errIs(t, err, appcharge.ErrProviderUnavailable)
	// Asaas back: the next try asks it, since no request was noted.
	w.expire(o, 3500, order.LateRefunding)
	w.provider.FailWith("RefundPayment", &appcharge.RefusedError{Reasons: []string{"Saldo insuficiente."}})
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeToRefund {
		t.Fatalf("refused: %+v, %v", res, err)
	}
	lates := w.orders.Lates()
	if len(lates) == 0 || lates[len(lates)-1].State != order.LateToRefund {
		t.Errorf("lates = %+v, want to_refund last", lates)
	}
	w.expire(o, 3500, order.LateToRefund)
	att, err := w.svc.Attention(w.as(w.staff))
	if err != nil || len(att) != 1 || att[0].Kind != appcharge.AttentionToRefund || !att[0].OrderCancelled {
		t.Errorf("Hoje = %+v, %v; want the failed refund for the owner", att, err)
	}
}

func TestCheckout_GiveUpLeavesTheRefundToTheOwner(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.checkoutOrder(3500, start.Add(time.Hour))
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.expire(o, 3500, "")
	w.provider.Pay(pay)
	w.provider.FailWith("RefundPayment", appcharge.ErrProviderUnavailable)
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err == nil {
		t.Fatal("no outage")
	}
	w.expire(o, 3500, order.LateRefunding)
	ev := appcharge.WebhookEvent{Kind: appcharge.WebhookPayment, PaymentID: pay}
	if err := w.svc.GiveUpLateRefund(w.as(w.system), w.tenant, ev); err != nil {
		t.Fatal(err)
	}
	if lates := w.orders.Lates(); len(lates) == 0 || lates[len(lates)-1].State != order.LateToRefund {
		t.Errorf("lates = %+v, want to_refund", lates)
	}
	if err := w.svc.GiveUpLateRefund(w.as(w.system), w.tenant, appcharge.WebhookEvent{PaymentID: "pay_unknown"}); err != nil {
		t.Errorf("an unknown payment: %v", err)
	}
}

func TestExpireCheckouts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.orders.UseClock(w.clock.Now)
	unpaid := w.checkoutOrder(3500, start.Add(time.Hour))
	paid := w.checkoutOrder(4000, start.Add(time.Hour))
	for _, o := range []storeOrder{unpaid, paid} {
		if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := w.svc.ExpireCheckouts(w.as(w.system), w.tenant, 10); err != nil || n != 0 {
		t.Fatalf("before the deadline: %d, %v", n, err)
	}
	w.clock.Advance(time.Hour)
	w.provider.Pay(w.firstPayment(paid))
	w.provider.FailWith("CancelPayment", nil)
	n, err := w.svc.ExpireCheckouts(w.as(w.system), w.tenant, 10)
	if err != nil || n != 1 {
		t.Fatalf("ExpireCheckouts = %d, %v", n, err)
	}
	if got := w.orders.Expired(); len(got) != 1 || got[0] != unpaid.ID {
		t.Errorf("expired %v, want the unpaid order only: a paid Pix holds the other", got)
	}
	if cs, as := w.state(unpaid); cs != charge.StateCancelled || as != charge.AttemptCancelled {
		t.Errorf("unpaid charge %s attempt %s, want cancelled", cs, as)
	}
	w.provider.FailWith("CancelPayment", appcharge.ErrProviderUnavailable)
	if _, err := w.svc.ExpireCheckouts(w.as(w.system), w.tenant, 10); !errors.Is(err, appcharge.ErrProviderUnavailable) {
		t.Errorf("an outage: %v", err)
	}
	if _, err := w.svc.ExpireCheckouts(w.as(w.staff), w.tenant, 10); err == nil {
		t.Error("staff ran the expiry")
	}
}

// notes reads the order's charge notes.
func (w *world) notes(o storeOrder) []appcharge.Note {
	w.t.Helper()
	var out []appcharge.Note
	err := w.tx.WithinTx(w.as(w.owner), func(ctx context.Context) error {
		var err error
		out, err = w.ledger.Charges().Notes(ctx, w.tenant, o.ID)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}
