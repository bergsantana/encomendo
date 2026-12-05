package handler_test

import (
	"fmt"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
)

// "Pagar ao fazer o pedido" and the minimum order on the store page (ADR
// 0046), every answer validated against docs/api/openapi.yaml.

func TestStoreQuote_CheckoutAndMinimum(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.uc.checkout, s.uc.below = true, true
	body := `{"lines":[{"itemId":"` + spItem.String() + `","quantity":1}],"handover":"pickup"}`
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/quote", body: body})
	got := rec.Body.String()
	for _, want := range []string{
		`"checkout":{"kind":"deposit","amount":{"cents":500,"currency":"BRL"},"raised":true}`,
		`"minimum":{"cents":500,"currency":"BRL"}`, `"belowMinimum":true`, `"missingToMinimum":{"cents":150,"currency":"BRL"}`,
	} {
		if rec.Code != 200 || !strings.Contains(got, want) {
			t.Errorf("%d %s, want %s", rec.Code, got, want)
		}
	}
	plain := newStoreHarness(t)
	rec = plain.call(t, spRequest{method: "POST", path: "/api/v1/store/quote", body: body})
	if got := rec.Body.String(); strings.Contains(got, `"checkout"`) || strings.Contains(got, "belowMinimum") || strings.Contains(got, "missingToMinimum") {
		t.Errorf("without the option or the minimum: %s", got)
	}
}

func TestStorePlace_CheckoutAndBelowMinimum(t *testing.T) {
	t.Parallel()
	key := map[string]string{"Idempotency-Key": "k-1"}
	s := newStoreHarness(t)
	s.uc.checkout = true
	withCheckout := strings.Replace(spOrderBody, `"readyBy":"2026-12-28"`, `"readyBy":"2026-12-28","checkout":true`, 1)
	rec := s.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: withCheckout, headers: key})
	in, _ := s.uc.got.(apporder.StorePlaceInput)
	body := rec.Body.String()
	if rec.Code != 201 || !strings.Contains(body, `"checkout":{"kind":"balance"`) || strings.Contains(body, `"pix"`) ||
		in.Expected.Checkout == nil || !*in.Expected.Checkout {
		t.Errorf("%d %s, expected %+v", rec.Code, body, in.Expected)
	}
	below := newStoreHarness(t)
	q := spQuoteView()
	q.BelowMinimum, q.Minimum, q.ShortOfMinimum = true, ctMoney(500), ctMoney(150)
	below.uc.err = fmt.Errorf("place store order: %w", &apporder.BelowMinimumError{Quote: q})
	rec = below.call(t, spRequest{method: "POST", path: "/api/v1/store/orders", body: spOrderBody, headers: key})
	p := clientProblem(t, rec)
	quote, _ := p["quote"].(map[string]any)
	if rec.Code != 400 || p["code"] != "below_minimum" || p["title"] != "O pedido mínimo é R$ 5,00." || quote == nil || quote["belowMinimum"] != true {
		t.Errorf("below the minimum: %d %v", rec.Code, p)
	}
}

func TestStoreTrack_ExpiredCheckoutWithItsLatePayment(t *testing.T) {
	t.Parallel()
	s := newStoreHarness(t)
	s.uc.checkout = true
	rec := s.call(t, spRequest{method: "GET", path: "/api/v1/store/track/" + spToken.Reveal()})
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, `"checkout":{"state":"expired","kind":"balance"`) ||
		!strings.Contains(body, `"latePayment":"store_refunds"`) || strings.Contains(body, "to_refund") {
		t.Errorf("%d %s", rec.Code, body)
	}
}
