//go:build e2e

package e2e_test

import (
	"testing"
)

// settingsOf turns the store's settings into the body of an update, keeping
// every field but the ones in change.
func (s *ordersStore) setSettings(t *testing.T, change map[string]any) {
	t.Helper()
	settings := must(t, call(t, "GET", "/api/v1/admin/settings", nil, s.owner.access), 200, "read settings")
	edit := map[string]any{"version": settings.Body["version"]}
	for _, k := range []string{"stockEnabled", "productionEnabled", "purchaseBeforeDeposit", "depositPercent", "assemblyDays", "safetyMarginDays", "whatsappPhone", "timeZone"} {
		edit[k] = settings.Body[k]
	}
	for k, v := range change {
		edit[k] = v
	}
	must(t, call(t, "PUT", "/api/v1/admin/settings", edit, s.owner.access), 200, "update settings")
}

// stockItem makes a catalog item of origin Estoque bought from the store's
// supplier in leadDays, and returns its id. Estoque must be on.
func (s *ordersStore) stockItem(t *testing.T, name string, leadDays int) string {
	t.Helper()
	item := must(t, call(t, "POST", "/api/v1/admin/catalog/items", map[string]any{
		"name": name, "description": "", "categoryId": nil, "sourcingMode": "stock", "priceCents": 20000,
		"productionDays": nil, "mainSupplier": map[string]any{"supplierId": firstSupplierID(t, s), "leadDays": leadDays, "costCents": 8000},
		"backupSupplier": nil, "attributeValueIds": []any{}, "options": []any{}, "published": true,
	}, s.owner.access), 201, "create the item de estoque")
	return item.str("id")
}

// enter puts units of a catalog item on the shelf and returns the item de
// estoque.
func (s *ordersStore) enter(t *testing.T, item string, units int) map[string]any {
	t.Helper()
	return must(t, callWith(t, "POST", "/api/v1/admin/inventory/entries",
		map[string]any{"catalogItemId": item, "choiceIds": []any{}, "quantity": units, "note": "Contagem inicial"},
		s.owner.access, map[string]string{"Idempotency-Key": unique("entry")}), 201, "enter stock").Body
}

// stockOf returns the item de estoque of a catalog item as Estoque lists it.
func (s *ordersStore) stockOf(t *testing.T, item string) map[string]any {
	t.Helper()
	list := must(t, call(t, "GET", "/api/v1/admin/inventory/stock", nil, s.owner.access), 200, "list stock").Body["items"].([]any)
	for _, it := range list {
		if row := it.(map[string]any); row["catalogItemId"] == item {
			return row
		}
	}
	t.Fatalf("Estoque has no item of catalog item %s: %v", item, list)
	return nil
}

// createQty makes an order of one item and quantity, not sent to the
// customer.
func (s *ordersStore) createQty(t *testing.T, item string, quantity int) map[string]any {
	t.Helper()
	return must(t, callWith(t, "POST", "/api/v1/admin/orders", map[string]any{
		"customerId": s.customer, "sendToCustomer": false,
		"lines": []any{map[string]any{"itemId": item, "quantity": quantity}},
		"terms": map[string]any{"handover": "pickup"},
	}, s.owner.access, map[string]string{"Idempotency-Key": unique("order")}), 201, "create order").Body["order"].(map[string]any)
}

// payDeposit records the deposit, which releases the order, and returns it.
func (s *ordersStore) payDeposit(t *testing.T, o map[string]any) map[string]any {
	t.Helper()
	deposit := map[string]any{"kind": "deposit", "amountCents": cents(o, "depositDue"), "method": "pix", "version": version(o)}
	return must(t, callWith(t, "POST", "/api/v1/admin/orders/"+o["id"].(string)+"/payments", deposit, s.owner.access,
		map[string]string{"Idempotency-Key": unique("deposit")}), 201, "record the deposit").Body
}

// advance moves the order to a status of its workflow.
func (s *ordersStore) advance(t *testing.T, o map[string]any, to string) map[string]any {
	t.Helper()
	return must(t, call(t, "POST", "/api/v1/admin/orders/"+o["id"].(string)+"/advance",
		map[string]any{"to": to, "version": version(o)}, s.owner.access), 200, "advance to "+to).Body
}

func itemOf(o map[string]any, n int) map[string]any { return o["items"].([]any)[n].(map[string]any) }

// A deposit reserves what is on the shelf, and installing the item takes it
// off (ADR 0032): the order holds the units from the release, "Disponível"
// falls while "Em estoque" does not, and "Marcar como instalada" consumes
// them with a movement that names the order.
func TestInventory_DepositReservesAndInstallConsumes(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	s.setSettings(t, map[string]any{"stockEnabled": true})
	item := s.stockItem(t, "Capa de moto", 7)
	entered := s.enter(t, item, 5)
	if entered["onHand"] != float64(5) || entered["reserved"] != float64(0) || entered["available"] != float64(5) {
		t.Fatalf("after the entry = %v, want 5 on hand, none reserved", entered)
	}

	// A draft holds nothing: an unpaid order only reads what is available.
	o := s.createQty(t, item, 2)
	if got := s.stockOf(t, item); got["reserved"] != float64(0) {
		t.Fatalf("an order awaiting the deposit holds %v units", got["reserved"])
	}

	// The deposit releases the order, and it holds its two units.
	o = s.payDeposit(t, o)
	if it := itemOf(o, 0); it["status"] != "reserved" || it["stockState"] != "reserved" {
		t.Fatalf("item after the deposit = %v, want reserved from the stock", it)
	}
	if got := s.stockOf(t, item); got["onHand"] != float64(5) || got["reserved"] != float64(2) || got["available"] != float64(3) {
		t.Errorf("stock after the deposit = %v, want 5 on hand, 2 reserved, 3 available", got)
	}

	// Nothing to buy: the item came from the shelf.
	if n := len(must(t, call(t, "GET", "/api/v1/admin/purchasing/to-buy", nil, s.owner.access), 200, "A comprar").Body["suppliers"].([]any)); n != 0 {
		t.Errorf("A comprar lists %d suppliers for an item reserved from stock, want none", n)
	}

	// Installing it consumes the units.
	o = s.advance(t, o, "purchasing")
	o = s.advance(t, o, "assembling")
	o = must(t, call(t, "POST", "/api/v1/admin/orders/"+o["id"].(string)+"/items/"+itemOf(o, 0)["id"].(string)+"/move",
		map[string]any{"to": "installed", "version": version(o)}, s.owner.access), 200, "install the item").Body
	if it := itemOf(o, 0); it["status"] != "installed" {
		t.Fatalf("item after installing = %v", it)
	}
	got := s.stockOf(t, item)
	if got["onHand"] != float64(3) || got["reserved"] != float64(0) || got["available"] != float64(3) {
		t.Errorf("stock after installing = %v, want 3 on hand, none reserved", got)
	}
	moves := must(t, call(t, "GET", "/api/v1/admin/inventory/stock/"+got["id"].(string)+"/movements", nil, s.owner.access), 200, "movements").Body["items"].([]any)
	if len(moves) != 2 {
		t.Fatalf("movements = %v, want the entry and the consumption", moves)
	}
	if last := moves[0].(map[string]any); last["kind"] != "consumption" || last["quantity"] != float64(-2) || last["ref"] != "P-0001" {
		t.Errorf("newest movement = %v, want a consumption of 2 for P-0001", last)
	}

	// An entry retried with its key is not counted twice.
	key := unique("entry-retry")
	body := map[string]any{"catalogItemId": item, "choiceIds": []any{}, "quantity": 1}
	for range 2 {
		must(t, callWith(t, "POST", "/api/v1/admin/inventory/entries", body, s.owner.access, map[string]string{"Idempotency-Key": key}), 201, "entry with a key")
	}
	if got := s.stockOf(t, item); got["onHand"] != float64(4) {
		t.Errorf("on hand after a retried entry of 1 = %v, want 4", got["onHand"])
	}
	if a := call(t, "POST", "/api/v1/admin/inventory/entries", body, s.owner.access); a.Status != 400 || a.str("code") != "idempotency_key_required" {
		t.Errorf("an entry without a key = %d %v, want 400 idempotency_key_required", a.Status, a.Body)
	}
}

// Whole or nothing: 5 needed with 3 on hand is bought, not split, and the
// item shows in Compras with its lead time (ADR 0032, answer Q2).
func TestInventory_ShortItemGoesToCompras(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	s.setSettings(t, map[string]any{"stockEnabled": true})
	item := s.stockItem(t, "Capa de moto", 7)
	s.enter(t, item, 3)

	o := s.createQty(t, item, 5)
	o = s.payDeposit(t, o)
	it := itemOf(o, 0)
	if it["status"] != "to_buy" || it["stockState"] != "out_of_stock" {
		t.Fatalf("item after the deposit = %v, want to_buy, out_of_stock", it)
	}
	if got := s.stockOf(t, item); got["reserved"] != float64(0) || got["onHand"] != float64(3) {
		t.Errorf("stock = %v, want nothing held and 3 on the shelf", got)
	}
	group := toBuyOf(t, s, firstSupplierID(t, s))
	row := group["items"].([]any)[0].(map[string]any)
	if row["orderItemId"] != it["id"] || row["quantity"] != float64(5) || row["outOfStock"] != true {
		t.Errorf("A comprar row = %v, want the 5 units of the item, Sem estoque", row)
	}

	// With the units counted in, a new order holds them again.
	s.enter(t, item, 5)
	second := s.payDeposit(t, s.createQty(t, item, 5))
	if st := itemOf(second, 0); st["status"] != "reserved" {
		t.Errorf("a second order with 8 on hand = %v, want reserved", st)
	}
}

// The board drives an in-house item from Na fila to Pronto, and the order
// moves into assembling on it (ADR 0032).
func TestProduction_BoardToMontagem(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	token := s.owner.access
	const base = "/api/v1/admin/production"

	stages := must(t, call(t, "PUT", base+"/stages", map[string]any{
		"stages": []any{map[string]any{"name": "Corte"}, map[string]any{"name": "Pintura"}}, "version": 0,
	}, token), 200, "save the stages").Body
	if len(stages["stages"].([]any)) != 2 || stages["version"] != float64(1) {
		t.Fatalf("stages = %v, want two at version 1", stages)
	}

	o := s.payDeposit(t, s.createQty(t, s.made, 1))
	o = s.advance(t, o, "purchasing")
	id := o["id"].(string)
	itemID := itemOf(o, 0)["id"].(string)

	// Na fila, with no job yet.
	board := must(t, call(t, "GET", base+"/board", nil, token), 200, "the board").Body
	queued := board["queued"].([]any)
	if len(queued) != 1 || queued[0].(map[string]any)["orderItemId"] != itemID || queued[0].(map[string]any)["version"] != float64(0) ||
		queued[0].(map[string]any)["orderNumber"] != "P-0001" {
		t.Fatalf("board = %v, want the item in Na fila at version 0", board)
	}
	// The order screen reads it as Na fila too.
	queuedJobs := must(t, call(t, "GET", base+"/orders/"+id+"/jobs", nil, token), 200, "the order's jobs").Body["jobs"].([]any)
	if len(queuedJobs) != 1 || queuedJobs[0].(map[string]any)["orderItemId"] != itemID || queuedJobs[0].(map[string]any)["state"] != "queued" {
		t.Fatalf("order jobs = %v, want the item queued", queuedJobs)
	}

	// Two people may not both move it blind: a stale version is refused.
	stale := call(t, "POST", base+"/jobs/"+itemID+"/start", map[string]any{"version": 3}, token)
	if stale.Status != 409 || stale.str("code") != "version_conflict" {
		t.Errorf("start at a version that is not the job's = %d %v, want 409 version_conflict", stale.Status, stale.Body)
	}

	// Take it, then start it: the assignee is the owner.
	taken := must(t, call(t, "POST", base+"/jobs/"+itemID+"/take", map[string]any{"version": 0}, token), 200, "take the job").Body
	if a, _ := taken["assignee"].(map[string]any); a["id"] != s.owner.userID || taken["state"] != "queued" {
		t.Fatalf("taken job = %v, want queued with the owner in charge", taken)
	}
	again := call(t, "POST", base+"/jobs/"+itemID+"/take", map[string]any{"version": taken["version"]}, token)
	if again.Status != 409 || again.str("code") != "already_assigned" {
		t.Errorf("taking a taken job = %d %v, want 409 already_assigned", again.Status, again.Body)
	}
	mine := must(t, call(t, "GET", base+"/board?mine=true", nil, token), 200, "my jobs").Body["queued"].([]any)
	if len(mine) != 1 {
		t.Errorf("Minhas lists %d jobs, want 1", len(mine))
	}
	job := must(t, call(t, "POST", base+"/jobs/"+itemID+"/start", map[string]any{"version": taken["version"]}, token), 200, "start").Body
	if st, _ := job["stage"].(map[string]any); job["state"] != "in_stage" || st["name"] != "Corte" {
		t.Fatalf("started job = %v, want in the first stage, Corte", job)
	}
	if st := itemOf(s.order(t, id), 0)["status"]; st != "in_production" {
		t.Errorf("order item after the start = %v, want in_production", st)
	}

	// Not at the last stage yet: finishing is refused; the next stage is not.
	early := call(t, "POST", base+"/jobs/"+itemID+"/finish", map[string]any{"check": "ok", "version": job["version"]}, token)
	if early.Status != 409 || early.str("code") != "not_last_stage" {
		t.Errorf("finish before the last stage = %d %v, want 409 not_last_stage", early.Status, early.Body)
	}
	job = must(t, call(t, "POST", base+"/jobs/"+itemID+"/next-stage", map[string]any{"version": job["version"]}, token), 200, "next stage").Body
	if st, _ := job["stage"].(map[string]any); st["name"] != "Pintura" {
		t.Fatalf("job after next = %v, want Pintura", job)
	}
	last := call(t, "POST", base+"/jobs/"+itemID+"/next-stage", map[string]any{"version": job["version"]}, token)
	if last.Status != 409 || last.str("code") != "last_stage" {
		t.Errorf("next at the last stage = %d %v, want 409 last_stage", last.Status, last.Body)
	}

	// A defect needs a note and sends it back to the first stage; then ok.
	noNote := call(t, "POST", base+"/jobs/"+itemID+"/finish", map[string]any{"check": "defective", "version": job["version"]}, token)
	if noNote.Status != 400 {
		t.Errorf("a defect with no note = %d %v, want 400", noNote.Status, noNote.Body)
	}
	job = must(t, call(t, "POST", base+"/jobs/"+itemID+"/finish", map[string]any{"check": "defective", "note": "Tinta escorreu", "version": job["version"]}, token), 200, "defect").Body
	if st, _ := job["stage"].(map[string]any); job["state"] != "in_stage" || st["name"] != "Corte" {
		t.Fatalf("job after a defect = %v, want back in Corte", job)
	}
	job = must(t, call(t, "POST", base+"/jobs/"+itemID+"/next-stage", map[string]any{"version": job["version"]}, token), 200, "next stage again").Body
	job = must(t, call(t, "POST", base+"/jobs/"+itemID+"/finish", map[string]any{"check": "ok", "version": job["version"]}, token), 200, "finish ok").Body
	if job["state"] != "done" {
		t.Fatalf("finished job = %v, want done", job)
	}

	// Pronto: the order's item arrived and checked, and it may be assembled.
	o = s.order(t, id)
	if it := itemOf(o, 0); it["status"] != "ready" || it["arrived"] != true || it["check"] != "ok" {
		t.Errorf("order item after the board = %v, want ready, arrived and checked ok", it)
	}
	if done := must(t, call(t, "GET", base+"/board", nil, token), 200, "the board").Body["done"].([]any); len(done) != 1 {
		t.Errorf("Pronto lists %d jobs, want 1", len(done))
	}
	jobs := must(t, call(t, "GET", base+"/orders/"+id+"/jobs", nil, token), 200, "the order's jobs").Body["jobs"].([]any)
	if len(jobs) != 1 || jobs[0].(map[string]any)["state"] != "done" {
		t.Errorf("the order's jobs = %v, want the one done", jobs)
	}
	s.advance(t, o, "assembling")

	// Hoje's card and the weeks answer for a store with Produção on.
	if today := must(t, call(t, "GET", base+"/today", nil, token), 200, "today").Body; today["enabled"] != true || today["startedThisWeek"] != float64(1) {
		t.Errorf("today = %v, want 1 started this week", today)
	}
	if weeks := must(t, call(t, "GET", base+"/weeks", nil, token), 200, "weeks").Body["weeks"].([]any); len(weeks) != 6 {
		t.Errorf("weeks = %d, want 6", len(weeks))
	}

	// With Produção off the board refuses, the stages still answer.
	s.setSettings(t, map[string]any{"productionEnabled": false})
	if off := call(t, "GET", base+"/board", nil, token); off.Status != 409 || off.str("code") != "production_disabled" {
		t.Errorf("the board with Produção off = %d %v, want 409 production_disabled", off.Status, off.Body)
	}
	must(t, call(t, "GET", base+"/stages", nil, token), 200, "stages with Produção off")
}

// An order of three kinds of item takes its delivery date from the slowest:
// the bought item's 15 days, not the stock item on the shelf or the 10 days
// of the item made in-house (docs/product/design-document.md, Done when of
// milestone 6).
func TestMixedOrder_DeliveryFromSlowestItem(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	s.setSettings(t, map[string]any{"stockEnabled": true})
	onShelf := s.stockItem(t, "Capa de moto", 7)
	s.enter(t, onShelf, 4)
	madeFast := must(t, call(t, "POST", "/api/v1/admin/catalog/items", map[string]any{
		"name": "Suporte feito na casa", "description": "", "categoryId": nil, "sourcingMode": "in_house", "priceCents": 30000,
		"productionDays": 10, "productionCostCents": 9000, "mainSupplier": nil, "backupSupplier": nil,
		"attributeValueIds": []any{}, "options": []any{}, "published": true,
	}, s.owner.access), 201, "create the in-house item").str("id")

	lines := func(items ...string) []any {
		out := make([]any, 0, len(items))
		for _, it := range items {
			out = append(out, map[string]any{"itemId": it, "quantity": 1})
		}
		return out
	}
	deliveryOf := func(items ...string) string {
		quote := must(t, call(t, "POST", "/api/v1/admin/orders/quote", map[string]any{
			"lines": lines(items...), "terms": map[string]any{"handover": "pickup"},
		}, s.owner.access), 200, "quote")
		return quote.str("deliveryDate")
	}
	bought, stocked, made := deliveryOf(s.item), deliveryOf(onShelf), deliveryOf(madeFast)
	mixed := deliveryOf(s.item, onShelf, madeFast)
	if mixed != bought {
		t.Errorf("the mixed order is promised for %s, want %s, the bought item's", mixed, bought)
	}
	if stocked >= made || made >= bought {
		t.Errorf("delivery dates: stock %s, made %s, bought %s; want them in that order, the stock item ready first", stocked, made, bought)
	}

	// Created and released, the forecast of each item follows its own path
	// and the promise stays the slowest's.
	created := must(t, callWith(t, "POST", "/api/v1/admin/orders", map[string]any{
		"customerId": s.customer, "sendToCustomer": false, "lines": lines(s.item, onShelf, madeFast), "terms": map[string]any{"handover": "pickup"},
	}, s.owner.access, map[string]string{"Idempotency-Key": unique("order")}), 201, "create the mixed order").Body["order"].(map[string]any)
	if created["deliveryDate"] != mixed {
		t.Errorf("created order promised for %v, want the quote's %s", created["deliveryDate"], mixed)
	}
	released := s.payDeposit(t, created)
	if released["deliveryDate"] != mixed {
		t.Errorf("the deposit moved the promise from %s to %v", mixed, released["deliveryDate"])
	}
	expected := map[string]string{}
	for _, it := range released["items"].([]any) {
		row := it.(map[string]any)
		expected[row["name"].(string)], _ = row["expectedDate"].(string)
	}
	if expected["Capa de moto"] >= expected["Suporte feito na casa"] || expected["Suporte feito na casa"] >= expected["Banco de couro"] {
		t.Errorf("expected dates = %v, want the shelf item first, the made item second, the bought item last", expected)
	}
	if st := itemOf(released, 1)["status"]; st != "reserved" {
		t.Errorf("the stock item after the deposit = %v, want reserved", st)
	}
}
