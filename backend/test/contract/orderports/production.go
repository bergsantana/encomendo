package orderports

import (
	"context"
	"reflect"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

var progressCases = []contractCase{
	{"a stock state and a start day read back", progressRoundTrip},
	{"an item that loses its stock state and its start day reads back without them", progressCleared},
	{"the queue: released first, then number, then position; closed and started items out", queueOrderAndContents},
	{"the queue with purchases before the deposit adds the orders past their draft", queueBeforeDeposit},
	{"the queue holds no other store's items", queueIsolation},
	{"started units over a week count each item's quantity, whatever its order's state", startedUnitsOverAWeek},
}

// inHouseLine is a loose in-house item of quantity qty.
func (h Harness) inHouseLine(t *testing.T, name string, qty int) order.LineSpec {
	t.Helper()
	it := h.itemSpec(t, catalog.ModeInHouse, name, 3, false)
	it.Snapshot.Quantity = qty
	return h.looseLine(t, it)
}

// stockLine is a loose stock item.
func (h Harness) stockLine(t *testing.T, name string) order.LineSpec {
	t.Helper()
	return h.looseLine(t, h.itemSpec(t, catalog.ModeStock, name, 1, false))
}

// itemsOf returns every item of the record, in order.
func itemsOf(r order.Record) []*order.ItemRecord {
	var out []*order.ItemRecord
	for li := range r.Lines {
		for ii := range r.Lines[li].Items {
			out = append(out, &r.Lines[li].Items[ii])
		}
	}
	return out
}

// release makes the record released on day, past its draft.
func (h Harness) release(t *testing.T, s store, day string) func(*order.Record) {
	return func(r *order.Record) {
		r.ReleaseDate, r.ReleasedBy = date(t, day), s.user
		r.StatusKey = h.status(t, workflow.PhaseSourcing).Key
	}
}

func progressRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insertAs(t, s, func(r *order.Record) {
		h.release(t, s, "2026-12-01")(r)
		items := itemsOf(*r)
		items[0].Status, items[0].Stock = order.ItemReserved, order.StockReserved
		items[0].Snapshot.Options = []order.ChosenOption{{
			Option: shared.OptionID(h.NewID()), Choice: shared.ChoiceID(h.NewID()), Name: "Tamanho", Label: "M",
			ExtraPrice: brl(t, 0), SplitsStock: true,
		}}
		items[1].Stock = order.StockOutOfStock
		items[2].Stock = order.StockNotUsed
		items[3].Status, items[3].StartedOn = order.ItemInProduction, date(t, "2026-12-02")
	}, withLines(h.stockLine(t, "Estoque A"), h.stockLine(t, "Estoque B"), h.stockLine(t, "Estoque C"),
		h.inHouseLine(t, "Peça própria", 2)))
	got := h.record(t, s, o.ID())
	sameRecord(t, got, o.Record())
	items := itemsOf(got)
	if items[0].Stock != order.StockReserved || items[1].Stock != order.StockOutOfStock ||
		items[2].Stock != order.StockNotUsed || !items[0].Snapshot.Options[0].SplitsStock || items[3].StartedOn != date(t, "2026-12-02") {
		t.Errorf("progress lost: %+v", got)
	}
}

func progressCleared(t *testing.T, h Harness) {
	s := h.newStore(t)
	o := h.insertAs(t, s, func(r *order.Record) {
		h.release(t, s, "2026-12-01")(r)
		items := itemsOf(*r)
		items[0].Stock = order.StockOutOfStock
		items[1].Status, items[1].StartedOn = order.ItemInProduction, date(t, "2026-12-02")
	}, withLines(h.stockLine(t, "Estoque"), h.inHouseLine(t, "Peça própria", 1)))
	// The stock gave nothing after all, and the production went back to the
	// queue: both rows are updated to NULLs, never deleted.
	next := o.Record()
	items := itemsOf(next)
	items[0].Stock = ""
	items[1].Status, items[1].StartedOn = order.ItemPlanned, shared.CivilDate{}
	cleared, err := order.Restore(next, h.Workflow)
	if err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, cleared)
	want := cleared.Record()
	want.Version = 2
	got := h.record(t, s, o.ID())
	sameRecord(t, got, want)
	if it := itemsOf(got); it[0].Stock != "" || !it[1].StartedOn.IsZero() {
		t.Errorf("progress survived its clearing: %+v", got)
	}
	// Set again: the NULL row takes the values back.
	again := cleared.Record()
	again.Version = 2
	items = itemsOf(again)
	items[0].Stock = order.StockNotUsed
	items[1].Status, items[1].StartedOn = order.ItemInProduction, date(t, "2026-12-03")
	restored, err := order.Restore(again, h.Workflow)
	if err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, restored)
	want = restored.Record()
	want.Version = 3
	sameRecord(t, h.record(t, s, o.ID()), want)
}

// queueOf reads the queue of the store.
func (h Harness) queueOf(t *testing.T, s store, beforeDeposit bool) []apporder.QueuedItem {
	t.Helper()
	var got []apporder.QueuedItem
	h.in(t, s, func(ctx context.Context) error {
		var err error
		got, err = h.Orders.InHouseQueue(ctx, s.id, beforeDeposit)
		return err
	})
	return got
}

// queued is what the queue holds for item of o with units.
func queued(o *order.Order, item, units int) apporder.QueuedItem {
	return apporder.QueuedItem{Order: o.ID(), Item: o.Record().Lines[item].Items[0].ID, Units: units}
}

func sameQueue(t *testing.T, got, want []apporder.QueuedItem) {
	t.Helper()
	if len(got) == 0 && len(want) == 0 {
		return
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("queue differs\n got: %+v\nwant: %+v", got, want)
	}
}

func queueOrderAndContents(t *testing.T, h Harness) {
	s := h.newStore(t)
	two := func() []buildOpt {
		return []buildOpt{withLines(h.inHouseLine(t, "Primeira", 2), h.inHouseLine(t, "Segunda", 3))}
	}
	// Numbers 1 and 2 are released on the same day, after number 3's.
	a := h.insertAs(t, s, h.release(t, s, "2026-12-02"), two()...)
	b := h.insertAs(t, s, h.release(t, s, "2026-12-02"), two()...)
	c := h.insertAs(t, s, h.release(t, s, "2026-12-01"), withLines(h.inHouseLine(t, "Mais antiga", 4)))
	// Out: a started item (the other planned item stays), an item of another
	// mode, a draft order, a cancelled one and a handed over one.
	started := h.insertAs(t, s, func(r *order.Record) {
		h.release(t, s, "2026-12-03")(r)
		items := itemsOf(*r)
		items[0].Status, items[0].StartedOn = order.ItemInProduction, date(t, "2026-12-04")
	}, withLines(h.inHouseLine(t, "Em produção", 5), h.inHouseLine(t, "Ainda na fila", 6)))
	h.insertAs(t, s, h.release(t, s, "2026-12-01"), withLines(h.stockLine(t, "Estoque")))
	h.insertAs(t, s, nil, withLines(h.inHouseLine(t, "Rascunho", 1)))
	h.insertAs(t, s, func(r *order.Record) {
		h.release(t, s, "2026-12-01")(r)
		r.CancelledAt, r.CancelReason = epoch.Add(time.Hour), "Desistiu"
	}, withLines(h.inHouseLine(t, "Cancelada", 1)))
	h.insertAs(t, s, func(r *order.Record) {
		h.release(t, s, "2026-12-01")(r)
		handOver(h, epoch.Add(time.Hour))(r)
	}, withLines(h.inHouseLine(t, "Entregue", 1)))

	want := []apporder.QueuedItem{
		queued(c, 0, 4),
		queued(a, 0, 2), queued(a, 1, 3),
		queued(b, 0, 2), queued(b, 1, 3),
		queued(started, 1, 6),
	}
	for _, beforeDeposit := range []bool{false, true} {
		sameQueue(t, h.queueOf(t, s, beforeDeposit), want)
	}
}

func queueBeforeDeposit(t *testing.T, h Harness) {
	s := h.newStore(t)
	paid := h.insertAs(t, s, h.release(t, s, "2026-12-03"), withLines(h.inHouseLine(t, "Liberada", 1)))
	// Not released, past the draft: its creation day counts.
	early := h.insertAs(t, s, func(r *order.Record) {
		r.StatusKey = h.status(t, workflow.PhaseSourcing).Key
		r.CreatedAt = epoch.Add(-3 * 24 * time.Hour)
	}, withLines(h.inHouseLine(t, "Sem sinal, antiga", 2)))
	late := h.insertAs(t, s, func(r *order.Record) {
		r.StatusKey = h.status(t, workflow.PhaseSourcing).Key
	}, withLines(h.inHouseLine(t, "Sem sinal, recente", 3)))
	h.insertAs(t, s, nil, withLines(h.inHouseLine(t, "Rascunho", 1)))

	sameQueue(t, h.queueOf(t, s, false), []apporder.QueuedItem{queued(paid, 0, 1)})
	sameQueue(t, h.queueOf(t, s, true), []apporder.QueuedItem{queued(early, 0, 2), queued(late, 0, 3), queued(paid, 0, 1)})
}

func queueIsolation(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	h.insertAs(t, other, h.release(t, other, "2026-12-01"), withLines(h.inHouseLine(t, "De outra loja", 1)))
	sameQueue(t, h.queueOf(t, s, true), nil)
}

func startedUnitsOverAWeek(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	started := func(day string) func(*order.Record) {
		return func(r *order.Record) {
			h.release(t, s, "2026-11-20")(r)
			it := itemsOf(*r)[0]
			it.Status, it.StartedOn = order.ItemInProduction, date(t, day)
		}
	}
	// The week is [Monday 2026-11-30, Monday 2026-12-07).
	h.insertAs(t, s, started("2026-11-29"), withLines(h.inHouseLine(t, "Domingo antes", 7)))
	h.insertAs(t, s, started("2026-11-30"), withLines(h.inHouseLine(t, "Segunda", 2)))
	h.insertAs(t, s, started("2026-12-06"), withLines(h.inHouseLine(t, "Domingo", 3)))
	h.insertAs(t, s, started("2026-12-07"), withLines(h.inHouseLine(t, "Segunda depois", 9)))
	// A cancelled order's started units still count.
	h.insertAs(t, s, func(r *order.Record) {
		started("2026-12-02")(r)
		r.CancelledAt, r.CancelReason = epoch.Add(time.Hour), "Desistiu"
	}, withLines(h.inHouseLine(t, "Cancelada", 4)))
	// An item still in the queue has no start day.
	h.insertAs(t, s, h.release(t, s, "2026-12-01"), withLines(h.inHouseLine(t, "Na fila", 5)))
	h.insertAs(t, other, func(r *order.Record) {
		h.release(t, other, "2026-11-20")(r)
		it := itemsOf(*r)[0]
		it.Status, it.StartedOn = order.ItemInProduction, date(t, "2026-12-01")
	}, withLines(h.inHouseLine(t, "De outra loja", 8)))

	units := func(st store, from, to string) int {
		var got int
		h.in(t, st, func(ctx context.Context) error {
			var err error
			got, err = h.Orders.StartedUnits(ctx, st.id, date(t, from), date(t, to))
			return err
		})
		return got
	}
	if got := units(s, "2026-11-30", "2026-12-07"); got != 2+3+4 {
		t.Errorf("started units in the week = %d, want 9", got)
	}
	if got := units(s, "2026-11-29", "2026-12-08"); got != 7+2+3+9+4 {
		t.Errorf("started units over the days around it = %d, want 25", got)
	}
	if got := units(s, "2026-12-08", "2026-12-15"); got != 0 {
		t.Errorf("started units in an empty week = %d, want 0", got)
	}
	if got := units(other, "2026-11-30", "2026-12-07"); got != 8 {
		t.Errorf("the other store's started units = %d, want 8", got)
	}
}
