package charge_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestStorefront_ScopeIsTheStorePage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	for name, ctx := range map[string]context.Context{
		"owner": w.as(w.owner), "staff": w.as(w.staff), "system": w.as(w.system), "nobody": context.Background(),
	} {
		if _, err := sf.PaymentOptions(ctx, o.Token); err == nil {
			t.Errorf("%s: PaymentOptions answered", name)
		}
		if _, err := sf.PayPix(ctx, w.pix(o)); err == nil {
			t.Errorf("%s: PayPix answered", name)
		}
		if _, err := sf.PayCard(ctx, appcharge.CardInput{PixInput: w.pix(o), Installments: 1}); err == nil {
			t.Errorf("%s: PayCard answered", name)
		}
		if _, err := sf.Check(ctx, o.Token); err == nil {
			t.Errorf("%s: Check answered", name)
		}
	}
	if n := w.provider.Count("CreatePayment"); n != 0 {
		t.Errorf("a refused call reached Asaas")
	}
}

func TestPaymentOptions_ShowsWhatIsDueAndTheInstallmentLines(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()

	v, err := sf.PaymentOptions(w.page(), o.Token)
	if err != nil || v.Enabled || v.Due != nil {
		t.Fatalf("without an account: %+v, %v", v, err)
	}
	w.approvedAccount()
	v, err = sf.PaymentOptions(w.page(), o.Token)
	if err != nil || !v.Enabled || v.Due == nil || v.Due.Kind != order.PaymentDeposit || v.Due.Amount.Cents() != 30000 || v.Number != "P-0231" {
		t.Fatalf("a sinal due: %+v, %v", v, err)
	}
	if len(v.Installments) != 12 || v.ClientPaysInterest || v.Installments[2].CardCost.Cents() != 0 || v.Installments[2].Installment.Cents() != 10000 {
		t.Errorf("the store pays: lines = %+v", v.Installments)
	}
	if v.Minimum.Cents() != 500 || v.BelowMinimum {
		t.Errorf("minimum = %v below %v", v.Minimum, v.BelowMinimum)
	}
	if _, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient); err != nil {
		t.Fatal(err)
	}
	v, _ = sf.PaymentOptions(w.page(), o.Token)
	if !v.ClientPaysInterest || v.Installments[2].CardCost.Cents() == 0 || v.Installments[0].CardCost.Cents() != 0 {
		t.Errorf("the client pays: lines = %+v", v.Installments)
	}
	if _, err := sf.PaymentOptions(w.page(), shared.Secret{9}); !errors.Is(err, appcharge.ErrOrderNotFound) {
		t.Errorf("unknown token: %v", err)
	}
}

func TestPaymentOptions_NoSinalAsksForTheWholeOrderAndAStaffChargeWins(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 0)
	sf := w.svc.Storefront()
	v, err := sf.PaymentOptions(w.page(), o.Token)
	if err != nil || v.Due == nil || v.Due.Kind != order.PaymentBalance || v.Due.Amount.Cents() != 100000 || v.Due.Charge != (shared.ChargeID{}) {
		t.Fatalf("no sinal: %+v, %v", v.Due, err)
	}
	c := w.staffCharge(o, order.PaymentBalance, "k")
	v, _ = sf.PaymentOptions(w.page(), o.Token)
	if v.Due.Charge != c.ID || !v.Due.ExpiresAt.Equal(c.ExpiresAt) {
		t.Errorf("the staff Cobrança is not the one asked: %+v", v.Due)
	}
	w.clock.Advance(4 * 24 * time.Hour)
	v, _ = sf.PaymentOptions(w.page(), o.Token)
	if v.Due.Charge != (shared.ChargeID{}) {
		t.Errorf("an expired staff Cobrança is still asked: %+v", v.Due)
	}
}

func TestPaymentOptions_BelowTheMinimumKeepsTheManualFlow(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 300)
	v, err := w.svc.Storefront().PaymentOptions(w.page(), o.Token)
	if err != nil || v.Enabled || !v.BelowMinimum || len(v.Installments) != 0 {
		t.Fatalf("%+v, %v", v, err)
	}
	_, err = w.svc.Storefront().PayPix(w.page(), w.pix(o))
	errIs(t, err, charge.ErrBelowMinimum)
}

func TestPayPix_OpensTheChargeAndTheAsaasPayment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	v, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	if err != nil {
		t.Fatal(err)
	}
	if v.Amount.Cents() != 40000 || v.Payload == "" || v.ImagePNG == "" || v.Expired || !v.ExpiresAt.After(start) {
		t.Fatalf("view = %+v", v)
	}
	pay, ok := w.provider.Payment(w.firstPayment(o))
	if !ok || pay.AmountCents != 40000 || pay.Method != appcharge.MethodPix || pay.ExternalReference != v.Attempt.String() {
		t.Fatalf("Asaas payment = %+v", pay)
	}
	if len(pay.Splits) != 1 || pay.Splits[0].WalletID != "wallet-encomendo" || pay.Splits[0].AmountCents != 400 {
		t.Errorf("the Taxa do Encomendo split = %+v, want R$ 4,00 to Encomendo's wallet", pay.Splits)
	}
	cs := w.provider.Customers()
	if len(cs) != 1 || cs[0].Name != "Maria Souza" || cs[0].CPFCNPJ.Reveal() != "24971563792" {
		t.Errorf("customer = %+v", cs)
	}
	list := w.charges(o)
	if len(list) != 1 || list[0].Origin() != charge.OriginStorePage || list[0].Attempts()[0].Price().Fee.Cents() != 400 {
		t.Errorf("stored charge = %+v", list)
	}
}

func TestPayPix_TappingAgainReusesTheOpenCode(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	first, err := sf.PayPix(w.page(), w.pix(o))
	if err != nil {
		t.Fatal(err)
	}
	again, err := sf.PayPix(w.page(), w.pix(o))
	if err != nil || again.Attempt != first.Attempt || again.Payload != first.Payload {
		t.Fatalf("again = %+v, %v", again, err)
	}
	if w.provider.Count("CreatePayment") != 1 || w.provider.Count("CreateCustomer") != 1 || len(w.charges(o)) != 1 {
		t.Errorf("a second tap asked Asaas again: %d payments", w.provider.Count("CreatePayment"))
	}
	// An expired code is replaced: "Gerar outro código".
	w.clock.Advance(10 * time.Hour)
	third, err := sf.PayPix(w.page(), w.pix(o))
	if err != nil || third.Attempt == first.Attempt {
		t.Fatalf("after expiry: %+v, %v", third, err)
	}
	if len(w.charges(o)) != 1 || len(w.charges(o)[0].Attempts()) != 2 {
		t.Errorf("the second code must be a second attempt of the same charge")
	}
}

func TestPayPix_TheOrderChangedAfterTheCharge(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	if _, err := sf.PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	w.orders.SetDue(appcharge.OrderDue{Order: o.ID, Number: "P-0231", Currency: "BRL", DepositOwed: brl(35000), BalanceDue: brl(90000), Total: brl(90000), AwaitingDeposit: true})
	w.ledger.SetOrder(o.ID, 90000, false)
	_, err := sf.PayPix(w.page(), w.pix(o))
	errIs(t, err, appcharge.ErrAmountChanged)
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != "O valor do pedido mudou. Confira e tente de novo." {
		t.Errorf("message: %v", err)
	}
}

func TestPayPix_PayerChecks(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	sf := w.svc.Storefront()
	bad := w.pix(o)
	bad.Payer = appcharge.Payer{Name: " ", CPFCNPJ: appcharge.NewSecret("12345678900")}
	_, err := sf.PayPix(w.page(), bad)
	var ve *shared.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 2 {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(fmt.Sprint(err, ve.Fields), "12345678900") {
		t.Error("the document is in the error")
	}
	// A valid CNPJ is accepted too.
	ok := w.pix(o)
	ok.Payer.CPFCNPJ = appcharge.NewSecret("11.222.333/0001-81")
	if _, err := sf.PayPix(w.page(), ok); err != nil {
		t.Errorf("CNPJ payer: %v", err)
	}
	if w.provider.Count("CreateCustomer") != 1 {
		t.Errorf("an invalid payer reached Asaas")
	}
}

func TestPayPix_AsaasRefusesTheDocument(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	w.provider.FailWith("CreateCustomer", &appcharge.RefusedError{Reasons: []string{"CPF 24971563792 inválido"}})
	_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	if fieldMessage(err) != "Confira o CPF." {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(err.Error(), "24971563792") || strings.Contains(fmt.Sprintf("%+v", err), "24971563792") {
		t.Errorf("the document is in the error: %v", err)
	}
}

func TestPayPix_AsaasDownLeavesTheOrderAndNoAttempt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	for _, method := range []string{"CreateCustomer", "CreatePayment", "PixCode"} {
		w.provider.FailWith(method, fmt.Errorf("timeout: %w", appcharge.ErrProviderUnavailable))
		_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
		var msg *appcharge.MessageError
		if !errors.As(err, &msg) || msg.Message() != "Não foi possível abrir o pagamento agora. Tente de novo em instantes." || !errors.Is(err, shared.ErrUnavailable) {
			t.Errorf("%s down: %v", method, err)
		}
		w.provider.FailWith(method, nil)
	}
	for _, c := range w.charges(o) {
		if len(c.Attempts()) != 0 {
			t.Errorf("an attempt was recorded for a payment that never opened")
		}
	}
	// PixCode failed after the payment existed: it was cancelled again.
	if got := w.provider.Count("CancelPayment"); got != 1 {
		t.Errorf("CancelPayment calls = %d: the payment with no code must be cancelled", got)
	}
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Errorf("after Asaas is back: %v", err)
	}
}

func TestPayPix_ARejectedKeyTellsTheWorker(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	w.provider.RejectKey(w.provider.Calls()[len(w.provider.Calls())-1].Key)
	_, err := w.svc.Storefront().PayPix(w.page(), w.pix(o))
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != appcharge.MsgPaymentUnavailable {
		t.Fatalf("error = %v", err)
	}
	names := w.eventNames()
	if len(names) != 1 || names[0] != "charge.key_rejected" {
		t.Fatalf("events = %v", names)
	}
	// The worker reads the account back; Asaas refuses the key again, so it is marked.
	if err := w.svc.RefreshStore(w.as(w.system), w.tenant); !errors.Is(err, appcharge.ErrProviderUnauthorized) {
		t.Fatalf("refresh = %v, want the key refused", err)
	}
	if v, _ := w.svc.Account(w.as(w.owner)); v.Approved {
		t.Error("the account still charges")
	}
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); !errors.Is(err, appcharge.ErrOnlinePaymentOff) {
		t.Errorf("a rejected account took a payment: %v", err)
	}
	if err := w.svc.RefreshStore(w.as(w.staff), w.tenant); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff ran the system's refresh: %v", err)
	}
}

func TestPayCard_PricesTheInstallmentsAndReturnsToTheTrackingPage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	if _, err := w.svc.SetInstallmentCost(w.as(w.owner), charge.InstallmentCostClient); err != nil {
		t.Fatal(err)
	}
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()
	if _, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 13}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("13x: %v", err)
	}
	v, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3})
	if err != nil {
		t.Fatal(err)
	}
	// 3x costs 3,49% against 2,99% in full: R$ 300,00 × 0,9701 ÷ 0,9651.
	if v.Amount.Cents() != 30000 || v.CardCost.Cents() != 156 || v.Total.Cents() != 30156 || v.Installments != 3 || v.ReturnDropped {
		t.Fatalf("view = %+v", v)
	}
	if !strings.HasPrefix(v.InvoiceURL, "https://asaas.test/i/") {
		t.Errorf("invoice = %q", v.InvoiceURL)
	}
	pay, _ := w.provider.Payment(w.firstPayment(o))
	if pay.InstallmentID == "" || pay.Splits[0].AmountCents == 0 {
		t.Errorf("payment = %+v", pay)
	}
	atts := w.charges(o)[0].Attempts()
	if atts[0].Price().Total.Cents() != 30156 || atts[0].Price().Fee.Cents() != 302 || atts[0].Installments() != 3 {
		t.Errorf("attempt price = %+v", atts[0].Price())
	}
	if got := w.provider.Count("CreatePayment"); got != 1 {
		t.Errorf("payments = %d", got)
	}
}

func TestPayCard_ReturnURLAndDroppedReturn(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	w.provider.DropReturn = true
	v, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 1})
	if err != nil || !v.ReturnDropped || v.CardCost.Cents() != 0 || v.Total.Cents() != 30000 {
		t.Fatalf("%+v, %v", v, err)
	}
}

func TestPayCard_TappingAgainReusesThePendingPayment(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()
	first, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 2})
	if err != nil {
		t.Fatal(err)
	}
	again, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 2})
	if err != nil || again.Attempt != first.Attempt || again.InvoiceURL != first.InvoiceURL {
		t.Fatalf("again = %+v, %v", again, err)
	}
	other, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3})
	if err != nil || other.Attempt == first.Attempt {
		t.Fatalf("another installment count reused: %+v, %v", other, err)
	}
	// A payment Asaas says is no longer open is replaced.
	w.provider.SetPaymentStatus(w.firstPayment(o), appcharge.StatusOverdue)
	third, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3})
	if err != nil || third.Attempt == other.Attempt {
		t.Fatalf("an overdue payment was reused: %+v, %v", third, err)
	}
}

func TestPaymentOptions_ShowsTheClientsOwnOpenAttempt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()
	pix, _ := sf.PayPix(w.page(), w.pix(o))
	v, err := sf.PaymentOptions(w.page(), o.Token)
	if err != nil || v.Pix == nil || v.Pix.Attempt != pix.Attempt || v.Pix.Payload != pix.Payload || v.Card != nil {
		t.Fatalf("%+v, %v", v, err)
	}
	w.clock.Advance(10 * time.Hour)
	v, _ = sf.PaymentOptions(w.page(), o.Token)
	if v.Pix == nil || !v.Pix.Expired {
		t.Errorf("an expired code is not marked: %+v", v.Pix)
	}
	if _, err := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 2}); err != nil {
		t.Fatal(err)
	}
}

func TestCheck_ReadsBackAndRaisesAnEvent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()
	if v, err := sf.Check(w.page(), o.Token); err != nil || v.Seen || v.Recorded {
		t.Fatalf("nothing pending: %+v, %v", v, err)
	}
	if _, err := sf.PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	if v, err := sf.Check(w.page(), o.Token); err != nil || v.Seen || len(w.eventNames()) != 0 {
		t.Fatalf("unpaid: %+v, %v", v, err)
	}
	pay := w.firstPayment(o)
	w.provider.Pay(pay)
	v, err := sf.Check(w.page(), o.Token)
	if err != nil || !v.Seen || v.Recorded {
		t.Fatalf("paid at Asaas: %+v, %v", v, err)
	}
	if names := w.eventNames(); len(names) != 1 || names[0] != "charge.payment_seen" {
		t.Fatalf("events = %v", names)
	}
	// The limiter allows 2 reads per attempt: the third is skipped.
	v, err = sf.Check(w.page(), o.Token)
	if err != nil || !v.Throttled {
		t.Fatalf("third read: %+v, %v", v, err)
	}
	// The worker records it; the page then sees it recorded.
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	if v, err := sf.Check(w.page(), o.Token); err != nil || !v.Recorded {
		t.Errorf("after recording: %+v, %v", v, err)
	}
	if _, err := sf.Check(w.page(), shared.Secret{7}); !errors.Is(err, appcharge.ErrOrderNotFound) {
		t.Errorf("unknown token: %v", err)
	}
}

func TestStorefront_AnswersNeverCarryTheFeeOrTheCPF(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 30000)
	sf := w.svc.Storefront()
	pix, _ := sf.PayPix(w.page(), w.pix(o))
	opts, _ := sf.PaymentOptions(w.page(), o.Token)
	card, _ := sf.PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 2})
	shown := fmt.Sprintf("%+v %+v %+v", pix, opts, card)
	for _, secret := range []string{payerCPF, "24971563792", "aact_key", "wallet-encomendo", "Taxa do Encomendo"} {
		if strings.Contains(shown, secret) {
			t.Errorf("a store page answer shows %q", secret)
		}
	}
	for _, e := range w.events.Records() {
		if strings.Contains(string(e.Payload), "24971563792") {
			t.Errorf("event %s carries the CPF", e.Name)
		}
	}
}
