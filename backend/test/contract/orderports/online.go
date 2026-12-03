package orderports

import (
	"context"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The worker's writes of an online payment (ADR 0039 sections 3 and 7): in
// the store's system scope, an Asaas card payment with its card cost, then a
// partial refund, then a full one that voids it, each reading back whole
// for staff, the charge and the installments included.

// systemSave loads order id in the system scope of s, lets change act on
// it and saves it there, as the worker does.
func (h Harness) systemSave(t *testing.T, s store, id shared.OrderID, change func(o *order.Order, by shared.Principal)) order.Record {
	t.Helper()
	by, err := shared.NewSystemPrincipal(s.id)
	if err != nil {
		t.Fatal(err)
	}
	var saved order.Record
	err = h.try(appshared.Scope{TenantID: s.id, System: true}, func(ctx context.Context) error {
		r, err := h.Orders.ByID(ctx, s.id, id)
		if err != nil {
			return err
		}
		o, err := order.Restore(r, h.Workflow)
		if err != nil {
			return err
		}
		change(o, by)
		saved = o.Record()
		return h.Orders.Update(ctx, o)
	})
	if err != nil {
		t.Fatalf("save as the system: %v", err)
	}
	saved.Version++
	return saved
}

func updateStoresOnlinePayment(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insert(t, s)
	charge, attempt := h.NewChargeAttempt(t, s.id, o.ID(), 3)
	payment := shared.PaymentID(h.NewID())
	at := epoch.Add(time.Hour)
	var due shared.Money
	want := h.systemSave(t, s, o.ID(), func(o *order.Order, by shared.Principal) {
		due = o.DepositDue()
		_, err := o.RecordOnlinePayment(order.OnlinePaymentSpec{
			PaymentSpec: order.PaymentSpec{ID: payment, Kind: order.PaymentDeposit, Amount: due, Method: order.MethodCreditCard,
				By: by, At: at, Today: today(at)},
			Charge: charge, Attempt: attempt, Installments: 3, CardCost: brl(t, 1_234),
		})
		if err != nil {
			t.Fatalf("record the online payment: %v", err)
		}
	})
	got := h.record(t, s, o.ID())
	sameRecord(t, got, want)
	if len(got.Payments) != 1 || got.Payments[0].Charge != charge || got.Payments[0].Attempt != attempt ||
		got.Payments[0].Installments != 3 || got.Payments[0].CardCost.Cents() != 1_234 || !got.Payments[0].By.IsZero() {
		t.Fatalf("payments = %+v, want the card payment of the system with its charge, attempt, 3x and card cost", got.Payments)
	}
	refund := func(cents int64) order.Record {
		return h.systemSave(t, s, o.ID(), func(o *order.Order, by shared.Principal) {
			if _, err := o.RefundPayment(order.RefundSpec{Payment: payment, Amount: brl(t, cents), By: by, At: at.Add(time.Hour)}); err != nil {
				t.Fatalf("refund %d: %v", cents, err)
			}
		})
	}
	want = refund(1_000)
	got = h.record(t, s, o.ID())
	sameRecord(t, got, want)
	if got.Payments[0].Refunded.Cents() != 1_000 || !got.Payments[0].VoidedAt.IsZero() {
		t.Errorf("after a partial refund: %+v, want 1000 refunded and not voided", got.Payments[0])
	}
	want = refund(due.Cents() - 1_000)
	got = h.record(t, s, o.ID())
	sameRecord(t, got, want)
	if got.Payments[0].VoidedAt.IsZero() || got.Payments[0].VoidReason != order.RefundReason || got.Payments[0].Refunded != due {
		t.Errorf("after the full refund: %+v, want it voided as %q with everything refunded", got.Payments[0], order.RefundReason)
	}
}
