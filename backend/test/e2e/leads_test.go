//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// fakeMetaURL is the fake Meta's address (cmd/fakemeta, compose profile
// "ads"): its /dev routes play what Meta does on its own.
var fakeMetaURL = env("E2E_FAKEMETA_URL", "http://localhost:8085")

// metaOn reports whether the stack runs with META_ENABLED on: with it off
// every ads and Interessados route answers 404 (ADR 0043).
func metaOn(t *testing.T, owner *session) bool {
	t.Helper()
	return call(t, "GET", "/api/v1/admin/ads/meta/connection", nil, owner.access).Status == 200
}

// connectMeta connects the owner's store to the fake Meta the way a browser
// does, and picks the first Page, ad account in reais and dataset.
func connectMeta(t *testing.T, owner *session) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, apiURL+"/api/v1/admin/ads/meta/connect", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+owner.access)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var start struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(res.Body).Decode(&start); err != nil || res.StatusCode != 200 || len(res.Cookies()) == 0 {
		t.Fatalf("connect answered %d (%v)", res.StatusCode, err)
	}
	dialog, err := url.Parse(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	decide := fakeMetaURL + "/dev/oauth/decide?" + url.Values{
		"approve": {"1"}, "redirect_uri": {dialog.Query().Get("redirect_uri")}, "state": {dialog.Query().Get("state")},
	}.Encode()
	back, err := url.Parse(redirectOf(t, decide, nil))
	if err != nil || back.Query().Get("code") == "" {
		t.Fatalf("the fake dialog sent the browser to %q", back)
	}
	if loc := redirectOf(t, apiURL+back.Path+"?"+back.RawQuery, res.Cookies()[0]); !strings.Contains(loc, "meta=conectado") {
		t.Fatalf("the callback went to %q", loc)
	}
	assets := must(t, call(t, "GET", "/api/v1/admin/ads/meta/assets", nil, owner.access), 200, "the Meta assets")
	pick := func(list string, ok func(map[string]any) bool) string {
		for _, a := range assets.Body[list].([]any) {
			if m := a.(map[string]any); ok(m) {
				return m["id"].(string)
			}
		}
		t.Fatalf("no %s to pick in %v", list, assets.Body)
		return ""
	}
	first := func(map[string]any) bool { return true }
	page := pick("pages", first)
	must(t, call(t, "PUT", "/api/v1/admin/ads/meta/connection", map[string]any{
		"pageId": page, "datasetId": pick("datasets", first),
		"adAccountId": pick("adAccounts", func(m map[string]any) bool { return m["currency"] == "BRL" }),
	}, owner.access), 200, "pick the Page, the ad account and the dataset")
	return page
}

// sendForm makes the fake Meta hold a form from phone for the store's Page
// and post its signed leadgen webhook to the API.
func sendForm(t *testing.T, page, name, phone string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"pageId": page, "name": name, "phone": phone, "email": "maria@teste.encomendo.local", "optIn": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Post(fakeMetaURL+"/dev/leads", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var sent struct {
		LeadgenID string `json:"leadgenId"`
		Delivered bool   `json:"delivered"`
	}
	if err := json.Unmarshal(raw, &sent); err != nil || res.StatusCode != 200 || !sent.Delivered {
		t.Fatalf("the fake Meta answered %d %s", res.StatusCode, raw)
	}
	return sent.LeadgenID
}

// leadByPhone returns the store's Interessado with phone, or nil.
func leadByPhone(t *testing.T, owner *session, digits string) map[string]any {
	t.Helper()
	page := must(t, call(t, "GET", "/api/v1/admin/leads?q="+digits[len(digits)-8:], nil, owner.access), 200, "list the leads")
	for _, it := range page.Body["items"].([]any) {
		if m := it.(map[string]any); strings.HasSuffix(m["phone"].(string), digits) {
			return m
		}
	}
	return nil
}

var privacySlug = regexp.MustCompile(`^https?://([^.]+)\.`)

// Phase 3 of ADR 0043 against the stack and the fake Meta: a signed leadgen
// webhook makes an Interessado, a second form from the same WhatsApp joins
// it, "Criar pedido" makes it "Virou pedido", another store never sees it,
// and the privacy notice serves the store's own data and never a CPF.
func TestLeads_FromAFormToAnOrder(t *testing.T) {
	t.Parallel()
	s := newOrdersStore(t)
	if !metaOn(t, s.owner) {
		t.Skip("META_ENABLED is off on this stack: start it with COMPOSE_PROFILES=ads and META_ENABLED=true")
	}
	page := connectMeta(t, s.owner)
	phone := fmt.Sprintf("9299%07d", time.Now().UnixNano()%10_000_000)
	sendForm(t, page, "Maria Souza", phone)
	var lead map[string]any
	waitFor(t, "the Interessado of the form", func() bool { lead = leadByPhone(t, s.owner, phone); return lead != nil })
	if lead["status"] != "new" || lead["name"] != "Maria Souza" || lead["source"].(map[string]any)["kind"] != "meta_form" {
		t.Fatalf("lead = %v", lead)
	}
	id := lead["id"].(string)
	sendForm(t, page, "Maria S.", "+55 "+phone)
	waitFor(t, "the second form joined", func() bool {
		got := must(t, call(t, "GET", "/api/v1/admin/leads/"+id, nil, s.owner.access), 200, "the lead")
		return got.Body["name"] == "Maria S." && len(got.Body["entries"].([]any)) == 2
	})
	order := must(t, callWith(t, "POST", "/api/v1/admin/orders", map[string]any{
		"customerId": s.customer, "leadId": id, "lines": []any{map[string]any{"itemId": s.item, "quantity": 1}},
		"terms": map[string]any{"handover": "pickup"},
	}, s.owner.access, map[string]string{"Idempotency-Key": unique("lead")}), 201, "Criar pedido")
	got := must(t, call(t, "GET", "/api/v1/admin/leads/"+id, nil, s.owner.access), 200, "the converted lead")
	if ref, _ := got.Body["order"].(map[string]any); got.Body["status"] != "converted" || ref["orderId"] != order.Body["order"].(map[string]any)["id"] {
		t.Errorf("after Criar pedido: %v", got.Body)
	}
	other := newOrdersStore(t)
	if a := call(t, "GET", "/api/v1/admin/leads/"+id, nil, other.owner.access); a.Status != 404 {
		t.Errorf("another store read the lead: %d", a.Status)
	}
	stolen := callWith(t, "POST", "/api/v1/admin/orders", map[string]any{
		"customerId": other.customer, "leadId": id, "lines": []any{map[string]any{"itemId": other.item, "quantity": 1}},
		"terms": map[string]any{"handover": "pickup"},
	}, other.owner.access, map[string]string{"Idempotency-Key": unique("stolen")})
	if stolen.Status != 400 || !strings.Contains(fmt.Sprint(stolen.Body["errors"]), "leadId") {
		t.Errorf("another store's order with this leadId = %d %v, want 400 on leadId", stolen.Status, stolen.Body)
	}
	checkPrivacy(t, s)
}

// checkPrivacy saves a CPF as the "Endereço de envio" document and reads the
// store's privacy notice: the store's name, no CNPJ and never the CPF.
func checkPrivacy(t *testing.T, s *ordersStore) {
	t.Helper()
	settings := must(t, call(t, "GET", "/api/v1/admin/ads/settings", nil, s.owner.access), 200, "the ads settings")
	m := privacySlug.FindStringSubmatch(settings.str("privacyPageUrl"))
	if m == nil {
		t.Fatalf("privacyPageUrl = %q", settings.str("privacyPageUrl"))
	}
	ship := must(t, call(t, "GET", "/api/v1/admin/shipping/settings", nil, s.owner.access), 200, "Envio settings")
	must(t, call(t, "PUT", "/api/v1/admin/shipping/settings", map[string]any{
		"origin": map[string]any{
			"name": "Alta RPM", "document": "123.456.789-09", "phone": "(11) 98123-4567", "email": "loja@teste.encomendo.local",
			"postalCode": "01310-100", "street": "Avenida Paulista", "number": "1000", "complement": "", "district": "Bela Vista",
			"city": "São Paulo", "state": "SP",
		},
		"declareValue": true, "version": ship.Body["version"],
	}, s.owner.access), 200, "save the origin with a CPF")
	got, raw := siteCall(t, "GET", m[1], "/api/v1/store/privacy", nil, "", "", nil)
	if got.Status != 200 || got.str("storeName") != "Alta RPM" || got.Body["cnpj"] != nil || bytes.Contains(raw, []byte("12345678909")) {
		t.Errorf("the privacy notice = %d %s", got.Status, raw)
	}
}
