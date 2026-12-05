//go:build e2e

package e2e_test

import (
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The store page takes orders only while the store's Asaas account is
// approved, and its orders are paid only through Asaas (ADR 0048). These
// helpers play the client's bank and Asaas on the stack's fake Asaas
// (cmd/fakeasaas, compose profile "payments"), started with
// ASAAS_ENABLED=true; with it off the store page tests skip.

// fakeAsaasURL is the fake Asaas as the machine running the tests reaches
// it; its /dev page approves accounts and pays payments.
var fakeAsaasURL = env("E2E_FAKEASAAS_URL", "http://localhost:8082")

// paymentsOn reports whether the stack serves online payments: with
// ASAAS_ENABLED off every payment route answers 404.
func paymentsOn(t *testing.T, owner *session) bool {
	t.Helper()
	a := call(t, "GET", "/api/v1/admin/payments/account", nil, owner.access)
	if a.Status != 200 && a.Status != 404 {
		t.Fatalf("GET /admin/payments/account = %d %v", a.Status, a.Body)
	}
	return a.Status == 200
}

// skipWithoutPayments skips t on a stack without online payments.
func skipWithoutPayments(t *testing.T, owner *session) {
	t.Helper()
	if !paymentsOn(t, owner) {
		t.Skip("online payments are off on this stack: start it with COMPOSE_PROFILES=payments and ASAAS_ENABLED=true (the fake Asaas)")
	}
}

// fakePost posts form to the fake's path, following its redirect to /dev.
func fakePost(t *testing.T, path string, form url.Values) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fakeAsaasURL+path, strings.NewReader(form.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST %s on the fake Asaas: %v", path, err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		raw, _ := io.ReadAll(res.Body)
		t.Fatalf("POST %s on the fake Asaas = %d %s", path, res.StatusCode, raw)
	}
}

// fakeAccountRow is one account of the fake's /dev page: its id, then the
// store's name and site.
var fakeAccountRow = regexp.MustCompile(`<tr><td><code>([^<]+)</code></td><td>[^<]*<br>([^<]*)</td>`)

// fakeAccountOf returns the fake's id of the account Encomendo opened for
// the store page of slug.
func fakeAccountOf(t *testing.T, slug string) string {
	t.Helper()
	res, err := client.Get(fakeAsaasURL + "/dev")
	if err != nil {
		t.Fatalf("the fake Asaas: %v", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range fakeAccountRow.FindAllStringSubmatch(string(raw), -1) {
		if strings.Contains(m[2], "//"+slug+".") {
			return m[1]
		}
	}
	t.Fatalf("the fake Asaas has no account for %s", slug)
	return ""
}

// approveAccount opens the store's Asaas account, approves it on the fake
// and waits until Encomendo reads it approved: from then on the store page
// takes orders.
func approveAccount(t *testing.T, owner *session, slug string) {
	t.Helper()
	must(t, callWith(t, "POST", "/api/v1/admin/payments/account", map[string]any{
		"terms": 2, "name": "Elisa Prado", "email": "asaas-" + slug + "@teste.encomendo.local", "cpfCnpj": "529.982.247-25",
		"birthDate": "1985-03-04", "companyType": nil, "mobilePhone": "92991234567", "incomeCents": 500000,
		"street": "Rua das Flores", "number": "10", "complement": "", "district": "Centro", "postalCode": "69005-010",
	}, owner.access, map[string]string{"Idempotency-Key": unique("conta")}), 201, "open the Asaas account")
	fakePost(t, "/dev/accounts/"+fakeAccountOf(t, slug)+"/status", url.Values{"status": {"APPROVED"}})
	eventually(t, "the account reads approved", func() bool {
		a := call(t, "POST", "/api/v1/admin/payments/account/refresh", map[string]any{}, owner.access)
		return a.Status == 200 && a.str("state") == "approved"
	})
}

// fakePaymentID is the fake's payment id inside a Pix code (asaasfake's
// pixPayload), so a test pays the very code the store page answered.
var fakePaymentID = regexp.MustCompile(`cobv/(pay_[0-9]+_[0-9a-f]{14})`)

// payByPix pays, on the store page of slug, what the order of token owes
// now (its checkout amount, or the store's open Cobrança) with a Pix the
// fake then marks paid, as the client's bank would. The worker records it
// from Asaas's webhook; the caller waits for it.
func payByPix(t *testing.T, slug, token string) {
	t.Helper()
	pix, _ := siteCall(t, "POST", slug, "/api/v1/store/track/"+token+"/payment/pix",
		map[string]any{"name": "Rafael Lima", "useOrderDocument": true}, "", "http://"+slug+".localhost", nil)
	must(t, pix, 200, "Pagar com Pix")
	m := fakePaymentID.FindStringSubmatch(pix.str("payload"))
	if m == nil {
		t.Fatalf("no fake payment id in the Pix code %q", pix.str("payload"))
	}
	fakePost(t, "/dev/payments/"+m[1]+"/pay", nil)
}

// eventually polls ok every second for up to 90 seconds: the worker reads
// Asaas's webhooks every OUTBOX_INTERVAL.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("%s: still not after 90 seconds", what)
		}
		time.Sleep(time.Second)
	}
}
