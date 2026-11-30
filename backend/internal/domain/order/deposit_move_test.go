package order_test

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// waitingOrder is a one-item order of preset key, waiting for its R$ 500,00
// deposit (a R$ 1.000,00 item at 50%).
func waitingOrder(t *testing.T, key string) *order.Order {
	t.Helper()
	o := testkit.NewOrder().WithPreset(key).WithItem(testkit.ItemOpts{Price: 100_000, LeadDays: 5}).Build(t)
	return restoreAt(t, o, "awaiting_deposit", nil)
}

// nextAfterWaiting is the status the sinal moves an order of wf to.
func nextAfterWaiting(t *testing.T, wf workflow.Workflow) workflow.Status {
	t.Helper()
	next, ok := wf.FirstAfter(workflow.PhaseAwaitingDeposit)
	if !ok {
		t.Fatalf("%s: nothing after awaiting_deposit", wf.Key())
	}
	return next
}

// systemMoves returns the status entries with no user among the entries
// not saved yet.
func systemMoves(o *order.Order) []order.HistoryEntry {
	var out []order.HistoryEntry
	for _, e := range o.PendingHistory() {
		if e.Kind == order.HistoryStatus && e.By.IsZero() {
			out = append(out, e)
		}
	}
	return out
}

func TestRecordPayment_DepositMovesAWaitingOrder_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			o := waitingOrder(t, p.Key)
			next := nextAfterWaiting(t, o.Workflow())

			if confirmed, err := pay(t, o, order.PaymentDeposit, 20_000, "2026-12-01"); err != nil || confirmed {
				t.Fatalf("part of the sinal: confirmed %v err %v", confirmed, err)
			}
			if o.Status().Phase != workflow.PhaseAwaitingDeposit || len(systemMoves(o)) != 0 {
				t.Fatalf("part of the sinal moved the order to %q", o.Status().Key)
			}
			if confirmed, err := pay(t, o, order.PaymentDeposit, 30_000, "2026-12-01"); err != nil || !confirmed {
				t.Fatalf("rest of the sinal: confirmed %v err %v", confirmed, err)
			}
			if o.Status().Key != next.Key {
				t.Errorf("after the sinal: status %q, want %q", o.Status().Key, next.Key)
			}
			moves := systemMoves(o)
			if len(moves) != 1 || moves[0].From.Key != "awaiting_deposit" || moves[0].To.Key != next.Key || !moves[0].At.Equal(day1) {
				t.Errorf("system moves = %+v, want one from awaiting_deposit to %q at the payment's time", moves, next.Key)
			}
		})
	}
}

func TestRelease_MovesAWaitingOrder_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			o := waitingOrder(t, p.Key)
			next := nextAfterWaiting(t, o.Workflow())
			by := owner(t, o)
			if err := o.Release(by, date(t, "2026-12-01"), day1); err != nil {
				t.Fatal(err)
			}
			if o.Status().Key != next.Key {
				t.Errorf("after the release: status %q, want %q", o.Status().Key, next.Key)
			}
			pending := o.PendingHistory()
			if len(pending) < 2 || pending[len(pending)-2].Kind != order.HistoryReleased || pending[len(pending)-2].By != by.UserID() {
				t.Fatalf("history = %+v, want the owner's release before the system's move", pending)
			}
			if last := pending[len(pending)-1]; last.Kind != order.HistoryStatus || !last.By.IsZero() || last.To.Key != next.Key {
				t.Errorf("last entry = %+v, want the system's move to %q", last, next.Key)
			}
		})
	}
}

func TestRecordPayment_PastTheSinalMovesNothing(t *testing.T) {
	t.Parallel()
	// A staff order that went ahead before the sinal ("Liberar compras antes
	// do sinal"): the deposit it confirms later leaves the status alone.
	o := testkit.NewOrder().WithItem(testkit.ItemOpts{Price: 100_000, LeadDays: 5}).Build(t)
	o = restoreAt(t, o, "purchasing", nil)
	if confirmed, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-01"); err != nil || !confirmed {
		t.Fatalf("confirmed %v err %v", confirmed, err)
	}
	if o.Status().Key != "purchasing" || len(systemMoves(o)) != 0 {
		t.Errorf("status %q, system moves %+v: want purchasing and none", o.Status().Key, systemMoves(o))
	}
}

func TestRecordPayment_SecondConfirmationDoesNotMoveAgain(t *testing.T) {
	t.Parallel()
	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	if _, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-01"); err != nil {
		t.Fatal(err)
	}
	first := o.Payments()[0].ID()
	if err := o.VoidPayment(first, "Pix devolvido", owner(t, o), day1); err != nil {
		t.Fatal(err)
	}
	if confirmed, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-02"); err != nil || !confirmed {
		t.Fatalf("the sinal again: confirmed %v err %v", confirmed, err)
	}
	if o.Status().Key != "purchasing" || len(systemMoves(o)) != 1 {
		t.Errorf("status %q, system moves %d: want purchasing and one move", o.Status().Key, len(systemMoves(o)))
	}
}

func TestRecordPayment_GuardThatFailsLeavesTheOrderWaiting(t *testing.T) {
	t.Parallel()
	// A list that goes from the sinal straight to ready, with no assembling:
	// entering ready needs every item arrived, so the system does not move
	// the order, and the sinal is still recorded.
	id := shared.WorkflowID(testkit.NextID())
	wf, err := workflow.New(id, 1, "direto_pronto", "Direto para pronto", []workflow.Status{
		{Key: "draft", Label: "Rascunho", ClientLabel: "Pedido recebido", Phase: workflow.PhaseDraft},
		{Key: "awaiting_deposit", Label: "Aguardando sinal", ClientLabel: "Aguardando o sinal", Phase: workflow.PhaseAwaitingDeposit},
		{Key: "ready", Label: "Pronto", ClientLabel: "Pronto", Phase: workflow.PhaseReady},
		{Key: "delivered", Label: "Entregue", ClientLabel: "Entregue", Phase: workflow.PhaseHandedOver},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := testkit.NewOrder().WithItem(testkit.ItemOpts{Price: 100_000, LeadDays: 5}).Spec(t)
	spec.Workflow = wf
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	o = restoreAt(t, o, "awaiting_deposit", nil)
	if confirmed, err := pay(t, o, order.PaymentDeposit, 50_000, "2026-12-01"); err != nil || !confirmed {
		t.Fatalf("confirmed %v err %v, want the sinal recorded", confirmed, err)
	}
	if o.Status().Key != "awaiting_deposit" || len(systemMoves(o)) != 0 {
		t.Errorf("status %q, want the order still waiting for staff", o.Status().Key)
	}
	if _, ok := o.ReleaseDate(); !ok {
		t.Error("the sinal did not release the order")
	}
}

func TestRelease_GuardThatFailsOrADraftLeavesTheStatus(t *testing.T) {
	t.Parallel()
	// A draft is released (the owner may do so before sending it) but is not
	// waiting for its sinal, so the system leaves it where it is.
	draft := testkit.NewOrder().WithItem(testkit.ItemOpts{Price: 100_000, LeadDays: 5}).Build(t)
	if err := draft.Release(owner(t, draft), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if draft.Status().Phase != workflow.PhaseDraft || len(systemMoves(draft)) != 0 {
		t.Errorf("released draft at %q, want it left in draft", draft.Status().Key)
	}

	// A list that goes straight to ready, items still to arrive: no move.
	id := shared.WorkflowID(testkit.NextID())
	wf, err := workflow.New(id, 1, "direto_pronto", "Direto para pronto", []workflow.Status{
		{Key: "draft", Label: "Rascunho", ClientLabel: "Pedido recebido", Phase: workflow.PhaseDraft},
		{Key: "awaiting_deposit", Label: "Aguardando sinal", ClientLabel: "Aguardando o sinal", Phase: workflow.PhaseAwaitingDeposit},
		{Key: "ready", Label: "Pronto", ClientLabel: "Pronto", Phase: workflow.PhaseReady},
		{Key: "delivered", Label: "Entregue", ClientLabel: "Entregue", Phase: workflow.PhaseHandedOver},
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := testkit.NewOrder().WithItem(testkit.ItemOpts{Price: 100_000, LeadDays: 5}).Spec(t)
	spec.Workflow = wf
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	o = restoreAt(t, o, "awaiting_deposit", nil)
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if o.Status().Key != "awaiting_deposit" || len(systemMoves(o)) != 0 {
		t.Errorf("status %q, want the released order still waiting for staff", o.Status().Key)
	}
}
