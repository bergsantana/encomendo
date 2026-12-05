//go:build e2e

package e2e_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// fakeMEURL is the fake Melhor Envio's address (cmd/fakemelhorenvio, compose
// profile "shipping"): its /dev page plays what Melhor Envio does on its own.
var fakeMEURL = env("E2E_FAKEME_URL", "http://localhost:8084")

// The fake's /dev page lists each label as <code>{id}</code> {protocol}.
var fakeLabel = regexp.MustCompile(`<code>([^<]+)</code> ORD-`)

// shippingStore is a store with Produção on for its in-house items, a
// published page and a product with "Peso e medidas" (ADR 0038).
type shippingStore struct {
	*ordersStore
	slug string
	pack string
}

func newShippingStore(t *testing.T) *shippingStore {
	t.Helper()
	s := &shippingStore{ordersStore: newOrdersStore(t)}
	s.pack = must(t, call(t, "POST", "/api/v1/admin/catalog/items", map[string]any{
		"name": "Banco com caixa", "description": "", "categoryId": nil, "sourcingMode": "in_house", "priceCents": 100000,
		"productionDays": 5, "productionCostCents": 30000, "mainSupplier": nil, "backupSupplier": nil,
		"attributeValueIds": []any{}, "options": []any{}, "published": true,
		"package": map[string]any{"weightGrams": 2500, "heightCm": 20, "widthCm": 30, "lengthCm": 40},
	}, s.owner.access), 201, "create the item with a package").str("id")
	page := must(t, call(t, "GET", "/api/v1/admin/portal", nil, s.owner.access), 200, "read the builder")
	pub := must(t, call(t, "POST", "/api/v1/admin/portal/publish", map[string]any{"version": page.Body["version"]}, s.owner.access), 200, "publish")
	m := regexp.MustCompile(`^http://([^.]+)\.localhost`).FindStringSubmatch(pub.str("address"))
	if m == nil {
		t.Fatalf("publish address = %q", pub.str("address"))
	}
	s.slug = m[1]
	return s
}

// fakeLabels returns the ids of the labels the fake Melhor Envio holds.
func fakeLabels(t *testing.T) map[string]bool {
	t.Helper()
	res, err := client.Get(fakeMEURL + "/dev")
	if err != nil {
		t.Fatalf("the fake Melhor Envio: %v", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, m := range fakeLabel.FindAllStringSubmatch(string(raw), -1) {
		out[m[1]] = true
	}
	return out
}

// authorization is a started connection: where the browser goes, and the
// cookie that binds it.
type authorization struct {
	url    string
	cookie *http.Cookie
}

// startConnection calls "Conectar Melhor Envio" and keeps the cookie it sets.
func (s *shippingStore) startConnection(t *testing.T) authorization {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, apiURL+"/api/v1/admin/shipping/melhor-envio/connect", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.owner.access)
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("connect answered %d %s (%v)", res.StatusCode, raw, err)
	}
	var body struct {
		AuthorizeURL string `json:"authorizeUrl"`
	}
	if err := json.Unmarshal(raw, &body); err != nil || body.AuthorizeURL == "" {
		t.Fatalf("connect body = %s", raw)
	}
	var binding *http.Cookie
	for _, c := range res.Cookies() {
		binding = c
	}
	if binding == nil || !binding.HttpOnly || binding.SameSite != http.SameSiteLaxMode || binding.Value == "" {
		t.Fatalf("the connect call set the cookie %+v, want an httpOnly SameSite=Lax binding", binding)
	}
	return authorization{url: body.AuthorizeURL, cookie: binding}
}

// callbackOf is the address the fake sends the browser back to, on the API
// (the stack reaches it through the admin origin's proxy).
func callbackOf(t *testing.T, a authorization) string {
	t.Helper()
	back, err := url.Parse(redirectOf(t, a.url, nil))
	if err != nil || back.Query().Get("code") == "" || back.Query().Get("state") == "" {
		t.Fatalf("the fake authorize page sent the browser to %q", back)
	}
	return apiURL + back.Path + "?" + back.RawQuery
}

// connect makes the owner connect the store's Melhor Envio account the way a
// browser does. A link opened in another browser, with no binding cookie, is
// "expirado" and links nothing; the one in the browser that started it is
// "conectado".
func (s *shippingStore) connect(t *testing.T) {
	t.Helper()
	other := s.startConnection(t)
	if loc := redirectOf(t, callbackOf(t, other), nil); !strings.Contains(loc, "melhorEnvio=expirado") {
		t.Errorf("the callback with no cookie went to %q, want expirado", loc)
	}
	conn := must(t, call(t, "GET", "/api/v1/admin/shipping/connection", nil, s.owner.access), 200, "the connection before")
	if conn.str("state") != "none" {
		t.Fatalf("a callback with no cookie linked the account: %v", conn.Body)
	}

	mine := s.startConnection(t)
	loc := redirectOf(t, callbackOf(t, mine), mine.cookie)
	if !strings.Contains(loc, "/configuracoes?melhorEnvio=conectado#envio") {
		t.Fatalf("the callback went to %q, want conectado", loc)
	}
	conn = must(t, call(t, "GET", "/api/v1/admin/shipping/connection", nil, s.owner.access), 200, "the connection after")
	if conn.str("state") != "connected" || conn.Body["balance"] == nil || conn.Body["accountName"] == nil {
		t.Errorf("connection = %v, want connected with an account and a balance", conn.Body)
	}
	for _, secret := range []string{"token", "Token"} {
		if raw, _ := json.Marshal(conn.Body); strings.Contains(string(raw), secret) {
			t.Errorf("the connection names a %s: %s", secret, raw)
		}
	}
}

// redirectOf GETs target without following redirects and returns the
// Location it answered.
func redirectOf(t *testing.T, target string, cookie *http.Cookie) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	noFollow := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := noFollow.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", target, err)
	}
	defer res.Body.Close()
	return res.Header.Get("Location")
}

// melhorEnvioOn reports whether the stack runs with MELHOR_ENVIO_ENABLED on.
// The flow below needs the fake Melhor Envio and the worker, which the plain
// CI stack does not start; the typed code's test and the contract checks
// run everywhere.
func melhorEnvioOn(t *testing.T, owner *session) bool {
	t.Helper()
	got := must(t, call(t, "GET", "/api/v1/admin/shipping/settings", nil, owner.access), 200, "Envio settings")
	return got.Body["melhorEnvioEnabled"] == true
}

// Milestone 11's flow against the real stack and the fake Melhor Envio (ADR
// 0038, code design 5.9): the owner fills the origin and a Tabela de frete and
// connects Melhor Envio; a client quotes a cart by CEP and orders with a
// Melhor Envio option; the team records the sinal, makes the item and pays
// the balance; the owner buys the label; the carrier's signed webhook says it
// was posted, the worker confirms it and hands the order over as "O sistema";
// the tracking page shows the code and never a cost.
func TestShipping_FromQuoteToHandedOverByTheCarrier(t *testing.T) {
	t.Parallel()

	s := newShippingStore(t)
	if !melhorEnvioOn(t, s.owner) {
		t.Skip("MELHOR_ENVIO_ENABLED is off on this stack: start it with COMPOSE_PROFILES=shipping and MELHOR_ENVIO_ENABLED=true")
	}
	// The store page takes orders, and they are paid, only through Asaas
	// (ADR 0048).
	skipWithoutPayments(t, s.owner)
	approveAccount(t, s.owner, s.slug)

	// Configurações › Envio.
	settings := must(t, call(t, "GET", "/api/v1/admin/shipping/settings", nil, s.owner.access), 200, "settings")
	if settings.Body["origin"] != nil || settings.Body["declareValue"] != true || settings.Body["connection"].(map[string]any)["state"] != "none" {
		t.Fatalf("a new store's settings = %v", settings.Body)
	}
	saved := must(t, call(t, "PUT", "/api/v1/admin/shipping/settings", map[string]any{
		"origin": map[string]any{
			"name": "Alta RPM", "document": "123.456.789-09", "phone": "(11) 98123-4567", "email": "loja@teste.encomendo.local",
			"postalCode": "01310-100", "street": "Avenida Paulista", "number": "1000", "complement": "", "district": "Bela Vista",
			"city": "São Paulo", "state": "SP",
		},
		"declareValue": true, "version": settings.Body["version"],
	}, s.owner.access), 200, "save the origin")
	if origin, _ := saved.Body["origin"].(map[string]any); origin["document"] != "12345678909" || origin["postalCode"] != "01310100" {
		t.Errorf("origin = %v, want the document and CEP as digits", saved.Body["origin"])
	}
	must(t, call(t, "PUT", "/api/v1/admin/shipping/rules", map[string]any{
		"rules":   []any{map[string]any{"label": "Entrega local", "region": "states", "states": []any{"AM"}, "cepRanges": []any{}, "priceCents": 1500, "days": 2}},
		"version": saved.Body["version"],
	}, s.owner.access), 200, "save the Tabela de frete")
	s.connect(t)

	// The team's calculator: the table and Melhor Envio, by price, with the
	// carrier's need of the recipient's CPF.
	cart := []any{map[string]any{"itemId": s.pack, "quantity": 1}}
	staffQuote := must(t, call(t, "POST", "/api/v1/admin/orders/shipping-quote", map[string]any{"lines": cart, "cep": "69057000"}, s.owner.access), 200, "staff quote")
	if staffQuote.str("melhorEnvio") != "ok" || len(staffQuote.Body["options"].([]any)) < 2 {
		t.Fatalf("the team's quote = %v, want Melhor Envio's options with the table's", staffQuote.Body)
	}

	// The client quotes by CEP: the table and Melhor Envio, by price.
	quote := must(t, site(t, "POST", s.slug, "/api/v1/store/shipping/quote", map[string]any{"lines": cart, "cep": "69057000"}, ""), 200, "quote the frete")
	var me, table map[string]any
	for _, o := range quote.Body["options"].([]any) {
		opt := o.(map[string]any)
		if strings.HasPrefix(opt["id"].(string), "me-") && me == nil {
			me = opt
		}
		if strings.HasPrefix(opt["id"].(string), "rule-") {
			table = opt
		}
	}
	if me == nil || table == nil || quote.Body["toAgree"] != false || quote.Body["carrierFailed"] != false {
		t.Fatalf("quote = %v, want a Melhor Envio option and the table's", quote.Body)
	}
	_, rawQuote := siteCall(t, "POST", s.slug, "/api/v1/store/shipping/quote", map[string]any{"lines": cart, "cep": "69057000"}, "", "", nil)
	for _, internal := range []string{"packed", "weight", "labelCost", "melhorEnvio", "missing", "origin", "01310100"} {
		if strings.Contains(string(rawQuote), internal) {
			t.Errorf("the store page's quote holds %q: %s", internal, rawQuote)
		}
	}

	// The frete is in the total, the sinal is not.
	pick := map[string]any{"cep": "69057000", "optionId": me["id"]}
	quoted := must(t, site(t, "POST", s.slug, "/api/v1/store/quote", map[string]any{"lines": cart, "handover": "delivery", "shipping": pick}, ""), 200, "quote the cart")
	freight, total := cents(quoted.Body, "freight"), cents(quoted.Body, "total")
	if freight != cents(me, "price") || total != 100000+freight || cents(quoted.Body, "deposit") != 50000 || quoted.Body["freightToAgree"] != false {
		t.Fatalf("quote = %v, want the frete %v in the total and none in the sinal", quoted.Body, cents(me, "price"))
	}
	email := unique("maria") + "@teste.encomendo.local"
	placing := map[string]any{
		"lines": cart, "handover": "delivery", "shippingOptionId": me["id"],
		"address":  map[string]any{"cep": "69057000", "street": "Rua A", "number": "10", "district": "Centro", "city": "Manaus", "state": "AM"},
		"contact":  map[string]any{"name": "Maria Souza", "phone": "5592988887777", "email": email, "document": e2eDocument},
		"expected": map[string]any{"totalCents": total, "readyBy": quoted.str("readyBy")},
	}
	if a, _ := siteCall(t, "POST", s.slug, "/api/v1/store/orders", withState(placing, "SP"), "", "", map[string]string{"Idempotency-Key": "uf-" + email}); a.Status != 400 {
		t.Errorf("an address whose UF is not its CEP's = %d %v, want 400", a.Status, a.Body)
	}
	placed, _ := siteCall(t, "POST", s.slug, "/api/v1/store/orders", placing, "", "", map[string]string{"Idempotency-Key": "order-" + email})
	must(t, placed, 201, "place the order")
	if cents(placed.Body, "freight") != freight || cents(placed.Body, "total") != total || cents(placed.Body, "deposit") != 50000 {
		t.Errorf("placed = %v", placed.Body)
	}
	token := tokenOfURL(t, placed.str("trackingUrl"))

	// The team: the order took the option, the sinal moves it, the item is made.
	list := must(t, call(t, "GET", "/api/v1/admin/orders?origin=store&scope=all", nil, s.owner.access), 200, "list store orders")
	id := list.Body["items"].([]any)[0].(map[string]any)["id"].(string)
	o := s.order(t, id)
	choice, _ := o["shipping"].(map[string]any)
	if choice["source"] != "melhor_envio" || choice["stale"] != false || cents(o, "freight") != freight {
		t.Fatalf("the order's choice = %v, freight %v", o["shipping"], o["freight"])
	}
	// The client pays the sinal at checkout by Pix; the worker records it.
	payByPix(t, s.slug, token)
	eventually(t, "the sinal paid through Asaas", func() bool { return s.order(t, id)["depositPaid"] == true })
	o = s.order(t, id)
	s.setProduction(t, false)
	itemID := o["items"].([]any)[0].(map[string]any)["id"].(string)
	o = must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/items/"+itemID+"/move", map[string]any{"to": "in_production", "version": version(s.order(t, id))}, s.owner.access), 200, "start making the item").Body
	o = must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/items/"+itemID+"/move", map[string]any{"to": "ready", "check": "ok", "version": version(o)}, s.owner.access), 200, "the item is made").Body
	o = must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/advance", map[string]any{"to": "assembling", "version": version(o)}, s.owner.access), 200, "advance to assembling").Body
	must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/advance", map[string]any{"to": "ready", "version": version(o)}, s.owner.access), 200, "advance to ready")
	// The saldo goes through a staff Cobrança, paid on the order's link.
	must(t, callWith(t, "POST", "/api/v1/admin/orders/"+id+"/charges", map[string]any{"kind": "balance"}, s.owner.access,
		map[string]string{"Idempotency-Key": unique("saldo")}), 201, "Cobrar pelo Asaas the saldo")
	payByPix(t, s.slug, token)
	eventually(t, "the saldo paid through Asaas", func() bool { return cents(s.order(t, id), "balanceDue") == 0 })
	o = s.order(t, id)

	// Comprar etiqueta: a key is required, the label is bought once.
	labelPath := "/api/v1/admin/orders/" + id + "/shipments/label"
	body := map[string]any{}
	if choice["needsRecipientDocument"] == true {
		body["recipientDocument"] = "529.982.247-25"
	}
	if a := call(t, "POST", labelPath, body, s.owner.access); a.Status != 400 || a.str("code") != "idempotency_key_required" {
		t.Errorf("a label without a key = %d %v, want 400 idempotency_key_required", a.Status, a.Body)
	}
	before := fakeLabels(t)
	key := map[string]string{"Idempotency-Key": unique("etiqueta")}
	bought := must(t, callWith(t, "POST", labelPath, body, s.owner.access, key), 201, "buy the label")
	shipments, _ := bought.Body["shipments"].([]any)
	if len(shipments) != 1 || bought.Body["labelCostTotal"] == nil {
		t.Fatalf("label purchase = %v, want one shipment and the owner's cost", bought.Body)
	}
	label := shipments[0].(map[string]any)
	if label["kind"] != "label" || label["state"] != "generated" || label["labelCost"] == nil {
		t.Errorf("label = %v", label)
	}
	replay := must(t, callWith(t, "POST", labelPath, body, s.owner.access, key), 201, "buy the label again")
	if again := replay.Body["shipments"].([]any); len(again) != 1 || again[0].(map[string]any)["id"] != label["id"] {
		t.Errorf("a replay made %v, want the same shipment", replay.Body["shipments"])
	}
	if len(fakeLabels(t)) != len(before)+1 {
		t.Errorf("the fake holds %d labels, want one more than %d: a retry must never pay twice", len(fakeLabels(t)), len(before))
	}
	printed := must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/shipments/"+label["id"].(string)+"/print", map[string]any{}, s.owner.access), 200, "print")
	if !strings.HasPrefix(printed.str("url"), "http") {
		t.Errorf("print = %v", printed.Body)
	}
	// A second label for an order that has one is refused only if it cannot
	// pay twice: the same call is a replay, not a new purchase.

	// The carrier posts: the fake signs and posts its webhook, the worker
	// confirms it with Melhor Envio and moves the order to "Enviado".
	var labels []string
	for providerID := range fakeLabels(t) {
		if !before[providerID] {
			labels = append(labels, providerID)
			postFakeEvent(t, providerID, "posted")
		}
	}
	waitFor(t, "the order shipped by the carrier", func() bool {
		o = s.order(t, id)
		st, _ := o["status"].(map[string]any)
		return st["phase"] == "shipped"
	})
	// The carrier delivers: the worker confirms it and hands the order over.
	for _, providerID := range labels {
		postFakeEvent(t, providerID, "delivered")
	}
	waitFor(t, "the order handed over by the carrier", func() bool {
		o = s.order(t, id)
		st, _ := o["status"].(map[string]any)
		return st["phase"] == "handed_over"
	})
	hist := must(t, call(t, "GET", "/api/v1/admin/orders/"+id+"/history", nil, s.owner.access), 200, "history")
	events := map[string]bool{}
	for _, e := range hist.Body["items"].([]any) {
		h := e.(map[string]any)
		if h["kind"] == "status" && h["by"] == nil && h["carrier"] != nil {
			event, _ := h["carrierEvent"].(string)
			events[event] = true
		}
	}
	if !events["posted"] || !events["delivered"] {
		t.Errorf("history = %v, want the system's moves on the post and the delivery, naming the carrier", hist.Body["items"])
	}
	list2 := must(t, call(t, "GET", "/api/v1/admin/orders/"+id+"/shipments", nil, s.owner.access), 200, "shipments")
	posted := list2.Body["shipments"].([]any)[0].(map[string]any)
	tracking, _ := posted["tracking"].(map[string]any)
	if posted["state"] != "delivered" || tracking["trackingCode"] == nil {
		t.Errorf("shipment after the delivery = %v, want delivered with a code", posted)
	}
	if a := call(t, "POST", "/api/v1/admin/orders/"+id+"/shipments/"+label["id"].(string)+"/cancel", map[string]any{}, s.owner.access); a.Status != 409 || a.str("code") != "shipment_state" {
		t.Errorf("cancelling a posted label = %d %v, want 409 shipment_state", a.Status, a.Body)
	}

	// The client's tracking page: the package and its code, nothing internal.
	track, raw := siteCall(t, "GET", s.slug, "/api/v1/store/track/"+token, nil, "", "", nil)
	must(t, track, 200, "track")
	ships, _ := track.Body["order"].(map[string]any)["shipments"].([]any)
	if len(ships) != 1 || ships[0].(map[string]any)["state"] != "delivered" || ships[0].(map[string]any)["tracking"] == nil {
		t.Errorf("tracking = %s, want one delivered package with its code", raw)
	}
	for _, internal := range []string{"labelCost", "providerOrderId", "protocol", "12345678909", "01310100", "Avenida Paulista", "recipientDocument", "529982247"} {
		if strings.Contains(string(raw), internal) {
			t.Errorf("the tracking page holds %q: %s", internal, raw)
		}
	}
}

func withState(body map[string]any, state string) map[string]any {
	out := map[string]any{}
	for k, v := range body {
		out[k] = v
	}
	addr := map[string]any{}
	for k, v := range body["address"].(map[string]any) {
		addr[k] = v
	}
	addr["state"] = state
	out["address"] = addr
	return out
}

// postFakeEvent plays an event of the fake Melhor Envio, which signs and posts
// the webhook to the API.
func postFakeEvent(t *testing.T, providerID, event string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, fakeMEURL+"/dev/orders/"+providerID+"/event?event="+event, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out struct{ Delivered bool }
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || res.StatusCode != 200 || !out.Delivered {
		t.Fatalf("the fake's %s event: %d delivered=%v (%v)", event, res.StatusCode, out.Delivered, err)
	}
}

// waitFor polls cond until it holds, or fails after a minute: the worker
// applies events on its own interval.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(time.Second):
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The webhook and the callback are public and answer without a body or with a
// redirect, whatever is sent: a wrong signature is 401, and Melhor Envio off
// is 404.
func TestShipping_WebhookAndCallbackArePublicAndStrict(t *testing.T) {
	t.Parallel()

	owner := signUp(t, "Ana Souza")
	owner.newStore(t, "Loja Envio")
	on := melhorEnvioOn(t, owner)

	hook := callWith(t, "POST", "/api/v1/webhooks/melhor-envio", map[string]any{"event": "order.posted", "data": map[string]any{"id": "nao-existe"}}, "",
		map[string]string{"X-ME-Signature": "assinatura-errada"})
	cb := redirectOf(t, apiURL+"/api/v1/shipping/melhor-envio/callback?state=x&code=y", nil)
	if !on {
		if hook.Status != 404 {
			t.Errorf("the webhook with Melhor Envio off = %d, want 404", hook.Status)
		}
		return
	}
	if hook.Status != 401 || len(hook.Body) != 0 {
		t.Errorf("the webhook with a wrong signature = %d %v, want a bare 401", hook.Status, hook.Body)
	}
	if !strings.Contains(cb, "melhorEnvio=expirado") {
		t.Errorf("a callback with a made-up state went to %q, want expirado", cb)
	}
}

// A typed tracking code on a delivery order: recorded with its history entry
// and the wa.me link, listed, removed as a typo; refused on a pickup. It needs
// no Melhor Envio (ADR 0038).
func TestShipping_ATypedCode(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	created := must(t, callWith(t, "POST", "/api/v1/admin/orders", map[string]any{
		"customerId": s.customer, "sendToCustomer": false,
		"lines": []any{map[string]any{"itemId": s.made, "quantity": 1}},
		"terms": map[string]any{"handover": "delivery", "freightCents": 2000, "newAddress": map[string]any{
			"label": "Casa", "cep": "69057000", "street": "Rua A", "number": "10", "district": "Centro", "city": "Manaus", "state": "AM",
		}},
	}, s.owner.access, map[string]string{"Idempotency-Key": unique("entrega")}), 201, "create a delivery order")
	o := created.Body["order"].(map[string]any)
	id := o["id"].(string)
	if o["shipping"] != nil {
		t.Errorf("an order with a typed frete has the choice %v", o["shipping"])
	}

	path := "/api/v1/admin/orders/" + id + "/shipments"
	if a := call(t, "POST", path, map[string]any{"tracking": map[string]any{"carrier": "correios", "trackingCode": "123"}, "version": version(o)}, s.owner.access); a.Status != 400 {
		t.Errorf("a code that is no Correios code = %d %v, want 400", a.Status, a.Body)
	}
	added := must(t, call(t, "POST", path, map[string]any{
		"tracking": map[string]any{"carrier": "correios", "trackingCode": "aa123456789br"}, "version": version(o),
	}, s.owner.access), 201, "inform the code")
	shipment := added.Body["shipment"].(map[string]any)
	if track, _ := shipment["tracking"].(map[string]any); shipment["kind"] != "typed" || track["trackingCode"] != "AA123456789BR" {
		t.Errorf("shipment = %v, want the typed code upper-cased", shipment)
	}
	if !strings.HasPrefix(added.str("whatsappUrl"), "https://wa.me/5592981234567?text=") {
		t.Errorf("whatsappUrl = %q", added.str("whatsappUrl"))
	}
	listed := must(t, call(t, "GET", path, nil, s.owner.access), 200, "list shipments")
	if n := len(listed.Body["shipments"].([]any)); n != 1 {
		t.Errorf("%d shipments, want 1", n)
	}
	msg := must(t, call(t, "POST", path+"/"+shipment["id"].(string)+"/whatsapp", map[string]any{}, s.owner.access), 200, "the message")
	if text, _ := url.QueryUnescape(msg.str("whatsappUrl")); !strings.Contains(text, "AA123456789BR") || strings.Contains(text, "/p/") {
		t.Errorf("message = %q, want the code and no tracking link", text)
	}
	hist := must(t, call(t, "GET", "/api/v1/admin/orders/"+id+"/history", nil, s.owner.access), 200, "history").Body["items"].([]any)
	if first := hist[0].(map[string]any); first["kind"] != "tracking_code" || first["trackingCode"] != "AA123456789BR" {
		t.Errorf("last history entry = %v, want tracking_code", first)
	}
	must(t, call(t, "DELETE", path+"/"+shipment["id"].(string), nil, s.owner.access), 204, "remove the typo")

	// A pickup has no tracking code.
	pickup := s.createOf(t, s.made, unique("retirada"), false).Body["order"].(map[string]any)
	if a := call(t, "POST", "/api/v1/admin/orders/"+pickup["id"].(string)+"/shipments", map[string]any{
		"tracking": map[string]any{"carrier": "correios", "trackingCode": "AA123456789BR"}, "version": version(pickup),
	}, s.owner.access); a.Status != 400 {
		t.Errorf("a code on a pickup = %d %v, want 400", a.Status, a.Body)
	}
}
