//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

// siteCall is a call made from a store's page, {slug}.localhost: its Host
// and its own Origin, as the store app would send them. origin is empty for
// a read, which the browser sends no Origin for.
func siteCall(t *testing.T, method, slug, path string, body any, token, origin string, headers map[string]string) (answer, []byte) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, apiURL+path, buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = slug + ".localhost"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := answer{Status: res.StatusCode, Header: res.Header}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out.Body) // a non-JSON body leaves Body nil
	}
	return out, raw
}

func site(t *testing.T, method, slug, path string, body any, token string) answer {
	t.Helper()
	a, _ := siteCall(t, method, slug, path, body, token, "", nil)
	return a
}

// clientSession signs a client account in with the code from Mailpit and
// returns its access token.
func clientSession(t *testing.T, prefix string) string {
	t.Helper()
	email := unique(prefix) + "@teste.encomendo.local"
	if a, _ := clientCall(t, "POST", "/auth/client/email-code", map[string]any{"email": email}, ""); a.Status != 202 {
		t.Fatalf("Receber código = %d %v", a.Status, a.Body)
	}
	a, _ := clientCall(t, "POST", "/auth/client/email-code/verify", map[string]any{"email": email, "code": waitForLoginCode(t, email)}, "")
	return must(t, a, 200, "Entrar").str("accessToken")
}

// storeSeller is a store with a published page, an item and a kit, both
// bought from a supplier the client must never learn about.
type storeSeller struct {
	owner *session
	slug  string
	item  string
	other string
	kit   string
}

const sellerSupplier = "Couros Paulista"

func newStoreSeller(t *testing.T) *storeSeller {
	t.Helper()
	owner := signUp(t, "Ana Souza")
	slug := unique("loja")
	created := must(t, call(t, "POST", "/api/v1/admin/tenants", map[string]any{"name": "Alta <RPM> & Filhos", "slug": slug}, owner.access), 201, "create store")
	owner.switchTo(t, created.str("id"))
	supplier := must(t, call(t, "POST", "/api/v1/admin/suppliers", map[string]any{"name": sellerSupplier, "whatsappPhone": "5511987654321"}, owner.access), 201, "create supplier")
	item := func(name string, price, cost int) string {
		return must(t, call(t, "POST", "/api/v1/admin/catalog/items", map[string]any{
			"name": name, "description": "", "categoryId": nil, "sourcingMode": "to_order", "priceCents": price,
			"productionDays": nil, "mainSupplier": map[string]any{"supplierId": supplier.str("id"), "leadDays": 15, "costCents": cost},
			"backupSupplier": nil, "attributeValueIds": []any{}, "options": []any{}, "published": true,
		}, owner.access), 201, "create item "+name).str("id")
	}
	s := &storeSeller{owner: owner, slug: slug, item: item("Banco de couro", 100000, 40000), other: item("Pedal", 20000, 7000)}
	s.kit = must(t, call(t, "POST", "/api/v1/admin/catalog/kits", map[string]any{
		"name": "Kit Trilha", "description": "", "priceCents": 110000, "swapDiscount": "keep", "assemblyDays": nil, "safetyMarginDays": nil,
		"items": []any{
			map[string]any{"itemId": s.item, "quantity": 1, "swappable": false, "alternativeItemIds": []any{}},
			map[string]any{"itemId": s.other, "quantity": 1, "swappable": false, "alternativeItemIds": []any{}},
		},
		"attributeValueIds": []any{}, "published": true,
	}, owner.access), 201, "create kit").str("id")
	return s
}

// order reads one order as the owner sees it.
func (s *storeSeller) order(t *testing.T, id string) map[string]any {
	t.Helper()
	return must(t, call(t, "GET", "/api/v1/admin/orders/"+id, nil, s.owner.access), 200, "get order").Body
}

func (s *storeSeller) publish(t *testing.T) {
	t.Helper()
	page := must(t, call(t, "GET", "/api/v1/admin/portal", nil, s.owner.access), 200, "read the builder")
	pub := must(t, call(t, "POST", "/api/v1/admin/portal/publish", map[string]any{"version": page.Body["version"]}, s.owner.access), 200, "publish")
	if pub.Body["published"] != true || !strings.HasPrefix(pub.str("address"), "http://"+s.slug+".localhost") {
		t.Fatalf("publish = %v", pub.Body)
	}
}

var trackingPath = regexp.MustCompile(`/p/([A-Za-z0-9_-]{43})$`)

func tokenOfURL(t *testing.T, url string) string {
	t.Helper()
	m := trackingPath.FindStringSubmatch(url)
	if m == nil {
		t.Fatalf("no tracking token in %q", url)
	}
	return m[1]
}

// Milestone 7's flow against the real stack, from a store page that is not
// open yet to a client account that owns its order (ADR 0033, code design
// 5.6): publish, quote, order with no account, track, the client pays the
// sinal through Asaas (ADR 0048: the team can't record it by hand), a
// client claims the order by an emailed code, Minhas encomendas lists it, a
// second account is refused, the team unlinks, and the second account
// claims with the new link.
func TestStore_FromPublishToClaim(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	skipWithoutPayments(t, s.owner)
	approveAccount(t, s.owner, s.slug)

	// Before it is published the page is "Loja em preparação": no catalog,
	// no quote and no order, and its head is Encomendo's own.
	page := must(t, site(t, "GET", s.slug, "/api/v1/store/page", nil, ""), 200, "page before publish")
	if page.Body["published"] != false || page.Body["sections"] != nil {
		t.Errorf("an unpublished page = %v", page.Body)
	}
	if a := site(t, "GET", s.slug, "/api/v1/store/catalog", nil, ""); a.Status != 404 || a.str("code") != "store_not_published" {
		t.Errorf("catalog before publish = %d %v", a.Status, a.Body)
	}
	cart := []any{map[string]any{"itemId": s.item, "quantity": 1}, map[string]any{"kitId": s.kit}}
	if a := site(t, "POST", s.slug, "/api/v1/store/quote", map[string]any{"lines": cart, "handover": "pickup"}, ""); a.Status != 404 || a.str("code") != "store_not_published" {
		t.Errorf("quote before publish = %d %v", a.Status, a.Body)
	}
	s.publish(t)

	page = must(t, site(t, "GET", s.slug, "/api/v1/store/page", nil, ""), 200, "page")
	if page.Body["published"] != true || page.str("name") != "Alta <RPM> & Filhos" || page.Body["takesOrders"] != true {
		t.Errorf("page = %v", page.Body)
	}
	catalog := must(t, site(t, "GET", s.slug, "/api/v1/store/catalog", nil, ""), 200, "catalog")
	if items, _ := catalog.Body["items"].([]any); len(items) != 2 {
		t.Errorf("catalog items = %v", catalog.Body["items"])
	}
	if kits, _ := catalog.Body["kits"].([]any); len(kits) != 1 {
		t.Errorf("catalog kits = %v", catalog.Body["kits"])
	}
	// The head: the store's own tags, HTML-escaped, never an error.
	_, head := siteCall(t, "GET", s.slug, "/api/v1/store/head", nil, "", "", nil)
	if !strings.Contains(string(head), "<title>Alta &lt;RPM&gt; &amp; Filhos</title>") || strings.Contains(string(head), "<RPM>") {
		t.Errorf("head = %s", head)
	}
	if h, raw := siteCall(t, "GET", "nao-existe-"+s.slug, "/api/v1/store/head", nil, "", "", nil); h.Status != 200 || !strings.Contains(string(raw), "<title>Encomendo</title>") {
		t.Errorf("head of an unknown store = %d %s", h.Status, raw)
	}
	if a := site(t, "GET", "nao-existe-"+s.slug, "/api/v1/store/page", nil, ""); a.Status != 404 || a.str("code") != "store_not_found" {
		t.Errorf("an unknown store = %d %v", a.Status, a.Body)
	}

	// Monte o seu: the live total, the sinal and the ready-by date.
	quote := must(t, site(t, "POST", s.slug, "/api/v1/store/quote", map[string]any{"lines": cart, "handover": "pickup"}, ""), 200, "quote")
	total := cents(quote.Body, "total")
	if total != 210000 || cents(quote.Body, "deposit") <= 0 || quote.str("readyBy") == "" || quote.Body["checkout"] == nil {
		t.Errorf("quote = %v, want the sinal asked at checkout", quote.Body)
	}

	// An order with no account. A stale quote saves nothing.
	email := unique("maria") + "@teste.encomendo.local"
	placing := func(expectedTotal float64) map[string]any {
		return map[string]any{
			"lines": cart, "handover": "pickup",
			"contact": map[string]any{
				"name": "Maria Souza", "phone": "5592988887777", "email": email, "note": "Sem pressa", "document": e2eDocument,
			},
			"expected": map[string]any{"totalCents": expectedTotal, "readyBy": quote.str("readyBy")},
		}
	}
	place := func(body map[string]any, key string) answer {
		a, _ := siteCall(t, "POST", s.slug, "/api/v1/store/orders", body, "", "", map[string]string{"Idempotency-Key": key})
		return a
	}
	if a := place(placing(total+100), "stale-"+email); a.Status != 409 || a.str("code") != "store_quote_changed" || a.Body["quote"] == nil {
		t.Errorf("a stale quote = %d %v", a.Status, a.Body)
	}
	noDocument := placing(total)
	noDocument["contact"] = map[string]any{"name": "Maria Souza", "phone": "5592988887777", "email": email}
	if a := place(noDocument, "no-doc-"+email); a.Status != 400 || !hasFieldError(a, "contact.document") {
		t.Errorf("an order without a document = %d %v, want 400 on contact.document", a.Status, a.Body)
	}
	bot := placing(total)
	bot["website"] = "http://spam.example"
	if a := place(bot, "bot-"+email); a.Status != 400 || a.str("code") != "invalid" {
		t.Errorf("the honeypot = %d %v", a.Status, a.Body)
	}
	key := "order-" + email
	placed := must(t, place(placing(total), key), 201, "place the order")
	number, trackingURL := placed.str("number"), placed.str("trackingUrl")
	token := tokenOfURL(t, trackingURL)
	if !strings.HasPrefix(number, "P-") || placed.Body["replayed"] != false || placed.Body["checkout"] == nil {
		t.Errorf("placed = %v, want the payment it waits for", placed.Body)
	}
	replay := must(t, place(placing(total), key), 201, "the same order again")
	if replay.str("number") != number || replay.Body["replayed"] != true || replay.str("trackingUrl") != "" {
		t.Errorf("a replay = %v", replay.Body)
	}

	// The tracking page: the order awaits its payment, with no date, and
	// holds nothing of the supplier or the cost.
	track, raw := siteCall(t, "GET", s.slug, "/api/v1/store/track/"+token, nil, "", "", nil)
	must(t, track, 200, "track")
	order, _ := track.Body["order"].(map[string]any)
	if term, _ := order["checkout"].(map[string]any); term["state"] != "awaiting" || order["deliveryDate"] != nil || order["number"] != number {
		t.Errorf("tracking = %v", track.Body)
	}
	for _, secret := range []string{sellerSupplier, "40000", "costCents", "expected", "Pode atrasar"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("the tracking page holds %q: %s", secret, raw)
		}
	}
	for _, bad := range []string{"abc", strings.Repeat("A", 43), strings.Repeat("A", 100)} {
		if a := site(t, "GET", s.slug, "/api/v1/store/track/"+bad, nil, ""); a.Status != 404 || a.str("code") != "tracking_not_found" {
			t.Errorf("tracking %q = %d %v", bad, a.Status, a.Body)
		}
	}
	// Another store's page does not know this order.
	other := newStoreSeller(t)
	if a := site(t, "GET", other.slug, "/api/v1/store/track/"+token, nil, ""); a.Status != 404 || a.str("code") != "tracking_not_found" {
		t.Errorf("another store's tracking = %d %v", a.Status, a.Body)
	}

	// The team sees a store order waiting for its payment, with no supplier
	// or cost yet; the sinal, paid through Asaas, fixes both.
	list := must(t, call(t, "GET", "/api/v1/admin/orders?origin=store&scope=all", nil, s.owner.access), 200, "list store orders")
	var id string
	for _, it := range list.Body["items"].([]any) {
		if o := it.(map[string]any); o["number"] == number {
			id = o["id"].(string)
			if o["origin"] != "store" {
				t.Errorf("summary origin = %v", o["origin"])
			}
		}
	}
	if id == "" {
		t.Fatalf("order %s is not in the store orders: %v", number, list.Body)
	}
	staff := s.order(t, id)
	contact, _ := staff["contact"].(map[string]any)
	if staff["origin"] != "store" || staff["sourcingPending"] != true || staff["clientLinked"] != false || contact["name"] != "Maria Souza" || contact["email"] != email ||
		staff["onlineOnly"] != true {
		t.Errorf("staff view = origin %v pending %v linked %v contact %v onlineOnly %v", staff["origin"], staff["sourcingPending"], staff["clientLinked"], staff["contact"], staff["onlineOnly"])
	}
	byHand := func(kind string, amount float64) answer {
		return callWith(t, "POST", "/api/v1/admin/orders/"+id+"/payments", map[string]any{
			"kind": kind, "amountCents": amount, "method": "pix", "version": version(s.order(t, id)),
		}, s.owner.access, map[string]string{"Idempotency-Key": unique("a-mao")})
	}
	if a := byHand("deposit", cents(staff, "depositOwed")); a.Status != 409 || a.str("code") != "awaiting_checkout_payment" {
		t.Errorf("the sinal by hand while the client pays = %d %v, want 409 awaiting_checkout_payment", a.Status, a.Body)
	}
	// The client pays the sinal by Pix; the worker records it from Asaas.
	payByPix(t, s.slug, token)
	eventually(t, "the sinal paid through Asaas", func() bool { return s.order(t, id)["depositPaid"] == true })
	staff = s.order(t, id)
	// The saldo too goes through Asaas only (ADR 0048 answer 2).
	if a := byHand("balance", cents(staff, "balanceDue")); a.Status != 409 || a.str("code") != "online_payment_only" {
		t.Errorf("the saldo by hand = %d %v, want 409 online_payment_only", a.Status, a.Body)
	}
	items, _ := staff["items"].([]any)
	if staff["sourcingPending"] != false || len(items) == 0 || items[0].(map[string]any)["supplier"] == nil {
		t.Errorf("after the sinal the sourcing is missing: pending %v, items %v", staff["sourcingPending"], staff["items"])
	}
	// The sinal moves a store page order past "Aguardando o sinal" by itself (ADR 0034).
	if st, _ := staff["status"].(map[string]any); st["phase"] == "awaiting_deposit" {
		t.Errorf("after the sinal the order still waits: status %v", staff["status"])
	}
	track = must(t, site(t, "GET", s.slug, "/api/v1/store/track/"+token, nil, ""), 200, "track after the sinal")
	if o, _ := track.Body["order"].(map[string]any); o["awaitingDeposit"] != false || o["deliveryDate"] == nil {
		t.Errorf("tracking after the sinal = %v", track.Body)
	}

	// A client claims the order: the first claim wins.
	first, second := clientSession(t, "bia"), clientSession(t, "cris")
	claimPath := "/api/v1/store/track/" + token + "/claim"
	origin := "http://" + s.slug + ".localhost"
	claim := func(bearer, path string) answer {
		a, _ := siteCall(t, "POST", s.slug, path, map[string]any{}, bearer, origin, nil)
		return a
	}
	if a, _ := siteCall(t, "POST", s.slug, claimPath, map[string]any{}, first, "", nil); a.Status != 403 {
		t.Errorf("a claim with no Origin = %d %v, want 403", a.Status, a.Body)
	}
	if a := claim("", claimPath); a.Status != 401 {
		t.Errorf("a claim with no account = %d %v, want 401", a.Status, a.Body)
	}
	if a := claim("forged.token.here", claimPath); a.Status != 401 {
		t.Errorf("a claim with a forged token = %d %v, want 401", a.Status, a.Body)
	}
	if got := must(t, claim(first, claimPath), 200, "claim"); got.str("result") != "claimed" {
		t.Errorf("claim = %v", got.Body)
	}
	if got := must(t, claim(first, claimPath), 200, "claim again"); got.str("result") != "already_yours" {
		t.Errorf("claim again = %v", got.Body)
	}
	mine, _ := clientCall(t, "GET", "/api/v1/me/orders", nil, first)
	must(t, mine, 200, "Minhas encomendas")
	listed, _ := mine.Body["items"].([]any)
	if len(listed) != 1 || listed[0].(map[string]any)["id"] != id || listed[0].(map[string]any)["number"] != number {
		t.Fatalf("Minhas encomendas = %v", mine.Body)
	}
	store, _ := listed[0].(map[string]any)["store"].(map[string]any)
	if store["slug"] != s.slug {
		t.Errorf("the order's store = %v", store)
	}
	one, _ := clientCall(t, "GET", "/api/v1/me/orders/"+id, nil, first)
	must(t, one, 200, "one of Minhas encomendas")
	if o, _ := one.Body["order"].(map[string]any); o["linked"] != true || o["id"] != id {
		t.Errorf("one order = %v", one.Body)
	}
	if a, _ := clientCall(t, "GET", "/api/v1/me/orders/"+id, nil, second); a.Status != 404 || a.str("code") != "not_found" {
		t.Errorf("another account's read = %d %v, want 404", a.Status, a.Body)
	}
	if a, _ := clientCall(t, "GET", "/api/v1/me/orders", nil, ""); a.Status != 401 {
		t.Errorf("Minhas encomendas with no token = %d", a.Status)
	}
	if a := claim(second, claimPath); a.Status != 409 || a.str("code") != "claimed_by_other" {
		t.Errorf("a second account's claim = %d %v, want 409 claimed_by_other", a.Status, a.Body)
	}

	// The team unlinks: the order leaves the first account, its old link
	// stops working, and the second account claims with the new one.
	staff = s.order(t, id)
	if staff["clientLinked"] != true {
		t.Errorf("clientLinked = %v after the claim", staff["clientLinked"])
	}
	unlinked := must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/unlink-client", map[string]any{"version": version(staff)}, s.owner.access), 200, "unlink")
	fresh := tokenOfURL(t, unlinked.str("trackingUrl"))
	if fresh == token || !strings.HasPrefix(unlinked.str("whatsappUrl"), "https://wa.me/5592988887777") {
		t.Errorf("unlinked = %v", unlinked.Body)
	}
	if a := call(t, "POST", "/api/v1/admin/orders/"+id+"/unlink-client", map[string]any{"version": version(s.order(t, id))}, s.owner.access); a.Status != 409 || a.str("code") != "not_linked" {
		t.Errorf("unlinking an order in no account = %d %v, want 409 not_linked", a.Status, a.Body)
	}
	if a := site(t, "GET", s.slug, "/api/v1/store/track/"+token, nil, ""); a.Status != 404 {
		t.Errorf("the old link after the unlink = %d, want 404", a.Status)
	}
	if mine, _ := clientCall(t, "GET", "/api/v1/me/orders", nil, first); len(mine.Body["items"].([]any)) != 0 {
		t.Errorf("the first account still has the order: %v", mine.Body)
	}
	if a := claim(first, claimPath); a.Status != 404 || a.str("code") != "tracking_not_found" {
		t.Errorf("a claim with the old link = %d %v, want 404", a.Status, a.Body)
	}
	if got := must(t, claim(second, "/api/v1/store/track/"+fresh+"/claim"), 200, "claim with the new link"); got.str("result") != "claimed" {
		t.Errorf("claim with the new link = %v", got.Body)
	}
	mine, _ = clientCall(t, "GET", "/api/v1/me/orders", nil, second)
	if listed, _ := mine.Body["items"].([]any); len(listed) != 1 {
		t.Errorf("the second account's orders = %v", mine.Body)
	}
}

// A store without an approved Asaas account keeps its page published and
// browsable, but takes no order through it: the page says so, and Place
// answers 409 store_not_taking_orders and saves nothing (ADR 0048 answer 4,
// choice I). It holds with online payments on or off.
func TestStore_WithoutAnApprovedAccountTakesNoOrders(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	s.publish(t)
	page := must(t, site(t, "GET", s.slug, "/api/v1/store/page", nil, ""), 200, "page")
	if page.Body["published"] != true || page.Body["takesOrders"] != false {
		t.Errorf("page = %v, want published and taking no orders", page.Body)
	}
	cart := []any{map[string]any{"itemId": s.item, "quantity": 1}}
	quote := must(t, site(t, "POST", s.slug, "/api/v1/store/quote", map[string]any{"lines": cart, "handover": "pickup"}, ""), 200, "the cart still quotes")
	a, _ := siteCall(t, "POST", s.slug, "/api/v1/store/orders", map[string]any{
		"lines": cart, "handover": "pickup",
		"contact":  map[string]any{"name": "Maria Souza", "phone": "5592988887777", "document": e2eDocument},
		"expected": map[string]any{"totalCents": cents(quote.Body, "total"), "readyBy": quote.str("readyBy")},
	}, "", "", map[string]string{"Idempotency-Key": unique("sem-conta")})
	if a.Status != 409 || a.str("code") != "store_not_taking_orders" || a.str("title") != "Esta loja ainda não recebe pedidos pelo site." {
		t.Errorf("an order on a store without an approved account = %d %v, want 409 store_not_taking_orders", a.Status, a.Body)
	}
	list := must(t, call(t, "GET", "/api/v1/admin/orders?origin=store&scope=all", nil, s.owner.access), 200, "list store orders")
	if items, _ := list.Body["items"].([]any); len(items) != 0 {
		t.Errorf("store orders after the refusal = %v, want none", items)
	}
}

// A client token is no staff token and a staff token is no client token, on
// the store page's routes too: the e2e of the isolation (ADR 0033).
func TestStore_RoutesRefuseStaffTokens(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	s.publish(t)
	a := site(t, "GET", s.slug, "/api/v1/store/page", nil, s.owner.access)
	if a.Status != 401 || a.str("code") != "unauthenticated" {
		t.Errorf("a store page read with a staff token = %d %v, want 401", a.Status, a.Body)
	}
	// A store host serves no admin route to a client either.
	client := clientSession(t, "iso")
	if a := call(t, "GET", "/api/v1/admin/portal", nil, client); a.Status != 401 {
		t.Errorf("the page builder with a client token = %d, want 401", a.Status)
	}
	if a := call(t, "GET", "/api/v1/store/photos/01936d1e-8b5a-7c2e-9f3a-00000000abcd", nil, ""); a.Status != 404 {
		t.Errorf("a photo on no store host = %d, want 404", a.Status)
	}
	if a := site(t, "GET", s.slug, "/api/v1/store/photos/01936d1e-8b5a-7c2e-9f3a-00000000abcd", nil, ""); a.Status != 404 || a.str("code") != "not_found" {
		t.Errorf("an unknown photo = %d %v", a.Status, a.Body)
	}
}
