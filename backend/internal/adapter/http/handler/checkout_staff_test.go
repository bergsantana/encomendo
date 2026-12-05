package handler_test

import (
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// "Pagar ao fazer o pedido" stopped being a setting (ADR 0048 section 2):
// the settings carry none of its fields, and paysAtCheckout in an update is
// an unknown field, refused as any other. Every answer is validated against
// docs/api/openapi.yaml.
func TestTenancy_SettingsCarryNoPaysAtCheckout(t *testing.T) {
	t.Parallel()
	f := newTenancyFixture(t)
	got := body(t, f.call(t, staffIn(t, shared.RoleOwner), "GET", "/api/v1/admin/settings", ""))
	for _, gone := range []string{"paysAtCheckout", "paysAtCheckoutAvailable", "paysAtCheckoutSuggested"} {
		if _, ok := got[gone]; ok {
			t.Errorf("settings carry %s: %v", gone, got)
		}
	}
	sent := strings.Replace(settingsBody, `"whatsappPhone":null,`, `"whatsappPhone":null,"paysAtCheckout":true,`, 1)
	rec := f.call(t, staffIn(t, shared.RoleOwner), "PUT", "/api/v1/admin/settings", sent)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"field":"paysAtCheckout"`) || f.uc.got != nil {
		t.Errorf("an update with paysAtCheckout: %d %s (input %+v), want 400 on the field and no call", rec.Code, rec.Body.String(), f.uc.got)
	}
}

// Store page orders awaiting their checkout payment on the admin's routes
// (ADR 0046).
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
