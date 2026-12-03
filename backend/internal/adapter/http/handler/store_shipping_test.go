package handler_test

import (
	"fmt"
	"strings"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
)

var spShippingLines = `[{"itemId":"` + spItem.String() + `","quantity":1}]`

// The store page's frete calculator reads the cart and the CEP, and answers
// the options in the client's words: no carrier id, package, account or cost,
// and nothing of why Melhor Envio gave none.
func TestStoreShippingQuote(t *testing.T) {
	t.Parallel()

	s := newStoreHarness(t)
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/shipping/quote", body: fmt.Sprintf(`{"lines":%s,"cep":"69057000"}`, spShippingLines)})
	in, _ := s.uc.got.(apporder.StoreShippingInput)
	if rec.Code != 200 || in.PostalCode != "69057000" || len(in.Lines) != 1 {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	b := body(t, rec)
	opts, _ := b["options"].([]any)
	if len(opts) != 2 || b["carrierFailed"] != true || b["toAgree"] != false {
		t.Fatalf("quote = %v", b)
	}
	for _, o := range opts {
		for key := range o.(map[string]any) {
			switch key {
			case "id", "name", "price", "days", "free":
			default:
				t.Errorf("an option has the key %q, which a client never sees", key)
			}
		}
	}
	for _, word := range []string{"carrier\"", "melhorEnvio", "missing", "package", "cost", "balance", "account", "document"} {
		if strings.Contains(rec.Body.String(), word) {
			t.Errorf("the answer carries %q: %s", word, rec.Body.String())
		}
	}

	for name, c := range map[string]struct {
		body string
		err  error
		want int
		code string
	}{
		"no lines":     {`{"cep":"69057000"}`, nil, 400, "invalid"},
		"no cep":       {fmt.Sprintf(`{"lines":%s}`, spShippingLines), nil, 400, "invalid"},
		"a state":      {fmt.Sprintf(`{"lines":%s,"cep":"69057000","state":"AM"}`, spShippingLines), nil, 400, "invalid"},
		"not on store": {fmt.Sprintf(`{"lines":%s,"cep":"69057000"}`, spShippingLines), &appcatalog.NotOnStoreError{Line: 0}, 404, "not_on_store"},
		"unpublished":  {fmt.Sprintf(`{"lines":%s,"cep":"69057000"}`, spShippingLines), storefront.ErrNotPublished, 404, "store_not_published"},
	} {
		s.uc.err = c.err
		rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/shipping/quote", body: c.body})
		if p := clientProblem(t, rec); rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %v", name, rec.Code, p)
		}
	}
}

// A quote with the client's pick carries the frete in the total, and a pick
// that is gone says so.
func TestStoreQuote_CarriesTheChosenFrete(t *testing.T) {
	t.Parallel()

	s := newStoreHarness(t)
	s.uc.shipping = true
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/quote",
		body: fmt.Sprintf(`{"lines":%s,"handover":"delivery","shipping":{"cep":"69057000","optionId":"me-2"}}`, spShippingLines)})
	in, _ := s.uc.got.(apporder.StoreQuoteInput)
	if rec.Code != 200 || in.Shipping == nil || in.Shipping.PostalCode != "69057000" || in.Shipping.Option != "me-2" {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	b := body(t, rec)
	shipping, _ := b["shipping"].(map[string]any)
	if shipping["name"] != "Correios SEDEX" || shipping["days"] != float64(3) || b["freight"] == nil || b["freightToAgree"] != false {
		t.Errorf("quote = %v", b)
	}
	if _, ok := b["shippingGone"]; ok {
		t.Error("shippingGone is written when the option is offered")
	}

	s = newStoreHarness(t)
	rec = s.call(t, spRequest{method: "POST", path: "/api/v1/store/quote",
		body: fmt.Sprintf(`{"lines":%s,"handover":"delivery","shipping":{"cep":"69057000"}}`, spShippingLines)})
	if rec.Code != 400 {
		t.Errorf("a pick with no option id answered %d, want 400", rec.Code)
	}
}

// A placed order names the option, never a price, and the answer carries the
// frete in the total in the client's words; with none ("a combinar") it has
// neither key.
func TestStorePlace_CarriesTheFrete(t *testing.T) {
	t.Parallel()

	delivery := strings.Replace(spOrderBody, `"handover":"pickup",`,
		`"handover":"delivery","shippingOptionId":"me-2","address":{"cep":"69057000","street":"Rua A","number":"10","city":"Manaus","state":"AM"},`, 1)
	s := newStoreHarness(t)
	s.uc.shipping = true
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: delivery, headers: map[string]string{"Idempotency-Key": "k-1"}})
	in, _ := s.uc.got.(apporder.StorePlaceInput)
	if rec.Code != 201 || in.ShippingOption != "me-2" {
		t.Fatalf("answered %d %s with input %+v", rec.Code, rec.Body.String(), in)
	}
	b := body(t, rec)
	if sh, _ := b["shipping"].(map[string]any); sh["name"] != "Correios SEDEX" || b["freight"] == nil {
		t.Errorf("placed = %v", b)
	}

	s = newStoreHarness(t)
	rec = s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: spOrderBody, headers: map[string]string{"Idempotency-Key": "k-1"}})
	b = body(t, rec)
	if _, ok := b["freight"]; ok || b["shipping"] != nil {
		t.Errorf("an order with no frete carries one: %v", b)
	}

	s = newStoreHarness(t)
	long := strings.Replace(spOrderBody, `"handover":"pickup",`, `"shippingOptionId":"`+strings.Repeat("m", 51)+`",`, 1)
	rec = s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: long, headers: map[string]string{"Idempotency-Key": "k-1"}})
	if rec.Code != 400 {
		t.Errorf("an option id of 51 characters answered %d, want 400", rec.Code)
	}
}

// The tracking page shows the frete and the packages on their way with their
// code, carrier and the events a client may see, and nothing a label cost.
func TestStoreTrack_ShowsTheShipments(t *testing.T) {
	t.Parallel()

	s := newStoreHarness(t)
	s.uc.shipping = true
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/track/" + spToken.Reveal()})
	if rec.Code != 200 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	order, _ := body(t, rec)["order"].(map[string]any)
	ships, _ := order["shipments"].([]any)
	if len(ships) != 1 {
		t.Fatalf("shipments = %v", order["shipments"])
	}
	sh := ships[0].(map[string]any)
	tracking, _ := sh["tracking"].(map[string]any)
	if sh["state"] != "posted" || sh["carrierName"] != "Correios" || tracking["trackingCode"] != "AA123456789BR" {
		t.Errorf("shipment = %v", sh)
	}
	for _, key := range []string{"labelCost", "cost", "providerOrderId", "protocol", "service", "createdBy", "volume", "id"} {
		if _, ok := sh[key]; ok {
			t.Errorf("a client's shipment has %q", key)
		}
	}
	if order["freight"] == nil {
		t.Error("the order has no freight")
	}
}
