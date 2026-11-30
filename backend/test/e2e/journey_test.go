//go:build e2e

package e2e_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// What the client of a store page order typed, and what staff wrote on it:
// none of it may reach the staff email.
const (
	journeyClient = "Maria Jornada"
	journeyNote   = "Deixar com o porteiro"
	journeyStreet = "Rua das Flores"
	journeyCEP    = "69057000"
)

// placedOrder is a store page order as its client got it, with the contact
// the client typed.
type placedOrder struct {
	number, token string
	email, phone  string
}

// uniquePhone returns a WhatsApp number no earlier call used: the store
// order limit by phone (5 an hour) then never refuses the suite.
func uniquePhone() string {
	return fmt.Sprintf("559299%07d", seq.Add(1)%10_000_000)
}

// formatPhone writes a number as the app shows it: "(92) 99888-7777".
func formatPhone(p string) string {
	return fmt.Sprintf("(%s) %s-%s", p[2:4], p[4:9], p[9:])
}

// placeStoreOrder quotes and places an order on the store page of slug as a
// client with no account, and checks that neither answer holds an internal
// field or one of the extra words. An address makes it a delivery, none a
// pickup.
//
// Every call here comes from one address, and each store order spends the
// StoreOrderByIP budget (10 an hour, ratelimit.StoreOrderByIP) that every
// test shares. signUp clears the counts before each test's store, so a test
// that places two or three orders stays inside it; one that places ten
// without a sign-up first would not.
func placeStoreOrder(t *testing.T, slug string, lines []any, address map[string]any, extra ...string) placedOrder {
	t.Helper()
	extra = append(extra, sellerSupplier)
	handover := "pickup"
	if address != nil {
		handover = "delivery"
	}
	quote, raw := siteCall(t, "POST", slug, "/api/v1/store/quote", map[string]any{"lines": lines, "handover": handover}, "", "", nil)
	must(t, quote, 200, "quote")
	assertNoInternal(t, "the quote", raw, extra...)
	p := placedOrder{email: unique("maria") + "@teste.encomendo.local", phone: uniquePhone()}
	body := map[string]any{
		"lines": lines, "handover": handover,
		"contact":  map[string]any{"name": journeyClient, "phone": p.phone, "email": p.email, "note": journeyNote},
		"expected": map[string]any{"totalCents": cents(quote.Body, "total"), "readyBy": quote.str("readyBy")},
	}
	if address != nil {
		body["address"] = address
	}
	got, raw := siteCall(t, "POST", slug, "/api/v1/store/orders", body, "", "", map[string]string{"Idempotency-Key": unique("store-order")})
	must(t, got, 201, "place the store order")
	assertNoInternal(t, "the placed order", raw, extra...)
	p.number, p.token = got.str("number"), tokenOfURL(t, got.str("trackingUrl"))
	return p
}

// track reads the tracking page, checks that it holds no internal field, no
// order id and none of the extra words, and returns its order.
func track(t *testing.T, slug, token, when string, extra ...string) map[string]any {
	t.Helper()
	got, raw := siteCall(t, "GET", slug, "/api/v1/store/track/"+token, nil, "", "", nil)
	must(t, got, 200, "track "+when)
	assertNoInternal(t, "the tracking page "+when, raw, append(extra, sellerSupplier)...)
	order, _ := got.Body["order"].(map[string]any)
	if order["id"] != nil {
		t.Errorf("the tracking page %s names the order's id: %v", when, order["id"])
	}
	return order
}

// orderIDByNumber finds a store page order in the staff list.
func orderIDByNumber(t *testing.T, owner *session, number string) string {
	t.Helper()
	list := must(t, call(t, "GET", "/api/v1/admin/orders?origin=store", nil, owner.access), 200, "list store orders")
	for _, it := range list.Body["items"].([]any) {
		if o := it.(map[string]any); o["number"] == number {
			return o["id"].(string)
		}
	}
	t.Fatalf("order %s is not in the store orders: %v", number, list.Body)
	return ""
}

// joinAs invites a new member of role, accepts the invitation and returns
// the member's session in the owner's store.
func joinAs(t *testing.T, owner *session, role, name string) *session {
	t.Helper()
	email := unique("equipe") + "@teste.encomendo.local"
	must(t, call(t, "POST", "/api/v1/admin/invitations", map[string]any{"email": email, "role": role}, owner.access), 201, "invite "+role)
	member := &session{email: email, password: "segredo-forte-2"}
	member.take(must(t, call(t, "POST", "/auth/invitations/accept", map[string]any{
		"token": invitationLink(t, email), "name": name, "password": member.password, "refreshTransport": "body",
	}, ""), 200, "accept the invitation"))
	return member
}

// assertCleanNotice fails t when the staff email about a store page order
// holds anything the client typed, in any way the app writes it
// (docs/product/design-document.md, "E-mail to staff: new store page order").
func assertCleanNotice(t *testing.T, to string, mail mailMessage, p placedOrder) {
	t.Helper()
	for _, secret := range []string{journeyClient, p.phone, p.phone[2:], p.phone[4:], formatPhone(p.phone), p.email, journeyNote, journeyStreet, journeyCEP} {
		if strings.Contains(mail.Text, secret) {
			t.Errorf("the staff email to %s holds %q: %s", to, secret, mail.Text)
		}
	}
}

// statusKeys returns the keys and phases of the order's own workflow, in order.
func statusKeys(o map[string]any) (keys, phases []string) {
	wf, _ := o["workflow"].(map[string]any)
	for _, s := range wf["statuses"].([]any) {
		st := s.(map[string]any)
		keys = append(keys, st["key"].(string))
		phases = append(phases, st["phase"].(string))
	}
	return keys, phases
}

// keyOfPhase returns the key of the first status of the order's workflow in
// phase. Rules hang on phases, never on a key or a label (CLAUDE.md rule 9).
func keyOfPhase(t *testing.T, o map[string]any, phase string) string {
	t.Helper()
	keys, phases := statusKeys(o)
	for i, p := range phases {
		if p == phase {
			return keys[i]
		}
	}
	t.Fatalf("the workflow has no %s status: %v", phase, keys)
	return ""
}

// keyAfterPhase returns the key of the status that follows the first one in
// phase.
func keyAfterPhase(t *testing.T, o map[string]any, phase string) string {
	t.Helper()
	keys, phases := statusKeys(o)
	for i, p := range phases {
		if p == phase && i+1 < len(keys) {
			return keys[i+1]
		}
	}
	t.Fatalf("the workflow has no status after %s: %v", phase, keys)
	return ""
}

// phaseOf returns the phase of the order's status.
func phaseOf(o map[string]any) string {
	st, _ := o["status"].(map[string]any)
	phase, _ := st["phase"].(string)
	return phase
}

// journeyCosts are the costs the journey's catalog sets, as Money encodes
// them: no client answer may carry one.
var journeyCosts = []string{`"cents":9000,`, `"cents":11000,`, `"cents":7000,`, `"cents":40000,`, `"cents":8000,`}

// journeyStore is the store of the journey: a bought item, a kit with a
// swap, an item from the shelf and an item made in-house, all published.
// The fields after kit are the journey's state as the steps move it.
type journeyStore struct {
	*ordersStore
	slug, stock, swapFrom, swapTo, kit string
	supplier                           string
	placed                             placedOrder
	orderID                            string
	clientToken                        string
}

// catalogItem makes a published item bought from the store's supplier.
func (s *journeyStore) catalogItem(t *testing.T, name string, price, cost int) string {
	t.Helper()
	return must(t, call(t, "POST", "/api/v1/admin/catalog/items", map[string]any{
		"name": name, "description": "", "categoryId": nil, "sourcingMode": "to_order", "priceCents": price,
		"productionDays": nil, "mainSupplier": map[string]any{"supplierId": s.supplier, "leadDays": 10, "costCents": cost},
		"backupSupplier": nil, "attributeValueIds": []any{}, "options": []any{}, "published": true,
	}, s.owner.access), 201, "create item "+name).str("id")
}

// newJourneyStore signs up an owner, opens a store, chooses a workflow, adds
// an item of each sourcing mode and a kit with a swap, sets the production
// stages and publishes the store page.
func newJourneyStore(t *testing.T) *journeyStore {
	t.Helper()
	s := &journeyStore{ordersStore: newOrdersStore(t)}
	s.supplier = firstSupplierID(t, s.ordersStore)
	s.setSettings(t, map[string]any{"stockEnabled": true})
	s.stock = s.stockItem(t, "Capa de moto", 7)
	s.enter(t, s.stock, 5)
	s.addKit(t)
	must(t, call(t, "PUT", "/api/v1/admin/production/stages", map[string]any{
		"stages": []any{map[string]any{"name": "Corte"}, map[string]any{"name": "Pintura"}}, "version": 0,
	}, s.owner.access), 200, "save the stages")

	page := must(t, call(t, "GET", "/api/v1/admin/portal", nil, s.owner.access), 200, "read the builder")
	pub := must(t, call(t, "POST", "/api/v1/admin/portal/publish", map[string]any{"version": page.Body["version"]}, s.owner.access), 200, "publish")
	address, err := url.Parse(pub.str("address"))
	if err != nil || pub.Body["published"] != true {
		t.Fatalf("publish = %v (%v)", pub.Body, err)
	}
	s.slug = strings.TrimSuffix(address.Hostname(), ".localhost")
	return s
}

// addKit makes the kit of the journey: a seat that may be swapped for a gel
// one, and a pedal.
func (s *journeyStore) addKit(t *testing.T) {
	t.Helper()
	s.swapFrom = s.catalogItem(t, "Selim padrão", 30000, 9000)
	s.swapTo = s.catalogItem(t, "Selim gel", 36000, 11000)
	pedal := s.catalogItem(t, "Pedal", 20000, 7000)
	s.kit = must(t, call(t, "POST", "/api/v1/admin/catalog/kits", map[string]any{
		"name": "Kit Trilha", "description": "", "priceCents": 45000, "swapDiscount": "keep", "assemblyDays": nil, "safetyMarginDays": nil,
		"items": []any{
			map[string]any{"itemId": s.swapFrom, "quantity": 1, "swappable": true, "alternativeItemIds": []any{s.swapTo}},
			map[string]any{"itemId": pedal, "quantity": 1, "swappable": false, "alternativeItemIds": []any{}},
		},
		"attributeValueIds": []any{}, "published": true,
	}, s.owner.access), 201, "create the kit").str("id")
}

// lines is the cart of the journey: one of each sourcing mode and the kit
// with its swap.
func (s *journeyStore) lines() []any {
	return []any{
		map[string]any{"itemId": s.item, "quantity": 1},
		map[string]any{"itemId": s.stock, "quantity": 1},
		map[string]any{"itemId": s.made, "quantity": 1},
		map[string]any{"kitId": s.kit, "swaps": []any{map[string]any{"itemId": s.swapFrom, "withItemId": s.swapTo}}},
	}
}

// hidden is what only staff know: the supplier's id, the store's other
// customer, what staff and the supplier wrote, and every cost. A client
// answer holds none of it.
func (s *journeyStore) hidden(more ...string) []string {
	return append(append([]string{s.supplier, "João Pereira", "Veio rasgado"}, journeyCosts...), more...)
}

// Milestone 8's journey against the real stack, with the worker and
// Mailpit: from sign-up to the hand-over of a store page order, by delivery
// and by pickup (docs/plans/m8-code-design.md, 8.1).
func TestJourney_SignUpToHandover(t *testing.T) {
	t.Parallel()

	for _, handover := range []string{"delivery", "pickup"} {
		t.Run(handover, func(t *testing.T) {
			t.Parallel()
			journey(t, handover)
		})
	}
}

func journey(t *testing.T, handover string) {
	s := newJourneyStore(t)
	s.browse(t)
	s.placeAndNotice(t, handover)
	s.paySinal(t, handover)
	s.claim(t)
	s.buyAndReceive(t)
	s.produce(t)
	s.handOver(t, handover)
}

// browse reads the open page and its catalog.
func (s *journeyStore) browse(t *testing.T) {
	t.Helper()
	page, raw := siteCall(t, "GET", s.slug, "/api/v1/store/page", nil, "", "", nil)
	must(t, page, 200, "page")
	assertNoInternal(t, "the store page", raw, s.hidden()...)
	if page.Body["published"] != true {
		t.Fatalf("page = %v", page.Body)
	}
	catalog, raw := siteCall(t, "GET", s.slug, "/api/v1/store/catalog", nil, "", "", nil)
	must(t, catalog, 200, "catalog")
	assertNoInternal(t, "the catalog", raw, s.hidden()...)
}

// placeAndNotice places the order as a client with no account, and checks
// the owner's email about it.
func (s *journeyStore) placeAndNotice(t *testing.T, handover string) {
	t.Helper()
	var address map[string]any
	if handover == "delivery" {
		address = map[string]any{"cep": journeyCEP, "street": journeyStreet, "number": "10", "city": "Manaus", "state": "AM"}
	}
	s.placed = placeStoreOrder(t, s.slug, s.lines(), address, s.hidden()...)
	if s.placed.number != "P-0001" {
		t.Fatalf("the first store order is %s, want P-0001", s.placed.number)
	}
	s.orderID = orderIDByNumber(t, s.owner, s.placed.number)
	if o := track(t, s.slug, s.placed.token, "before the sinal", s.hidden(s.orderID)...); o["awaitingDeposit"] != true {
		t.Errorf("tracking before the sinal = %v", o)
	}
	notice := waitForMail(t, s.owner.email, "Novo pedido na página da loja: "+s.placed.number)
	assertCleanNotice(t, s.owner.email, notice, s.placed)
}

// paySinal records the sinal and checks that the system moved the order to
// the status after the waiting one, with a history entry of no one (ADR 0034).
func (s *journeyStore) paySinal(t *testing.T, handover string) {
	t.Helper()
	o := s.order(t, s.orderID)
	if phaseOf(o) != "awaiting_deposit" || o["handover"] != handover {
		t.Fatalf("the order before the sinal = phase %s, handover %v", phaseOf(o), o["handover"])
	}
	want := keyAfterPhase(t, o, "awaiting_deposit")
	o = s.payDeposit(t, o)
	if st, _ := o["status"].(map[string]any); st["key"] != want {
		t.Fatalf("after the sinal the status is %v, want %s", o["status"], want)
	}
	history := must(t, call(t, "GET", "/api/v1/admin/orders/"+s.orderID+"/history", nil, s.owner.access), 200, "history")
	var moved bool
	for _, e := range history.Body["items"].([]any) {
		entry := e.(map[string]any)
		to, _ := entry["to"].(map[string]any)
		moved = moved || entry["kind"] == "status" && entry["by"] == nil && to["key"] == want
	}
	if !moved {
		t.Errorf("history %v has no userless move to %s", history.Body["items"], want)
	}
	if got := track(t, s.slug, s.placed.token, "after the sinal", s.hidden(s.orderID)...); got["awaitingDeposit"] != false {
		t.Errorf("tracking after the sinal = %v", got)
	}
}

// claim signs the client in and adds the order to the account, then reads
// Minhas encomendas.
func (s *journeyStore) claim(t *testing.T) {
	t.Helper()
	s.clientToken = clientSession(t, "jornada")
	path := "/api/v1/store/track/" + s.placed.token + "/claim"
	got, raw := siteCall(t, "POST", s.slug, path, map[string]any{}, s.clientToken, "http://"+s.slug+".localhost", nil)
	if must(t, got, 200, "claim").str("result") != "claimed" {
		t.Fatalf("claim = %v", got.Body)
	}
	assertNoInternal(t, "the claim answer", raw, s.hidden(s.orderID)...)
	s.clientArea(t, "after the claim")
}

// clientArea reads the order in Minhas encomendas, as the list and alone.
func (s *journeyStore) clientArea(t *testing.T, when string) {
	t.Helper()
	list := clientRead(t, "/api/v1/me/orders", s.clientToken, "Minhas encomendas "+when, s.hidden()...)
	if items, _ := list.Body["items"].([]any); len(items) != 1 {
		t.Errorf("Minhas encomendas %s = %v, want the one order", when, list.Body)
	}
	clientRead(t, "/api/v1/me/orders/"+s.orderID, s.clientToken, "the order in Minhas encomendas "+when, s.hidden()...)
}

// watch reads what the client sees: the tracking page and Minhas encomendas.
func (s *journeyStore) watch(t *testing.T, when string) {
	t.Helper()
	track(t, s.slug, s.placed.token, when, s.hidden(s.orderID)...)
	s.clientArea(t, when)
}

// clientRead reads a client area answer and checks it for internal fields.
func clientRead(t *testing.T, path, token, what string, extra ...string) answer {
	t.Helper()
	got, _ := clientCall(t, "GET", path, nil, token)
	must(t, got, 200, what)
	assertNoInternal(t, what, rawOf(t, got), append(extra, sellerSupplier)...)
	return got
}

// buyAndReceive sends the bought items to the supplier, lets the order run
// late, and receives them with one defect and its replacement.
func (s *journeyStore) buyAndReceive(t *testing.T) {
	t.Helper()
	group := toBuyOf(t, s.ordersStore, s.supplier)
	rows := group["items"].([]any)
	if len(rows) != 3 {
		t.Fatalf("A comprar = %v, want the bought item and the kit's two", rows)
	}
	var ids []any
	for _, r := range rows {
		ids = append(ids, r.(map[string]any)["orderItemId"])
	}
	sent := s.send(t, ids)
	if sent["number"] != "C-0001" {
		t.Errorf("the first send = %v, want C-0001", sent)
	}
	s.makeAtRisk(t, sent)
	s.watch(t, "while at risk")

	// The swapped-in item arrives defective, the others are fine.
	got := s.receive(t, "Selim gel")
	if back, _ := got.Body["backToBuy"].([]any); len(back) != 1 {
		t.Fatalf("receipt = %v, want one item back to buy", got.Body)
	}
	s.watch(t, "after a defect")

	row := toBuyOf(t, s.ordersStore, s.supplier)["items"].([]any)
	if len(row) != 1 || row[0].(map[string]any)["replacement"] != true {
		t.Fatalf("A comprar after the defect = %v, want the one replacement", row)
	}
	s.send(t, []any{row[0].(map[string]any)["orderItemId"]})
	s.receive(t, "")
	s.watch(t, "after the receipts")
}

// send makes one pedido de compra of the items and returns it.
func (s *journeyStore) send(t *testing.T, itemIDs []any) map[string]any {
	t.Helper()
	pick := map[string]any{"supplierId": s.supplier, "orderItemIds": itemIDs}
	sent := must(t, callWith(t, "POST", "/api/v1/admin/purchasing/supplier-orders", pick, s.owner.access,
		map[string]string{"Idempotency-Key": unique("send")}), 201, "send")
	return sent.Body["supplierOrder"].(map[string]any)
}

// receive saves one receipt over every open line of Receber itens: "Com
// defeito" for the item named defective (none when empty), "Tudo certo"
// for the rest.
func (s *journeyStore) receive(t *testing.T, defective string) answer {
	t.Helper()
	groups := must(t, call(t, "GET", "/api/v1/admin/purchasing/to-receive", nil, s.owner.access), 200, "Receber itens").Body["groups"].([]any)
	var entries []any
	for _, g := range groups {
		for _, l := range g.(map[string]any)["lines"].([]any) {
			line := l.(map[string]any)
			entry := map[string]any{"lineId": line["lineId"], "check": "ok"}
			if defective != "" && line["name"] == defective {
				entry["check"], entry["note"] = "defective", "Veio rasgado"
			}
			entries = append(entries, entry)
		}
	}
	if len(entries) == 0 {
		t.Fatal("Receber itens has no open line")
	}
	return must(t, callWith(t, "POST", "/api/v1/admin/purchasing/receipts", map[string]any{"entries": entries}, s.owner.access,
		map[string]string{"Idempotency-Key": unique("receipt")}), 201, "receive")
}

// makeAtRisk has the supplier promise a date far past the arrival limit,
// asserts staff see "Pode atrasar" on an item, and that the client sees no
// alert and no new promise.
func (s *journeyStore) makeAtRisk(t *testing.T, supplierOrder map[string]any) {
	t.Helper()
	promise := track(t, s.slug, s.placed.token, "before the late date", s.hidden(s.orderID)...)["deliveryDate"]
	date := time.Now().AddDate(0, 0, 90).Format("2006-01-02")
	must(t, call(t, "PUT", "/api/v1/admin/purchasing/supplier-orders/"+supplierOrder["id"].(string)+"/promised-date",
		map[string]any{"version": supplierOrder["version"], "date": date}, s.owner.access), 200, "promised date")
	var alerted bool
	for _, it := range s.order(t, s.orderID)["items"].([]any) {
		for _, a := range it.(map[string]any)["alerts"].([]any) {
			alerted = alerted || a == "at_risk" || a == "late"
		}
	}
	if !alerted {
		t.Fatalf("no item is at risk with a promised date of %s: %v", date, s.order(t, s.orderID)["items"])
	}
	if got := track(t, s.slug, s.placed.token, "at risk", s.hidden(s.orderID)...)["deliveryDate"]; got != promise {
		t.Errorf("the client's date moved from %v to %v: the supplier's date never moves the promise", promise, got)
	}
}

// produce takes the order's in-house item through the stages of the board.
func (s *journeyStore) produce(t *testing.T) {
	t.Helper()
	const base = "/api/v1/admin/production"
	var itemID string
	for _, it := range s.order(t, s.orderID)["items"].([]any) {
		if item := it.(map[string]any); item["name"] == "Banco de couro sob medida" {
			itemID = item["id"].(string)
		}
	}
	if itemID == "" {
		t.Fatal("the order has no in-house item")
	}
	step := func(action string, body map[string]any) map[string]any {
		return must(t, call(t, "POST", base+"/jobs/"+itemID+"/"+action, body, s.owner.access), 200, action).Body
	}
	job := step("start", map[string]any{"version": 0})
	job = step("next-stage", map[string]any{"version": job["version"]})
	if job = step("finish", map[string]any{"check": "ok", "version": job["version"]}); job["state"] != "done" {
		t.Fatalf("job = %v, want done", job)
	}
	s.watch(t, "after production")
}

// handOver moves the order through Montagem and Pronto by phase, takes the
// balance, and hands it over as the client chose.
func (s *journeyStore) handOver(t *testing.T, handover string) {
	t.Helper()
	o := s.order(t, s.orderID)
	for _, item := range o["items"].([]any) {
		if st := item.(map[string]any)["status"]; st == "to_buy" || st == "sent_to_supplier" {
			t.Fatalf("an item is still %v after every receipt: %v", st, item)
		}
	}
	o = s.advance(t, o, keyOfPhase(t, o, "assembling"))
	s.watch(t, "while assembling")
	if o = s.advance(t, o, keyOfPhase(t, o, "ready")); phaseOf(o) != "ready" {
		t.Fatalf("phase = %s, want ready", phaseOf(o))
	}
	s.watch(t, "when ready")
	balance := map[string]any{"kind": "balance", "amountCents": cents(o, "balanceDue"), "method": "dinheiro", "version": version(o)}
	o = must(t, callWith(t, "POST", "/api/v1/admin/orders/"+s.orderID+"/payments", balance, s.owner.access,
		map[string]string{"Idempotency-Key": unique("balance")}), 201, "record the balance").Body
	o = must(t, call(t, "POST", "/api/v1/admin/orders/"+s.orderID+"/advance", map[string]any{
		"to": keyOfPhase(t, o, "handed_over"), "handover": handover, "version": version(o),
	}, s.owner.access), 200, "hand over").Body
	if phaseOf(o) != "handed_over" || o["handover"] != handover {
		t.Errorf("final order = phase %s, handover %v; want handed_over by %s", phaseOf(o), o["handover"], handover)
	}
	s.watch(t, "after the hand-over")
}

// Every store page order tells the members who turned "Avisos por e-mail"
// on, and only them: the Dono has it from the start, an Admin who switches
// it on gets it, a Funcionário who left it off does not (ADR 0034).
func TestStoreOrder_EmailsOptedInStaff(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	s.publish(t)
	admin := joinAs(t, s.owner, "admin", "Bia Admin")
	staff := joinAs(t, s.owner, "staff", "Caio Reis")
	assertSwitches(t, s.owner, admin, staff)

	placed := placeStoreOrder(t, s.slug, []any{map[string]any{"itemId": s.item, "quantity": 1}}, nil)
	subject := "Novo pedido na página da loja: " + placed.number
	for _, who := range []*session{s.owner, admin} {
		assertCleanNotice(t, who.email, waitForMail(t, who.email, subject), placed)
	}
	// The relay has handed over everything, so the Funcionário's email is
	// not merely late.
	waitOutboxRelayed(t, s.owner.store)
	for _, m := range mailsTo(t, staff.email) {
		if m.Subject == subject {
			t.Errorf("a Funcionário with the switch off got the notice: %s", m.Text)
		}
	}
}

// assertSwitches checks each member's own "Avisos por e-mail" (on for the
// Dono, off for the rest), then turns the Admin's on.
func assertSwitches(t *testing.T, owner, admin, staff *session) {
	t.Helper()
	mine := func(who *session) map[string]any {
		return must(t, call(t, "GET", "/api/v1/admin/membership", nil, who.access), 200, "Minha conta").Body
	}
	for who, want := range map[*session]bool{owner: true, admin: false, staff: false} {
		if m := mine(who); m["notifyStoreOrders"] != want {
			t.Fatalf("the membership of %s = %v, want the switch %v", who.email, m, want)
		}
	}
	saved := must(t, call(t, "PUT", "/api/v1/admin/membership/notifications", map[string]any{
		"storeOrders": true, "version": mine(admin)["version"],
	}, admin.access), 200, "turn Avisos por e-mail on")
	if saved.Body["notifyStoreOrders"] != true {
		t.Fatalf("saved membership = %v", saved.Body)
	}
}

// signInClient signs a client in with an emailed code that is not one of
// skip, and returns the session's access token, its refresh cookie and the
// code used.
func signInClient(t *testing.T, email string, skip ...string) (string, []*http.Cookie, string) {
	t.Helper()
	if a, _ := clientCall(t, "POST", "/auth/client/email-code", map[string]any{"email": email}, ""); a.Status != 202 {
		t.Fatalf("Receber código = %d %v", a.Status, a.Body)
	}
	code := waitForLoginCode(t, email, skip...)
	signed, cookies := clientCall(t, "POST", "/auth/client/email-code/verify", map[string]any{"email": email, "code": code}, "")
	return must(t, signed, 200, "Entrar").str("accessToken"), cookies, code
}

// Excluir minha conta: the account and its sessions are gone, on every
// device; the order, its tracking link and the store's records stay, and
// the team's history says the client left (ADR 0034).
func TestClientAccount_Delete(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	s.publish(t)
	line := []any{map[string]any{"itemId": s.item, "quantity": 1}}
	mine, other := placeStoreOrder(t, s.slug, line, nil), placeStoreOrder(t, s.slug, line, nil)
	id := orderIDByNumber(t, s.owner, mine.number)

	// Two devices of one account; the first claims the order.
	email := unique("exclui") + "@teste.encomendo.local"
	access1, cookies1, code := signInClient(t, email)
	access2, cookies2, _ := signInClient(t, email, code)
	claim, _ := siteCall(t, "POST", s.slug, "/api/v1/store/track/"+mine.token+"/claim", map[string]any{}, access1, "http://"+s.slug+".localhost", nil)
	if must(t, claim, 200, "claim").str("result") != "claimed" || s.order(t, id)["clientLinked"] != true {
		t.Fatalf("claim = %v", claim.Body)
	}

	// DELETE with no body and no Content-Type, as the web client sends it.
	deleted, cleared := clientCall(t, "DELETE", "/api/v1/me", nil, access1, cookies1...)
	if deleted.Status != 204 || len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatalf("Excluir minha conta = %d, cookies %v; want 204 and the cookie cleared", deleted.Status, cleared)
	}
	assertSessionsEnded(t, []string{access1, access2}, append(cookies1, cookies2...))

	// The old token cannot claim another order; the tracking link still works.
	if a, _ := siteCall(t, "POST", s.slug, "/api/v1/store/track/"+other.token+"/claim", map[string]any{}, access1, "http://"+s.slug+".localhost", nil); a.Status != 401 {
		t.Errorf("a claim with the deleted account's token = %d %v, want 401", a.Status, a.Body)
	}
	if o := track(t, s.slug, mine.token, "after the account was deleted", email, id); o["number"] != mine.number || o["linked"] != false {
		t.Errorf("tracking after the deletion = %v, want the order, no longer linked", o)
	}
	assertDeletionRecorded(t, s, id)
}

// assertSessionsEnded checks that every access token and refresh cookie of
// the deleted account is refused.
func assertSessionsEnded(t *testing.T, tokens []string, cookies []*http.Cookie) {
	t.Helper()
	for _, token := range tokens {
		for _, path := range []string{"/api/v1/me", "/api/v1/me/orders"} {
			if a, _ := clientCall(t, "GET", path, nil, token); a.Status != 401 {
				t.Errorf("GET %s after the deletion = %d %v, want 401", path, a.Status, a.Body)
			}
		}
	}
	for _, c := range cookies {
		if a, _ := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", c); a.Status != 401 {
			t.Errorf("refresh with a cookie of the deleted account = %d, want 401", a.Status)
		}
	}
}

// assertDeletionRecorded checks the staff order screen: unlinked, with a
// history entry of no one ("O cliente excluiu a conta").
func assertDeletionRecorded(t *testing.T, s *storeSeller, id string) {
	t.Helper()
	if s.order(t, id)["clientLinked"] != false {
		t.Error("the order is still linked to the deleted account")
	}
	history := must(t, call(t, "GET", "/api/v1/admin/orders/"+id+"/history", nil, s.owner.access), 200, "history")
	for _, e := range history.Body["items"].([]any) {
		if entry := e.(map[string]any); entry["kind"] == "client_deleted" {
			if entry["by"] != nil {
				t.Errorf("the deletion entry names someone: %v", entry)
			}
			return
		}
	}
	t.Errorf("history %v has no client_deleted entry (\"O cliente excluiu a conta\")", history.Body["items"])
}
