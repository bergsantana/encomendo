package handler_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
)

// The names no store page answer about payments may have: the Taxa do
// Encomendo and its rate, the account, its card and anticipation rates and
// what anticipation costs the store, who made a Cobrança, what was
// refunded, and the provider's own ids (ADR 0039, ADR 0048; backend/CLAUDE.md,
// client visibility).
var forbiddenInStorePayments = []string{
	"fee", "feeReturned", "feeRefunded", "createdBy", "refunded", "needsRefund", "account", "apiKey", "walletId", "wallet",
	"webhook", "providerPayment", "installmentId", "paymentId", "origin", "state", "costCents", "cost", "margin", "supplier", "alert",
	"feeBasisPoints", "basisPoints", "cardRates", "rates", "anticipation", "anticipationCents", "anticipationEstimated",
	"anticipationEstimate", "anticipationPayer", "anticipationCost", "suspect",
}

// keysOf collects every object key of a decoded JSON value, at any depth.
func keysOf(v any, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			out[k] = true
			keysOf(child, out)
		}
	case []any:
		for _, child := range x {
			keysOf(child, out)
		}
	}
}

func assertClientSafe(t *testing.T, what, raw string) {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%s: not JSON: %s", what, raw)
	}
	keys := map[string]bool{}
	keysOf(v, keys)
	for _, bad := range forbiddenInStorePayments {
		if keys[bad] {
			t.Errorf("%s has the key %q: %s", what, bad, raw)
		}
	}
	for _, digits := range []string{"24971563792", "249.715.637-92", "52998224725", "529.982.247-25"} {
		if strings.Contains(raw, digits) {
			t.Errorf("%s repeats a CPF: %s", what, raw)
		}
	}
}

// With no approved account the page keeps the manual flow: the block says
// so, and a payment is refused.
func TestStorePayments_WithNoApprovedAccount(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	o := f.order(100_000, 40_000)

	rec := f.onPage("GET", o.pagePath(""), "")
	got := body(t, rec)
	if rec.Code != 200 || got["enabled"] != false || got["due"] != nil || got["pix"] != nil || got["card"] != nil {
		t.Errorf("block: %d %v", rec.Code, got)
	}
	if rec = f.onPage("POST", o.pagePath("/pix"), payerBody("")); rec.Code != 409 || code(t, rec) != respond.CodeOnlinePaymentOff {
		t.Errorf("pix: %d %s, want 409 online_payment_off", rec.Code, rec.Body.String())
	}
	if f.provider.Count("CreatePayment") != 0 {
		t.Error("Asaas was called for a store with no approved account")
	}
}

// The payment block: what is due, the twelve lines, the minimum, and
// nothing internal.
func TestStorePayments_Block(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)

	rec := f.onPage("GET", o.pagePath(""), "")
	got := body(t, rec)
	due, _ := got["due"].(map[string]any)
	lines, _ := got["installments"].([]any)
	if rec.Code != 200 || got["enabled"] != true || got["number"] != "P-0231" || due["kind"] != "deposit" || len(lines) != 12 {
		t.Fatalf("block: %d %v", rec.Code, got)
	}
	if amount, _ := due["amount"].(map[string]any); amount["cents"] != float64(40_000) {
		t.Errorf("due = %v, want the sinal", due)
	}
	if first, _ := lines[0].(map[string]any); first["count"] != float64(1) {
		t.Errorf("first line = %v", first)
	}
	assertClientSafe(t, "block", rec.Body.String())

	// An order with no sinal due offers the whole order.
	none := f.order(80_000, 0)
	got = body(t, f.onPage("GET", none.pagePath(""), ""))
	if due, _ = got["due"].(map[string]any); due["kind"] != "balance" {
		t.Errorf("no sinal due: %v, want the balance", got)
	}

	// Below the minimum the manual flow stays.
	tiny := f.order(400, 400)
	if got = body(t, f.onPage("GET", tiny.pagePath(""), "")); got["enabled"] != false || got["belowMinimum"] != true {
		t.Errorf("below the minimum: %v", got)
	}
	// A staff Cobrança is shown with its expiry, and none of who made it.
	staff := f.asOwner("POST", o.chargesPath(), `{"kind":"balance"}`, keyHeader, "k-1")
	if staff.Code != 201 {
		t.Fatal(staff.Body.String())
	}
	rec = f.onPage("GET", o.pagePath(""), "")
	if due, _ = body(t, rec)["due"].(map[string]any); due["chargeId"] == nil || due["expiresAt"] == nil {
		t.Errorf("a staff Cobrança is not shown: %s", rec.Body.String())
	}
	assertClientSafe(t, "block with a Cobrança", rec.Body.String())

	// An unknown token, in any shape, is the same 404.
	for _, token := range []string{"nope", strings.Repeat("A", 43)} {
		rec := f.onPage("GET", "/api/v1/store/track/"+token+"/payment", "")
		if rec.Code != 404 || code(t, rec) != respond.CodeTrackingNotFound {
			t.Errorf("token %q: %d %s", token, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), token) {
			t.Errorf("the token came back: %s", rec.Body.String())
		}
	}
}

func TestStorePayments_PixAndCard(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)

	rec := f.onPage("POST", o.pagePath("/pix"), payerBody(""))
	got := body(t, rec)
	if rec.Code != 200 || got["payload"] == "" || got["imagePng"] == "" || got["expired"] != false {
		t.Fatalf("pix: %d %v", rec.Code, got)
	}
	assertClientSafe(t, "pix", rec.Body.String())
	// Tapping again reuses the open code, and the block shows it.
	again := f.onPage("POST", o.pagePath("/pix"), payerBody(""))
	if body(t, again)["attemptId"] != got["attemptId"] || f.provider.Count("CreatePayment") != 1 {
		t.Errorf("the second tap made another payment: %s", again.Body.String())
	}
	block := f.onPage("GET", o.pagePath(""), "")
	if pix, _ := body(t, block)["pix"].(map[string]any); pix["payload"] != got["payload"] {
		t.Errorf("the block does not show the open code: %s", block.Body.String())
	}
	assertClientSafe(t, "block with a code", block.Body.String())

	rec = f.onPage("POST", o.pagePath("/card"), payerBody(`,"installments":3`))
	card := body(t, rec)
	if rec.Code != 200 || card["invoiceUrl"] == "" || card["installments"] != float64(3) || card["returnDropped"] != false {
		t.Fatalf("card: %d %v", rec.Code, card)
	}
	assertClientSafe(t, "card", rec.Body.String())
	if rec = f.onPage("POST", o.pagePath("/card"), payerBody(`,"installments":13`)); rec.Code != 400 || !strings.Contains(rec.Body.String(), `"installments"`) {
		t.Errorf("13 installments: %d %s", rec.Code, rec.Body.String())
	}
	if rec = f.onPage("POST", o.pagePath("/card"), payerBody("")); rec.Code != 400 {
		t.Errorf("no installments: %d %s", rec.Code, rec.Body.String())
	}
}

// The client reads their own mistakes in the design document's words, and
// the CPF never comes back or reaches a log.
func TestStorePayments_RefusalsNeverEchoTheCPF(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)

	for name, tc := range map[string]struct {
		body    string
		status  int
		message string
	}{
		"a CPF that is wrong":      {`{"name":"Maria","cpf":"123.456.789-00"}`, 400, "Confira o CPF."},
		"no name":                  {`{"name":"","cpf":"` + payPayerCPF + `"}`, 400, "Informe o nome de quem paga."},
		"an unknown field":         {`{"name":"Maria","cpf":"` + payPayerCPF + `","surprise":1}`, 400, "Campo não reconhecido."},
		"a CPF sent as number":     {`{"name":"Maria","cpf":24971563792}`, 400, ""},
		"a body that is no JSON":   {`name=Maria&cpf=` + payPayerCPF, 400, "JSON inválido."},
		"a charge id that is none": {`{"name":"Maria","cpf":"` + payPayerCPF + `","chargeId":"x"}`, 400, "Identificador inválido."},
	} {
		rec := f.onPage("POST", o.pagePath("/pix"), tc.body)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.message) {
			t.Errorf("%s: %d %s, want %d with %q", name, rec.Code, rec.Body.String(), tc.status, tc.message)
		}
		for _, digits := range []string{"24971563792", "123.456.789-00", "12345678900"} {
			if strings.Contains(rec.Body.String(), digits) {
				t.Errorf("%s: the CPF came back: %s", name, rec.Body.String())
			}
		}
	}

	// Asaas refusing the payer's document is the same "Confira o CPF.", and
	// its reasons, which may echo the document, never reach the page.
	f.provider.FailWith("CreateCustomer", &appcharge.RefusedError{Reasons: []string{"O CPF " + payPayerCPF + " é inválido."}})
	rec := f.onPage("POST", o.pagePath("/pix"), payerBody(""))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "Confira o CPF.") || strings.Contains(rec.Body.String(), "inválido.") {
		t.Errorf("Asaas refused the document: %d %s", rec.Code, rec.Body.String())
	}
	f.provider.FailWith("CreateCustomer", nil)

	// An Asaas that does not answer, and one that breaks, leave the page its
	// sentence, and the log what the provider's error said and nothing the client typed.
	f.provider.FailWith("CreatePayment", appcharge.ErrProviderUnavailable)
	rec = f.onPage("POST", o.pagePath("/pix"), payerBody(""))
	var p respond.Problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != 503 || p.Code != respond.CodeProviderUnavailable || p.Title != "Não foi possível abrir o pagamento agora. Tente de novo em instantes." ||
		rec.Header().Get("Retry-After") == "" {
		t.Errorf("Asaas down: %d %s", rec.Code, rec.Body.String())
	}
	// Asaas refusing the payment, or the store's key, is the same sentence:
	// its reasons and the state of the account are the owner's.
	for _, failure := range []error{
		&appcharge.RefusedError{Reasons: []string{"A conta da loja está bloqueada."}}, appcharge.ErrProviderUnauthorized,
	} {
		f.provider.FailWith("CreatePayment", failure)
		rec = f.onPage("POST", o.pagePath("/pix"), payerBody(""))
		if rec.Code != 503 || code(t, rec) != respond.CodeProviderUnavailable || strings.Contains(rec.Body.String(), "bloqueada") ||
			!strings.Contains(rec.Body.String(), "Não foi possível abrir o pagamento agora.") {
			t.Errorf("%v: %d %s", failure, rec.Code, rec.Body.String())
		}
	}
	f.provider.FailWith("CreatePayment", fmt.Errorf("asaas says the CPF %s is odd", payPayerCPF))
	rec = f.onPage("POST", o.pagePath("/pix"), payerBody(""))
	if rec.Code != 503 || strings.Contains(rec.Body.String(), "24971563792") || strings.Contains(rec.Body.String(), payPayerCPF) {
		t.Errorf("a broken Asaas: %d %s", rec.Code, rec.Body.String())
	}

	if !strings.Contains(f.logs.String(), "request could not be served now") {
		t.Fatal("the handlers' log was not captured, so the checks below prove nothing")
	}
	// A CPF that does not pass the use case's own check never reaches the
	// provider, and no log line carries what the client typed. A provider
	// error that echoes it is the adapter's to mask (RefusedError); the use
	// case's own and the handler's lines never name it.
	for _, digits := range []string{"24971563792", "123.456.789-00", "12345678900"} {
		for _, line := range strings.Split(f.logs.String(), "\n") {
			if strings.Contains(line, digits) && !strings.Contains(line, "asaas says the CPF") {
				t.Errorf("a log line carries a CPF: %s", line)
			}
		}
	}
	if strings.Contains(f.logs.String(), "123.456.789-00") {
		t.Errorf("a refused CPF was logged: %s", f.logs.String())
	}
	if strings.Contains(f.logs.String(), o.Token.Reveal()) {
		t.Error("the tracking token was logged")
	}
}

// A late "check" asks Asaas, and the problem's instance never carries the
// tracking token.
func TestStorePayments_CheckAndTheTokenInInstance(t *testing.T) {
	t.Parallel()
	f := newPayFixture(t)
	f.approvedStore()
	o := f.order(100_000, 40_000)
	if rec := f.onPage("POST", o.pagePath("/pix"), payerBody("")); rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}

	rec := f.onPage("POST", o.pagePath("/check"), `{}`)
	if got := body(t, rec); rec.Code != 200 || got["seen"] != false || got["recorded"] != false || got["throttled"] != false {
		t.Errorf("check before the payment: %d %v", rec.Code, got)
	}
	f.provider.Pay(f.firstProviderPayment())
	rec = f.onPage("POST", o.pagePath("/check"), `{}`)
	if got := body(t, rec); rec.Code != 200 || got["seen"] != true {
		t.Errorf("check after the payment: %d %v", rec.Code, got)
	}
	rec = f.onPage("POST", o.pagePath("/check"), `{}`)
	if got := body(t, rec); rec.Code != 200 || got["throttled"] != true {
		t.Errorf("the third check of an attempt is throttled: %d %v", rec.Code, got)
	}
	if rec = f.onPage("POST", o.pagePath("/check"), `{"x":1}`); rec.Code != 400 {
		t.Errorf("a body that is not empty: %d %s", rec.Code, rec.Body.String())
	}

	rec = f.onPage("POST", "/api/v1/store/track/nope/payment/check", `{}`)
	var p respond.Problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != http.StatusNotFound || p.Instance != "/api/v1/store/track/{token}/payment/check" {
		t.Errorf("instance = %q (%d)", p.Instance, rec.Code)
	}
	rec = f.onPage("GET", o.pagePath(""), "")
	if strings.Contains(rec.Body.String(), o.Token.Reveal()) {
		t.Errorf("the block repeats the tracking token: %s", rec.Body.String())
	}
}
