package purchasing_test

import (
	"errors"
	"strings"
	"testing"

	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/app/purchasing/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

var tamanhoM = purchasing.Choice{Option: shared.OptionID(testkit.NextID()), ChoiceID: shared.ChoiceID(testkit.NextID()), Name: "Tamanho", Label: "M"}

// stockItem registers an item de estoque of the store, bought from the
// world's supplier at cost cents (0 for none). Its catalog item is the one
// the world's orders use for the same name.
func (w *world) stockItem(name string, cost int64, choices ...purchasing.Choice) apppurchasing.StockItem {
	w.t.Helper()
	return w.stockItemOf(w.supplier, name, cost, choices...)
}

func (w *world) stockItemOf(sup apppurchasing.SupplierContact, name string, cost int64, choices ...purchasing.Choice) apppurchasing.StockItem {
	w.t.Helper()
	if _, ok := w.catalog[name]; !ok {
		w.catalog[name] = shared.ItemID(w.ids.NewID())
	}
	si := apppurchasing.StockItem{
		ID: shared.StockItemID(w.ids.NewID()), CatalogItem: w.catalog[name], Name: name, Choices: choices,
		Supplier: sup.ID, SupplierName: sup.Name,
	}
	w.stock.Add(si)
	var unit *shared.Money
	if cost > 0 {
		m := testkit.BRL(w.t, cost)
		unit = &m
	}
	w.repo.KnowStockItem(w.tenant, si.ID, sup.ID, unit)
	return si
}

func (w *world) addRestock(who shared.Principal, si apppurchasing.StockItem, qty int) (apppurchasing.RestockLineView, error) {
	return w.svc.AddRestockLine(w.ctx(who), apppurchasing.RestockInput{StockItem: si.ID, Quantity: qty, Idempotency: w.key()})
}

func (w *world) mustRestock(si apppurchasing.StockItem, qty int) apppurchasing.RestockLineView {
	w.t.Helper()
	v, err := w.addRestock(w.owner, si, qty)
	if err != nil {
		w.t.Fatalf("AddRestockLine: %v", err)
	}
	return v
}

func (w *world) sendMixed(who shared.Principal, items []shared.OrderItemID, restock ...shared.PurchaseLineID) (apppurchasing.SentView, error) {
	return w.svc.Send(w.ctx(who), apppurchasing.SendInput{
		PickInput:   apppurchasing.PickInput{Supplier: w.supplier.ID, OrderItems: items, RestockLines: restock},
		Idempotency: w.key(),
	})
}

func TestAddRestockLine_PendingLineForTheMainSupplier(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 3_500, tamanhoM)

	v, err := w.addRestock(w.owner, si, 40)
	if err != nil {
		t.Fatal(err)
	}
	if v.StockItem != si.ID || v.CatalogItem != si.CatalogItem || v.Name != "Dobradiça" || v.Quantity != 40 ||
		v.Supplier != w.supplier.ID || v.SupplierName != "Couros Paulista" || len(v.Choices) != 1 || v.Choices[0] != (apppurchasing.ChoiceView{Name: "Tamanho", Label: "M"}) {
		t.Errorf("view = %+v", v)
	}
	if v.Cost == nil || v.Cost.Cents() != 3_500 {
		t.Errorf("the owner's cost = %v, want the supplier's 3500", v.Cost)
	}
	got := w.repo.RestockLines()
	if len(got) != 1 || got[0].Status != purchasing.LinePending || got[0].ID != v.Line || !got[0].SupplierOrder.IsZero() {
		t.Fatalf("stored = %+v, want one pending line on no supplier order", got)
	}
	// An admin adds one too, never seeing the cost, yet it keeps the owner's.
	other := w.stockItem("Parafuso", 100)
	a, err := w.addRestock(w.admin, other, 500)
	if err != nil {
		t.Fatal(err)
	}
	if a.Cost != nil {
		t.Errorf("an admin sees the cost %v", a.Cost)
	}
	if stored := w.repo.RestockLines(); stored[1].Cost == nil || stored[1].Cost.Cents() != 100 {
		t.Errorf("the admin's line cost = %v, want the supplier's copied by the repository", stored[1].Cost)
	}
}

func TestAddRestockLine_TakesTheSuggestionWithNoQuantity(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 0)
	w.stock.Suggestion(si.ID, 18)
	v, err := w.addRestock(w.owner, si, 0)
	if err != nil || v.Quantity != 18 {
		t.Errorf("quantity = %d, %v, want the suggested 18", v.Quantity, err)
	}
}

func TestAddRestockLine_Refusals(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 0)
	w.mustRestock(si, 5)
	noSupplier := w.stockItem("Parafuso", 0)
	noSupplier.Supplier = shared.SupplierID{}
	w.stock.Add(noSupplier)

	for _, c := range []struct {
		name string
		call func() error
		want error
	}{
		{"a second pending line", func() error { _, err := w.addRestock(w.owner, si, 1); return err }, apppurchasing.ErrRestockPending},
		{"no main supplier", func() error { _, err := w.addRestock(w.owner, noSupplier, 1); return err }, apppurchasing.ErrNoMainSupplier},
		{"an unknown stock item", func() error {
			_, err := w.addRestock(w.owner, apppurchasing.StockItem{ID: shared.StockItemID(w.ids.NewID())}, 1)
			return err
		}, shared.ErrNotFound},
		{"more than 9999", func() error { _, err := w.addRestock(w.owner, w.stockItem("Pedal", 0), 10_000); return err }, shared.ErrInvalid},
		{"a negative quantity", func() error { _, err := w.addRestock(w.owner, w.stockItem("Capa", 0), -1); return err }, shared.ErrInvalid},
		{"no key", func() error {
			_, err := w.svc.AddRestockLine(w.ctx(w.owner), apppurchasing.RestockInput{StockItem: si.ID, Quantity: 1})
			return err
		}, apppurchasing.ErrIdempotencyKeyRequired},
		{"staff", func() error { _, err := w.addRestock(w.staff, si, 1); return err }, shared.ErrForbidden},
	} {
		if err := c.call(); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}
	if n := len(w.repo.RestockLines()); n != 1 {
		t.Errorf("%d restock lines stored, want only the first", n)
	}
}

func TestAddRestockLine_WithoutStockIsUnavailable(t *testing.T) {
	w := newWorld(t)
	d := w.deps()
	d.Stock = nil
	svc, err := apppurchasing.NewService(d)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.AddRestockLine(w.ctx(w.owner), apppurchasing.RestockInput{StockItem: shared.StockItemID(w.ids.NewID()), Quantity: 1, Idempotency: w.key()})
	if !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("err = %v, want ErrUnavailable while Estoque is not wired", err)
	}
	// Orders still send and receive.
	_, items := w.order(231, bought{name: "Banco de couro", qty: 1})
	if _, err := svc.Send(w.ctx(w.owner), apppurchasing.SendInput{PickInput: apppurchasing.PickInput{Supplier: w.supplier.ID, OrderItems: items}, Idempotency: w.key()}); err != nil {
		t.Errorf("Send without Stock: %v", err)
	}
}

func TestAddRestockLine_ReplayAnswersTheLineWhilePending(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 0)
	key := w.key()
	in := apppurchasing.RestockInput{StockItem: si.ID, Quantity: 4, Idempotency: key}
	first, err := w.svc.AddRestockLine(w.ctx(w.owner), in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.AddRestockLine(w.ctx(w.owner), in)
	if err != nil || again.Line != first.Line || len(w.repo.RestockLines()) != 1 {
		t.Fatalf("replay = %+v, %v (%d lines), want the same line", again, err, len(w.repo.RestockLines()))
	}
	if err := w.svc.RemoveRestockLine(w.ctx(w.owner), first.Line); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.AddRestockLine(w.ctx(w.owner), in); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("replay after the removal: err = %v, want ErrLineClosed", err)
	}
	// A key that made something else is a reused key.
	other := w.key()
	remember(t, w, other, "not-a-line")
	if _, err := w.svc.AddRestockLine(w.ctx(w.owner), apppurchasing.RestockInput{StockItem: si.ID, Quantity: 1, Idempotency: other}); !errors.Is(err, appshared.ErrIdempotencyKeyReused) {
		t.Errorf("a key of something else: err = %v, want ErrIdempotencyKeyReused", err)
	}
}

func TestRemoveRestockLine(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 0)
	v := w.mustRestock(si, 3)
	if err := w.svc.RemoveRestockLine(w.ctx(w.staff), v.Line); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff: err = %v, want ErrForbidden", err)
	}
	if err := w.svc.RemoveRestockLine(w.ctx(w.admin), v.Line); err != nil {
		t.Fatal(err)
	}
	got := w.repo.RestockLines()
	if len(got) != 1 || got[0].Status != purchasing.LineCancelled || got[0].CancelReason != purchasing.CancelRemoved {
		t.Errorf("stored = %+v, want the line cancelled as removed, not deleted", got)
	}
	if err := w.svc.RemoveRestockLine(w.ctx(w.owner), v.Line); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("removing twice: err = %v, want ErrLineClosed", err)
	}
	if tb, err := w.svc.ToBuy(w.ctx(w.owner)); err != nil || len(tb.Suppliers) != 0 {
		t.Errorf("to buy after the removal = %+v, %v, want nothing", tb, err)
	}
	// The stock item can be restocked again.
	w.mustRestock(si, 8)

	// A sent line is the supplier's now.
	sent := w.mustRestock(w.stockItem("Parafuso", 0), 10)
	if _, err := w.sendMixed(w.owner, nil, sent.Line); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.RemoveRestockLine(w.ctx(w.owner), sent.Line); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("removing a sent line: err = %v, want ErrLineClosed", err)
	}
	// An order's line is no restock line, and neither is an unknown id.
	_, items := w.order(231, bought{name: "Banco de couro", qty: 1})
	order := w.send(w.owner, items[0]).SupplierOrder
	for name, id := range map[string]shared.PurchaseLineID{"an order line": order.Lines[0].ID, "an unknown line": shared.PurchaseLineID(w.ids.NewID())} {
		if err := w.svc.RemoveRestockLine(w.ctx(w.owner), id); !errors.Is(err, purchasing.ErrLineNotFound) {
			t.Errorf("%s: err = %v, want ErrLineNotFound", name, err)
		}
	}
}

func TestToBuy_ShowsRestockLinesBySupplier(t *testing.T) {
	w := newWorld(t)
	other := apppurchasing.SupplierContact{ID: shared.SupplierID(w.ids.NewID()), Name: "Ferragens Sul", Phone: supplierPhone}
	w.suppliers.Add(other)
	w.order(231, bought{name: "Banco de couro", qty: 1})
	w.mustRestock(w.stockItem("Dobradiça", 3_500), 40)
	w.mustRestock(w.stockItemOf(other, "Parafuso", 0), 500) // a supplier with nothing else to buy

	tb, err := w.svc.ToBuy(w.ctx(w.owner))
	if err != nil || len(tb.Suppliers) != 2 {
		t.Fatalf("to buy = %+v, %v", tb, err)
	}
	couros, ferragens := tb.Suppliers[0], tb.Suppliers[1]
	if couros.Name != "Couros Paulista" || len(couros.Items) != 1 || len(couros.RestockLines) != 1 ||
		couros.RestockLines[0].Name != "Dobradiça" || couros.RestockLines[0].Quantity != 40 || couros.RestockLines[0].Cost == nil {
		t.Errorf("first supplier = %+v", couros)
	}
	if ferragens.Name != "Ferragens Sul" || ferragens.Phone != supplierPhone || len(ferragens.Items) != 0 || len(ferragens.RestockLines) != 1 ||
		ferragens.RestockLines[0].SupplierName != "Ferragens Sul" {
		t.Errorf("a supplier with only a restock line = %+v", ferragens)
	}
}

func TestRestockLine_CostOwnerOnly(t *testing.T) {
	w := newWorld(t)
	v := w.mustRestock(w.stockItem("Dobradiça", 3_500), 40)
	sent, err := w.sendMixed(w.owner, nil, v.Line)
	if err != nil {
		t.Fatal(err)
	}
	price := apppurchasing.PaidPricesInput{ID: sent.SupplierOrder.ID, Version: sent.SupplierOrder.Version, Prices: []apppurchasing.LinePrice{{Line: v.Line, Cents: 3_900}}}
	if _, err := w.svc.RecordPaidPrices(w.ctx(w.owner), price); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		who  shared.Principal
		cost bool
	}{{w.owner, true}, {w.admin, false}} {
		tb, err := w.svc.ToBuy(w.ctx(c.who))
		if err != nil {
			t.Fatal(err)
		}
		if len(tb.Suppliers) != 0 {
			t.Fatalf("a sent line is still to buy: %+v", tb)
		}
		so, err := w.svc.SupplierOrder(w.ctx(c.who), sent.SupplierOrder.ID)
		if err != nil || len(so.RestockLines) != 1 || len(so.Lines) != 0 {
			t.Fatalf("supplier order = %+v, %v, want the restock line apart", so, err)
		}
		l := so.RestockLines[0]
		if (l.Cost != nil) != c.cost || (l.Paid != nil) != c.cost {
			t.Errorf("%s sees cost %v and paid %v, want them: %v", c.who.Role(), l.Cost, l.Paid, c.cost)
		}
		if c.cost && (l.Cost.Cents() != 3_500 || l.Paid.Cents() != 3_900) {
			t.Errorf("owner's cost %v and paid %v", l.Cost, l.Paid)
		}
	}
	// Pending lines hide the cost from an admin in "A comprar" too.
	w.mustRestock(w.stockItem("Parafuso", 100), 5)
	tb, err := w.svc.ToBuy(w.ctx(w.admin))
	if err != nil || tb.Suppliers[0].RestockLines[0].Cost != nil {
		t.Errorf("an admin's ToBuy shows a restock cost: %+v, %v", tb, err)
	}
}

func TestSend_MixesRestockAndOrderLines(t *testing.T) {
	w := newWorld(t)
	orderID, items := w.order(231, bought{name: "Dobradiça", qty: 3}, bought{name: "Banco de couro", qty: 1})
	hinge := w.stockItem("Dobradiça", 3_500) // the same catalog item as the order's
	line := w.mustRestock(hinge, 20)
	extra := w.mustRestock(w.stockItem("Parafuso", 0), 100)

	pick := apppurchasing.PickInput{Supplier: w.supplier.ID, OrderItems: items, RestockLines: []shared.PurchaseLineID{line.Line, extra.Line}}
	text, err := w.svc.Preview(w.ctx(w.owner), pick)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(w.repo.RestockLines()); n != 2 {
		t.Fatalf("Preview changed the restock lines: %d", n)
	}
	v, err := w.sendMixed(w.admin, items, line.Line, extra.Line)
	if err != nil {
		t.Fatal(err)
	}
	if v.Text != text {
		t.Errorf("sent text differs from the preview:\n%s\n%s", v.Text, text)
	}
	want := "Olá, Couros Paulista! Aqui é da Alta RPM.\nPedido de compra C-0001:\n• 23× Dobradiça\n• 1× Banco de couro\n• 100× Parafuso\nPode me confirmar a data de entrega?"
	if v.Text != want {
		t.Errorf("text = %q\nwant %q", v.Text, want)
	}
	for _, secret := range maria.fields() {
		if strings.Contains(v.Text, secret) || strings.Contains(v.WhatsAppURL, strings.ReplaceAll(secret, " ", "%20")) {
			t.Errorf("the message carries %q", secret)
		}
	}
	so := v.SupplierOrder
	if len(so.Lines) != 2 || len(so.RestockLines) != 2 || so.Total != 4 || so.State != purchasing.StateSent {
		t.Fatalf("supplier order = %+v", so)
	}
	if so.RestockLines[0].ID != line.Line || so.RestockLines[0].Status != purchasing.LineSent || so.RestockLines[0].Quantity != 20 {
		t.Errorf("restock line = %+v", so.RestockLines[0])
	}
	if got := w.itemStatus(orderID, items[0]); got != order.ItemSentToSupplier {
		t.Errorf("order item = %s, want sent_to_supplier", got)
	}
	if n := len(pendingOf(t, w)); n != 0 {
		t.Errorf("%d lines still pending after the send", n)
	}
	// Both kinds are open lines now: a notice cannot be made of a restock
	// line, and the pedido is in Enviadas.
	if ns, err := w.svc.Notices(w.ctx(w.owner)); err != nil || len(ns) != 0 {
		t.Errorf("notices = %+v, %v, want none", ns, err)
	}
	if page, err := w.svc.SupplierOrders(w.ctx(w.owner), true, shared.PageRequest{}); err != nil || len(page.Items) != 1 || page.Items[0].Total != 4 {
		t.Errorf("open supplier orders = %+v, %v", page, err)
	}
}

func pendingOf(t *testing.T, w *world) []purchasing.LineRecord {
	t.Helper()
	var out []purchasing.LineRecord
	for _, l := range w.repo.RestockLines() {
		if l.Status == purchasing.LinePending {
			out = append(out, l)
		}
	}
	return out
}

func TestSend_RestockOnlyAndRefusals(t *testing.T) {
	w := newWorld(t)
	line := w.mustRestock(w.stockItem("Dobradiça", 0), 7)
	v, err := w.sendMixed(w.owner, nil, line.Line)
	if err != nil || len(v.SupplierOrder.RestockLines) != 1 || len(v.SupplierOrder.Lines) != 0 {
		t.Fatalf("a restock-only send = %+v, %v", v, err)
	}
	if w.items.Moves() != 0 {
		t.Errorf("%d item moves for a restock line", w.items.Moves())
	}
	// It was taken: sending it again, or a removed one, is "not to buy".
	if _, err := w.sendMixed(w.owner, nil, line.Line); !errors.Is(err, apppurchasing.ErrItemNotToBuy) {
		t.Errorf("sending a sent line: err = %v, want ErrItemNotToBuy", err)
	}
	gone := w.mustRestock(w.stockItem("Parafuso", 0), 1)
	if err := w.svc.RemoveRestockLine(w.ctx(w.owner), gone.Line); err != nil {
		t.Fatal(err)
	}
	if _, err := w.sendMixed(w.owner, nil, gone.Line); !errors.Is(err, apppurchasing.ErrItemNotToBuy) {
		t.Errorf("sending a removed line: err = %v, want ErrItemNotToBuy", err)
	}
	// Another supplier's line is not this pick's.
	other := apppurchasing.SupplierContact{ID: shared.SupplierID(w.ids.NewID()), Name: "Ferragens Sul", Phone: supplierPhone}
	w.suppliers.Add(other)
	theirs := w.mustRestock(w.stockItemOf(other, "Pedal", 0), 1)
	if _, err := w.sendMixed(w.owner, nil, theirs.Line); !errors.Is(err, apppurchasing.ErrItemNotToBuy) {
		t.Errorf("another supplier's line: err = %v, want ErrItemNotToBuy", err)
	}
	if _, err := w.sendMixed(w.owner, nil, theirs.Line, theirs.Line); err == nil {
		t.Error("the same pick twice succeeded")
	}
	if _, err := w.sendMixed(w.owner, nil); !errors.Is(err, purchasing.ErrEmptyPick) {
		t.Errorf("an empty pick: err = %v, want ErrEmptyPick", err)
	}
	if n := len(pendingOf(t, w)); n != 1 {
		t.Errorf("%d pending lines after the refusals, want the other supplier's", n)
	}
}

func TestToReceive_ListsRestockLines(t *testing.T) {
	w := newWorld(t)
	sentLine := w.mustRestock(w.stockItem("Dobradiça", 0, tamanhoM), 12)
	if _, err := w.sendMixed(w.owner, nil, sentLine.Line); err != nil {
		t.Fatal(err)
	}
	pending := w.mustRestock(w.stockItem("Parafuso", 0), 300)

	v, err := w.svc.ToReceive(w.ctx(w.staff))
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Groups) != 1 || len(v.Groups[0].Lines) != 0 || len(v.Groups[0].RestockLines) != 1 {
		t.Fatalf("groups = %+v, want one group with a restock line", v.Groups)
	}
	g := v.Groups[0].RestockLines[0]
	if g.Line != sentLine.Line || g.Name != "Dobradiça" || g.Quantity != 12 || g.StockItem != sentLine.StockItem || len(g.Choices) != 1 {
		t.Errorf("group restock line = %+v", g)
	}
	if len(v.RestockToBuy) != 1 || v.RestockToBuy[0].Line != pending.Line || v.RestockToBuy[0].Quantity != 300 {
		t.Errorf("restock to buy = %+v, want the pending line", v.RestockToBuy)
	}
}

func TestReceive_RestockOkAddsStock(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 3_500, tamanhoM)
	line := w.mustRestock(si, 12)
	sent, err := w.sendMixed(w.owner, nil, line.Line)
	if err != nil {
		t.Fatal(err)
	}

	v, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(line.Line, purchasing.CheckOK, "")}})
	if err != nil {
		t.Fatal(err)
	}
	got := w.stock.Received()
	if len(got) != 1 || got[0].CatalogItem != si.CatalogItem || got[0].Quantity != 12 || got[0].Ref != "C-0001" ||
		len(got[0].Choices) != 1 || got[0].Choices[0] != tamanhoM.ChoiceID {
		t.Fatalf("stock receipts = %+v, want 12 units of the item with its choice, from C-0001", got)
	}
	if len(v.Entries) != 0 || len(v.RestockEntries) != 1 || v.RestockEntries[0].Check != purchasing.CheckOK ||
		v.RestockEntries[0].StockItem != si.ID || v.RestockEntries[0].Name != "Dobradiça" {
		t.Errorf("entries = %+v, restock entries = %+v", v.Entries, v.RestockEntries)
	}
	if len(v.ToStock) != 1 || v.ToStock[0] != (apppurchasing.ToStockView{StockItem: si.ID, Name: "Dobradiça", Quantity: 12}) {
		t.Errorf("to stock = %+v", v.ToStock)
	}
	if len(v.BackToBuy) != 0 || len(v.CompletedOrders) != 0 || len(w.repo.RestockLines()) != 0 {
		t.Errorf("a restock receipt touched orders or made lines: %+v", v)
	}
	so, err := w.svc.SupplierOrder(w.ctx(w.owner), sent.SupplierOrder.ID)
	if err != nil || so.State != purchasing.StateReceived || so.RestockLines[0].Status != purchasing.LineReceived {
		t.Errorf("supplier order = %+v, %v, want it received", so, err)
	}
	// A replay answers the same receipt without a second movement.
	in := apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(line.Line, purchasing.CheckOK, "")}, Idempotency: w.key()}
	third := w.stockItem("Parafuso", 0)
	w2 := w.mustRestock(third, 3)
	if _, err := w.sendMixed(w.owner, nil, w2.Line); err != nil {
		t.Fatal(err)
	}
	in.Entries = []apppurchasing.ReceiptEntryInput{entry(w2.Line, purchasing.CheckOK, "")}
	if _, err := w.svc.Receive(w.ctx(w.staff), in); err != nil {
		t.Fatal(err)
	}
	again, err := w.svc.Receive(w.ctx(w.staff), in)
	if err != nil || len(again.ToStock) != 1 || again.ToStock[0].Quantity != 3 || len(w.stock.Received()) != 2 {
		t.Errorf("replay = %+v, %v (%d movements), want the same receipt and one movement", again, err, len(w.stock.Received()))
	}
}

func TestReceive_RestockOkRollsBackWithTheReceipt(t *testing.T) {
	w := newWorld(t)
	line := w.mustRestock(w.stockItem("Dobradiça", 0), 12)
	order1, items := w.order(231, bought{name: "Banco de couro", qty: 1})
	orderLine := w.send(w.owner, items[0]).SupplierOrder.Lines[0]
	if _, err := w.sendMixed(w.owner, nil, line.Line); err != nil {
		t.Fatal(err)
	}
	// The order context fails after the stock was written: all is undone.
	w.items.Fail(errors.New("order context down"))
	_, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{
		entry(line.Line, purchasing.CheckOK, ""), entry(orderLine.ID, purchasing.CheckOK, ""),
	}})
	w.items.Fail(nil)
	if err == nil {
		t.Fatal("the receipt succeeded with the order context down")
	}
	if n := len(w.stock.Received()); n != 0 {
		t.Errorf("%d stock movements stayed after the rollback", n)
	}
	if w.repo.Receipts() != 0 || w.itemStatus(order1, items[0]) != order.ItemSentToSupplier {
		t.Error("the receipt or the item move stayed after the rollback")
	}
	// Estoque turned off: the receipt is refused whole, and nothing is saved.
	w.stock.SetEnabled(false)
	_, err = w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(line.Line, purchasing.CheckOK, "")}})
	if !errors.Is(err, shared.ErrConflict) || w.repo.Receipts() != 0 {
		t.Errorf("Estoque off: err = %v (%d receipts), want a conflict and nothing saved", err, w.repo.Receipts())
	}
}

func TestReceive_RestockDefectReplaces(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 3_500, tamanhoM)
	line := w.mustRestock(si, 12)
	if _, err := w.sendMixed(w.owner, nil, line.Line); err != nil {
		t.Fatal(err)
	}

	v, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(line.Line, purchasing.CheckDefective, "Empenadas")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(w.stock.Received()) != 0 || len(v.ToStock) != 0 {
		t.Errorf("a defect went into the stock: %+v %+v", w.stock.Received(), v.ToStock)
	}
	if len(v.RestockEntries) != 1 || v.RestockEntries[0].Check != purchasing.CheckDefective || len(v.BackToBuy) != 0 {
		t.Errorf("view = %+v", v)
	}
	pending := pendingOf(t, w)
	if len(pending) != 1 || pending[0].Item.StockItem != si.ID || pending[0].Item.Quantity != 12 || pending[0].Supplier != w.supplier.ID ||
		len(pending[0].Item.Choices) != 1 || pending[0].ID == line.Line {
		t.Fatalf("pending = %+v, want a new line of 12 for the same stock item and supplier", pending)
	}
	tb, err := w.svc.ToBuy(w.ctx(w.owner))
	if err != nil || len(tb.Suppliers) != 1 || len(tb.Suppliers[0].RestockLines) != 1 || tb.Suppliers[0].RestockLines[0].Quantity != 12 {
		t.Fatalf("to buy = %+v, %v, want the replacement in A comprar", tb, err)
	}

	// The replacement is sent, and a new restock line of the same stock
	// item waits; a defect of the sent one adds its quantity to the pending.
	if _, err := w.sendMixed(w.owner, nil, pending[0].ID); err != nil {
		t.Fatal(err)
	}
	w.mustRestock(si, 5)
	if _, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(pending[0].ID, purchasing.CheckDefective, "Quebrada")}}); err != nil {
		t.Fatal(err)
	}
	pending = pendingOf(t, w)
	if len(pending) != 1 || pending[0].Item.Quantity != 17 {
		t.Errorf("pending after a second defect = %+v, want one line of 5 + 12", pending)
	}
}

func TestReceive_RestockAtTheCounter(t *testing.T) {
	w := newWorld(t)
	si := w.stockItem("Dobradiça", 0, tamanhoM)
	line := w.mustRestock(si, 6)
	v, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(line.Line, purchasing.CheckOK, "")}})
	if err != nil {
		t.Fatal(err)
	}
	got := w.stock.Received()
	if len(got) != 1 || got[0].Quantity != 6 || got[0].Ref != "" || len(v.ToStock) != 1 || len(v.RestockEntries) != 1 {
		t.Fatalf("received %+v, view %+v, want 6 units with no pedido de compra", got, v)
	}
	if n := len(pendingOf(t, w)); n != 0 {
		t.Errorf("%d pending lines after the counter receipt", n)
	}
	// A defect at the counter makes a replacement; receiving a removed line is refused.
	again := w.mustRestock(si, 4)
	if _, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(again.Line, purchasing.CheckDefective, "Quebrada")}}); err != nil {
		t.Fatal(err)
	}
	if p := pendingOf(t, w); len(p) != 1 || p[0].Item.Quantity != 4 || p[0].ID == again.Line {
		t.Errorf("pending after a counter defect = %+v, want a replacement of 4", p)
	}
	gone := w.mustRestockOf(t, "Parafuso")
	if err := w.svc.RemoveRestockLine(w.ctx(w.owner), gone); err != nil {
		t.Fatal(err)
	}
	if _, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(gone, purchasing.CheckOK, "")}}); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("receiving a removed line: err = %v, want ErrLineClosed", err)
	}
	if _, err := w.receive(w.staff, apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{entry(shared.PurchaseLineID(w.ids.NewID()), purchasing.CheckOK, "")}}); !errors.Is(err, purchasing.ErrLineNotFound) {
		t.Errorf("an unknown line: err = %v, want ErrLineNotFound", err)
	}
}

func (w *world) mustRestockOf(t *testing.T, name string) shared.PurchaseLineID {
	t.Helper()
	return w.mustRestock(w.stockItem(name, 0), 1).Line
}

// notice makes a sent line of an order a notice, "Avisar o fornecedor": the
// order is cancelled, or its item changes quantity.
func noticeLine(t *testing.T, w *world, reason purchasing.NoticeReason) (shared.OrderID, shared.OrderItemID, apppurchasing.PurchaseLineView) {
	t.Helper()
	orderID, items := w.order(231, bought{name: "Banco de couro", qty: 2})
	line := w.send(w.owner, items[0]).SupplierOrder.Lines[0]
	switch reason {
	case purchasing.NoticeOrderCancelled:
		w.items.Cancel(orderID)
	case purchasing.NoticeItemChanged:
		w.items.SetQuantity(orderID, items[0], 5)
	case purchasing.NoticeItemRemoved:
		w.items.RemoveItem(orderID, items[0])
	}
	return orderID, items[0], line
}

func TestToReceive_OffersKeepInStockForANoticeTheStockTakes(t *testing.T) {
	w := newWorld(t)
	_, _, line := noticeLine(t, w, purchasing.NoticeOrderCancelled)
	_, otherItems := w.order(232, bought{name: "Pedal", qty: 1})
	fine := w.send(w.owner, otherItems[0]).SupplierOrder.Lines[0]

	find := func() map[shared.PurchaseLineID]apppurchasing.ToReceiveLineView {
		v, err := w.svc.ToReceive(w.ctx(w.staff))
		if err != nil {
			t.Fatal(err)
		}
		out := map[shared.PurchaseLineID]apppurchasing.ToReceiveLineView{}
		for _, g := range v.Groups {
			for _, l := range g.Lines {
				out[l.Line] = l
			}
		}
		return out
	}
	got := find()
	if got[line.ID].Notice != purchasing.NoticeOrderCancelled || got[line.ID].KeepInStockAllowed {
		t.Errorf("a notice the stock does not take = %+v, want the notice and no offer", got[line.ID])
	}
	if got[fine.ID].Notice != "" || got[fine.ID].KeepInStockAllowed {
		t.Errorf("a line still needed = %+v, want no notice", got[fine.ID])
	}
	w.stock.Accept(w.catalog["Banco de couro"], true)
	w.stock.Accept(w.catalog["Pedal"], true)
	got = find()
	if !got[line.ID].KeepInStockAllowed || got[fine.ID].KeepInStockAllowed {
		t.Errorf("with the stock taking both: notice %+v, other %+v; want the offer on the notice only", got[line.ID], got[fine.ID])
	}
	w.stock.SetEnabled(false)
	if find()[line.ID].KeepInStockAllowed {
		t.Error("offered with Estoque off")
	}
}

func TestReceive_KeepInStock(t *testing.T) {
	keep := func(line shared.PurchaseLineID) apppurchasing.ReceiptInput {
		e := entry(line, purchasing.CheckOK, "")
		e.KeepInStock = true
		return apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{e}}
	}
	t.Run("a cancelled order's line goes into the stock", func(t *testing.T) {
		w := newWorld(t)
		_, _, line := noticeLine(t, w, purchasing.NoticeOrderCancelled)
		w.stock.Accept(w.catalog["Banco de couro"], true)
		in := keep(line.ID)
		in.Idempotency = w.key()
		v, err := w.receive(w.staff, in)
		if err != nil {
			t.Fatal(err)
		}
		// A replay writes nothing again and answers the entry, without the
		// kept line's ToStock, which nothing stored records (see Receive).
		again, err := w.receive(w.staff, in)
		if err != nil || len(again.Entries) != 1 || again.Entries[0].Check != purchasing.CheckOK || len(again.ToStock) != 0 {
			t.Errorf("replay = %+v, %v; want the entry and no ToStock", again, err)
		}
		got := w.stock.Received()
		if len(got) != 1 || got[0].Quantity != 2 || got[0].CatalogItem != w.catalog["Banco de couro"] || got[0].Ref != "C-0001" {
			t.Fatalf("stock receipts = %+v, want the line's 2 units from C-0001", got)
		}
		if len(v.ToStock) != 1 || v.ToStock[0].Quantity != 2 || v.ToStock[0].Name != "Banco de couro" || !v.ToStock[0].Kept || len(v.Entries) != 1 {
			t.Errorf("view = %+v", v)
		}
		if w.items.Moves() != 1 { // only the send: the cancelled order's item was never moved
			t.Errorf("%d moves, want only the send's", w.items.Moves())
		}
	})
	t.Run("a changed item goes back to A comprar", func(t *testing.T) {
		w := newWorld(t)
		orderID, item, line := noticeLine(t, w, purchasing.NoticeItemChanged)
		w.stock.Accept(w.catalog["Banco de couro"], true)
		v, err := w.receive(w.staff, keep(line.ID))
		if err != nil {
			t.Fatal(err)
		}
		if got := w.itemStatus(orderID, item); got != order.ItemToBuy {
			t.Errorf("item = %s, want back in to_buy, as resolving does", got)
		}
		if len(v.BackToBuy) != 1 || v.BackToBuy[0].OrderItem != item || len(v.CompletedOrders) != 0 {
			t.Errorf("back to buy = %+v, completed = %+v", v.BackToBuy, v.CompletedOrders)
		}
		if got := w.stock.Received(); len(got) != 1 || got[0].Quantity != 2 {
			t.Errorf("stock receipts = %+v, want the line's own 2 units, not the order's 5", got)
		}
		tb, err := w.svc.ToBuy(w.ctx(w.owner))
		if err != nil || len(tb.Suppliers) != 1 || len(tb.Suppliers[0].Items) != 1 || tb.Suppliers[0].Items[0].Quantity != 5 {
			t.Errorf("to buy = %+v, %v, want the item as the order has it now", tb, err)
		}
	})
	t.Run("a removed item's line goes into the stock", func(t *testing.T) {
		w := newWorld(t)
		_, _, line := noticeLine(t, w, purchasing.NoticeItemRemoved)
		w.stock.Accept(w.catalog["Banco de couro"], true)
		if _, err := w.receive(w.staff, keep(line.ID)); err != nil || len(w.stock.Received()) != 1 {
			t.Errorf("err = %v, %d receipts", err, len(w.stock.Received()))
		}
	})
	refused := map[string]func(t *testing.T, w *world) apppurchasing.ReceiptInput{
		"a line still needed": func(t *testing.T, w *world) apppurchasing.ReceiptInput {
			_, items := w.order(231, bought{name: "Banco de couro", qty: 1})
			w.stock.Accept(w.catalog["Banco de couro"], true)
			return keep(w.send(w.owner, items[0]).SupplierOrder.Lines[0].ID)
		},
		"an item the stock does not take": func(t *testing.T, w *world) apppurchasing.ReceiptInput {
			_, _, line := noticeLine(t, w, purchasing.NoticeOrderCancelled)
			return keep(line.ID)
		},
		"Estoque off": func(t *testing.T, w *world) apppurchasing.ReceiptInput {
			_, _, line := noticeLine(t, w, purchasing.NoticeOrderCancelled)
			w.stock.Accept(w.catalog["Banco de couro"], true)
			w.stock.SetEnabled(false)
			return keep(line.ID)
		},
		"a defect": func(t *testing.T, w *world) apppurchasing.ReceiptInput {
			_, _, line := noticeLine(t, w, purchasing.NoticeOrderCancelled)
			w.stock.Accept(w.catalog["Banco de couro"], true)
			in := keep(line.ID)
			in.Entries[0].Check, in.Entries[0].Note = purchasing.CheckDefective, "Rasgado"
			return in
		},
		"an item bought at the counter": func(t *testing.T, w *world) apppurchasing.ReceiptInput {
			_, items := w.order(231, bought{name: "Banco de couro", qty: 1})
			w.stock.Accept(w.catalog["Banco de couro"], true)
			return apppurchasing.ReceiptInput{Entries: []apppurchasing.ReceiptEntryInput{{OrderItem: items[0], Check: purchasing.CheckOK, KeepInStock: true}}}
		},
		"a restock line": func(t *testing.T, w *world) apppurchasing.ReceiptInput {
			line := w.mustRestock(w.stockItem("Dobradiça", 0), 3)
			w.stock.Accept(w.catalog["Dobradiça"], true)
			if _, err := w.sendMixed(w.owner, nil, line.Line); err != nil {
				t.Fatal(err)
			}
			return keep(line.Line)
		},
	}
	for name, setup := range refused {
		t.Run("is refused for "+name, func(t *testing.T) {
			w := newWorld(t)
			in := setup(t, w)
			if _, err := w.receive(w.staff, in); !errors.Is(err, apppurchasing.ErrCannotKeepInStock) || !errors.Is(err, shared.ErrConflict) {
				t.Errorf("err = %v, want ErrCannotKeepInStock", err)
			}
			if len(w.stock.Received()) != 0 || w.repo.Receipts() != 0 {
				t.Errorf("a refused entry stored something: %d movements, %d receipts", len(w.stock.Received()), w.repo.Receipts())
			}
		})
	}
	t.Run("is refused with no Stock wired", func(t *testing.T) {
		w := newWorld(t)
		_, _, line := noticeLine(t, w, purchasing.NoticeOrderCancelled)
		d := w.deps()
		d.Stock = nil
		svc, err := apppurchasing.NewService(d)
		if err != nil {
			t.Fatal(err)
		}
		in := keep(line.ID)
		in.Idempotency = w.key()
		if _, err := svc.Receive(w.ctx(w.staff), in); !errors.Is(err, apppurchasing.ErrCannotKeepInStock) {
			t.Errorf("err = %v, want ErrCannotKeepInStock", err)
		}
	})
}

func TestRemoveRestockLine_OfAnotherStoreIsNotFound(t *testing.T) {
	w := newWorld(t)
	line := w.mustRestock(w.stockItem("Dobradiça", 0), 3)
	other := testkit.Staff(t, shared.TenantID(w.ids.NewID()), shared.RoleOwner)
	if err := w.svc.RemoveRestockLine(w.ctx(other), line.Line); !errors.Is(err, purchasing.ErrLineNotFound) {
		t.Errorf("another store's owner: err = %v, want ErrLineNotFound", err)
	}
	if got := pendingOf(t, w); len(got) != 1 {
		t.Errorf("the line is gone: %+v", got)
	}
}

// TestToBuy_MarksAShortStockItem: a stock item the stock could not hold is
// "Sem estoque" next to its order; a plain bought item is not.
func TestToBuy_MarksAShortStockItem(t *testing.T) {
	w := newWorld(t)
	short, plain := shared.OrderItemID(w.ids.NewID()), shared.OrderItemID(w.ids.NewID())
	id := shared.OrderID(w.ids.NewID())
	w.items.AddOrder(apppurchasing.OrderFacts{Order: id, Number: "P-0231", ArrivalLimit: w.today.AddDays(17)}, true,
		fake.Item{Mode: catalog.ModeStock, Stock: order.StockOutOfStock, CatalogItem: shared.ItemID(w.ids.NewID()),
			Facts: apppurchasing.OrderItemFacts{Item: short, Status: order.ItemToBuy, Name: "Dobradiça", Quantity: 2,
				Supplier: w.supplier.ID, SupplierName: w.supplier.Name}},
		fake.Item{CatalogItem: shared.ItemID(w.ids.NewID()),
			Facts: apppurchasing.OrderItemFacts{Item: plain, Bought: true, Status: order.ItemToBuy, Name: "Banco de couro", Quantity: 1,
				Supplier: w.supplier.ID, SupplierName: w.supplier.Name}},
	)
	v, err := w.svc.ToBuy(w.ctx(w.admin))
	if err != nil {
		t.Fatal(err)
	}
	got := map[shared.OrderItemID]bool{}
	for _, s := range v.Suppliers {
		for _, it := range s.Items {
			got[it.OrderItem] = it.OutOfStock
		}
	}
	if len(got) != 2 || !got[short] || got[plain] {
		t.Errorf("Sem estoque = %v, want only the short stock item", got)
	}
}
