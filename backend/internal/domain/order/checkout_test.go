package order_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// checkoutOrder is a store page order placed under "Pagar ao fazer o
// pedido" with one item of priceCents and the deposit percent given, its
// sourcing filled as the system's write does.
func checkoutOrder(t *testing.T, preset string, priceCents int64, percent int) *order.Order {
	t.Helper()
	o := testkit.NewOrder().WithPreset(preset).FromStore().PaidAtCheckout().
		WithItem(testkit.ItemOpts{Price: priceCents, LeadDays: 5}).
		WithTerms(func(tr *order.Terms) { tr.DepositPercent = percent }).Build(t)
	fillSourcing(t, o)
	return o
}

func TestCheckoutDue_SinalRaisedToTheMinimumAndCappedAtTheTotal(t *testing.T) {
	t.Parallel()
	// ADR 0046 choices D and F, and ADR 0048 choice D: a saldo left above
	// zero and below R$ 5,00 is taken too.
	tests := []struct {
		name        string
		price       int64
		freight     int64
		percent     int
		want        int64
		wantKind    order.PaymentKind
		wantBalance int64
	}{
		{name: "a sinal above the minimum is the sinal", price: 200_000, percent: 50, want: 100_000, wantKind: order.PaymentDeposit},
		{name: "a sinal below the minimum is raised to it", price: 1_200, percent: 10, want: 500, wantKind: order.PaymentDeposit},
		{name: "raised, never above the total: zero left", price: 500, percent: 10, want: 500, wantKind: order.PaymentDeposit},
		{name: "R$ 8,00 at 50%: a R$ 3,00 saldo is taken too", price: 800, percent: 50, want: 800, wantKind: order.PaymentDeposit},
		{name: "exactly R$ 5,00 left stays a saldo", price: 1_000, percent: 10, want: 500, wantKind: order.PaymentDeposit},
		{name: "one cent under R$ 5,00 left is taken", price: 999, percent: 10, want: 999, wantKind: order.PaymentDeposit},
		{name: "a sinal above the minimum with a small saldo", price: 1_200, percent: 80, want: 1_200, wantKind: order.PaymentDeposit},
		{name: "the frete counts in what is left", price: 600, freight: 200, percent: 50, want: 800, wantKind: order.PaymentDeposit},
		{name: "the frete leaves enough", price: 600, freight: 1_500, percent: 50, want: 500, wantKind: order.PaymentDeposit},
		{name: "no sinal: the total with the frete", price: 2_000, freight: 1_500, percent: 0, want: 3_500, wantKind: order.PaymentBalance},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			b := testkit.NewOrder().FromStore().PaidAtCheckout().WithItem(testkit.ItemOpts{Price: tc.price, LeadDays: 5}).
				WithTerms(func(tr *order.Terms) { tr.DepositPercent = tc.percent })
			if tc.freight > 0 {
				b = b.WithShipping(tc.freight)
			}
			o := b.Build(t)
			if got := o.CheckoutDue().Cents(); got != tc.want {
				t.Errorf("CheckoutDue = %d, want %d", got, tc.want)
			}
			if got := o.CheckoutKind(); got != tc.wantKind {
				t.Errorf("CheckoutKind = %s, want %s", got, tc.wantKind)
			}
		})
	}
}

func TestCheckout_UnpaidOrderEntersNoFlow_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			o := checkoutOrder(t, p.Key, 2_000, 0)
			c, ok := o.Checkout()
			if !ok || c.State != order.CheckoutAwaiting || !c.ExpiresAt.Equal(time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC)) {
				t.Fatalf("checkout = %+v %v, want awaiting for 24 hours", c, ok)
			}
			if !o.AwaitsCheckout() || o.AwaitsSystemRelease() || o.Phase() != workflow.PhaseAwaitingDeposit {
				t.Fatal("an unpaid checkout order with no sinal must wait for its payment, not the system's release")
			}
			if o.Purchasable(true) || len(o.StockCandidates(true)) != 0 || len(o.Moves(order.Move{})) != 0 {
				t.Error("an unpaid checkout order is purchasable, holds stock or has moves")
			}
			next := nextAfterWaiting(t, o.Workflow())
			today := date(t, "2026-12-01")
			if _, err := o.Advance(next.Key, order.Move{}, owner(t, o), today, day1); !errors.Is(err, order.ErrAwaitingCheckout) {
				t.Errorf("Advance = %v, want ErrAwaitingCheckout", err)
			}
			if _, err := o.RecordPayment(order.PaymentSpec{
				ID: shared.PaymentID(testkit.NextID()), Kind: order.PaymentBalance, Amount: brl(t, 2_000),
				Method: order.MethodPix, By: owner(t, o), At: day1, Today: today,
			}); !errors.Is(err, order.ErrAwaitingCheckout) {
				t.Errorf("a payment by hand = %v, want ErrAwaitingCheckout", err)
			}
			if err := o.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrAwaitingCheckout) {
				t.Errorf("ReleaseWithoutDeposit = %v, want ErrAwaitingCheckout", err)
			}
			if _, err := o.ChangeDeliveryDate(date(t, "2026-12-30"), "", owner(t, o), today, day1); !errors.Is(err, order.ErrAwaitingCheckout) {
				t.Errorf("ChangeDeliveryDate = %v, want ErrAwaitingCheckout", err)
			}
			if _, ok := o.ReleaseDate(); ok {
				t.Error("an unpaid checkout order was released")
			}
		})
	}
}

func TestCheckout_PaidTotalReleasesAndMovesOn_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			o := checkoutOrder(t, p.Key, 2_000, 0)
			confirmed, err := o.RecordOnlinePayment(online(t, o, order.PaymentBalance, 2_000))
			if err != nil || confirmed {
				t.Fatalf("confirmed %v err %v, want a balance that confirms no sinal", confirmed, err)
			}
			if c, _ := o.Checkout(); c.State != order.CheckoutPaid || o.AwaitsCheckout() {
				t.Fatalf("checkout state %s, want paid", c.State)
			}
			if got, ok := o.ReleaseDate(); !ok || got != date(t, "2026-12-02") {
				t.Errorf("release = %s %v, want the payment's day", got, ok)
			}
			if o.Status().Key != nextAfterWaiting(t, o.Workflow()).Key {
				t.Errorf("status %q, want moved on by the system", o.Status().Key)
			}
			for _, e := range o.PendingHistory() {
				if e.Kind == order.HistoryReleasedNoDeposit || e.Kind == order.HistoryReleased {
					t.Errorf("history %s: the payment releases it, with no release entry", e.Kind)
				}
			}
			if !o.BalanceDue().IsZero() {
				t.Errorf("balance %s, want paid in full", o.BalanceDue().PtBR())
			}
		})
	}
}

func TestCheckout_RaisedSinalPaysTheSinalAndPartOfTheBalance(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 1_200, 25)
	if o.DepositDue().Cents() != 300 || o.CheckoutDue().Cents() != 500 {
		t.Fatalf("deposit %d checkout %d, want 300 and 500", o.DepositDue().Cents(), o.CheckoutDue().Cents())
	}
	confirmed, err := o.RecordOnlinePayment(online(t, o, order.PaymentDeposit, 500))
	if err != nil || !confirmed {
		t.Fatalf("confirmed %v err %v", confirmed, err)
	}
	if c, _ := o.Checkout(); c.State != order.CheckoutPaid {
		t.Errorf("checkout %s, want paid", c.State)
	}
	if o.DepositDue().Cents() != 300 || o.BalanceDue().Cents() != 700 {
		t.Errorf("deposit %d balance %d, want the sinal kept at 300 and 700 left", o.DepositDue().Cents(), o.BalanceDue().Cents())
	}
	if o.Phase() == workflow.PhaseAwaitingDeposit {
		t.Error("a paid checkout sinal left the order waiting")
	}
}

func TestCheckout_SmallSaldoIsPaidAtCheckout(t *testing.T) {
	t.Parallel()
	// ADR 0048 choice D: R$ 8,00 at 50% would leave R$ 3,00 that nobody
	// could pay, so the checkout takes the whole order.
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 800, 50)
	if o.CheckoutKind() != order.PaymentDeposit || o.CheckoutDue().Cents() != 800 {
		t.Fatalf("checkout %s %d, want the sinal kind for the total, 800", o.CheckoutKind(), o.CheckoutDue().Cents())
	}
	confirmed, err := o.RecordOnlinePayment(online(t, o, order.PaymentDeposit, 800))
	if err != nil || !confirmed {
		t.Fatalf("confirmed %v err %v", confirmed, err)
	}
	if c, _ := o.Checkout(); c.State != order.CheckoutPaid || !o.BalanceDue().IsZero() {
		t.Errorf("checkout %s balance %s, want paid in full", c.State, o.BalanceDue().PtBR())
	}
}

func TestCheckout_PaymentBelowTheAmountKeepsItAwaiting(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 0)
	if _, err := o.RecordOnlinePayment(online(t, o, order.PaymentBalance, 1_000)); err != nil {
		t.Fatal(err)
	}
	if !o.AwaitsCheckout() || o.Phase() != workflow.PhaseAwaitingDeposit {
		t.Error("half the checkout amount released the order")
	}
}

func TestCheckout_OwnerReleasesWithoutThePayment(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 0)
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if c, _ := o.Checkout(); c.State != order.CheckoutReleased || o.AwaitsCheckout() {
		t.Errorf("checkout %s, want released", c.State)
	}
	if o.Phase() == workflow.PhaseAwaitingDeposit {
		t.Error("the release did not move the order on")
	}
	found := false
	for _, e := range o.PendingHistory() {
		if e.Kind == order.HistoryReleased {
			found = e.Checkout && !e.By.IsZero()
		}
	}
	if !found {
		t.Error(`want "{Nome} liberou o pedido sem o pagamento": a released entry by the owner with checkout`)
	}
}

func TestExpireCheckout(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 0)
	c, _ := o.Checkout()
	if done, err := o.ExpireCheckout(c.ExpiresAt.Add(-time.Second)); err != nil || done {
		t.Fatalf("before the deadline: %v %v, want nothing", done, err)
	}
	if _, err := o.ExpireCheckout(time.Time{}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no time: %v, want ErrInvalid", err)
	}
	done, err := o.ExpireCheckout(c.ExpiresAt)
	if err != nil || !done {
		t.Fatalf("at the deadline: %v %v", done, err)
	}
	reason, cancelled := o.CancelReason()
	if !cancelled || reason != order.CheckoutExpiredReason {
		t.Errorf("cancel %q %v, want %q", reason, cancelled, order.CheckoutExpiredReason)
	}
	if c, _ := o.Checkout(); c.State != order.CheckoutExpired || o.AwaitsCheckout() {
		t.Errorf("checkout %s, want expired", c.State)
	}
	last := o.PendingHistory()[len(o.PendingHistory())-1]
	if last.Kind != order.HistoryCancelled || !last.By.IsZero() || !last.Checkout || last.Reason != order.CheckoutExpiredReason {
		t.Errorf("history %+v, want the system's cancel", last)
	}
	if done, _ := o.ExpireCheckout(c.ExpiresAt.Add(time.Hour)); done {
		t.Error("a second expiry did something")
	}
	if _, err := o.RecordOnlinePayment(online(t, o, order.PaymentBalance, 2_000)); !errors.Is(err, order.ErrOrderClosed) {
		t.Errorf("a payment after the cancel: %v, want ErrOrderClosed (the charge refunds it)", err)
	}

	paid := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 0)
	if _, err := paid.RecordOnlinePayment(online(t, paid, order.PaymentBalance, 2_000)); err != nil {
		t.Fatal(err)
	}
	if done, _ := paid.ExpireCheckout(c.ExpiresAt.Add(time.Hour)); done {
		t.Error("a paid order expired")
	}
}

func TestNoteLatePayment(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 0)
	if _, err := o.NoteLatePayment(order.LateRefunding, nil); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("before the expiry: %v, want ErrInvalid", err)
	}
	c, _ := o.Checkout()
	if _, err := o.ExpireCheckout(c.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	before := len(o.PendingHistory())
	if changed, err := o.NoteLatePayment(order.LateRefunding, nil); err != nil || !changed {
		t.Fatalf("refunding: %v %v", changed, err)
	}
	if changed, _ := o.NoteLatePayment(order.LateRefunding, nil); changed {
		t.Error("the same state twice changed something")
	}
	if _, err := o.NoteLatePayment(order.LateRefunded, nil); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("refunded without the refund: %v, want ErrInvalid", err)
	}
	refund := &order.LateRefund{Amount: brl(t, 2_000), Method: order.MethodPix, At: day1}
	if changed, err := o.NoteLatePayment(order.LateRefunded, refund); err != nil || !changed {
		t.Fatalf("refunded: %v %v", changed, err)
	}
	entries := o.PendingHistory()[before:]
	if len(entries) != 1 || entries[0].Kind != order.HistoryPaymentRefunded || !entries[0].Checkout ||
		!entries[0].By.IsZero() || !entries[0].Payment.IsZero() || entries[0].Amount.Cents() != 2_000 || !entries[0].Online {
		t.Errorf("history %+v, want the system's refund of the late payment", entries)
	}
	if changed, _ := o.NoteLatePayment(order.LateToRefund, nil); changed {
		t.Error("a refunded late payment went back to to_refund")
	}
	if c, _ := o.Checkout(); c.Late != order.LateRefunded {
		t.Errorf("late %s, want refunded", c.Late)
	}
}

func TestNew_CheckoutOnlyForStorePageOrders(t *testing.T) {
	t.Parallel()
	s := testkit.NewOrder().Spec(t)
	s.Checkout = true
	if _, err := order.New(s); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a staff order paid at checkout: %v, want ErrInvalid", err)
	}
	// ADR 0048 section 2: every new store page order is paid when it is made.
	s = testkit.NewOrder().FromStore().Spec(t)
	s.Checkout = false
	if _, err := order.New(s); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a store page order without the checkout term: %v, want ErrInvalid", err)
	}
	o := testkit.NewOrder().FromStore().PaidAtCheckout().Build(t)
	created := o.PendingHistory()[0]
	if created.Kind != order.HistoryCreated || !created.Checkout {
		t.Errorf("created entry %+v, want the checkout mark", created)
	}
}

func TestBelowStoreMinimum(t *testing.T) {
	t.Parallel()
	low := testkit.NewOrder().FromStore().WithItem(testkit.ItemOpts{Price: 499}).Build(t)
	ok := testkit.NewOrder().FromStore().WithItem(testkit.ItemOpts{Price: 500}).Build(t)
	staff := testkit.NewOrder().WithItem(testkit.ItemOpts{Price: 100}).Build(t)
	if !low.BelowStoreMinimum() || ok.BelowStoreMinimum() || staff.BelowStoreMinimum() {
		t.Errorf("below: 4,99 %v, 5,00 %v, staff %v; want true, false, false",
			low.BelowStoreMinimum(), ok.BelowStoreMinimum(), staff.BelowStoreMinimum())
	}
	withFreight := testkit.NewOrder().FromStore().WithItem(testkit.ItemOpts{Price: 400}).WithShipping(2_000).Build(t)
	if !withFreight.BelowStoreMinimum() {
		t.Error("the frete counted towards the minimum (ADR 0046 choice E)")
	}
}

func TestRestore_CheckoutTerm(t *testing.T) {
	t.Parallel()
	o := checkoutOrder(t, testkit.PresetEncomendaMontagem, 2_000, 0)
	rec := o.Record()
	back, err := order.Restore(rec, o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := back.Checkout(); !ok || c.State != order.CheckoutAwaiting {
		t.Errorf("restored checkout %+v %v", c, ok)
	}
	bad := []func(r *order.Record){
		func(r *order.Record) { r.Checkout.State = "lost" },
		func(r *order.Record) { r.Checkout.ExpiresAt = time.Time{} },
		func(r *order.Record) { r.Checkout.State = order.CheckoutExpired },
		func(r *order.Record) { r.Checkout.Late = order.LateRefunding },
		func(r *order.Record) { r.Checkout.Late = "lost" },
	}
	for i, change := range bad {
		r := o.Record()
		change(&r)
		if _, err := order.Restore(r, o.Workflow()); !errors.Is(err, order.ErrInvalidRecord) {
			t.Errorf("case %d: err = %v, want ErrInvalidRecord", i, err)
		}
	}
	staff := testkit.NewOrder().Build(t).Record()
	staff.Checkout = &order.Checkout{State: order.CheckoutAwaiting, ExpiresAt: day1}
	if _, err := order.Restore(staff, testkit.Preset(t, testkit.PresetEncomendaMontagem)); !errors.Is(err, order.ErrInvalidRecord) {
		t.Errorf("a staff order with a checkout term: %v, want ErrInvalidRecord", err)
	}
}
