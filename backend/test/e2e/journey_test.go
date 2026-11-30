//go:build e2e

package e2e_test

import (
	"net/url"
	"strings"
	"testing"
)

// The contact of a store page order: the staff email must carry none of it.
const (
	journeyClient = "Maria Jornada"
	journeyPhone  = "5592988887777"
	journeyNote   = "Deixar com o porteiro"
)

// placedOrder is a store page order as its client got it.
type placedOrder struct {
	number string
	token  string
}

// placeStoreOrder quotes and places an order on the store page of slug as a
// client with no account, and checks that neither answer holds an internal
// field. An address makes it a delivery, none a pickup.
func placeStoreOrder(t *testing.T, slug string, lines []any, address map[string]any) placedOrder {
	t.Helper()
	handover := "pickup"
	if address != nil {
		handover = "delivery"
	}
	quote, raw := siteCall(t, "POST", slug, "/api/v1/store/quote", map[string]any{"lines": lines, "handover": handover}, "", "", nil)
	must(t, quote, 200, "quote")
	assertNoInternal(t, "the quote", raw, sellerSupplier, journeySupplier)
	body := map[string]any{
		"lines": lines, "handover": handover,
		"contact":  map[string]any{"name": journeyClient, "phone": journeyPhone, "note": journeyNote},
		"expected": map[string]any{"totalCents": cents(quote.Body, "total"), "readyBy": quote.str("readyBy")},
	}
	if address != nil {
		body["address"] = address
	}
	got, raw := siteCall(t, "POST", slug, "/api/v1/store/orders", body, "", "", map[string]string{"Idempotency-Key": unique("store-order")})
	must(t, got, 201, "place the store order")
	assertNoInternal(t, "the placed order", raw, sellerSupplier, journeySupplier)
	return placedOrder{number: got.str("number"), token: tokenOfURL(t, got.str("trackingUrl"))}
}

// track reads the tracking page and checks that it holds no internal field.
func track(t *testing.T, slug, token, when string) map[string]any {
	t.Helper()
	got, raw := siteCall(t, "GET", slug, "/api/v1/store/track/"+token, nil, "", "", nil)
	must(t, got, 200, "track "+when)
	assertNoInternal(t, "the tracking page "+when, raw, sellerSupplier, journeySupplier)
	order, _ := got.Body["order"].(map[string]any)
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

// journeySupplier is the supplier the journey buys from, never shown to the
// client.
const journeySupplier = "Couros Paulista"

// journeyStore is the store of the journey: a bought item, a kit with a
// swap, an item from the shelf and an item made in-house, all published.
type journeyStore struct {
	*ordersStore
	slug     string
	stock    string
	swapFrom string
	swapTo   string
	kit      string
}

// catalogItem makes a published item bought from the store's supplier.
func (s *ordersStore) catalogItem(t *testing.T, name string, price, cost int) string {
	t.Helper()
	return must(t, call(t, "POST", "/api/v1/admin/catalog/items", map[string]any{
		"name": name, "description": "", "categoryId": nil, "sourcingMode": "to_order", "priceCents": price,
		"productionDays": nil, "mainSupplier": map[string]any{"supplierId": firstSupplierID(t, s), "leadDays": 10, "costCents": cost},
		"backupSupplier": nil, "attributeValueIds": []any{}, "options": []any{}, "published": true,
	}, s.owner.access), 201, "create item "+name).str("id")
}

// newJourneyStore signs up an owner, opens a store, chooses a workflow, adds
// an item of each sourcing mode and a kit with a swap, sets the production
// stages and publishes the store page.
func newJourneyStore(t *testing.T) *journeyStore {
	t.Helper()
	s := &journeyStore{ordersStore: newOrdersStore(t)}
	s.setSettings(t, map[string]any{"stockEnabled": true})
	s.stock = s.stockItem(t, "Capa de moto", 7)
	s.enter(t, s.stock, 5)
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
	token := s.owner.access

	// The page is open, and holds all four kinds of line.
	page := must(t, site(t, "GET", s.slug, "/api/v1/store/page", nil, ""), 200, "page")
	if page.Body["published"] != true {
		t.Fatalf("page = %v", page.Body)
	}
	catalog, raw := siteCall(t, "GET", s.slug, "/api/v1/store/catalog", nil, "", "", nil)
	must(t, catalog, 200, "catalog")
	assertNoInternal(t, "the catalog", raw, journeySupplier)

	// A client with no account places the order.
	var address map[string]any
	if handover == "delivery" {
		address = map[string]any{"cep": "69057000", "street": "Rua das Flores", "number": "10", "city": "Manaus", "state": "AM"}
	}
	placed := placeStoreOrder(t, s.slug, s.lines(), address)
	if placed.number != "P-0001" {
		t.Fatalf("the first store order is %s, want P-0001", placed.number)
	}
	if o := track(t, s.slug, placed.token, "before the sinal"); o["awaitingDeposit"] != true {
		t.Errorf("tracking before the sinal = %v", o)
	}

	// The owner's mailbox gets the notice, with nothing of the client in it.
	notice := waitForMail(t, s.owner.email, "Novo pedido na página da loja: "+placed.number)
	for _, secret := range []string{journeyClient, journeyPhone, journeyPhone[2:], journeyNote, "Rua das Flores", "69057000"} {
		if strings.Contains(notice.Text, secret) {
			t.Errorf("the staff email holds %q: %s", secret, notice.Text)
		}
	}

	// The sinal moves the order past the waiting status, by the system.
	id := orderIDByNumber(t, s.owner, placed.number)
	o := s.order(t, id)
	if phaseOf(o) != "awaiting_deposit" || o["handover"] != handover {
		t.Fatalf("the order before the sinal = phase %s, handover %v", phaseOf(o), o["handover"])
	}
	want := keyAfterPhase(t, o, "awaiting_deposit")
	o = s.payDeposit(t, o)
	if st, _ := o["status"].(map[string]any); st["key"] != want {
		t.Fatalf("after the sinal the status is %v, want %s", o["status"], want)
	}
	assertSystemMove(t, s, id, want)
	if got := track(t, s.slug, placed.token, "after the sinal"); got["awaitingDeposit"] != false {
		t.Errorf("tracking after the sinal = %v", got)
	}

	// Compras: the three bought items go to the supplier in one pedido de compra.
	supplier := firstSupplierID(t, s.ordersStore)
	group := toBuyOf(t, s.ordersStore, supplier)
	rows := group["items"].([]any)
	if len(rows) != 3 {
		t.Fatalf("A comprar = %v, want the bought item and the kit's two", rows)
	}
	var ids []any
	for _, r := range rows {
		ids = append(ids, r.(map[string]any)["orderItemId"])
	}
	pick := map[string]any{"supplierId": supplier, "orderItemIds": ids}
	sent := must(t, callWith(t, "POST", "/api/v1/admin/purchasing/supplier-orders", pick, token, map[string]string{"Idempotency-Key": unique("send")}), 201, "send")
	if sent.Body["supplierOrder"].(map[string]any)["number"] != "C-0001" {
		t.Errorf("the first send = %v, want C-0001", sent.Body["supplierOrder"])
	}

	// Receber itens: the swapped-in item arrives defective, the others are fine.
	receipt := map[string]any{"entries": receiveEntries(t, s.ordersStore, "Selim gel")}
	got := must(t, callWith(t, "POST", "/api/v1/admin/purchasing/receipts", receipt, token, map[string]string{"Idempotency-Key": unique("receipt")}), 201, "receive")
	if back, _ := got.Body["backToBuy"].([]any); len(back) != 1 {
		t.Fatalf("receipt = %v, want one item back to buy", got.Body)
	}
	track(t, s.slug, placed.token, "after a defect")

	// The replacement is bought again and arrives.
	row := toBuyOf(t, s.ordersStore, supplier)["items"].([]any)
	if len(row) != 1 || row[0].(map[string]any)["replacement"] != true {
		t.Fatalf("A comprar after the defect = %v, want the one replacement", row)
	}
	again := map[string]any{"supplierId": supplier, "orderItemIds": []any{row[0].(map[string]any)["orderItemId"]}}
	must(t, callWith(t, "POST", "/api/v1/admin/purchasing/supplier-orders", again, token, map[string]string{"Idempotency-Key": unique("send")}), 201, "send again")
	receipt = map[string]any{"entries": receiveEntries(t, s.ordersStore, "")}
	must(t, callWith(t, "POST", "/api/v1/admin/purchasing/receipts", receipt, token, map[string]string{"Idempotency-Key": unique("receipt")}), 201, "receive the replacement")
	track(t, s.slug, placed.token, "after the receipts")

	// Produção: the in-house item goes through both stages.
	produce(t, s, id)
	o = s.order(t, id)
	for _, it := range o["items"].([]any) {
		if st := it.(map[string]any)["status"]; st == "to_buy" || st == "sent_to_supplier" {
			t.Fatalf("an item is still %v after every receipt: %v", st, it)
		}
	}
	track(t, s.slug, placed.token, "after production")

	// Montagem and Pronto, by phase.
	o = s.advance(t, o, keyOfPhase(t, o, "assembling"))
	track(t, s.slug, placed.token, "while assembling")
	o = s.advance(t, o, keyOfPhase(t, o, "ready"))
	if phaseOf(o) != "ready" {
		t.Fatalf("phase = %s, want ready", phaseOf(o))
	}
	track(t, s.slug, placed.token, "when ready")

	// The balance, then the hand-over the client chose.
	balance := map[string]any{"kind": "balance", "amountCents": cents(o, "balanceDue"), "method": "dinheiro", "version": version(o)}
	o = must(t, callWith(t, "POST", "/api/v1/admin/orders/"+id+"/payments", balance, token, map[string]string{"Idempotency-Key": unique("balance")}), 201, "record the balance").Body
	o = must(t, call(t, "POST", "/api/v1/admin/orders/"+id+"/advance", map[string]any{
		"to": keyOfPhase(t, o, "handed_over"), "handover": handover, "version": version(o),
	}, token), 200, "hand over").Body
	if phaseOf(o) != "handed_over" || o["handover"] != handover {
		t.Errorf("final order = phase %s, handover %v; want handed_over by %s", phaseOf(o), o["handover"], handover)
	}
	track(t, s.slug, placed.token, "after the hand-over")
}

// assertSystemMove checks that the order's history holds the system's move
// to the status key: an entry with no one signed in (ADR 0034).
func assertSystemMove(t *testing.T, s *journeyStore, id, key string) {
	t.Helper()
	history := must(t, call(t, "GET", "/api/v1/admin/orders/"+id+"/history", nil, s.owner.access), 200, "history")
	for _, e := range history.Body["items"].([]any) {
		entry := e.(map[string]any)
		to, _ := entry["to"].(map[string]any)
		if entry["kind"] == "status" && entry["by"] == nil && to["key"] == key {
			return
		}
	}
	t.Errorf("history %v has no userless move to %s", history.Body["items"], key)
}

// receiveEntries answers every open line of Receber itens: "Com defeito"
// for the item named defective (none when empty), "Tudo certo" for the rest.
func receiveEntries(t *testing.T, s *ordersStore, defective string) []any {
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
	return entries
}

// produce takes the order's in-house item through the stages of the board.
func produce(t *testing.T, s *journeyStore, orderID string) {
	t.Helper()
	const base = "/api/v1/admin/production"
	token := s.owner.access
	var itemID string
	for _, it := range s.order(t, orderID)["items"].([]any) {
		if item := it.(map[string]any); item["name"] == "Banco de couro sob medida" {
			itemID = item["id"].(string)
		}
	}
	if itemID == "" {
		t.Fatal("the order has no in-house item")
	}
	job := must(t, call(t, "POST", base+"/jobs/"+itemID+"/start", map[string]any{"version": 0}, token), 200, "start the job").Body
	job = must(t, call(t, "POST", base+"/jobs/"+itemID+"/next-stage", map[string]any{"version": job["version"]}, token), 200, "next stage").Body
	job = must(t, call(t, "POST", base+"/jobs/"+itemID+"/finish", map[string]any{"check": "ok", "version": job["version"]}, token), 200, "finish").Body
	if job["state"] != "done" {
		t.Fatalf("job = %v, want done", job)
	}
}

// Every store page order tells the members who turned "Avisos por e-mail"
// on, and only them: the Dono has it from the start, an Admin who switches
// it on gets it, a Funcionário who left it off does not (ADR 0034).
func TestStoreOrder_EmailsOptedInStaff(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	s.publish(t)
	storeID := s.owner.store
	if storeID == "" {
		t.Fatal("the owner's store is unknown")
	}
	admin := joinAs(t, s.owner, "admin", "Bia Admin")
	staff := joinAs(t, s.owner, "staff", "Caio Reis")

	notices := func(who *session) map[string]any {
		return must(t, call(t, "GET", "/api/v1/admin/membership", nil, who.access), 200, "Minha conta").Body
	}
	if m := notices(admin); m["notifyStoreOrders"] != false || m["role"] != "admin" {
		t.Fatalf("a new Admin's membership = %v, want the switch off", m)
	}
	if m := notices(staff); m["notifyStoreOrders"] != false {
		t.Fatalf("a new Funcionário's membership = %v, want the switch off", m)
	}
	if m := notices(s.owner); m["notifyStoreOrders"] != true {
		t.Fatalf("the Dono's membership = %v, want the switch on", m)
	}
	saved := must(t, call(t, "PUT", "/api/v1/admin/membership/notifications", map[string]any{
		"storeOrders": true, "version": notices(admin)["version"],
	}, admin.access), 200, "turn Avisos por e-mail on")
	if saved.Body["notifyStoreOrders"] != true {
		t.Fatalf("saved membership = %v", saved.Body)
	}

	placed := placeStoreOrder(t, s.slug, []any{map[string]any{"itemId": s.item, "quantity": 1}}, nil)
	subject := "Novo pedido na página da loja: " + placed.number
	for _, who := range []*session{s.owner, admin} {
		mail := waitForMail(t, who.email, subject)
		for _, secret := range []string{journeyClient, journeyPhone, journeyNote} {
			if strings.Contains(mail.Text, secret) {
				t.Errorf("the email to %s holds %q: %s", who.email, secret, mail.Text)
			}
		}
	}
	// The relay has handed over everything, so the Funcionário's email is
	// not merely late.
	waitOutboxRelayed(t, storeID)
	for _, m := range mailsTo(t, staff.email) {
		if m.Subject == subject {
			t.Errorf("a Funcionário with the switch off got the notice: %s", m.Text)
		}
	}
}

// Excluir minha conta: the account and its sessions are gone; the order, its
// tracking link and the store's records stay, and the team's history says
// the client left (ADR 0034).
func TestClientAccount_Delete(t *testing.T) {
	t.Parallel()

	s := newStoreSeller(t)
	s.publish(t)
	placed := placeStoreOrder(t, s.slug, []any{map[string]any{"itemId": s.item, "quantity": 1}}, nil)
	id := orderIDByNumber(t, s.owner, placed.number)

	// Sign in with the emailed code, keeping the cookie, and claim the order.
	email := unique("exclui") + "@teste.encomendo.local"
	if a, _ := clientCall(t, "POST", "/auth/client/email-code", map[string]any{"email": email}, ""); a.Status != 202 {
		t.Fatalf("Receber código = %d %v", a.Status, a.Body)
	}
	signedIn, cookies := clientCall(t, "POST", "/auth/client/email-code/verify", map[string]any{"email": email, "code": waitForLoginCode(t, email)}, "")
	access := must(t, signedIn, 200, "Entrar").str("accessToken")
	claim, _ := siteCall(t, "POST", s.slug, "/api/v1/store/track/"+placed.token+"/claim", map[string]any{}, access, "http://"+s.slug+".localhost", nil)
	if must(t, claim, 200, "claim").str("result") != "claimed" {
		t.Fatalf("claim = %v", claim.Body)
	}
	if mine, _ := clientCall(t, "GET", "/api/v1/me/orders", nil, access); len(mine.Body["items"].([]any)) != 1 {
		t.Fatalf("Minhas encomendas = %v, want the claimed order", mine.Body)
	}
	if s.order(t, id)["clientLinked"] != true {
		t.Fatal("the order is not linked after the claim")
	}

	// DELETE with no body and no Content-Type, as the web client sends it.
	deleted, cleared := clientCall(t, "DELETE", "/api/v1/me", nil, access, cookies...)
	if deleted.Status != 204 || len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Fatalf("Excluir minha conta = %d, cookies %v; want 204 and the cookie cleared", deleted.Status, cleared)
	}
	if a, _ := clientCall(t, "GET", "/api/v1/me", nil, access); a.Status != 401 {
		t.Errorf("/me after the deletion = %d %v, want 401", a.Status, a.Body)
	}
	if a, _ := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", cookies...); a.Status != 401 {
		t.Errorf("refresh after the deletion = %d, want 401", a.Status)
	}

	// The tracking link still works, with nothing of the account.
	order := track(t, s.slug, placed.token, "after the account was deleted")
	if order["number"] != placed.number {
		t.Errorf("tracking after the deletion = %v", order)
	}

	// The team sees the order unlinked, and why.
	if s.order(t, id)["clientLinked"] != false {
		t.Error("the order is still linked to the deleted account")
	}
	history := must(t, call(t, "GET", "/api/v1/admin/orders/"+id+"/history", nil, s.owner.access), 200, "history")
	var saw bool
	for _, e := range history.Body["items"].([]any) {
		if entry := e.(map[string]any); entry["kind"] == "client_deleted" {
			saw = true
			if entry["by"] != nil {
				t.Errorf("the deletion entry names someone: %v", entry)
			}
		}
	}
	if !saw {
		t.Errorf("history %v has no client_deleted entry (\"O cliente excluiu a conta\")", history.Body["items"])
	}
}
