package order_test

import (
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// madeHarness is a store with Produção on, a weekly capacity of capacity
// units (0 for no limit) and an in-house item, Armário (4 production days).
func madeHarness(t *testing.T, capacity int) (*harness, shared.ItemID) {
	t.Helper()
	h := newHarness(t)
	h.facts.Edit(func(f *apporder.StoreFacts) { f.ProductionEnabled, f.WeeklyCapacity = true, capacity })
	id := shared.ItemID(h.ids.NewID())
	h.catalog.AddItem(fake.CatalogItem{ID: id, Name: "Armário", Mode: catalog.ModeInHouse, Price: brl(t, 300_000), LeadDays: 4})
	return h, id
}

func (h *harness) paidMade(t *testing.T, item shared.ItemID, qty int) apporder.View {
	t.Helper()
	v := h.createOf(h.owner(t), t, item, qty)
	return h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
}

func TestMoveItem_InHouseMovesOnTheBoardWhileProductionIsOn(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 0)
	v := h.paidMade(t, id, 1)
	if got := itemView(t, v).NextMoves; len(got) != 0 {
		t.Errorf("NextMoves = %v, want none: the board moves it", got)
	}
	_, err := h.svc.MoveItem(h.staff(t), apporder.MoveItemInput{Order: v.ID, Item: v.Items[0].ID, To: order.ItemInProduction, Version: v.Version})
	if !errors.Is(err, order.ErrItemMovedByProduction) {
		t.Errorf("err = %v, want ErrItemMovedByProduction", err)
	}
	h.facts.Edit(func(f *apporder.StoreFacts) { f.ProductionEnabled = false })
	if _, err := h.svc.MoveItem(h.staff(t), apporder.MoveItemInput{Order: v.ID, Item: v.Items[0].ID, To: order.ItemInProduction, Version: v.Version}); err != nil {
		t.Errorf("Produção off: %v, want the move allowed by hand", err)
	}
}

func TestForProduction_RequiresPermission(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 0)
	v := h.paidMade(t, id, 1)
	move := []apporder.MadeMoveInput{{Order: v.ID, Move: order.MadeMove{Item: v.Items[0].ID, To: order.ItemInProduction, Stage: "Corte"}}}
	if err := h.svc.MoveMade(h.viewer(t), move); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("viewer: err = %v, want forbidden", err)
	}
	if err := h.svc.MoveMade(h.staff(t), move); err != nil {
		t.Fatal(err)
	}
	board, err := h.svc.Production(h.viewer(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Items) != 1 || board.Items[0].Status != order.ItemInProduction || board.Items[0].StartedOn.IsZero() {
		t.Errorf("board = %+v, want the item in production", board.Items)
	}
}

func TestForProduction_OnlyPurchasableOrders(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 0)
	h.createOf(h.owner(t), t, id, 1) // a draft: not on the board
	paid := h.paidMade(t, id, 1)
	board, err := h.svc.Production(h.staff(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Items) != 1 || board.Items[0].Order != paid.ID {
		t.Errorf("board = %+v, want only the paid order's item", board.Items)
	}
}

func TestPlan_NoCapacityKeepsTheProductionDays(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 0)
	v := h.paidMade(t, id, 1)
	if got := itemView(t, v).Expected; got != testDay(t, "2026-12-05") {
		t.Errorf("expected = %v, want the release day plus 4", got)
	}
}

func TestPlan_AFullWeekWaitsAndACancelMovesItForward(t *testing.T) {
	t.Parallel()
	// One unit a week: the first armário starts on Tuesday 12-01, the second
	// waits for Monday 12-07.
	h, id := madeHarness(t, 1)
	first := h.paidMade(t, id, 1)
	second := h.paidMade(t, id, 1)
	got, err := h.svc.Get(h.staff(t), second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e := itemView(t, got).Expected; e != testDay(t, "2026-12-11") {
		t.Errorf("second: expected %v, want 2026-12-11 (next Monday + 4)", e)
	}
	if got.DeliveryDate != testDay(t, "2026-12-16") {
		t.Errorf("second: promised %v, want the wait counted: 2026-12-16", got.DeliveryDate)
	}
	if _, err := h.svc.Cancel(h.admin(t), apporder.CancelInput{Order: first.ID, Reason: "Desistiu", Version: first.Version}); err != nil {
		t.Fatal(err)
	}
	got, err = h.svc.Get(h.staff(t), second.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e := itemView(t, got).Expected; e != testDay(t, "2026-12-05") {
		t.Errorf("after the cancel: expected %v, want 2026-12-05", e)
	}
}

func TestQuote_ANewOrderQueuesLast(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	h.paidMade(t, id, 1)
	q, err := h.svc.Quote(h.owner(t), apporder.QuoteInput{Lines: []apporder.LineRequest{{Item: id, Quantity: 1}},
		Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	// Next Monday + 4 production days, + 3 assembly and 2 margin.
	if q.DeliveryDate != testDay(t, "2026-12-16") {
		t.Errorf("quote delivery = %v, want 2026-12-16 behind the paid order", q.DeliveryDate)
	}
}

func TestPlan_AFailingQueueFailsTheRead(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	v := h.paidMade(t, id, 1)
	boom := errors.New("boom")
	h.repo.Fail(boom)
	if _, err := h.svc.Get(h.staff(t), v.ID); !errors.Is(err, boom) {
		t.Errorf("err = %v, want the repository's", err)
	}
}

func TestForProduction_BoardOrderAndStates(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	first, second, third := h.paidMade(t, id, 1), h.paidMade(t, id, 1), h.paidMade(t, id, 1)
	done := []apporder.MadeMoveInput{
		{Order: first.ID, Move: order.MadeMove{Item: first.Items[0].ID, To: order.ItemInProduction, Stage: "Corte"}},
	}
	if err := h.svc.MoveMade(h.staff(t), done); err != nil {
		t.Fatal(err)
	}
	ok := order.CheckOK
	if err := h.svc.MoveMade(h.staff(t), []apporder.MadeMoveInput{
		{Order: first.ID, Move: order.MadeMove{Item: first.Items[0].ID, To: order.ItemReady, Check: &ok}},
	}); err != nil {
		t.Fatal(err)
	}
	board, err := h.svc.Production(h.staff(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Items) != 3 || board.Capacity != 1 || board.StartedThisWeek != 1 {
		t.Fatalf("board = %+v", board)
	}
	// The first one started today and is ready; the other two wait a week
	// each, in order.
	got := []shared.OrderID{board.Items[0].Order, board.Items[1].Order, board.Items[2].Order}
	if got[0] != first.ID || got[1] != second.ID || got[2] != third.ID {
		t.Errorf("board order = %v, want first, second, third", got)
	}
	if board.Items[0].Status != order.ItemReady || board.Items[1].Start != testDay(t, "2026-12-07") || board.Items[2].Start != testDay(t, "2026-12-14") {
		t.Errorf("board = %+v", board.Items)
	}
}

// TestPlan_AListAgreesWithTheOrder: two drafts each wait behind the stored
// queue alone, so Pedidos and the order screen give the same date (review
// of PR D).
func TestPlan_AListAgreesWithTheOrder(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	h.paidMade(t, id, 1)
	h.createOf(h.owner(t), t, id, 1)
	second := h.createOf(h.owner(t), t, id, 1)
	one, err := h.svc.Get(h.staff(t), second.ID)
	if err != nil {
		t.Fatal(err)
	}
	page, err := h.svc.List(h.staff(t), apporder.ListFilter{}, shared.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range page.Items {
		if s.ID == second.ID && s.DeliveryDate != one.DeliveryDate {
			t.Errorf("list says %v, the order %v", s.DeliveryDate, one.DeliveryDate)
		}
	}
}

// TestChange_StoresTheDatesWithTheWait: a changed draft is stored with the
// plan's dates, not only answered with them (review of PR D).
func TestChange_StoresTheDatesWithTheWait(t *testing.T) {
	t.Parallel()
	h, id := madeHarness(t, 1)
	h.paidMade(t, id, 1)
	v := h.createOf(h.owner(t), t, id, 1)
	if _, err := h.svc.Change(h.owner(t), apporder.ChangeInput{Order: v.ID, Version: v.Version,
		Lines: []apporder.LineRequest{{Item: id, Quantity: 2}}, Terms: apporder.TermsInput{Handover: order.HandoverPickup}}); err != nil {
		t.Fatal(err)
	}
	stored, ok := h.repo.Stored(h.store, v.ID)
	if !ok {
		t.Fatal("not stored")
	}
	// Next Monday 12-07, 4 production days, 3 assembly and 2 margin.
	if stored.Promise != testDay(t, "2026-12-16") || stored.Lines[0].Items[0].Expected != testDay(t, "2026-12-11") {
		t.Errorf("stored promise %v, expected %v; want 2026-12-16 and 2026-12-11", stored.Promise, stored.Lines[0].Items[0].Expected)
	}
}
