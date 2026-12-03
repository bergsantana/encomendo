package charge_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// state reads the order's newest charge and its newest attempt's state.
func (w *world) state(o storeOrder) (charge.State, charge.AttemptState) {
	w.t.Helper()
	c := w.charges(o)[0]
	atts := c.Attempts()
	return c.State(), atts[len(atts)-1].State()
}

func TestApplyPayment_RecordsAPaidPixOnTheOrder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)

	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeUnchanged {
		t.Fatalf("unpaid: %+v, %v", res, err)
	}
	w.provider.Pay(pay)
	res, err = w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("paid: %+v, %v", res, err)
	}
	rec := w.orders.Recorded()
	if len(rec) != 1 || rec[0].Amount.Cents() != 40000 || rec[0].Method != order.MethodPix || rec[0].Kind != order.PaymentDeposit ||
		rec[0].Order != o.ID || rec[0].Charge != res.Charge || rec[0].Attempt != res.Attempt || rec[0].CardCost.Cents() != 0 {
		t.Fatalf("recorded = %+v", rec)
	}
	if cs, as := w.state(o); cs != charge.StatePaid || as != charge.AttemptReceived {
		t.Errorf("states = %s, %s", cs, as)
	}
	// A replay of the webhook changes nothing.
	res, err = w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeUnchanged || len(w.orders.Recorded()) != 1 {
		t.Errorf("replay: %+v, %v (%d payments)", res, err, len(w.orders.Recorded()))
	}
}

func TestApplyPayment_PayingOneAttemptCancelsTheOthersAtAsaas(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	if _, err := sf.PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pixPay := w.firstPayment(o)
	if _, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 1}); err != nil {
		t.Fatal(err)
	}
	w.provider.Pay(pixPay)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pixPay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	card, _ := w.provider.Payment(w.firstPayment(o))
	if !card.Deleted {
		t.Errorf("the card payment nobody will pay is still alive at Asaas")
	}
	atts := w.charges(o)[0].Attempts()
	if atts[0].State() != charge.AttemptReceived || atts[1].State() != charge.AttemptCancelled {
		t.Errorf("attempt states = %s, %s", atts[0].State(), atts[1].State())
	}
}

func TestApplyPayment_ALatePaymentIsToRefundNeverLost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	// The order shrank below the sinal after the code was made.
	w.orders.SetDue(appcharge.OrderDue{Order: o.ID, Number: "P-0231", Currency: "BRL", DepositOwed: brl(10000), BalanceDue: brl(60000), Total: brl(60000), AwaitingDeposit: true})
	w.provider.Pay(pay)
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeToRefund {
		t.Fatalf("late: %+v, %v", res, err)
	}
	if cs, as := w.state(o); cs != charge.StateToRefund || as != charge.AttemptToRefund || len(w.orders.Recorded()) != 0 {
		t.Errorf("states = %s, %s; recorded %d", cs, as, len(w.orders.Recorded()))
	}
	// The owner refunds it whole through Asaas; the event path closes it.
	c := w.charges(o)[0]
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID(), Attempt: c.Attempts()[0].ID(), Key: key("r")}); err != nil {
		t.Fatal(err)
	}
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRefunded {
		t.Fatalf("refund: %+v, %v", res, err)
	}
	if cs, _ := w.state(o); cs != charge.StateRefunded || len(w.orders.Refunds()) != 0 {
		t.Errorf("state = %s, order refunds %d: a payment the order never recorded has nothing to void", cs, len(w.orders.Refunds()))
	}
}

func TestApplyPayment_ACancelledOrderMakesItToRefund(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.orders.SetDue(appcharge.OrderDue{Order: o.ID, Number: "P-0231", Currency: "BRL", Closed: true})
	w.provider.Pay(pay)
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeToRefund {
		t.Fatalf("%+v, %v", res, err)
	}
}

func TestApplyPayment_TwoAttemptsPaidTheSecondIsToRefund(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	if _, err := sf.PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	first := w.firstPayment(o)
	w.clock.Advance(10 * time.Hour) // the first code expires, the client gets another
	if _, err := sf.PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	second := w.firstPayment(o)
	w.provider.Pay(first)
	w.provider.Pay(second)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, first); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("first: %+v, %v", res, err)
	}
	// The cancel at Asaas raced the payment: both were paid.
	w.provider.Pay(second)
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, second)
	if err != nil || res.Outcome != appcharge.OutcomeToRefund {
		t.Fatalf("second: %+v, %v", res, err)
	}
	c := w.charges(o)[0]
	if c.State() != charge.StatePaid || !c.NeedsRefund() || len(w.orders.Recorded()) != 1 {
		t.Errorf("charge %s, needs refund %v, recorded %d", c.State(), c.NeedsRefund(), len(w.orders.Recorded()))
	}
}

func TestApplyPayment_ACardInInstallmentsIsRecordedOnceWhenAllArePaid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	if _, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient); err != nil {
		t.Fatal(err)
	}
	o := w.newOrder(120000, 0)
	if _, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3}); err != nil {
		t.Fatal(err)
	}
	first := w.firstPayment(o)
	p1, _ := w.provider.Payment(first)
	// Only the first installment is confirmed so far.
	w.provider.SetPaymentStatus(first, appcharge.StatusConfirmed)
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, first)
	if err != nil || res.Outcome != appcharge.OutcomeWaiting || len(w.orders.Recorded()) != 0 {
		t.Fatalf("one of three: %+v, %v", res, err)
	}
	w.provider.Pay(first) // every payment of the installment
	// The event may name the second payment: it finds the same attempt.
	var second string
	for _, id := range []string{"pay_0005", "pay_0006", "pay_0007", "pay_0008"} {
		if p, ok := w.provider.Payment(id); ok && p.InstallmentID == p1.InstallmentID && p.ID != first {
			second = id
		}
	}
	res, err = w.svc.ApplyPayment(w.as(w.system), w.tenant, second)
	if err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("all confirmed: %+v, %v", res, err)
	}
	rec := w.orders.Recorded()
	if len(rec) != 1 || rec[0].Installments != 3 || rec[0].Method != order.MethodCreditCard || rec[0].Amount.Cents() != 120000 || rec[0].CardCost.Cents() == 0 {
		t.Fatalf("recorded = %+v, want one card payment with its card cost", rec)
	}
	if _, as := w.state(o); as != charge.AttemptConfirmed {
		t.Errorf("attempt = %s, want confirmed until the money lands", as)
	}
	w.provider.Receive(first)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, first); err != nil || res.Outcome != appcharge.OutcomeSettled {
		t.Fatalf("landed: %+v, %v", res, err)
	}
	if _, as := w.state(o); as != charge.AttemptReceived || len(w.orders.Recorded()) != 1 {
		t.Errorf("attempt = %s", as)
	}
}

func TestApplyPayment_Chargebacks(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		end   func(w *world, pay string)
		want  appcharge.Outcome
		state charge.State
		void  int
	}{
		{"won", func(w *world, pay string) {
			w.provider.SetPaymentStatus(pay, appcharge.StatusAwaitingChargebackReversal)
		}, appcharge.OutcomeContestWon, charge.StatePaid, 0},
		{"lost", func(w *world, pay string) { w.provider.Refund(pay, 40000, 400) }, appcharge.OutcomeContestLost, charge.StateRefunded, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.approvedAccount()
			o := w.newOrder(100000, 40000)
			_, _, pay := w.paidPix(o)
			w.provider.SetPaymentStatus(pay, appcharge.StatusChargebackRequested)
			res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
			if err != nil || res.Outcome != appcharge.OutcomeContested {
				t.Fatalf("chargeback: %+v, %v", res, err)
			}
			if cs, _ := w.state(o); cs != charge.StateContested {
				t.Fatalf("charge = %s", cs)
			}
			if res, _ := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); res.Outcome != appcharge.OutcomeUnchanged {
				t.Errorf("a replayed chargeback = %s", res.Outcome)
			}
			tt.end(w, pay)
			res, err = w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
			if err != nil || res.Outcome != tt.want {
				t.Fatalf("decision: %+v, %v", res, err)
			}
			if cs, _ := w.state(o); cs != tt.state || len(w.orders.Refunds()) != tt.void {
				t.Errorf("charge = %s, voids = %d", cs, len(w.orders.Refunds()))
			}
		})
	}
}

func TestApplyPayment_AnUnpaidPaymentThatExpiresCancelsTheAttempt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.provider.SetPaymentStatus(pay, appcharge.StatusOverdue)
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeCancelled {
		t.Fatalf("%+v, %v", res, err)
	}
	if cs, as := w.state(o); cs != charge.StateOpen || as != charge.AttemptCancelled {
		t.Errorf("states = %s, %s", cs, as)
	}
	// A payment that still arrives is recorded all the same.
	w.provider.Pay(pay)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Errorf("a late Pix: %+v, %v", res, err)
	}
}

func TestApplyPayment_NeverTrustsAPaymentThatIsNotTheAttempts(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.provider.Pay(pay)
	// Asaas says it is another reference, or another amount.
	w.provider.Tamper(pay, func(p *appcharge.ProviderPayment) { p.ExternalReference = "someone-else" })
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); !errors.Is(err, appcharge.ErrPaymentMismatch) {
		t.Errorf("another reference: %v", err)
	}
	// A payment that names no attempt is not this attempt's either: every
	// payment Encomendo makes names one.
	w.provider.Tamper(pay, func(p *appcharge.ProviderPayment) { p.ExternalReference = "" })
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); !errors.Is(err, appcharge.ErrPaymentMismatch) {
		t.Errorf("no reference: %v", err)
	}
	attempt := w.charges(o)[0].Attempts()[0].ID().String()
	w.provider.Tamper(pay, func(p *appcharge.ProviderPayment) { p.ExternalReference = attempt; p.AmountCents = 1 })
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); !errors.Is(err, appcharge.ErrPaymentMismatch) {
		t.Errorf("another amount: %v", err)
	}
	if len(w.orders.Recorded()) != 0 {
		t.Error("a payment that did not match was recorded")
	}
}

func TestApplyPayment_UnknownPaymentsAreIgnored(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	// Asaas has no such payment for the store's key.
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, "pay_nope"); err != nil || res.Outcome != appcharge.OutcomeIgnored {
		t.Errorf("unknown at Asaas: %+v, %v", res, err)
	}
	// A payment the owner made in Asaas itself: it exists but no attempt holds it.
	key := w.accountKey()
	if _, err := w.provider.CreatePayment(context.Background(), key, appcharge.PaymentInput{CustomerID: "c", Method: appcharge.MethodPix, AmountCents: 1000, Installments: 1}); err != nil {
		t.Fatal(err)
	}
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, "pay_0003"); err != nil || res.Outcome != appcharge.OutcomeIgnored {
		t.Errorf("not ours: %+v, %v", res, err)
	}
}

func TestApplyPayment_Authorization(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	other := shared.TenantID(w.ids.NewID())
	otherSystem, _ := shared.NewSystemPrincipal(other)
	for name, ctx := range map[string]context.Context{
		"owner": w.as(w.owner), "staff": w.as(w.staff), "store page": w.page(), "nobody": context.Background(),
		"another store's system": w.as(otherSystem),
	} {
		if _, err := w.svc.ApplyPayment(ctx, w.tenant, "pay_1"); err == nil {
			t.Errorf("%s ran ApplyPayment", name)
		}
		if _, err := w.svc.CancelOpenCharges(ctx, w.tenant, shared.OrderID{1}); err == nil {
			t.Errorf("%s ran CancelOpenCharges", name)
		}
		if err := w.svc.RefreshStore(ctx, w.tenant); err == nil {
			t.Errorf("%s ran RefreshStore", name)
		}
		if _, err := w.svc.Unsettled(ctx, w.tenant, start, 10); err == nil {
			t.Errorf("%s ran Unsettled", name)
		}
	}
	if n := w.provider.Count("GetPayment"); n != 0 {
		t.Errorf("a refused call reached Asaas")
	}
}

func TestApplyPayment_OtherStoresKeyIsNeverUsed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w2 := newWorld(t)
	w2.approvedAccount()
	// The system of store B asks for a payment of store A: B has no such
	// charge, and Asaas (with B's key) has no such payment.
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	if res, err := w2.svc.ApplyPayment(w2.as(w2.system), w2.tenant, w.firstPayment(o)); err != nil || res.Outcome != appcharge.OutcomeIgnored {
		t.Errorf("B applied A's payment: %+v, %v", res, err)
	}
}

func TestCancelOpenCharges(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	sys := w.as(w.system)
	n, err := w.svc.CancelOpenCharges(sys, w.tenant, o.ID)
	if err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if cs, as := w.state(o); cs != charge.StateCancelled || as != charge.AttemptCancelled {
		t.Errorf("states = %s, %s", cs, as)
	}
	if p, _ := w.provider.Payment(w.firstPayment(o)); !p.Deleted {
		t.Error("the Asaas payment is alive")
	}
	if got := w.eventNames(); got[len(got)-1] != "charge.cancelled" {
		t.Errorf("events = %v", got)
	}
	if n, err := w.svc.CancelOpenCharges(sys, w.tenant, o.ID); err != nil || n != 0 {
		t.Errorf("again: %d, %v", n, err)
	}
	// A charge paid meanwhile is left to ApplyPayment.
	o2 := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o2)); err != nil {
		t.Fatal(err)
	}
	w.provider.Pay(w.firstPayment(o2))
	if n, err := w.svc.CancelOpenCharges(sys, w.tenant, o2.ID); err != nil || n != 0 {
		t.Errorf("paid: %d, %v", n, err)
	}
	if cs, _ := w.state(o2); cs != charge.StateOpen {
		t.Errorf("a paid charge was cancelled: %s", cs)
	}
}

func TestRefreshStoreAndUnsettled(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.OpenAccount(w.as(w.owner), openInput()); err != nil {
		t.Fatal(err)
	}
	sys := w.as(w.system)
	if err := w.svc.RefreshStore(sys, w.tenant); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.svc.Account(w.as(w.owner)); !v.Approved || w.ledger.LastRefreshed(w.tenant).IsZero() {
		t.Errorf("not refreshed: %+v", v)
	}
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	if ids, err := w.svc.Unsettled(sys, w.tenant, start, 10); err != nil || len(ids) != 0 {
		t.Errorf("a fresh attempt is not stale: %v, %v", ids, err)
	}
	w.clock.Advance(20 * time.Minute)
	ids, err := w.svc.Unsettled(sys, w.tenant, w.clock.Now().Add(-15*time.Minute), 10)
	if err != nil || len(ids) != 1 || ids[0] != w.firstPayment(o) {
		t.Errorf("stale = %v, %v", ids, err)
	}
	// A daily refresh with a rejected key marks the account, once.
	w.provider.RejectKey(w.accountKey().Reveal())
	if err := w.svc.RefreshStore(sys, w.tenant); !errors.Is(err, appcharge.ErrProviderUnauthorized) {
		t.Fatalf("rejected key: %v", err)
	}
	if v, _ := w.svc.Account(w.as(w.owner)); v.State != charge.AccountRejected {
		t.Errorf("state = %s", v.State)
	}
}

func TestAttention_ListsWhatHojeShows(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	_, _, pay := w.paidPix(o)
	w.provider.SetPaymentStatus(pay, appcharge.StatusChargebackRequested)
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil {
		t.Fatal(err)
	}
	var list []*charge.Charge
	err := w.tx.WithinTx(w.as(w.staff), func(ctx context.Context) error {
		var err error
		list, err = w.ledger.Charges().Attention(ctx, w.tenant)
		return err
	})
	if err != nil || len(list) != 1 || list[0].State() != charge.StateContested {
		t.Errorf("%v, %v", list, err)
	}
}
