package handler_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

const (
	orLabelPath   = "/api/v1/admin/orders/%s/shipments/label"
	orMessagePath = "/api/v1/admin/orders/%s/shipments/%s/whatsapp"
)

// The frete calculator reads the lines, the CEP and the order of a change; the
// UF the contract lets the client send is ignored, because a rule matches on
// the CEP's own UF (code design section 11, H1).
func TestOrderShipping_QuoteReadsLinesAndCEP(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	rec := h.call(t, "POST", "/api/v1/admin/orders/shipping-quote",
		fmt.Sprintf(`{"lines":%s,"cep":"69057000","state":"SP","orderId":%q}`, orLines, orOrder.String()))
	in, _ := h.orders.got.(apporder.ShippingQuoteInput)
	if rec.Code != 200 || in.PostalCode != "69057000" || in.Order != orOrder || len(in.Lines) != 1 {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	b := body(t, rec)
	opts, _ := b["options"].([]any)
	if len(opts) != 2 || b["melhorEnvio"] != "missing_packages" || b["hasTable"] != true {
		t.Errorf("quote = %v", b)
	}
	table := opts[0].(map[string]any)
	if _, ok := table["carrier"]; ok {
		t.Errorf("a table option names a carrier: %v", table)
	}
	if opts[1].(map[string]any)["needsRecipientDocument"] != true {
		t.Errorf("Melhor Envio's option does not say it needs the CPF: %v", opts[1])
	}
	if names, _ := b["missing"].([]any); len(names) != 1 || names[0] != "Banco de couro" {
		t.Errorf("missing = %v, want the product without packages", b["missing"])
	}
}

// A CEP and lines are required; the CEP's format is the use case's to refuse
// in pt-BR.
func TestOrderShipping_QuoteNeedsLinesAndCEP(t *testing.T) {
	t.Parallel()

	for name, bad := range map[string]string{
		"no lines": `{"cep":"69057000"}`,
		"no cep":   fmt.Sprintf(`{"lines":%s}`, orLines),
	} {
		h := newOrHandlers(t)
		rec := h.call(t, "POST", "/api/v1/admin/orders/shipping-quote", bad)
		if rec.Code != 400 || h.uses() != 0 {
			t.Errorf("%s answered %d with %d calls, want 400 and none", name, rec.Code, h.uses())
		}
	}
}

// A typed code is recorded with the field errors named tracking.<field>, and
// the answer carries the order, the shipment and the wa.me link.
func TestOrderShipping_AddTrackingCode(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	rec := h.call(t, "POST", "/api/v1/admin/orders/"+orOrder.String()+"/shipments",
		`{"tracking":{"carrier":"correios","trackingCode":"aa123456789br"},"version":3}`)
	in, _ := h.orders.got.(apporder.TrackingCodeInput)
	if rec.Code != 201 || in.Order != orOrder || in.Version != 3 || in.Tracking.Carrier != "correios" || in.Tracking.Code != "aa123456789br" {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	b := body(t, rec)
	sh, _ := b["shipment"].(map[string]any)
	if b["whatsappUrl"] == "" || sh["kind"] != "typed" || sh["carrier"] != "correios" {
		t.Errorf("answer = %v", b)
	}
	if _, ok := b["order"].(map[string]any)["shipping"]; !ok {
		t.Error("the order has no shipping key")
	}

	for name, bad := range map[string]string{
		"no tracking":     `{"version":3}`,
		"no code":         `{"tracking":{"carrier":"correios"},"version":3}`,
		"no carrier":      `{"tracking":{"trackingCode":"AA123456789BR"},"version":3}`,
		"no version":      `{"tracking":{"carrier":"correios","trackingCode":"AA123456789BR"}}`,
		"an unknown key":  `{"tracking":{"carrier":"correios","trackingCode":"AA123456789BR","site":"x"},"version":3}`,
		"a stray top key": `{"tracking":{"carrier":"correios","trackingCode":"AA123456789BR"},"version":3,"order":"x"}`,
	} {
		h = newOrHandlers(t)
		rec := h.call(t, "POST", "/api/v1/admin/orders/"+orOrder.String()+"/shipments", bad)
		if rec.Code != 400 || h.uses() != 0 {
			t.Errorf("%s answered %d with %d calls, want 400 and none", name, rec.Code, h.uses())
		}
	}
	h = newOrHandlers(t)
	rec = h.call(t, "POST", "/api/v1/admin/orders/"+orOrder.String()+"/shipments", `{"tracking":{"trackingCode":"X"},"version":3}`)
	if !strings.Contains(rec.Body.String(), `"tracking.carrier"`) {
		t.Errorf("body = %s, want an error on tracking.carrier", rec.Body.String())
	}
}

// "Marcar como entregue" may carry the carrier and code, its errors named
// shipment.<field>.
func TestOrderShipping_AdvanceCarriesTheShipment(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	rec := h.call(t, "POST", "/api/v1/admin/orders/"+orOrder.String()+"/advance",
		`{"to":"entregue","handover":"delivery","shipment":{"carrier":"jadlog","trackingCode":"10002345678"},"version":3}`)
	in, _ := h.orders.got.(apporder.AdvanceInput)
	if rec.Code != 200 || in.Shipment == nil || in.Shipment.Carrier != "jadlog" || in.Shipment.Code != "10002345678" {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	h = newOrHandlers(t)
	rec = h.call(t, "POST", "/api/v1/admin/orders/"+orOrder.String()+"/advance", `{"to":"entregue","shipment":{"carrier":"jadlog"},"version":3}`)
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), `"shipment.trackingCode"`) {
		t.Errorf("answered %d %s, want 400 on shipment.trackingCode", rec.Code, rec.Body.String())
	}
}

// The terms carry the frete option and the price the screen showed; the order
// answers its choice, stale or not, and the carrier's post (ADR 0038).
func TestOrderShipping_TermsAndTheOrdersChoice(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	terms := `{"handover":"delivery","shippingOptionId":"me-2","shippingPriceCents":3100,"freightCents":2500}`
	rec := h.call(t, "POST", "/api/v1/admin/orders/quote", fmt.Sprintf(`{"lines":%s,"terms":%s}`, orLines, terms))
	in, _ := h.orders.got.(apporder.QuoteInput)
	if rec.Code != 200 || in.Terms.ShippingOption != "me-2" || in.Terms.ShippingPriceCents == nil || *in.Terms.ShippingPriceCents != 3100 ||
		in.Terms.FreightCents == nil || *in.Terms.FreightCents != 2500 || in.Terms.RemoveShipping {
		t.Fatalf("answered %d %s with terms %+v", rec.Code, rec.Body.String(), in.Terms)
	}
	if got := body(t, rec)["shipping"].(map[string]any); got["serviceName"] != "SEDEX" || got["stale"] != true || got["needsRecipientDocument"] != true {
		t.Errorf("quote shipping = %v", got)
	}

	h = newOrHandlers(t)
	rec = h.call(t, "POST", "/api/v1/admin/orders/quote", fmt.Sprintf(`{"lines":%s,"terms":{"handover":"pickup","removeShipping":true}}`, orLines))
	in, _ = h.orders.got.(apporder.QuoteInput)
	if rec.Code != 200 || !in.Terms.RemoveShipping || in.Terms.ShippingOption != "" {
		t.Errorf("answered %d with terms %+v", rec.Code, in.Terms)
	}

	h = newOrHandlers(t)
	long := strings.Repeat("m", 51)
	rec = h.call(t, "POST", "/api/v1/admin/orders/quote", fmt.Sprintf(`{"lines":%s,"terms":{"handover":"delivery","shippingOptionId":%q}}`, orLines, long))
	if rec.Code != 400 || h.uses() != 0 {
		t.Errorf("an option id of 51 characters answered %d with %d calls, want 400 and none", rec.Code, h.uses())
	}

	h = newOrHandlers(t)
	b := body(t, h.call(t, "GET", "/api/v1/admin/orders/"+orOrder.String(), ""))
	if b["carrierPostedAt"] == nil || b["shipping"] == nil {
		t.Errorf("order = shipping %v, carrierPostedAt %v", b["shipping"], b["carrierPostedAt"])
	}
}

// The history names the carrier of a typed code and of the post.
func TestOrderShipping_HistoryCarriesTheCarrier(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	rec := h.call(t, "GET", "/api/v1/admin/orders/"+orOrder.String()+"/history", "")
	items, _ := body(t, rec)["items"].([]any)
	kinds := map[string]map[string]any{}
	for _, it := range items {
		e := it.(map[string]any)
		kinds[e["kind"].(string)] = e
	}
	for _, kind := range []string{"tracking_code", "carrier_posted", "carrier_delivered"} {
		e := kinds[kind]
		if e == nil || e["carrier"] != "correios" || e["trackingCode"] != "AA123456789BR" {
			t.Errorf("%s entry = %v", kind, e)
		}
	}
	// ADR 0041: the system's delivery names its event, and a hand-over by
	// hand says no tracking confirmed it; other entries carry neither.
	var system, byHand int
	for _, it := range items {
		e := it.(map[string]any)
		switch {
		case e["carrierEvent"] == "delivered" && e["by"] == nil && e["withoutTracking"] == nil:
			system++
		case e["withoutTracking"] == true && e["by"] != nil && e["carrierEvent"] == nil:
			byHand++
		case e["carrierEvent"] != nil || e["withoutTracking"] != nil:
			t.Errorf("entry %v carries a carrier event or withoutTracking", e)
		}
	}
	if system != 1 || byHand != 1 {
		t.Errorf("history = %v, want one system delivery and one hand-over by hand", items)
	}
}

// "Comprar etiqueta" needs the Idempotency-Key, and its hash is made without
// the recipient's CPF, so no CPF can be recovered from the stored hash (code
// design section 11, M2).
func TestOrderShipping_BuyLabelHashesWithoutTheCPF(t *testing.T) {
	t.Parallel()

	keyOf := func(body string) apporder.LabelInput {
		h := newOrHandlers(t)
		rec := h.call(t, "POST", fmt.Sprintf(orLabelPath, orOrder.String()), body)
		if rec.Code != 201 {
			t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
		}
		in, _ := h.orders.got.(apporder.LabelInput)
		return in
	}
	a := keyOf(`{"recipientDocument":"123.456.789-09","invoiceKey":"35210112345678901234550010000000011000000015"}`)
	b := keyOf(`{"recipientDocument":"987.654.321-00","invoiceKey":"35210112345678901234550010000000011000000015"}`)
	c := keyOf(`{"invoiceKey":"35210112345678901234550010000000011000000015"}`)
	d := keyOf(`{"recipientDocument":"123.456.789-09","invoiceKey":"35210112345678901234550010000000019999999999"}`)
	if a.Idempotency.RequestHash != b.Idempotency.RequestHash || a.Idempotency.RequestHash != c.Idempotency.RequestHash {
		t.Error("the hash changes with the CPF, so a CPF can be tried against it")
	}
	if a.Idempotency.RequestHash == d.Idempotency.RequestHash {
		t.Error("the hash ignores the invoice key")
	}
	if a.RecipientDocument != "123.456.789-09" || b.RecipientDocument != "987.654.321-00" || c.RecipientDocument != "" {
		t.Errorf("the CPF did not reach the use case: %q %q %q", a.RecipientDocument, b.RecipientDocument, c.RecipientDocument)
	}
	if a.Order != orOrder || a.InvoiceKey == "" || a.Idempotency.Key != "key-1" {
		t.Errorf("input = %+v", a)
	}
}

func TestDTO_BuyLabelHashBody(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"with the CPF":    {`{"recipientDocument":"1","invoiceKey":"k"}`, `{"invoiceKey":"k"}`},
		"without":         {`{"invoiceKey":"k"}`, `{"invoiceKey":"k"}`},
		"only the CPF":    {`{"recipientDocument":"1"}`, `{}`},
		"not an object":   {`[1]`, `[1]`},
		"not JSON at all": {`oops`, `oops`},
		// encoding/json matches keys case-insensitively, so the decoder reads
		// these as the CPF too.
		"capitalised":     {`{"RecipientDocument":"1","invoiceKey":"k"}`, `{"invoiceKey":"k"}`},
		"upper case":      {`{"RECIPIENTDOCUMENT":"1","invoiceKey":"k"}`, `{"invoiceKey":"k"}`},
		"escaped letters": {`{"recipient\u0044ocument":"1","invoiceKey":"k"}`, `{"invoiceKey":"k"}`},
		"two spellings":   {`{"recipientDocument":"1","Recipientdocument":"2"}`, `{}`},
	} {
		if got := string(dto.BuyLabelHashBody([]byte(c.in))); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// The label's answer has the cost for the owner only; the CPF is never
// answered.
func TestOrderShipping_BuyLabelAnswer(t *testing.T) {
	t.Parallel()

	for _, owner := range []bool{true, false} {
		h := newOrHandlers(t)
		h.orders.costs = owner
		rec := h.call(t, "POST", fmt.Sprintf(orLabelPath, orOrder.String()), `{"recipientDocument":"123.456.789-09"}`)
		if rec.Code != 201 {
			t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
		}
		b := body(t, rec)
		ship := b["shipments"].([]any)[0].(map[string]any)
		_, hasTotal := b["labelCostTotal"]
		_, hasCost := ship["labelCost"]
		if hasTotal != owner || hasCost != owner {
			t.Errorf("owner %v: labelCostTotal %v, labelCost %v", owner, hasTotal, hasCost)
		}
		if strings.Contains(rec.Body.String(), "123.456.789") || strings.Contains(rec.Body.String(), "recipientDocument") {
			t.Errorf("the answer carries the CPF: %s", rec.Body.String())
		}
	}
}

// Without a key the use case answers 400 idempotency_key_required, and a key
// of the wrong shape is refused before it runs.
func TestOrderShipping_BuyLabelNeedsAKey(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	rec := h.serve(t, orRequest{
		caller: staffIn(t, shared.RoleOwner), method: "POST", path: fmt.Sprintf(orLabelPath, orOrder.String()), body: `{}`,
	})
	if rec.Code != 400 || code(t, rec) != respond.CodeIdempotencyKeyMissing {
		t.Errorf("without a key: %d %s, want 400 idempotency_key_required", rec.Code, rec.Body.String())
	}
	h = newOrHandlers(t)
	rec = h.serve(t, orRequest{
		caller: staffIn(t, shared.RoleOwner), method: "POST", path: fmt.Sprintf(orLabelPath, orOrder.String()), body: `{}`,
		headers: map[string]string{"Idempotency-Key": "has space"},
	})
	if rec.Code != 400 || h.uses() != 0 {
		t.Errorf("a key with a space: %d with %d calls, want 400 and none", rec.Code, h.uses())
	}
}

// The label's refusals keep their codes on the order routes too.
func TestOrderShipping_BuyLabelRefusals(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{apporder.ErrLabelNotAllowed, 409, respond.CodeLabelState},
		{shipping.ErrShipmentBusy, 409, respond.CodeConflict},
		{shared.ErrForbidden, 403, respond.CodeForbidden},
	} {
		h := newOrHandlers(t)
		h.fail(c.err)
		rec := h.call(t, "POST", fmt.Sprintf(orLabelPath, orOrder.String()), `{}`)
		if rec.Code != c.status || code(t, rec) != c.code {
			t.Errorf("%v answered %d %s, want %d %s", c.err, rec.Code, rec.Body.String(), c.status, c.code)
		}
	}
}

func TestOrderShipping_ShipmentMessage(t *testing.T) {
	t.Parallel()

	h := newOrHandlers(t)
	rec := h.call(t, "POST", fmt.Sprintf(orMessagePath, orOrder.String(), shShipment.String()), `{}`)
	if rec.Code != 200 || !strings.HasPrefix(body(t, rec)["whatsappUrl"].(string), "https://wa.me/") {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	h = newOrHandlers(t)
	h.fail(shipping.ErrShipmentState)
	rec = h.call(t, "POST", fmt.Sprintf(orMessagePath, orOrder.String(), shShipment.String()), `{}`)
	if rec.Code != 409 || code(t, rec) != respond.CodeShipmentState {
		t.Errorf("a shipment with no code answered %d %s, want 409 shipment_state", rec.Code, rec.Body.String())
	}
	h = newOrHandlers(t)
	rec = h.call(t, "POST", fmt.Sprintf(orMessagePath, orOrder.String(), "nope"), `{}`)
	if rec.Code != http.StatusNotFound || h.uses() != 0 {
		t.Errorf("a bad shipment id answered %d with %d calls, want 404 and none", rec.Code, h.uses())
	}
}
