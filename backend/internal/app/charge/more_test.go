package charge_test

import (
	"errors"
	"fmt"
	"testing"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewService_NamesTheMissingDependency(t *testing.T) {
	t.Parallel()
	if _, err := appcharge.NewService(appcharge.Deps{}); err == nil || err.Error() != "charge service: Provider is required" {
		t.Errorf("error = %v", err)
	}
}

func TestErrors_ReadForLogsAndForUsers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.provider.FailWith("CreateAccount", fmt.Errorf("x: %w", appcharge.ErrProviderUnavailable))
	_, err := w.svc.OpenAccount(w.as(w.owner), openInput())
	if err == nil || !errors.Is(err, appcharge.ErrProviderUnavailable) {
		t.Fatal(err)
	}
	o := w.newOrder(100000, 40000)
	w.provider.FailWith("CreateAccount", nil)
	w.approvedAccount()
	_, err = w.svc.CreateCharge(w.as(w.staff), appcharge.CreateChargeInput{Order: o.ID, Kind: order.PaymentBalance, Key: key("a")})
	if err != nil {
		t.Fatal(err)
	}
	w2 := newWorld(t)
	w2.approvedAccount()
	paid := w2.newOrder(100000, 0)
	_, err = w2.svc.CreateCharge(w2.as(w2.staff), appcharge.CreateChargeInput{Order: paid.ID, Kind: order.PaymentDeposit, Key: key("b")})
	if err == nil || err.Error() == "" || !errors.Is(err, appcharge.ErrNothingToCharge) {
		t.Errorf("refusal text: %v", err)
	}
}

func TestRefresh_AnOutageIsTheOwnersPtBRMessage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	w.provider.FailWith("AccountStatus", appcharge.ErrProviderUnavailable)
	_, err := w.svc.RefreshAccount(w.as(w.owner))
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != appcharge.MsgAsaasUnavailable || msg.Error() == "" {
		t.Fatalf("%v", err)
	}
	if v, _ := w.svc.Account(w.as(w.owner)); !v.Approved {
		t.Error("an outage must not reject the account")
	}
	if err := w.svc.RefreshStore(w.as(w.system), shared.TenantID{1}); err == nil {
		t.Error("refreshed another store")
	}
}

func TestRefund_AnotherSplitIsNotEncomendos(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, pay := w.paidPix(o)
	w.provider.Tamper(pay, func(p *appcharge.ProviderPayment) {
		p.Splits = []appcharge.ProviderSplit{{ID: "a", WalletID: "w1"}, {ID: "b", WalletID: "w2"}}
	})
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(1000), Key: key("r")}); err != nil {
		t.Fatal(err)
	}
	p, _ := w.provider.Payment(pay)
	if len(p.Refunds[0].Splits) != 0 {
		t.Errorf("a split that is not Encomendo's was named: %+v", p.Refunds[0].Splits)
	}
	// Two splits, one of them Encomendo's wallet.
	w.provider.Tamper(pay, func(p *appcharge.ProviderPayment) {
		p.Splits = []appcharge.ProviderSplit{{ID: "a", WalletID: "w1"}, {ID: "b", WalletID: "wallet-encomendo"}}
	})
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(1000), Key: key("r2")}); err != nil {
		t.Fatal(err)
	}
	p, _ = w.provider.Payment(pay)
	if got := p.Refunds[1].Splits; len(got) != 1 || got[0].SplitID != "b" {
		t.Errorf("splits = %+v", got)
	}
}

func TestApplyPayment_APaymentThatExpiresAfterItWasPaidChangesNothing(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	_, _, pay := w.paidPix(o)
	w.provider.SetPaymentStatus(pay, appcharge.StatusOverdue)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeUnchanged {
		t.Errorf("%+v, %v", res, err)
	}
	w.provider.SetPaymentStatus(pay, appcharge.StatusRefundInProgress)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeUnchanged {
		t.Errorf("refund in progress: %+v, %v", res, err)
	}
}

func TestApplyPayment_OutagesAndRejectedKeys(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.provider.FailWith("GetPayment", appcharge.ErrProviderUnavailable)
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("outage: %v", err)
	}
	w.provider.FailWith("GetPayment", nil)
	w.provider.Pay(pay)
	w.orders.FailWith(errors.New("order store down"))
	if _, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err == nil {
		t.Error("an order store failure was swallowed")
	}
	w.orders.FailWith(nil)
	if cs, as := w.state(o); cs != charge.StateOpen || as != charge.AttemptPending {
		t.Errorf("a failed apply left %s, %s: it must change nothing so the event retries", cs, as)
	}
	w.provider.FailWith("ListInstallmentPayments", appcharge.ErrProviderUnavailable)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Errorf("a single payment never lists an installment: %+v, %v", res, err)
	}
}

func TestPayPix_ClosedWhileTheCodeWasBeingMade(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	w.provider.OnCreatePayment = func() { w.ledger.SetOrder(o.ID, 40000, true) }
	_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
	if w.provider.Count("CancelPayment") != 1 {
		t.Error("the payment nobody can match was left alive")
	}
	card := w.newOrder(100000, 40000)
	w.provider.OnCreatePayment = func() { w.ledger.SetOrder(card.ID, 40000, true) }
	_, err = w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(card), Installments: 2})
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
	if w.provider.Count("CancelInstallment") != 1 {
		t.Error("the installment nobody can match was left alive")
	}
}

// TestPayPix_TheOrderShrankWhileTheCodeWasBeingMade: the store function
// refuses the attempt when its Cobrança asks more than the order still owes;
// the page then hears that the amount changed, not that payments are off,
// and the Asaas payment nobody can match is cancelled. Found by the step
// 10.11 end to end: the page re-showed the form with no word.
func TestPayPix_TheOrderShrankWhileTheCodeWasBeingMade(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	w.provider.OnCreatePayment = func() {
		w.ledger.SetOrder(o.ID, 30000, false)
		w.orders.SetDue(appcharge.OrderDue{
			Order: o.ID, Number: "P-0231", CustomerName: "Maria Souza", Currency: "BRL", DepositOwed: brl(12000), BalanceDue: brl(30000),
			Total: brl(30000), AwaitingDeposit: true,
		})
	}
	_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	errIs(t, err, appcharge.ErrAmountChanged)
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != appcharge.MsgAmountChanged {
		t.Errorf("message = %v, want %q", err, appcharge.MsgAmountChanged)
	}
	if w.provider.Count("CancelPayment") != 1 {
		t.Error("the payment nobody can match was left alive")
	}
}

func TestPayPix_RefusesWhatCannotBePaid(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	_, err := sf.PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: shared.ChargeID{9}, Payer: payer()})
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
	_, err = sf.PayPix(w.page(), appcharge.PixInput{Token: shared.Secret{3}, Payer: payer()})
	errIs(t, err, appcharge.ErrOrderNotFound)
	// The store function bounds what a store page may ask: the order owes less than the order side says.
	w.ledger.SetOrder(o.ID, 100, false)
	_, err = sf.PayPix(w.page(), w.pix(o))
	if err == nil {
		t.Error("a charge above what the order owes was opened")
	}
	// An order that owes nothing: nothing to pay.
	w.ledger.SetOrder(o.ID, 0, false)
	if v, err := sf.PaymentOptions(w.page(), o.Token); err != nil || v.Enabled {
		t.Errorf("%+v, %v", v, err)
	}
}

func TestPaymentOptions_ShowsTheOpenCardPayment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()
	card, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 2})
	if err != nil {
		t.Fatal(err)
	}
	v, err := sf.PaymentOptions(w.page(), o.Token)
	if err != nil || v.Card == nil || v.Card.InvoiceURL != card.InvoiceURL || v.Pix != nil {
		t.Fatalf("%+v, %v", v, err)
	}
}

func TestCheck_AnOutageOnlyDelays(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	w.provider.FailWith("GetPayment", appcharge.ErrProviderUnavailable)
	v, err := w.svc.Storefront().Check(w.page(), o.Token)
	if err != nil || v.Seen {
		t.Errorf("%+v, %v", v, err)
	}
}

func TestRates_ComeFromTheAccountWhenAsaasAnswers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	if _, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient); err != nil {
		t.Fatal(err)
	}
	w.provider.SetFees(&appcharge.Fees{CardFixedCents: 0, CardOneBP: 200, CardUpToSixBP: 300, CardUpToTwelveBP: 400})
	o := w.newOrder(100000, 30000)
	v, err := w.svc.Storefront().PaymentOptions(w.page(), o.Token)
	if err != nil {
		t.Fatal(err)
	}
	// The store's own 3x: R$ 300,00 × 0,98 ÷ 0,97 = R$ 303,10 (rounded up).
	if got := v.Installments[2]; got.CardCost.Cents() != 310 || got.Total.Cents() != 30310 {
		t.Errorf("3x line = %+v", got)
	}
	// Asaas is read once; the next view comes from the cache.
	before := w.provider.Count("AccountFees")
	if _, err := w.svc.Storefront().PaymentOptions(w.page(), o.Token); err != nil {
		t.Fatal(err)
	}
	if w.provider.Count("AccountFees") != before {
		t.Errorf("the rates were read again: %d calls", w.provider.Count("AccountFees"))
	}
}
