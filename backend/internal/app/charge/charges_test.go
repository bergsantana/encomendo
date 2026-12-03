package charge_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestCreateCharge_TakesTheAmountFromTheOrder(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)

	dep := w.staffCharge(o, order.PaymentDeposit, "k1")
	if dep.Amount.Cents() != 40000 || dep.State != charge.StateOpen || dep.Origin != charge.OriginStaff || dep.Kind != order.PaymentDeposit {
		t.Fatalf("deposit charge = %+v", dep)
	}
	if want := start.Add(charge.StaffLifetime); !dep.ExpiresAt.Equal(want) {
		t.Errorf("expires at %v, want 3 days after creation (%v)", dep.ExpiresAt, want)
	}
	if dep.CreatedBy.IsZero() {
		t.Error("a staff charge keeps its author")
	}
	bal := w.staffCharge(o, order.PaymentBalance, "k2")
	if bal.Amount.Cents() != 100000 {
		t.Errorf("balance charge = %d, want what the order still owes", bal.Amount.Cents())
	}
	if got := w.eventNames(); len(got) != 2 || got[0] != "charge.created" {
		t.Errorf("events = %v", got)
	}
}

func TestCreateCharge_IsIdempotent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	first := w.staffCharge(o, order.PaymentDeposit, "same")
	again := w.staffCharge(o, order.PaymentDeposit, "same")
	if first.ID != again.ID {
		t.Fatalf("a retry made another charge: %v and %v", first.ID, again.ID)
	}
	if n := len(w.charges(o)); n != 1 || len(w.eventNames()) != 1 {
		t.Errorf("charges = %d, events = %v", n, w.eventNames())
	}
	_, err := w.svc.CreateCharge(w.as(w.staff), appcharge.CreateChargeInput{Order: o.ID, Kind: order.PaymentBalance, Key: appKey("same", 9)})
	errIs(t, err, errKeyReused())
}

func TestCreateCharge_Refusals(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	o := w.newOrder(100000, 40000)
	ctx := w.as(w.staff)
	in := appcharge.CreateChargeInput{Order: o.ID, Kind: order.PaymentDeposit, Key: key("a")}

	if _, err := w.svc.CreateCharge(ctx, in); !errors.Is(err, charge.ErrAccountNotApproved) {
		t.Errorf("no account: %v", err)
	}
	w.approvedAccount()
	noKey := in
	noKey.Key = appKey("", 0)
	if _, err := w.svc.CreateCharge(ctx, noKey); !errors.Is(err, appcharge.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
	bad := in
	bad.Kind = "tip"
	if _, err := w.svc.CreateCharge(ctx, bad); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("bad kind: %v", err)
	}
	paid := w.newOrder(100000, 0)
	_, err := w.svc.CreateCharge(ctx, appcharge.CreateChargeInput{Order: paid.ID, Kind: order.PaymentDeposit, Key: key("b")})
	errIs(t, err, appcharge.ErrNothingToCharge)
	tiny := w.newOrder(300, 300)
	_, err = w.svc.CreateCharge(ctx, appcharge.CreateChargeInput{Order: tiny.ID, Kind: order.PaymentDeposit, Key: key("c")})
	errIs(t, err, charge.ErrBelowMinimum)
	if !strings.Contains(fieldMessage(err), "Pagamentos online a partir de R$ 5,00.") {
		t.Errorf("below-minimum message = %q", fieldMessage(err))
	}
	closed := w.newOrder(100000, 40000)
	w.orders.SetDue(appcharge.OrderDue{Order: closed.ID, Number: "P-1", Currency: "BRL", DepositOwed: brl(1), BalanceDue: brl(1), Closed: true})
	_, err = w.svc.CreateCharge(ctx, appcharge.CreateChargeInput{Order: closed.ID, Kind: order.PaymentDeposit, Key: key("d")})
	errIs(t, err, appcharge.ErrOnlinePaymentOff)
	_, err = w.svc.CreateCharge(ctx, appcharge.CreateChargeInput{Order: shared.OrderID(w.ids.NewID()), Kind: order.PaymentDeposit, Key: key("e")})
	errIs(t, err, shared.ErrNotFound)
}

func TestCreateCharge_Authorization(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	in := appcharge.CreateChargeInput{Order: o.ID, Kind: order.PaymentDeposit, Key: key("a")}
	for name, ctx := range map[string]context.Context{
		"viewer": w.as(w.viewer), "system": w.as(w.system), "store page": w.page(), "nobody": context.Background(),
	} {
		if _, err := w.svc.CreateCharge(ctx, in); !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, p := range map[string]shared.Principal{"owner": w.owner, "admin": w.admin, "staff": w.staff} {
		in.Key = key(name)
		if _, err := w.svc.CreateCharge(w.as(p), in); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCancelCharge_CancelsTheAttemptsAtAsaasToo(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)

	if _, err := w.svc.CancelCharge(w.as(w.viewer), c.ID); !errors.Is(err, shared.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	v, err := w.svc.CancelCharge(w.as(w.staff), c.ID)
	if err != nil || v.State != charge.StateCancelled || v.Attempts[0].State != charge.AttemptCancelled {
		t.Fatalf("cancel: %+v, %v", v, err)
	}
	if p, _ := w.provider.Payment(pay); !p.Deleted {
		t.Error("the Asaas payment was left alive")
	}
	if _, err := w.svc.CancelCharge(w.as(w.staff), c.ID); !errors.Is(err, charge.ErrChargeNotOpen) {
		t.Errorf("cancelling twice: %v", err)
	}
	if _, err := w.svc.CancelCharge(w.as(w.staff), shared.ChargeID(w.ids.NewID())); !errors.Is(err, appcharge.ErrChargeNotFound) {
		t.Errorf("unknown: %v", err)
	}
}

func TestCancelCharge_APaidAttemptStopsIt(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	w.provider.Pay(w.firstPayment(o))
	_, err := w.svc.CancelCharge(w.as(w.staff), c.ID)
	errIs(t, err, charge.ErrAlreadyPaid)
	if got := w.charges(o)[0].State(); got != charge.StateOpen {
		t.Errorf("charge state = %s, want it left open for the payment to be recorded", got)
	}
}

func TestCancelCharge_AsaasDown(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c := w.staffCharge(o, order.PaymentDeposit, "k")
	if _, err := w.svc.Storefront().PayPix(w.page(), appcharge.PixInput{Token: o.Token, Charge: c.ID, Payer: payer()}); err != nil {
		t.Fatal(err)
	}
	w.provider.FailWith("CancelPayment", appcharge.ErrProviderUnavailable)
	_, err := w.svc.CancelCharge(w.as(w.staff), c.ID)
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) || msg.Message() != appcharge.MsgAsaasUnavailable {
		t.Fatalf("outage: %v", err)
	}
	if got := w.charges(o)[0].State(); got != charge.StateOpen {
		t.Errorf("charge state = %s: it must stay open when Asaas could not cancel", got)
	}
	// A payment Asaas no longer has is already gone.
	w.provider.FailWith("CancelPayment", appcharge.ErrNotFound)
	if _, err := w.svc.CancelCharge(w.as(w.staff), c.ID); err != nil {
		t.Errorf("a payment gone at Asaas: %v", err)
	}
}

func TestCharges_TheFeeIsTheOwners(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		t.Fatal(err)
	}
	for role, p := range map[string]shared.Principal{"owner": w.owner, "admin": w.admin, "staff": w.staff, "viewer": w.viewer} {
		list, err := w.svc.Charges(w.as(p), o.ID)
		if err != nil || len(list) != 1 || len(list[0].Attempts) != 1 {
			t.Fatalf("%s: %+v, %v", role, list, err)
		}
		a := list[0].Attempts[0]
		if (role == "owner") != (a.Fee != nil && a.FeeRefunded != nil) {
			t.Errorf("%s sees fee %v", role, a.Fee)
		}
		if role == "owner" && a.Fee.Cents() != 400 {
			t.Errorf("fee = %d, want 1%% of R$ 400,00", a.Fee.Cents())
		}
	}
	if _, err := w.svc.Charges(w.as(w.system), o.ID); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("system: %v", err)
	}
}

func TestCharges_AnExpiredStaffChargeReadsExpired(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	w.staffCharge(o, order.PaymentDeposit, "k")
	w.clock.Advance(73 * time.Hour)
	list, err := w.svc.Charges(w.as(w.staff), o.ID)
	if err != nil || list[0].State != charge.StateExpired {
		t.Fatalf("%+v, %v", list, err)
	}
}

func TestRefund_Authorization(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for name, ctx := range map[string]context.Context{
		"admin": w.as(w.admin), "staff": w.as(w.staff), "viewer": w.as(w.viewer), "system": w.as(w.system), "store page": w.page(),
	} {
		_, err := w.svc.Refund(ctx, appcharge.RefundRequest{Key: key("k")})
		if !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{}); !errors.Is(err, appcharge.ErrIdempotencyKeyRequired) {
		t.Errorf("no key: %v", err)
	}
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Key: key("k")}); !errors.Is(err, appcharge.ErrChargeNotFound) {
		t.Errorf("no charge: %v", err)
	}
}

// paidPix makes a paid Pix attempt of R$ 400,00 on a R$ 1.000,00 order and
// returns its charge, attempt and provider payment.
func (w *world) paidPix(o storeOrder) (appcharge.OrderCharge, shared.ChargeAttemptID, string) {
	w.t.Helper()
	if _, err := w.svc.Storefront().PayPix(w.page(), w.pix(o)); err != nil {
		w.t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.provider.Pay(pay)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		w.t.Fatalf("apply: %+v, %v", res, err)
	}
	list, err := w.svc.Charges(w.as(w.owner), o.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	return list[0], list[0].Attempts[0].ID, pay
}

func TestRefund_PartialPixNamesTheFeeToGiveBack(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, pay := w.paidPix(o)

	v, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(10000), Key: key("r1")})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := w.provider.Payment(pay)
	if p.RefundedCents() != 10000 || len(p.Refunds) != 1 || len(p.Refunds[0].Splits) != 1 || p.Refunds[0].Splits[0].AmountCents != 100 {
		t.Fatalf("Asaas refunds = %+v, want R$ 100,00 with R$ 1,00 of the fee", p.Refunds)
	}
	if p.Refunds[0].Splits[0].SplitID != p.Splits[0].ID {
		t.Errorf("the split refund names %q, want Encomendo's split %q", p.Refunds[0].Splits[0].SplitID, p.Splits[0].ID)
	}
	// The order's payment changes only when Asaas confirms: nothing yet.
	if len(w.orders.Refunds()) != 0 || v.Attempts[0].Refunded.Cents() != 0 {
		t.Errorf("the refund reached the order before the event: %+v", w.orders.Refunds())
	}
	if got := w.eventNames(); got[len(got)-1] != "charge.refund_requested" {
		t.Errorf("events = %v", got)
	}
	// Same key: Asaas is not asked again.
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(10000), Key: key("r1")}); err != nil {
		t.Fatal(err)
	}
	if w.provider.Count("RefundPayment") != 1 {
		t.Errorf("Asaas was asked %d times", w.provider.Count("RefundPayment"))
	}
	// The confirmation (the event path) applies it.
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomePartlyRefunded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	if r := w.orders.Refunds(); len(r) != 1 || r[0].Amount.Cents() != 10000 {
		t.Errorf("order refunds = %+v", r)
	}
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeUnchanged || len(w.orders.Refunds()) != 1 {
		t.Errorf("replay: %+v, %v", res, err)
	}
}

func TestRefund_DefaultsToEverythingLeftAndRefusesMore(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, pay := w.paidPix(o)

	_, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Amount: brl(40001), Key: key("r0")})
	errIs(t, err, charge.ErrRefundExceeds)
	if got := fieldMessage(err); got != "O valor passa do que pode ser devolvido (R$ 400,00)." {
		t.Errorf("message = %q", got)
	}
	_, err = w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: shared.ChargeAttemptID(w.ids.NewID()), Key: key("r00")})
	errIs(t, err, charge.ErrAttemptNotFound)
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Key: key("r1")}); err != nil {
		t.Fatal(err)
	}
	p, _ := w.provider.Payment(pay)
	if p.Status != appcharge.StatusRefunded || p.Refunds[0].Splits[0].AmountCents != 400 {
		t.Errorf("payment = %+v", p)
	}
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeRefunded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	list, _ := w.svc.Charges(w.as(w.owner), o.ID)
	if list[0].State != charge.StateRefunded || list[0].Attempts[0].FeeRefunded.Cents() != 400 {
		t.Errorf("charge = %+v", list[0])
	}
}

func TestRefund_ACardInInstallmentsGoesBackWhole(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(120000, 0)
	card, err := w.svc.Storefront().PayCard(w.page(), appcharge.CardInput{PixInput: w.pix(o), Installments: 3})
	if err != nil {
		t.Fatal(err)
	}
	pay := w.firstPayment(o)
	w.provider.Pay(pay)
	if res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay); err != nil || res.Outcome != appcharge.OutcomeRecorded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
	_, err = w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: card.Charge, Attempt: card.Attempt, Amount: brl(1000), Key: key("p")})
	errIs(t, err, charge.ErrPartialInstallmentRefund)
	if got := fieldMessage(err); got != "Cartão parcelado: só devolução total." {
		t.Errorf("message = %q", got)
	}
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: card.Charge, Attempt: card.Attempt, Key: key("w")}); err != nil {
		t.Fatal(err)
	}
	if w.provider.Count("RefundInstallment") != 1 {
		t.Error("the installment was not refunded as one")
	}
	res, err := w.svc.ApplyPayment(w.as(w.system), w.tenant, pay)
	if err != nil || res.Outcome != appcharge.OutcomeRefunded {
		t.Fatalf("apply: %+v, %v", res, err)
	}
}

func TestRefund_AsaasDownAndRejectedKey(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.approvedAccount()
	o := w.newOrder(100000, 40000)
	c, att, _ := w.paidPix(o)
	w.provider.FailWith("RefundPayment", appcharge.ErrProviderUnavailable)
	_, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Key: key("r")})
	var msg *appcharge.MessageError
	if !errors.As(err, &msg) {
		t.Fatalf("outage: %v", err)
	}
	if len(w.eventNames()) != 0 {
		t.Errorf("a refund Asaas did not take was recorded: %v", w.eventNames())
	}
	// The same key may be tried again once Asaas is back.
	w.provider.FailWith("RefundPayment", nil)
	if _, err := w.svc.Refund(w.as(w.owner), appcharge.RefundRequest{Charge: c.ID, Attempt: att, Key: key("r")}); err != nil {
		t.Fatal(err)
	}
}
