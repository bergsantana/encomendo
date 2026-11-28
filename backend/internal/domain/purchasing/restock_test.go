package purchasing_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// restockItem is an item bought for the stock: a stock item, no order.
func restockItem(name string, qty int, choices ...purchasing.Choice) purchasing.Item {
	return purchasing.Item{
		StockItem: shared.StockItemID(testkit.NextID()), CatalogItem: shared.ItemID(testkit.NextID()),
		Name: name, Quantity: qty, Choices: choices,
	}
}

func newRestock(t *testing.T, it purchasing.Item) purchasing.Line {
	t.Helper()
	l, err := purchasing.NewRestockLine(purchasing.RestockSpec{ID: lineID(), Supplier: shared.SupplierID(testkit.NextID()), Item: it})
	if err != nil {
		t.Fatalf("NewRestockLine: %v", err)
	}
	return l
}

func TestNewRestockLine(t *testing.T) {
	t.Parallel()
	supplier := shared.SupplierID(testkit.NextID())
	t.Run("is pending, on no supplier order, for the stock", func(t *testing.T) {
		t.Parallel()
		it := restockItem("Dobradiça", 12, choice("Tamanho", "M"))
		l, err := purchasing.NewRestockLine(purchasing.RestockSpec{ID: lineID(), Supplier: supplier, Item: it})
		if err != nil {
			t.Fatal(err)
		}
		if l.Status() != purchasing.LinePending || !l.SupplierOrder().IsZero() || l.Supplier() != supplier || !l.Restock() {
			t.Errorf("line = %v on %v for %v (restock %v), want pending, on none, for the supplier", l.Status(), l.SupplierOrder(), l.Supplier(), l.Restock())
		}
		if l.Status().Open() {
			t.Error("a pending line is open: only sent and in transit are")
		}
		if l.Item().Quantity != 12 || l.Item().StockItem != it.StockItem || len(l.Item().Choices) != 1 {
			t.Errorf("item = %+v, want what was given", l.Item())
		}
		if again, err := purchasing.RestoreLine(l.Record()); err != nil || again.ID() != l.ID() {
			t.Errorf("RestoreLine of its own record = %v, %v", again, err)
		}
	})
	for name, c := range map[string]struct {
		qty   int
		field string
	}{
		"0 units":      {0, "item.quantity"},
		"10000 units":  {10000, "item.quantity"},
		"a blank name": {1, "item.name"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			t.Parallel()
			it := restockItem("Dobradiça", c.qty)
			if c.field == "item.name" {
				it.Name = "  "
			}
			_, err := purchasing.NewRestockLine(purchasing.RestockSpec{ID: lineID(), Supplier: supplier, Item: it})
			if !errors.Is(err, shared.ErrInvalid) || fieldOf(t, err) != c.field {
				t.Errorf("err = %v, want a validation error on %s", err, c.field)
			}
		})
	}
	t.Run("takes 9999 units, where an order line stops at 99", func(t *testing.T) {
		t.Parallel()
		newRestock(t, restockItem("Parafuso", 9999))
		it := item("Banco", 100)
		if _, err := purchasing.Send(sendOf(t, it).spec); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("an order line of 100: err = %v, want ErrInvalid", err)
		}
	})
	t.Run("needs a stock item, no order, and a supplier", func(t *testing.T) {
		t.Parallel()
		forOrder := item("Banco", 1)
		both := restockItem("Dobradiça", 1)
		both.Order = shared.OrderID(testkit.NextID())
		for name, s := range map[string]purchasing.RestockSpec{
			"an order item":      {ID: lineID(), Supplier: supplier, Item: forOrder},
			"an order and stock": {ID: lineID(), Supplier: supplier, Item: both},
			"no supplier":        {ID: lineID(), Item: restockItem("Dobradiça", 1)},
			"no id":              {Supplier: supplier, Item: restockItem("Dobradiça", 1)},
		} {
			if _, err := purchasing.NewRestockLine(s); err == nil || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("%s: err = %v, want a caller bug (not input error)", name, err)
			}
		}
	})
}

func TestRestoreLine_PendingRules(t *testing.T) {
	t.Parallel()
	l := newRestock(t, restockItem("Dobradiça", 2))
	onOrder := l.Record()
	onOrder.SupplierOrder = shared.SupplierOrderID(testkit.NextID())
	if _, err := purchasing.RestoreLine(onOrder); !errors.Is(err, purchasing.ErrInvalidRecord) {
		t.Errorf("a pending line on a supplier order: err = %v, want ErrInvalidRecord", err)
	}
	orderLine := sent(t, item("Banco", 1)).Lines()[0].Record()
	orderLine.Status = purchasing.LinePending
	if _, err := purchasing.RestoreLine(orderLine); !errors.Is(err, purchasing.ErrInvalidRecord) {
		t.Errorf("a pending order line: err = %v, want ErrInvalidRecord", err)
	}
	orderLine.Status, orderLine.CancelReason = purchasing.LineCancelled, purchasing.CancelRemoved
	if _, err := purchasing.RestoreLine(orderLine); !errors.Is(err, purchasing.ErrInvalidRecord) {
		t.Errorf("an order line cancelled as removed: err = %v, want ErrInvalidRecord", err)
	}
}

func TestSend_WithRestockLines(t *testing.T) {
	t.Parallel()
	t.Run("moves pending restock lines onto the supplier order, with order lines, in order", func(t *testing.T) {
		t.Parallel()
		f := sendOf(t, item("Banco", 2))
		pending := newRestock(t, restockItem("Dobradiça", 40))
		f.spec.Lines = append(f.spec.Lines, purchasing.LineSpec{ID: pending.ID(), Item: pending.Item(), Pending: true})
		o, err := purchasing.Send(f.spec)
		if err != nil {
			t.Fatal(err)
		}
		lines := o.Lines()
		if len(lines) != 2 || lines[1].ID() != pending.ID() || lines[1].Status() != purchasing.LineSent ||
			lines[1].SupplierOrder() != o.ID() || !lines[1].Restock() || lines[0].Restock() {
			t.Fatalf("lines = %+v, want the order line, then the restock line sent on the order", lines)
		}
		if o.State() != purchasing.StateSent || o.Record().Lines[1].Item.StockItem != pending.Item().StockItem {
			t.Errorf("state %v, record %+v", o.State(), o.Record().Lines[1])
		}
	})
	t.Run("a restock line twice is picked twice", func(t *testing.T) {
		t.Parallel()
		f := sendOf(t)
		pending := newRestock(t, restockItem("Dobradiça", 1))
		ls := purchasing.LineSpec{ID: pending.ID(), Item: pending.Item(), Pending: true}
		f.spec.Lines = []purchasing.LineSpec{ls, ls}
		if _, err := purchasing.Send(f.spec); !errors.Is(err, purchasing.ErrItemPickedTwice) {
			t.Errorf("err = %v, want ErrItemPickedTwice", err)
		}
	})
	t.Run("only restock lines go with Pending", func(t *testing.T) {
		t.Parallel()
		f := sendOf(t)
		pending := newRestock(t, restockItem("Dobradiça", 1))
		f.spec.Lines = []purchasing.LineSpec{{ID: pending.ID(), Item: pending.Item()}}
		if _, err := purchasing.Send(f.spec); err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("a restock line not marked pending: err = %v, want a caller bug", err)
		}
		f.spec.Lines = []purchasing.LineSpec{{ID: lineID(), Item: item("Banco", 1), Pending: true}}
		if _, err := purchasing.Send(f.spec); err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("an order line marked pending: err = %v, want a caller bug", err)
		}
	})
	t.Run("a restock line is received like any line, and returns with its check", func(t *testing.T) {
		t.Parallel()
		f := sendOf(t)
		pending := newRestock(t, restockItem("Dobradiça", 6))
		f.spec.Lines = []purchasing.LineSpec{{ID: pending.ID(), Item: pending.Item(), Pending: true}}
		o, err := purchasing.Send(f.spec)
		if err != nil {
			t.Fatal(err)
		}
		got, err := o.Receive(pending.ID(), purchasing.CheckDefective, "Amassada", date(t, "2026-12-03"))
		if err != nil || !got.Restock() || got.Status() != purchasing.LineDefective || got.Item().Quantity != 6 {
			t.Errorf("Receive = %+v, %v, want the restock line defective with its 6 units", got, err)
		}
	})
	t.Run("a restock line is never a notice", func(t *testing.T) {
		t.Parallel()
		f := sendOf(t)
		pending := newRestock(t, restockItem("Dobradiça", 6))
		f.spec.Lines = []purchasing.LineSpec{{ID: pending.ID(), Item: pending.Item(), Pending: true}}
		o, err := purchasing.Send(f.spec)
		if err != nil {
			t.Fatal(err)
		}
		if r, ok := purchasing.NoticeOf(o.Lines()[0], purchasing.OrderSide{ItemRemoved: true, OrderCancelled: true}); ok {
			t.Errorf("a restock line is a notice (%s)", r)
		}
	})
	t.Run("a supplier order restored with a pending line is a broken record", func(t *testing.T) {
		t.Parallel()
		rec := sent(t, item("Banco", 1)).Record()
		rec.Lines[0].Status = purchasing.LinePending
		if _, err := purchasing.Restore(rec); !errors.Is(err, purchasing.ErrInvalidRecord) {
			t.Errorf("err = %v, want ErrInvalidRecord", err)
		}
	})
}

func TestRemovePending(t *testing.T) {
	t.Parallel()
	pending := newRestock(t, restockItem("Dobradiça", 3))
	removed, err := purchasing.RemovePending(pending)
	if err != nil || removed.Status() != purchasing.LineCancelled || removed.CancelReason() != purchasing.CancelRemoved {
		t.Fatalf("RemovePending = %+v, %v, want cancelled as removed", removed, err)
	}
	if pending.Status() != purchasing.LinePending {
		t.Error("RemovePending changed the line it was given")
	}
	for name, l := range map[string]purchasing.Line{
		"a removed line":  removed,
		"a sent line":     sent(t, item("Banco", 1)).Lines()[0],
		"a counter line":  mustCounter(t),
		"a received line": receivedRestock(t),
	} {
		if _, err := purchasing.RemovePending(l); !errors.Is(err, purchasing.ErrLineClosed) {
			t.Errorf("%s: err = %v, want ErrLineClosed", name, err)
		}
	}
}

func mustCounter(t *testing.T) purchasing.Line {
	t.Helper()
	l, err := purchasing.CounterLine(purchasing.CounterSpec{
		ID: lineID(), Supplier: shared.SupplierID(testkit.NextID()), Item: item("Banco", 1),
		Check: purchasing.CheckOK, Today: date(t, "2026-12-02"),
	})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func receivedRestock(t *testing.T) purchasing.Line {
	t.Helper()
	l, err := purchasing.ReceiveAtCounter(newRestock(t, restockItem("Dobradiça", 1)), purchasing.CheckOK, "", date(t, "2026-12-02"))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAddToPending(t *testing.T) {
	t.Parallel()
	pending := newRestock(t, restockItem("Dobradiça", 4, choice("Tamanho", "M")))
	more, err := purchasing.AddToPending(pending, 6)
	if err != nil || more.Item().Quantity != 10 || more.Status() != purchasing.LinePending || len(more.Item().Choices) != 1 {
		t.Fatalf("AddToPending = %+v, %v, want 10 pending with its choices", more.Item(), err)
	}
	if pending.Item().Quantity != 4 {
		t.Errorf("the line it was given changed to %d", pending.Item().Quantity)
	}
	if _, err := purchasing.AddToPending(pending, 9996); fieldOf(t, err) != "quantity" {
		t.Errorf("past 9999: err = %v, want a validation error on quantity", err)
	}
	if _, err := purchasing.AddToPending(pending, 0); fieldOf(t, err) != "quantity" {
		t.Errorf("adding none: err = %v, want a validation error on quantity", err)
	}
	if _, err := purchasing.AddToPending(sent(t, item("Banco", 1)).Lines()[0], 1); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("a sent line: err = %v, want ErrLineClosed (its quantity never changes)", err)
	}
}

func TestReceiveAtCounter(t *testing.T) {
	t.Parallel()
	pending := newRestock(t, restockItem("Dobradiça", 4))
	today := date(t, "2026-12-02")
	ok, err := purchasing.ReceiveAtCounter(pending, purchasing.CheckOK, "ignored", today)
	if err != nil || ok.Status() != purchasing.LineReceived || ok.CheckNote() != "" || ok.ReceivedOn() != today || !ok.SupplierOrder().IsZero() {
		t.Errorf("ok at the counter = %+v, %v, want received today, no note, on no order", ok, err)
	}
	bad, err := purchasing.ReceiveAtCounter(pending, purchasing.CheckDefective, " Quebrada ", today)
	if err != nil || bad.Status() != purchasing.LineDefective || bad.CheckNote() != "Quebrada" {
		t.Errorf("defective at the counter = %+v, %v", bad, err)
	}
	if _, err := purchasing.ReceiveAtCounter(pending, purchasing.CheckDefective, "", today); fieldOf(t, err) != "note" {
		t.Errorf("a defect with no note: err = %v, want a validation error on note", err)
	}
	if _, err := purchasing.ReceiveAtCounter(pending, "maybe", "", today); fieldOf(t, err) != "check" {
		t.Errorf("an unknown check: err = %v, want a validation error on check", err)
	}
	if _, err := purchasing.ReceiveAtCounter(ok, purchasing.CheckOK, "", today); !errors.Is(err, purchasing.ErrLineClosed) {
		t.Errorf("a line already received: err = %v, want ErrLineClosed", err)
	}
}

func TestOrderMessage_RestockLinesAreSummedWithOrderLines(t *testing.T) {
	t.Parallel()
	black := choice("Cor", "Preto")
	hinge := item("Dobradiça", 3, black)
	restock := restockItem("Dobradiça", 20, black)
	restock.CatalogItem = hinge.CatalogItem // the same catalog item and choices
	other := restockItem("Parafuso", 100)
	got := purchasing.OrderMessage(purchasing.MessageFacts{
		Store: "Moto Custom", Supplier: "Ferragens Sul", Number: 3, Items: []purchasing.Item{hinge, restock, other},
	})
	want := "Olá, Ferragens Sul! Aqui é da Moto Custom.\n" +
		"Pedido de compra C-0003:\n" +
		"• 23× Dobradiça (Cor: Preto)\n" +
		"• 100× Parafuso\n" +
		"Pode me confirmar a data de entrega?"
	if got != want {
		t.Errorf("OrderMessage =\n%s\nwant\n%s", got, want)
	}
}

// TestOrderMessage_RestockLinesNeverCarryClientData is the fuzz of the M5
// message with restock lines in the pick: a restock line has no client at
// all, and the order lines beside it still leak none.
func TestOrderMessage_RestockLinesNeverCarryClientData(t *testing.T) {
	t.Parallel()
	secrets := []string{"Maria Aparecida Souza", "(92) 99999-1234", "Rua das Flores, 120", "P-0231", "P-0"}
	items := []purchasing.Item{
		item("Banco de couro", 1, choice("Cor", "Preto")),
		restockItem("Dobradiça", 25, choice("Tamanho", "M")),
	}
	facts := purchasing.MessageFacts{Store: "Moto Custom", Supplier: "Ferragens Sul", Number: 12, Items: items}
	for name, text := range map[string]string{
		"OrderMessage": purchasing.OrderMessage(facts), "TalkMessage": purchasing.TalkMessage(facts), "CancelMessage": purchasing.CancelMessage(facts),
	} {
		for _, s := range secrets {
			if strings.Contains(text, s) {
				t.Errorf("%s carries %q:\n%s", name, s, text)
			}
		}
	}
}

func FuzzOrderMessage_RestockNames(f *testing.F) {
	f.Add("Moto Custom", "Ferragens", "Dobradiça", "Tamanho", "M")
	f.Add("L\u00e9a 5592999991234", "F\n", "Parafuso (G)", "", "")
	f.Add("P-0231", "Maria", "💥", "Cor", "Preto, G")
	f.Fuzz(func(t *testing.T, store, supplier, name, option, label string) {
		restock := purchasing.Item{
			StockItem: shared.StockItemID(testkit.NextID()), CatalogItem: shared.ItemID(testkit.NextID()), Name: name, Quantity: 5,
			Choices: []purchasing.Choice{{Name: option, Label: label}},
		}
		order := purchasing.Item{
			Order: shared.OrderID(testkit.NextID()), OrderItem: shared.OrderItemID(testkit.NextID()),
			CatalogItem: restock.CatalogItem, Name: name, Quantity: 2, Choices: restock.Choices,
		}
		facts := purchasing.MessageFacts{Store: store, Supplier: supplier, Number: 12, Items: []purchasing.Item{order, restock}}
		inputs := strings.Join([]string{store, supplier, name, option, label}, "\x00")
		for _, text := range []string{purchasing.OrderMessage(facts), purchasing.TalkMessage(facts), purchasing.CancelMessage(facts)} {
			if strings.Contains(text, "P-0") && !strings.Contains(inputs, "P-0") {
				t.Fatalf("message made a P-0 out of nothing: %q", text)
			}
			for _, run := range longDigits.FindAllString(text, -1) {
				if !strings.Contains(inputs, run) {
					t.Fatalf("message made the digits %q out of nothing: %q", run, text)
				}
			}
		}
		if !strings.Contains(purchasing.OrderMessage(facts), "7× ") {
			t.Fatalf("the order line (2) and the restock line (5) of one catalog item were not summed: %q", purchasing.OrderMessage(facts))
		}
	})
}
