package handler_test

import (
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// "Pagar ao fazer o pedido" on the admin's routes (ADR 0046), every answer
// validated against docs/api/openapi.yaml.

func TestTenancy_SettingsCarryPaysAtCheckout(t *testing.T) {
	t.Parallel()
	f := newTenancyFixture(t)
	got := body(t, f.call(t, staffIn(t, shared.RoleOwner), "GET", "/api/v1/admin/settings", ""))
	if got["paysAtCheckout"] != false {
		t.Errorf("never chosen: paysAtCheckout = %v, want false", got["paysAtCheckout"])
	}
	if _, ok := got["paysAtCheckoutAvailable"]; ok {
		t.Errorf("online payments off: paysAtCheckoutAvailable present: %v", got)
	}
	f.uc.checkout = true
	got = body(t, f.call(t, staffIn(t, shared.RoleOwner), "GET", "/api/v1/admin/settings", ""))
	if got["paysAtCheckoutAvailable"] != true || got["paysAtCheckoutSuggested"] != true {
		t.Errorf("available and suggested: %v", got)
	}
	sent := strings.Replace(settingsBody, `"whatsappPhone":null,`, `"whatsappPhone":null,"paysAtCheckout":true,`, 1)
	if rec := f.call(t, staffIn(t, shared.RoleOwner), "PUT", "/api/v1/admin/settings", sent); rec.Code != 200 {
		t.Fatalf("answer %d %s", rec.Code, rec.Body.String())
	}
	if in, _ := f.uc.got.(apptenancy.UpdateSettingsInput); in.PaysAtCheckout == nil || !*in.PaysAtCheckout {
		t.Errorf("input %+v, want paysAtCheckout passed on", f.uc.got)
	}
	f.call(t, staffIn(t, shared.RoleOwner), "PUT", "/api/v1/admin/settings", settingsBody)
	if in, _ := f.uc.got.(apptenancy.UpdateSettingsInput); in.PaysAtCheckout != nil {
		t.Errorf("left out: %v, want nil (keep the stored choice)", in.PaysAtCheckout)
	}
	f.uc.err = charge.ErrAccountNotApproved
	rec := f.call(t, staffIn(t, shared.RoleOwner), "PUT", "/api/v1/admin/settings", sent)
	if p := body(t, rec); rec.Code != 409 || p["code"] != "account_not_approved" {
		t.Errorf("no approved account: %d %v", rec.Code, p)
	}
}

func TestOrders_AwaitingCheckoutPayment(t *testing.T) {
	t.Parallel()
	h := newOrHandlers(t)
	h.orders.checkout = true
	got := body(t, h.call(t, "GET", "/api/v1/admin/orders/"+orOrder.String(), ""))
	c, _ := got["checkout"].(map[string]any)
	if c == nil || c["state"] != "awaiting" || c["kind"] != "deposit" {
		t.Errorf("checkout = %v", got["checkout"])
	}
	rec := h.call(t, "GET", "/api/v1/admin/orders?scope=awaiting_payment", "")
	if f, _ := h.orders.got.([]any)[0].(apporder.ListFilter); rec.Code != 200 || f.Scope != apporder.ScopeAwaitingPayment {
		t.Errorf("scope: %d %+v", rec.Code, h.orders.got)
	}
	if !strings.Contains(rec.Body.String(), `"awaitingPayment":true`) {
		t.Errorf("list %s, want awaitingPayment", rec.Body.String())
	}
	rec = h.call(t, "GET", "/api/v1/admin/orders/"+orOrder.String()+"/history", "")
	if b := rec.Body.String(); rec.Code != 200 || strings.Count(b, `"checkout":true`) != 2 {
		t.Errorf("history %d %s", rec.Code, b)
	}
	h.orders.err = order.ErrAwaitingCheckout
	rec = h.call(t, "POST", "/api/v1/admin/orders/"+orOrder.String()+"/advance", `{"to":"separando","version":3}`)
	if p := body(t, rec); rec.Code != 409 || p["code"] != respond.CodeAwaitingCheckoutPayment {
		t.Errorf("a move while awaiting: %d %v", rec.Code, p)
	}
}

func TestPayments_AttentionNamesALatePaymentLeftToTheOwner(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(3_500, 0)
	if rec := f.onPage("POST", o.pagePath("/pix"), payerBody("")); rec.Code != 200 {
		t.Fatalf("pix: %d %s", rec.Code, rec.Body.String())
	}
	pay := f.firstProviderPayment()
	expired := appcharge.OrderDue{
		Order: o.ID, Number: "P-0231", CustomerName: "Maria Souza", Currency: "BRL", Total: payMoney(3_500), Closed: true, Cancelled: true,
		Checkout: &appcharge.DueCheckout{State: order.CheckoutExpired, Kind: order.PaymentBalance, Amount: payMoney(3_500), ExpiresAt: ctWhen},
	}
	f.orders.SetDue(expired)
	f.provider.Pay(pay)
	f.provider.FailWith("RefundPayment", &appcharge.RefusedError{Reasons: []string{"Saldo insuficiente."}})
	if res, err := f.svc.ApplyPayment(f.systemCtx(), tenantID, pay); err != nil || res.Outcome != appcharge.OutcomeToRefund {
		t.Fatalf("late payment: %+v, %v", res, err)
	}
	expired.Checkout.Late = order.LateToRefund
	f.orders.SetDue(expired)
	rec := f.as(shared.RoleOwner, "GET", "/api/v1/admin/payments/attention", "")
	if b := rec.Body.String(); rec.Code != 200 || !strings.Contains(b, `"orderCancelled":true`) || !strings.Contains(b, `"kind":"to_refund"`) {
		t.Errorf("%d %s", rec.Code, b)
	}
}
