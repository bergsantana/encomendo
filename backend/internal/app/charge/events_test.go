package charge_test

import (
	"errors"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The order screen's lines about a Cobrança: who made it, who cancelled it
// (or that the system did, as the order changed) and who asked for a refund.

func kinds(v appcharge.OrderCharge) []appcharge.EventKind {
	var out []appcharge.EventKind
	for _, e := range v.Events {
		out = append(out, e.Kind)
	}
	return out
}

func TestCharges_EventsOfAStaffCharge(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if len(c.Events) != 1 || c.Events[0].Kind != appcharge.EventCreated || c.Events[0].ByName != "Ana "+string(w.staff.Role()) ||
		c.Events[0].Amount.Cents() != 40000 || !c.Events[0].At.Equal(c.CreatedAt) {
		t.Fatalf("created = %+v", c.Events)
	}
	w.clock.Advance(3600e9)
	v, err := w.svc.CancelCharge(w.as(w.admin), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := kinds(v); len(got) != 2 || got[1] != appcharge.EventCancelled {
		t.Fatalf("answer's events = %v, want created then cancelled", got)
	}
	list, err := w.svc.Charges(w.as(w.viewer), o.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	e := list[0].Events[1]
	if e.By.IsZero() || e.ByName != "Ana admin" || e.Amount.Cents() != 40000 || !e.At.After(list[0].Events[0].At) {
		t.Errorf("cancelled event = %+v", e)
	}
}

func TestCharges_TheSystemCancelsWhenTheOrderChanged(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.CancelOpenCharges(w.as(w.system), w.tenant, o.ID); err != nil || n != 1 {
		t.Fatalf("CancelOpenCharges = %d, %v", n, err)
	}
	list, err := w.svc.Charges(w.as(w.owner), o.ID)
	if err != nil || len(list) != 1 {
		t.Fatalf("list = %+v, %v", list, err)
	}
	// The client's own Cobrança has no "created by" line; the system's cancellation has no author.
	if got := kinds(list[0]); len(got) != 1 || got[0] != appcharge.EventCancelled || !list[0].Events[0].By.IsZero() || list[0].Events[0].ByName != "" {
		t.Errorf("events = %+v", list[0].Events)
	}
}

func TestRefund_IsNotedAndTheMostIsServed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, pay := w.paidPix(o)
	if a := c.Attempts[0]; a.Refundable.Cents() != 40000 || a.RefundWholeOnly {
		t.Fatalf("a paid Pix: refundable %v whole-only %v, want R$ 400,00 and no", a.Refundable, a.RefundWholeOnly)
	}
	v, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(10000), Key: key("r1")})
	if err != nil {
		t.Fatal(err)
	}
	last := v.Events[len(v.Events)-1]
	if last.Kind != appcharge.EventRefundRequested || last.Amount.Cents() != 10000 || last.ByName != "Ana owner" {
		t.Errorf("events = %+v, want the refund asked by the owner", v.Events)
	}
	// A replay with the same key adds no second line.
	if v, err = w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(10000), Key: key("r1")}); err != nil || len(v.Events) != len(w.mustCharges(o)[0].Events) {
		t.Errorf("replay: %d events, %v", len(v.Events), err)
	}
	// Once Asaas confirms, what can still be asked is what is left.
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomePartlyRefunded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	if a := w.mustCharges(o)[0].Attempts[0]; a.Refundable.Cents() != 30000 || a.Refunded.Cents() != 10000 {
		t.Errorf("after the refund: refundable %v refunded %v, want R$ 300,00 and R$ 100,00", a.Refundable, a.Refunded)
	}
}

func TestCharges_ACardInInstallmentsIsRefundedWhole(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(120000, 0)
	if _, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3}); err != nil {
		t.Fatal(err)
	}
	// Pending: nothing to give back yet.
	if a := w.mustCharges(o)[0].Attempts[0]; !a.Refundable.IsZero() || a.RefundWholeOnly {
		t.Errorf("a pending card: refundable %v whole-only %v", a.Refundable, a.RefundWholeOnly)
	}
	pay := w.firstPayment(o)
	w.provider.Pay(pay)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	a := w.mustCharges(o)[0].Attempts[0]
	if a.Refundable.Cents() != 120000 || !a.RefundWholeOnly || a.State != charge.AttemptConfirmed && a.State != charge.AttemptReceived {
		t.Errorf("a paid card in 3x: %+v, want R$ 1.200,00, whole only", a)
	}
}

func (w *world) mustCharges(o storeOrder) []appcharge.OrderCharge {
	w.t.Helper()
	list, err := w.svc.Charges(w.as(w.owner), o.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

func TestStatus_ApprovedAndTheMinimumForEveryRoleThatReadsOrders(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, p := range []shared.Principal{w.owner, w.admin, w.staff, w.viewer} {
		v, err := w.svc.Status(w.as(p))
		if err != nil || v.Approved || v.Minimum.Cents() != 500 {
			t.Fatalf("%s before an account: %+v, %v", p.Role(), v, err)
		}
	}
	w.approvedAccount()
	for _, p := range []shared.Principal{w.owner, w.admin, w.staff, w.viewer} {
		if v, err := w.svc.Status(w.as(p)); err != nil || !v.Approved {
			t.Errorf("%s: %+v, %v", p.Role(), v, err)
		}
	}
	if _, err := w.svc.Status(w.page()); !errors.Is(err, shared.ErrUnauthenticated) && !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("the store page: %v, want a refusal", err)
	}
}
