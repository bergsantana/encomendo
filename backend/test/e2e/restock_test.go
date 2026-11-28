//go:build e2e

package e2e_test

import (
	"testing"
)

// minimum sets the "Estoque mínimo" of an item de estoque.
func (s *ordersStore) minimum(t *testing.T, stock map[string]any, units int) map[string]any {
	t.Helper()
	return must(t, call(t, "PUT", "/api/v1/admin/inventory/stock/"+stock["id"].(string)+"/minimum",
		map[string]any{"minQuantity": units, "version": stock["version"]}, s.owner.access), 200, "set the minimum").Body
}

// "Repor estoque": a restock line goes to Compras, is sent to the supplier
// with the other lines, and "Tudo certo" at Receber itens adds the quantity
// to the stock (ADR 0032).
func TestInventory_RestockReceivedIntoStock(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	const base = "/api/v1/admin/purchasing"
	token := s.owner.access
	s.setSettings(t, map[string]any{"stockEnabled": true})
	item := s.stockItem(t, "Capa de moto", 7)
	stock := s.minimum(t, s.enter(t, item, 2), 5)
	if stock["low"] != true {
		t.Fatalf("2 on hand under a minimum of 5 = %v, want Estoque baixo", stock)
	}
	if today := must(t, call(t, "GET", "/api/v1/admin/inventory/today", nil, token), 200, "Hoje's Estoque baixo").Body["low"].([]any); len(today) != 1 {
		t.Errorf("Hoje lists %d low items, want 1", len(today))
	}

	// "Repor estoque": a line in A comprar, with the owner's cost; a second one
	// is refused while the first is pending, and a retry of the first is the
	// same line.
	key := unique("restock")
	body := map[string]any{"stockItemId": stock["id"], "quantity": 6}
	added := must(t, callWith(t, "POST", base+"/restock-lines", body, token, map[string]string{"Idempotency-Key": key}), 201, "add a restock line")
	line := added.str("lineId")
	if added.Body["quantity"] != float64(6) || cents(added.Body, "cost") != 8000 || added.str("supplierName") != "Couros Paulista" {
		t.Fatalf("restock line = %v, want 6 units at the owner's cost from Couros Paulista", added.Body)
	}
	retry := must(t, callWith(t, "POST", base+"/restock-lines", body, token, map[string]string{"Idempotency-Key": key}), 201, "retry the restock line")
	if retry.str("lineId") != line {
		t.Errorf("the retry made another line: %v", retry.Body)
	}
	if again := callWith(t, "POST", base+"/restock-lines", body, token, map[string]string{"Idempotency-Key": unique("restock")}); again.Status != 409 || again.str("code") != "restock_pending" {
		t.Errorf("a second restock line = %d %v, want 409 restock_pending", again.Status, again.Body)
	}
	if none := call(t, "POST", base+"/restock-lines", body, token); none.Status != 400 || none.str("code") != "idempotency_key_required" {
		t.Errorf("a restock line without a key = %d %v, want 400 idempotency_key_required", none.Status, none.Body)
	}
	supplier := firstSupplierID(t, s)
	group := toBuyOf(t, s, supplier)
	if rl, _ := group["restockLines"].([]any); len(rl) != 1 || rl[0].(map[string]any)["lineId"] != line {
		t.Fatalf("A comprar group = %v, want the restock line", group)
	}

	// Send it: the pedido de compra holds the line and the text has no client.
	pick := map[string]any{"supplierId": supplier, "orderItemIds": []any{}, "restockLineIds": []any{line}}
	preview := must(t, call(t, "POST", base+"/supplier-orders/preview", pick, token), 200, "preview")
	sent := must(t, callWith(t, "POST", base+"/supplier-orders", pick, token, map[string]string{"Idempotency-Key": unique("send")}), 201, "send")
	order := sent.Body["supplierOrder"].(map[string]any)
	if rl, _ := order["restockLines"].([]any); len(rl) != 1 || rl[0].(map[string]any)["status"] != "sent" || order["number"] != "C-0001" {
		t.Fatalf("pedido de compra = %v, want C-0001 with the restock line sent", order)
	}
	for _, text := range []string{preview.str("text"), sent.str("text")} {
		if text == "" {
			t.Errorf("the supplier text is empty")
		}
	}
	if gone := call(t, "DELETE", base+"/restock-lines/"+line, nil, token); gone.Status != 409 || gone.str("code") != "line_closed" {
		t.Errorf("removing a sent restock line = %d %v, want 409 line_closed", gone.Status, gone.Body)
	}

	// Receber itens: "Para o estoque"; "Tudo certo" adds the units.
	receive := must(t, call(t, "GET", base+"/to-receive", nil, token), 200, "Receber itens").Body["groups"].([]any)[0].(map[string]any)
	if rl, _ := receive["restockLines"].([]any); len(rl) != 1 || rl[0].(map[string]any)["lineId"] != line {
		t.Fatalf("Receber itens group = %v, want the restock line", receive)
	}
	receipt := must(t, callWith(t, "POST", base+"/receipts",
		map[string]any{"entries": []any{map[string]any{"lineId": line, "check": "ok"}}},
		token, map[string]string{"Idempotency-Key": unique("receipt")}), 201, "receive ok")
	if to, _ := receipt.Body["toStock"].([]any); len(to) != 1 || to[0].(map[string]any)["quantity"] != float64(6) || to[0].(map[string]any)["kept"] != false {
		t.Fatalf("receipt = %v, want 6 units of the restock line to the stock", receipt.Body)
	}
	got := s.stockOf(t, item)
	if got["onHand"] != float64(8) || got["low"] != false {
		t.Errorf("stock after the receipt = %v, want 8 on hand, no longer low", got)
	}
	moves := must(t, call(t, "GET", "/api/v1/admin/inventory/stock/"+got["id"].(string)+"/movements", nil, token), 200, "movements").Body["items"].([]any)
	if last := moves[0].(map[string]any); last["kind"] != "receipt" || last["quantity"] != float64(6) || last["ref"] != "C-0001" {
		t.Errorf("newest movement = %v, want a receipt of 6 for C-0001", last)
	}

	// A line still in A comprar can be removed, and Estoque off refuses a new one.
	other := s.stockItem(t, "Luva", 7)
	otherStock := s.enter(t, other, 1)
	removable := must(t, callWith(t, "POST", base+"/restock-lines", map[string]any{"stockItemId": otherStock["id"], "quantity": 3}, token,
		map[string]string{"Idempotency-Key": unique("restock")}), 201, "add another restock line").str("lineId")
	must(t, call(t, "DELETE", base+"/restock-lines/"+removable, nil, token), 204, "remove the restock line")
	if closed := call(t, "DELETE", base+"/restock-lines/"+removable, nil, token); closed.Status != 409 || closed.str("code") != "line_closed" {
		t.Errorf("removing it twice = %d %v, want 409 line_closed", closed.Status, closed.Body)
	}
	s.setSettings(t, map[string]any{"stockEnabled": false})
	off := callWith(t, "POST", base+"/restock-lines", map[string]any{"stockItemId": otherStock["id"], "quantity": 3}, token,
		map[string]string{"Idempotency-Key": unique("restock")})
	if off.Status != 409 || off.str("code") != "stock_disabled" {
		t.Errorf("a restock line with Estoque off = %d %v, want 409 stock_disabled", off.Status, off.Body)
	}
}

// "Guardar no estoque": a line sent for an order that was then cancelled is
// flagged "Avisar o fornecedor"; if it arrives anyway, an item de estoque is
// kept instead of lost (ADR 0032).
func TestInventory_KeepInStockAfterACancelledOrder(t *testing.T) {
	t.Parallel()

	s := newOrdersStore(t)
	const base = "/api/v1/admin/purchasing"
	token := s.owner.access
	s.setSettings(t, map[string]any{"stockEnabled": true})
	item := s.stockItem(t, "Capa de moto", 7)

	// Nothing on the shelf: the order buys the item.
	o := s.payDeposit(t, s.createQty(t, item, 2))
	if st := itemOf(o, 0); st["stockState"] != "out_of_stock" {
		t.Fatalf("item = %v, want out_of_stock", st)
	}
	supplier := firstSupplierID(t, s)
	pick := map[string]any{"supplierId": supplier, "orderItemIds": []any{itemOf(o, 0)["id"]}}
	must(t, callWith(t, "POST", base+"/supplier-orders", pick, token, map[string]string{"Idempotency-Key": unique("send")}), 201, "send")

	// The order is cancelled after the send: the line becomes a notice.
	must(t, call(t, "POST", "/api/v1/admin/orders/"+o["id"].(string)+"/cancel",
		map[string]any{"reason": "Cliente desistiu", "version": version(s.order(t, o["id"].(string)))}, token), 200, "cancel the order")
	group := must(t, call(t, "GET", base+"/to-receive", nil, token), 200, "Receber itens").Body["groups"].([]any)[0].(map[string]any)
	row := group["lines"].([]any)[0].(map[string]any)
	if row["notice"] != "order_cancelled" || row["keepInStockAllowed"] != true {
		t.Fatalf("the line = %v, want a notice that Guardar no estoque applies to", row)
	}

	receipt := must(t, callWith(t, "POST", base+"/receipts",
		map[string]any{"entries": []any{map[string]any{"lineId": row["lineId"], "check": "ok", "keepInStock": true}}},
		token, map[string]string{"Idempotency-Key": unique("receipt")}), 201, "receive and keep in stock")
	if to, _ := receipt.Body["toStock"].([]any); len(to) != 1 || to[0].(map[string]any)["quantity"] != float64(2) || to[0].(map[string]any)["kept"] != true {
		t.Fatalf("receipt = %v, want 2 kept units to the stock", receipt.Body)
	}
	if got := s.stockOf(t, item); got["onHand"] != float64(2) {
		t.Errorf("stock after keeping the units = %v, want 2 on hand", got)
	}
}
