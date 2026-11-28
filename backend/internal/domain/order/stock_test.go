package order_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// gravacao is an option that adds 2 days and does not split the stock;
// tamanho splits it (ADR 0032).
var (
	gravacaoOpt, gravacaoChoice = shared.OptionID(testkit.NextID()), shared.ChoiceID(testkit.NextID())
	tamanhoOpt, tamanhoChoice   = shared.OptionID(testkit.NextID()), shared.ChoiceID(testkit.NextID())
)

func gravacao(t *testing.T) order.ChosenOption {
	return order.ChosenOption{Option: gravacaoOpt, Choice: gravacaoChoice, Name: "Gravação", Label: "Com nome", ExtraPrice: brl(t, 0), ExtraDays: 2}
}

func tamanho(t *testing.T) order.ChosenOption {
	return order.ChosenOption{Option: tamanhoOpt, Choice: tamanhoChoice, Name: "Tamanho", Label: "M", ExtraPrice: brl(t, 0), SplitsStock: true}
}

// releasedStockOrder is an order of one stock item (10 lead days, options
// tamanho and gravacao) released by the owner on 2026-12-01.
func releasedStockOrder(t *testing.T) (*order.Order, shared.OrderItemID) {
	t.Helper()
	o := testkit.NewOrder().WithItem(testkit.ItemOpts{
		Name: "Camiseta", Mode: catalog.ModeStock, LeadDays: 10, Options: []order.ChosenOption{tamanho(t), gravacao(t)},
	}).Build(t)
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	return o, o.Items()[0].ID()
}

func itemOf(t *testing.T, o *order.Order, id shared.OrderItemID) order.Item {
	t.Helper()
	for _, it := range o.Items() {
		if it.ID() == id {
			return it
		}
	}
	t.Fatalf("item %v not in the order", id)
	return order.Item{}
}

func lastHistory(t *testing.T, o *order.Order) order.HistoryEntry {
	t.Helper()
	h := o.PendingHistory()
	if len(h) == 0 {
		t.Fatal("no history")
	}
	return h[len(h)-1]
}

func TestSnapshot_StockChoices(t *testing.T) {
	t.Parallel()
	s := order.ItemSnapshot{Options: []order.ChosenOption{gravacao(t), tamanho(t)}}
	got := s.StockChoices()
	if len(got) != 1 || got[0] != tamanhoChoice {
		t.Errorf("StockChoices() = %v, want only Tamanho's choice", got)
	}
}

func TestStockCandidates_OnlyOnceComprasStarts(t *testing.T) {
	t.Parallel()
	draft := testkit.NewOrder().WithItem(testkit.ItemOpts{Mode: catalog.ModeStock, LeadDays: 3}).Build(t)
	if got := draft.StockCandidates(true); got != nil {
		t.Errorf("a draft has candidates %v, even buying before the deposit", got)
	}
	waiting := restoreAt(t, draft, "awaiting_deposit", nil)
	if got := waiting.StockCandidates(false); got != nil {
		t.Errorf("an unpaid order has candidates %v", got)
	}
	if got := waiting.StockCandidates(true); len(got) != 1 {
		t.Errorf("past draft, buying before the deposit: %d candidates, want 1", len(got))
	}
	o, _ := releasedStockOrder(t)
	if got := o.StockCandidates(false); len(got) != 1 {
		t.Errorf("released: %d candidates, want 1", len(got))
	}
}

func TestSettleStock_HeldReservesOnReleaseDay(t *testing.T) {
	t.Parallel()
	o, id := releasedStockOrder(t)
	if err := o.SettleStock(id, true, date(t, "2026-12-03"), day1); err != nil {
		t.Fatal(err)
	}
	it := itemOf(t, o, id)
	// Ready on the release day plus Gravação's 2 days: the lead time is gone.
	if it.Status() != order.ItemReserved || it.Stock() != order.StockReserved || it.Expected() != date(t, "2026-12-03") {
		t.Errorf("item = %s, %s, expected %v; want reserved on 2026-12-03", it.Status(), it.Stock(), it.Expected())
	}
	if it.Bought() || !it.Arrived() {
		t.Errorf("bought %v, arrived %v; want off the shelf and arrived", it.Bought(), it.Arrived())
	}
	if h := lastHistory(t, o); h.Kind != order.HistoryStockReserved || !h.By.IsZero() || h.Item != id {
		t.Errorf("history = %+v, want stock_reserved by the store", h)
	}
	if len(o.StockCandidates(false)) != 0 {
		t.Error("a decided item is still a candidate")
	}
	if err := o.SettleStock(id, true, date(t, "2026-12-03"), day1); err != nil {
		t.Errorf("held again: %v, want nothing to do", err)
	}
}

func TestSettleStock_ShortStaysBought(t *testing.T) {
	t.Parallel()
	o, id := releasedStockOrder(t)
	before := itemOf(t, o, id).Expected()
	if err := o.SettleStock(id, false, date(t, "2026-12-03"), day1); err != nil {
		t.Fatal(err)
	}
	it := itemOf(t, o, id)
	if it.Status() != order.ItemToBuy || it.Stock() != order.StockOutOfStock || !it.Bought() || it.Expected() != before {
		t.Errorf("item = %s, %s, bought %v, expected %v; want to buy, Sem estoque, %v", it.Status(), it.Stock(), it.Bought(), it.Expected(), before)
	}
	if h := lastHistory(t, o); h.Kind != order.HistoryOutOfStock {
		t.Errorf("history = %+v, want out_of_stock", h)
	}
	if err := o.SettleStock(id, true, date(t, "2026-12-04"), day1); !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("stock arriving later: %v, want ErrInvalidItemMove (a short item stays bought)", err)
	}
}

func TestSettleStock_LostAfterChange(t *testing.T) {
	t.Parallel()
	o, id := releasedStockOrder(t)
	if err := o.SettleStock(id, true, date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if err := o.SettleStock(id, false, date(t, "2026-12-05"), day1); err != nil {
		t.Fatal(err)
	}
	it := itemOf(t, o, id)
	// Bought from today: 10 lead days plus Gravação's 2.
	if it.Status() != order.ItemToBuy || it.Stock() != order.StockOutOfStock || it.Expected() != date(t, "2026-12-17") {
		t.Errorf("item = %s, %s, expected %v; want to buy from 2026-12-05", it.Status(), it.Stock(), it.Expected())
	}
}

func TestSettleStock_Refusals(t *testing.T) {
	t.Parallel()
	o := testkit.NewOrder().WithItems(1).Build(t)
	if err := o.SettleStock(o.Items()[0].ID(), true, date(t, "2026-12-01"), day1); !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("a to_order item: %v, want ErrInvalidItemMove", err)
	}
	if err := o.SettleStock(shared.OrderItemID(testkit.NextID()), true, date(t, "2026-12-01"), day1); !errors.Is(err, order.ErrItemNotFound) {
		t.Errorf("an unknown item: %v, want ErrItemNotFound", err)
	}
	s, id := releasedStockOrder(t)
	if err := s.Cancel("Desistiu", owner(t, s), day1); err != nil {
		t.Fatal(err)
	}
	if err := s.SettleStock(id, true, date(t, "2026-12-01"), day1); !errors.Is(err, order.ErrOrderClosed) {
		t.Errorf("a cancelled order: %v, want ErrOrderClosed", err)
	}
}

func TestSkipStock(t *testing.T) {
	t.Parallel()
	o, id := releasedStockOrder(t)
	if err := o.SkipStock(id); err != nil {
		t.Fatal(err)
	}
	it := itemOf(t, o, id)
	if it.Stock() != order.StockNotUsed || !it.Bought() || len(o.StockCandidates(false)) != 0 {
		t.Errorf("item = %s, bought %v; want not used and bought", it.Stock(), it.Bought())
	}
	if err := o.SkipStock(id); !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("twice: %v, want ErrInvalidItemMove", err)
	}
}

func TestWriteOffStock_StillHeldAndLost(t *testing.T) {
	t.Parallel()
	reserved := func(t *testing.T) (*order.Order, shared.OrderItemID) {
		o, id := releasedStockOrder(t)
		if err := o.SettleStock(id, true, date(t, "2026-12-01"), day1); err != nil {
			t.Fatal(err)
		}
		return o, id
	}
	t.Run("another unit holds", func(t *testing.T) {
		t.Parallel()
		o, id := reserved(t)
		if err := o.WriteOffStock(id, " Veio rasgada ", true, date(t, "2026-12-02"), day1, owner(t, o)); err != nil {
			t.Fatal(err)
		}
		if it := itemOf(t, o, id); it.Status() != order.ItemReserved {
			t.Errorf("status = %s, want still reserved", it.Status())
		}
		if h := lastHistory(t, o); h.Kind != order.HistoryStockDefect || h.Reason != "Veio rasgada" || h.By.IsZero() {
			t.Errorf("history = %+v", h)
		}
	})
	t.Run("none left: bought whole", func(t *testing.T) {
		t.Parallel()
		o, id := reserved(t)
		if err := o.WriteOffStock(id, "Veio rasgada", false, date(t, "2026-12-02"), day1, owner(t, o)); err != nil {
			t.Fatal(err)
		}
		it := itemOf(t, o, id)
		if it.Status() != order.ItemToBuy || it.Stock() != order.StockOutOfStock || !it.Bought() {
			t.Errorf("item = %s, %s; want to buy, Sem estoque", it.Status(), it.Stock())
		}
	})
	t.Run("a note is needed", func(t *testing.T) {
		t.Parallel()
		o, id := reserved(t)
		err := o.WriteOffStock(id, "  ", true, date(t, "2026-12-02"), day1, owner(t, o))
		if got := fieldsOf(err)["note"]; got != "Conte o que houve com Camiseta." {
			t.Errorf("note error = %q (%v)", got, err)
		}
	})
	t.Run("only a reserved item", func(t *testing.T) {
		t.Parallel()
		o, id := releasedStockOrder(t)
		if err := o.WriteOffStock(id, "x", true, date(t, "2026-12-02"), day1, owner(t, o)); !errors.Is(err, order.ErrInvalidItemMove) {
			t.Errorf("err = %v, want ErrInvalidItemMove", err)
		}
	})
}

func TestMoveItem_ReservedInstalls(t *testing.T) {
	t.Parallel()
	o, id := releasedStockOrder(t)
	if err := o.SettleStock(id, true, date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if got := itemOf(t, o, id).NextMoves(); len(got) != 1 || got[0] != order.ItemInstalled {
		t.Errorf("NextMoves() = %v, want installed", got)
	}
	if err := o.MoveItem(id, order.ItemInstalled, nil, date(t, "2026-12-02"), day1, owner(t, o)); err != nil {
		t.Fatal(err)
	}
	if it := itemOf(t, o, id); it.Status() != order.ItemInstalled || it.Stock() != order.StockReserved {
		t.Errorf("item = %s, %s", it.Status(), it.Stock())
	}
}

// assemblyStatus is the first status where every item must have arrived:
// assembling, or ready in a workflow without it.
func assemblyStatus(wf workflow.Workflow) workflow.StatusKey {
	want := workflow.PhaseAssembling
	if !wf.HasPhase(want) {
		want = workflow.PhaseReady
	}
	for _, s := range wf.Statuses() {
		if s.Phase == want {
			return s.Key
		}
	}
	return ""
}

func TestAdvance_ReservedItemsPassAssembly(t *testing.T) {
	t.Parallel()
	for _, wf := range testkit.Presets(t) {
		t.Run(wf.Key(), func(t *testing.T) {
			t.Parallel()
			for name, held := range map[string]bool{"reserved passes": true, "short blocks": false} {
				o := testkit.NewOrder().WithPreset(wf.Key()).WithItem(testkit.ItemOpts{Mode: catalog.ModeStock, LeadDays: 4}).Build(t)
				if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
					t.Fatal(err)
				}
				if err := o.SettleStock(o.Items()[0].ID(), held, date(t, "2026-12-01"), day1); err != nil {
					t.Fatal(err)
				}
				err := o.Advance(assemblyStatus(o.Workflow()), nil, owner(t, o), date(t, "2026-12-01"), day1)
				switch {
				case held && err != nil:
					t.Errorf("%s: err = %v, want the move allowed", name, err)
				case !held && guardOf(err) != order.GuardItemsNotReady:
					t.Errorf("%s: err = %v, want items_not_ready", name, err)
				}
			}
		})
	}
}

func TestBought_StockByState(t *testing.T) {
	t.Parallel()
	for state, want := range map[order.StockState]bool{
		"": true, order.StockOutOfStock: true, order.StockNotUsed: true, order.StockReserved: false,
	} {
		o, _ := releasedStockOrder(t)
		o = restoreAt(t, o, o.Status().Key, func(r *order.Record) {
			it := &r.Lines[0].Items[0]
			it.Stock = state
			if state == order.StockReserved {
				it.Status = order.ItemReserved
			}
		})
		if got := o.Items()[0].Bought(); got != want {
			t.Errorf("stock state %q: Bought() = %v, want %v", state, got, want)
		}
	}
}

func TestRestore_RefusesABrokenProgress(t *testing.T) {
	t.Parallel()
	stock, _ := releasedStockOrder(t)
	made := testkit.NewOrder().WithItem(testkit.ItemOpts{Mode: catalog.ModeInHouse, LeadDays: 3}).Build(t)
	plain := testkit.NewOrder().WithItems(1).Build(t)
	for name, c := range map[string]struct {
		o      *order.Order
		change func(*order.ItemRecord)
	}{
		"reserved without the stock state": {stock, func(i *order.ItemRecord) { i.Status = order.ItemReserved }},
		"an unknown stock state":           {stock, func(i *order.ItemRecord) { i.Stock = "spare" }},
		"a stock state on a to_order item": {plain, func(i *order.ItemRecord) { i.Stock = order.StockOutOfStock }},
		"a start day on a stock item":      {stock, func(i *order.ItemRecord) { i.StartedOn = date(t, "2026-12-01") }},
		"reserved on an in-house item":     {made, func(i *order.ItemRecord) { i.Status = order.ItemReserved }},
	} {
		r := c.o.Record()
		c.change(&r.Lines[0].Items[0])
		if _, err := order.Restore(r, c.o.Workflow()); !errors.Is(err, order.ErrInvalidRecord) {
			t.Errorf("%s: err = %v, want ErrInvalidRecord", name, err)
		}
	}
}
