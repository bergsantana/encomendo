package order_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// releasedMadeOrder is an order of one in-house item (4 production days)
// released on 2026-12-01.
func releasedMadeOrder(t *testing.T) (*order.Order, shared.OrderItemID) {
	t.Helper()
	o := testkit.NewOrder().WithItem(testkit.ItemOpts{Name: "Armário", Mode: catalog.ModeInHouse, LeadDays: 4}).Build(t)
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	return o, o.Items()[0].ID()
}

func made(o *order.Order, id shared.OrderItemID, to order.ItemStatus, check *order.Check, note, stage, today string, t *testing.T) error {
	t.Helper()
	return o.MoveMade(order.MadeMove{Item: id, To: to, Check: check, Note: note, Stage: stage}, date(t, today), day1, owner(t, o))
}

func TestMoveMade_Lifecycle(t *testing.T) {
	t.Parallel()
	o, id := releasedMadeOrder(t)

	if err := made(o, id, order.ItemInProduction, nil, "", "Corte", "2026-12-03", t); err != nil {
		t.Fatal(err)
	}
	it := itemOf(t, o, id)
	started, isStarted := it.StartedOn()
	if it.Status() != order.ItemInProduction || !isStarted || started != date(t, "2026-12-03") || it.Expected() != date(t, "2026-12-07") {
		t.Errorf("after start: %s, started %v, expected %v; want counted from 2026-12-03", it.Status(), started, it.Expected())
	}
	if h := lastHistory(t, o); h.Kind != order.HistoryItem || h.Stage != "Corte" || h.ItemTo != order.ItemInProduction {
		t.Errorf("start history = %+v", h)
	}

	if err := made(o, id, order.ItemInProduction, nil, "", "Pintura", "2026-12-04", t); err != nil {
		t.Fatal(err)
	}
	if h := lastHistory(t, o); h.Kind != order.HistoryProductionStage || h.Stage != "Pintura" || itemOf(t, o, id).Status() != order.ItemInProduction {
		t.Errorf("stage move = %+v", h)
	}

	if err := made(o, id, order.ItemPlanned, nil, "", "", "2026-12-04", t); err != nil {
		t.Fatal(err)
	}
	it = itemOf(t, o, id)
	if _, isStarted := it.StartedOn(); it.Status() != order.ItemPlanned || isStarted || it.Expected() != date(t, "2026-12-05") {
		t.Errorf("back in Na fila: %s, started %v, expected %v; want from the release day", it.Status(), isStarted, it.Expected())
	}

	if err := made(o, id, order.ItemInProduction, nil, "", "Corte", "2026-12-04", t); err != nil {
		t.Fatal(err)
	}
	if err := made(o, id, order.ItemReady, &ok, "", "", "2026-12-08", t); err != nil {
		t.Fatal(err)
	}
	if it := itemOf(t, o, id); it.Status() != order.ItemReady || !it.Arrived() {
		t.Errorf("finished: %s, arrived %v", it.Status(), it.Arrived())
	}
}

func TestMoveMade_DefectNeedsNote(t *testing.T) {
	t.Parallel()
	o, id := releasedMadeOrder(t)
	if err := made(o, id, order.ItemInProduction, nil, "", "Corte", "2026-12-02", t); err != nil {
		t.Fatal(err)
	}
	err := made(o, id, order.ItemReady, &bad, " ", "Corte", "2026-12-06", t)
	if got := fieldsOf(err)["note"]; got != "Conte o que houve com Armário." {
		t.Fatalf("no note: %q (%v)", got, err)
	}
	if err := made(o, id, order.ItemReady, &bad, "Riscou a porta", "Corte", "2026-12-06", t); err != nil {
		t.Fatal(err)
	}
	it := itemOf(t, o, id)
	started, _ := it.StartedOn()
	if it.Status() != order.ItemInProduction || started != date(t, "2026-12-06") || it.Expected() != date(t, "2026-12-10") {
		t.Errorf("after a defect: %s, started %v, expected %v; want made again from 2026-12-06", it.Status(), started, it.Expected())
	}
	if h := lastHistory(t, o); h.Reason != "Riscou a porta" || h.Check != order.CheckDefective || h.Stage != "Corte" {
		t.Errorf("history = %+v", h)
	}
}

func TestMoveMade_RefusesBoughtAndStockItems(t *testing.T) {
	t.Parallel()
	for _, mode := range []catalog.SourcingMode{catalog.ModeToOrder, catalog.ModeStock} {
		o := testkit.NewOrder().WithItem(testkit.ItemOpts{Mode: mode, LeadDays: 3}).Build(t)
		err := made(o, o.Items()[0].ID(), order.ItemInProduction, nil, "", "Corte", "2026-12-02", t)
		if !errors.Is(err, order.ErrInvalidItemMove) {
			t.Errorf("%s: err = %v, want ErrInvalidItemMove (the board never bypasses Compras)", mode, err)
		}
	}
	o, id := releasedMadeOrder(t)
	if err := made(o, id, order.ItemReady, &ok, "", "", "2026-12-02", t); !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("finishing a queued job: %v, want ErrInvalidItemMove", err)
	}
}

func TestMovedByProduction(t *testing.T) {
	t.Parallel()
	o, id := releasedMadeOrder(t)
	planned := itemOf(t, o, id)
	if !planned.MovedByProduction(true, order.ItemInProduction) || planned.MovedByProduction(false, order.ItemInProduction) {
		t.Error("a queued in-house item: the board drives it only while Produção is on")
	}
	ready := restoreAt(t, o, o.Status().Key, func(r *order.Record) { setItems(r, order.ItemReady) }).Items()[0]
	if ready.MovedByProduction(true, order.ItemInstalled) {
		t.Error("ready → installed stays on the order")
	}
	plain := testkit.NewOrder().WithItems(1).Build(t).Items()[0]
	if plain.MovedByProduction(true, order.ItemInstalled) {
		t.Error("a bought item is never the board's")
	}
}

func TestApplyProductionStarts_OnlyQueued(t *testing.T) {
	t.Parallel()
	o := testkit.NewOrder().
		WithItem(testkit.ItemOpts{Mode: catalog.ModeInHouse, LeadDays: 4}).
		WithItem(testkit.ItemOpts{Mode: catalog.ModeInHouse, LeadDays: 4}).
		WithItem(testkit.ItemOpts{Mode: catalog.ModeToOrder, LeadDays: 4}).Build(t)
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	items := o.Items()
	if err := made(o, items[1].ID(), order.ItemInProduction, nil, "", "Corte", "2026-12-02", t); err != nil {
		t.Fatal(err)
	}
	start := date(t, "2026-12-14")
	o.ApplyProductionStarts(map[shared.OrderItemID]shared.CivilDate{
		items[0].ID(): start, items[1].ID(): start, items[2].ID(): start,
	}, date(t, "2026-12-02"))
	got := o.Items()
	if got[0].Expected() != date(t, "2026-12-18") {
		t.Errorf("queued: expected %v, want the plan's start plus 4", got[0].Expected())
	}
	if got[1].Expected() != date(t, "2026-12-06") {
		t.Errorf("started: expected %v, want kept from its start", got[1].Expected())
	}
	if got[2].Expected() != date(t, "2026-12-05") {
		t.Errorf("bought: expected %v, want untouched", got[2].Expected())
	}
}

func TestMoveMade_NeverInstalls(t *testing.T) {
	t.Parallel()
	o, id := releasedMadeOrder(t)
	o = restoreAt(t, o, o.Status().Key, func(r *order.Record) { setItems(r, order.ItemReady) })
	if err := made(o, id, order.ItemInstalled, nil, "", "", "2026-12-08", t); !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("err = %v, want ErrInvalidItemMove: installing stays on the order", err)
	}
}

// TestApplyProductionStarts_ReleaseDatesWithTheWait: the planned start
// reaches the release, so the promise counts the wait for capacity (ADR
// 0032), and a start before the release day never dates it earlier.
func TestApplyProductionStarts_ReleaseDatesWithTheWait(t *testing.T) {
	t.Parallel()
	o := testkit.NewOrder().WithItem(testkit.ItemOpts{Mode: catalog.ModeInHouse, LeadDays: 4}).Build(t)
	id := o.Items()[0].ID()
	o.ApplyProductionStarts(map[shared.OrderItemID]shared.CivilDate{id: date(t, "2026-12-14")}, date(t, "2026-12-01"))
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	// 12-14 + 4 production days, then 3 assembly and 2 margin.
	if got := itemOf(t, o, id).Expected(); got != date(t, "2026-12-18") {
		t.Errorf("expected = %v, want 2026-12-18 from the planned start", got)
	}
	if got := o.Promise(); got != date(t, "2026-12-23") {
		t.Errorf("promise = %v, want 2026-12-23 with the wait", got)
	}
	early := testkit.NewOrder().WithItem(testkit.ItemOpts{Mode: catalog.ModeInHouse, LeadDays: 4}).Build(t)
	early.ApplyProductionStarts(map[shared.OrderItemID]shared.CivilDate{early.Items()[0].ID(): date(t, "2026-11-20")}, date(t, "2026-12-01"))
	if got := early.Items()[0].Expected(); got != date(t, "2026-12-05") {
		t.Errorf("a start before today: expected = %v, want from today", got)
	}
}
