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

func TestDepositPercentFor_AllOrNothing(t *testing.T) {
	t.Parallel()

	// ADR 0039 section 9 and the user's answer 9: one line that asks makes
	// the whole order ask.
	tests := []struct {
		name      string
		storeAsks bool
		linesAsk  []bool
		want      int
	}{
		{name: "store off, every line asks", storeAsks: false, linesAsk: []bool{true, true}, want: 0},
		{name: "store on, no line asks", storeAsks: true, linesAsk: []bool{false, false}, want: 0},
		{name: "store on, one line of three asks", storeAsks: true, linesAsk: []bool{false, true, false}, want: 30},
		{name: "store on, every line asks", storeAsks: true, linesAsk: []bool{true}, want: 30},
		{name: "store on, no lines", storeAsks: true, linesAsk: nil, want: 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := order.DepositPercentFor(tc.storeAsks, 30, tc.linesAsk); got != tc.want {
				t.Errorf("DepositPercentFor = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestDepositPercentFor_KitWithOneItemAsking(t *testing.T) {
	t.Parallel()

	// A kit has no switch: it asks when any of its items does (ADR 0039,
	// choice B), and then the whole order asks.
	seat, bar := shared.ItemID(testkit.NextID()), shared.ItemID(testkit.NextID())
	lookup := catalog.ItemLookup{
		seat: {Price: brl(t, 40_000), ReadyDays: 15, AsksDeposit: true},
		bar:  {Price: brl(t, 10_000), ReadyDays: 2},
	}
	kit, err := catalog.NewKit(shared.TenantID(testkit.NextID()), shared.KitID(testkit.NextID()), catalog.KitInput{
		Name: "Kit Scrambler", Price: brl(t, 45_000),
		Items: []catalog.KitItem{{Item: seat, Quantity: 1}, {Item: bar, Quantity: 1}},
	}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	asks, err := kit.AsksDeposit(lookup)
	if err != nil || !asks {
		t.Fatalf("kit asks = %v, %v; want true", asks, err)
	}
	loose := lookup[bar].AsksDeposit
	if got := order.DepositPercentFor(true, 50, []bool{asks, loose}); got != 50 {
		t.Errorf("an order with the kit and a loose item that does not ask: %d%%, want 50%%", got)
	}
	f := lookup[seat]
	f.AsksDeposit = false
	lookup[seat] = f
	if asks, _ = kit.AsksDeposit(lookup); asks {
		t.Error("a kit whose items all ask for nothing still asks")
	}
	if got := order.DepositPercentFor(true, 50, []bool{asks, loose}); got != 0 {
		t.Errorf("no line asks: %d%%, want 0%%", got)
	}
}

// systemRelease returns the "Pedido sem sinal" entries not saved yet.
func systemRelease(o *order.Order) []order.HistoryEntry {
	var out []order.HistoryEntry
	for _, e := range o.PendingHistory() {
		if e.Kind == order.HistoryReleasedNoDeposit {
			out = append(out, e)
		}
	}
	return out
}

// wantReleasedBySystem fails t unless o was released by the system on day
// and moved on to the first status after awaiting_deposit.
func wantReleasedBySystem(t *testing.T, o *order.Order, day string) {
	t.Helper()
	next := nextAfterWaiting(t, o.Workflow())
	if got, ok := o.ReleaseDate(); !ok || got != date(t, day) {
		t.Errorf("release = %s %v, want %s", got, ok, day)
	}
	if !o.ReleasedBySystem() || !o.NoDepositDue() {
		t.Errorf("ReleasedBySystem %v NoDepositDue %v, want both", o.ReleasedBySystem(), o.NoDepositDue())
	}
	if who, ok := o.Released(); ok {
		t.Errorf("released by %v, want nobody: the system did it", who)
	}
	if o.Status().Key != next.Key {
		t.Errorf("status %q, want %q", o.Status().Key, next.Key)
	}
	rel := systemRelease(o)
	if len(rel) != 1 || !rel[0].By.IsZero() {
		t.Fatalf("release entries = %+v, want one with no user", rel)
	}
	pending := o.PendingHistory()
	last := pending[len(pending)-1]
	if before := pending[len(pending)-2]; before.Kind != order.HistoryReleasedNoDeposit {
		t.Errorf("entry before the move = %+v, want the release", before)
	}
	if last.Kind != order.HistoryStatus || !last.By.IsZero() || last.From.Phase != workflow.PhaseAwaitingDeposit || last.To.Key != next.Key {
		t.Errorf("last entry = %+v, want the system's move to %q", last, next.Key)
	}
}

// wantWaiting fails t unless o waits in awaiting_deposit, not released.
func wantWaiting(t *testing.T, o *order.Order) {
	t.Helper()
	if o.Phase() != workflow.PhaseAwaitingDeposit {
		t.Errorf("phase %s, want awaiting_deposit", o.Phase())
	}
	if _, ok := o.ReleaseDate(); ok || o.ReleasedBySystem() || len(systemRelease(o)) != 0 {
		t.Error("an order with a sinal due was released")
	}
}

// fillSourcing fills a store page order's pending sourcing, as the app does
// before any write in the store's scope (ADR 0033).
func fillSourcing(t *testing.T, o *order.Order) {
	t.Helper()
	fill := map[shared.OrderItemID]order.Sourcing{}
	for item := range o.PendingSourcing() {
		fill[item] = order.Sourcing{}
	}
	if err := o.FillSourcing(fill); err != nil {
		t.Fatal(err)
	}
}

func TestStorePageOrder_NoSinal_WaitsForTheWorker_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			// ADR 0039 section 9, decided during the build: the store page
			// scope can't write what a release sets off, so New leaves the
			// order waiting and the worker releases it.
			// A store page order placed before ADR 0048: a new one waits
			// for its payment at checkout instead.
			o := testkit.NewOrder().WithPreset(p.Key).FromStore().PlacedBeforeTheTerm().
				WithTerms(func(tr *order.Terms) { tr.DepositPercent = 0 }).Build(t)
			wantWaiting(t, o)
			if !o.AwaitsSystemRelease() || !o.NoDepositDue() {
				t.Fatal("a store page order with no sinal does not await the system")
			}
			today := date(t, "2026-12-01")
			if err := o.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrSourcingPending) {
				t.Errorf("before the sourcing is filled: err = %v, want ErrSourcingPending", err)
			}
			fillSourcing(t, o)
			if err := o.ReleaseWithoutDeposit(today, day1); err != nil {
				t.Fatal(err)
			}
			wantReleasedBySystem(t, o, "2026-12-01")
			if o.AwaitsSystemRelease() {
				t.Error("a released order still awaits the system")
			}

			withSinal := testkit.NewOrder().WithPreset(p.Key).FromStore().PlacedBeforeTheTerm().Build(t)
			wantWaiting(t, withSinal)
			if withSinal.AwaitsSystemRelease() {
				t.Error("an order with a sinal due awaits the system")
			}
			fillSourcing(t, withSinal)
			if err := withSinal.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrDepositDue) || !errors.Is(err, shared.ErrConflict) {
				t.Errorf("with a sinal due: err = %v, want ErrDepositDue", err)
			}
			wantWaiting(t, withSinal)
		})
	}
}

func TestReleaseWithoutDeposit_Refusals(t *testing.T) {
	t.Parallel()

	zero := func(tr *order.Terms) { tr.DepositPercent = 0 }
	today := date(t, "2026-12-01")
	draft := testkit.NewOrder().WithTerms(zero).Build(t)
	if err := draft.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrInvalidTransition) {
		t.Errorf("a draft: %v", err)
	}
	past := restoreAt(t, testkit.NewOrder().WithTerms(zero).Build(t), "purchasing", nil)
	if err := past.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrInvalidTransition) {
		t.Errorf("past awaiting_deposit: %v", err)
	}
	waiting := restoreAt(t, testkit.NewOrder().WithTerms(zero).Build(t), "awaiting_deposit", nil)
	if err := waiting.ReleaseWithoutDeposit(shared.CivilDate{}, day1); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("no today: %v", err)
	}
	released := restoreAt(t, testkit.NewOrder().WithTerms(zero).Build(t), "awaiting_deposit", func(r *order.Record) { r.ReleaseDate = today })
	if err := released.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrAlreadyReleased) {
		t.Errorf("released: %v", err)
	}
	if err := waiting.Cancel("Cliente desistiu", owner(t, waiting), day1); err != nil {
		t.Fatal(err)
	}
	if err := waiting.ReleaseWithoutDeposit(today, day1); !errors.Is(err, order.ErrOrderClosed) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestAdvance_StaffOrderSentFromDraft_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			wf := testkit.Preset(t, p.Key)
			waiting, _ := wf.FirstAfter(workflow.PhaseDraft)

			o := testkit.NewOrder().WithPreset(p.Key).WithTerms(func(tr *order.Terms) { tr.DepositPercent = 0 }).Build(t)
			if o.Phase() != workflow.PhaseDraft {
				t.Fatalf("a staff order starts at %s, want its draft", o.Phase())
			}
			if _, ok := o.ReleaseDate(); ok {
				t.Fatal("a draft with no sinal was released before it was sent")
			}
			if _, err := o.Advance(waiting.Key, order.Move{}, owner(t, o), date(t, "2026-12-03"), day1); err != nil {
				t.Fatal(err)
			}
			wantReleasedBySystem(t, o, "2026-12-03")

			withSinal := testkit.NewOrder().WithPreset(p.Key).Build(t)
			if _, err := withSinal.Advance(waiting.Key, order.Move{}, owner(t, withSinal), date(t, "2026-12-03"), day1); err != nil {
				t.Fatal(err)
			}
			wantWaiting(t, withSinal)
		})
	}
}

func TestChange_DepositToZeroWhileWaiting_ReleasedBySystem_EveryPreset(t *testing.T) {
	t.Parallel()
	for _, p := range testkit.PresetSpecs() {
		t.Run(p.Key, func(t *testing.T) {
			t.Parallel()
			o := waitingOrder(t, p.Key)
			s := changeSpec(t, o, "2026-12-05")
			s.Terms.DepositPercent = 0
			res, err := o.Change(s)
			if err != nil {
				t.Fatal(err)
			}
			if !res.ReleasedBySystem || !res.DueChanged || res.NewPromise != o.Promise() {
				t.Errorf("result = %+v, want released, due changed and the new promise", res)
			}
			wantReleasedBySystem(t, o, "2026-12-05")
		})
	}
}

func TestChange_DepositToZeroInDraft_WaitsUntilSent(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().Build(t)
	s := changeSpec(t, o, "2026-12-02")
	s.Terms.DepositPercent = 0
	res, err := o.Change(s)
	if err != nil {
		t.Fatal(err)
	}
	if res.ReleasedBySystem || o.Phase() != workflow.PhaseDraft {
		t.Fatalf("a draft was released: %+v at %s", res, o.Phase())
	}
	if _, err := o.Advance("awaiting_deposit", order.Move{}, owner(t, o), date(t, "2026-12-03"), day1); err != nil {
		t.Fatal(err)
	}
	wantReleasedBySystem(t, o, "2026-12-03")
}

func TestOpenOrder_KeepsItsPercentWhenTheStoreStopsAsking(t *testing.T) {
	t.Parallel()

	// ADR 0039, choice D: the percent is a term frozen on the order. The
	// store turning "Pedir sinal" off changes the quote of new orders only.
	o := waitingOrder(t, testkit.PresetEncomendaMontagem)
	if got := order.DepositPercentFor(false, 50, []bool{true}); got != 0 {
		t.Fatalf("a new order's percent = %d, want 0", got)
	}
	if o.Terms().DepositPercent != 50 || o.DepositDue().Cents() != 50_000 {
		t.Errorf("open order: %d%%, due %v; want 50%% and R$ 500,00", o.Terms().DepositPercent, o.DepositDue())
	}
	r := o.Record()
	restored, err := order.Restore(r, o.Workflow())
	if err != nil {
		t.Fatal(err)
	}
	wantWaiting(t, restored)
}

func TestRelease_RefusedAfterTheSystemReleased(t *testing.T) {
	t.Parallel()

	// A list that goes straight to ready keeps the released order waiting
	// (a guard fails), so the owner could still try to release it.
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
	spec := testkit.NewOrder().WithTerms(func(tr *order.Terms) { tr.DepositPercent = 0 }).Spec(t)
	spec.Workflow = wf
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.Advance("awaiting_deposit", order.Move{}, owner(t, o), date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if !o.ReleasedBySystem() || o.Phase() != workflow.PhaseAwaitingDeposit || o.AwaitsSystemRelease() {
		t.Fatalf("released %v at %s, want released and still waiting for staff", o.ReleasedBySystem(), o.Phase())
	}
	if err := o.Release(owner(t, o), date(t, "2026-12-02"), day1); !errors.Is(err, order.ErrAlreadyReleased) {
		t.Errorf("owner's release: err = %v, want ErrAlreadyReleased", err)
	}
	if err := o.ReleaseWithoutDeposit(date(t, "2026-12-02"), day1); !errors.Is(err, order.ErrAlreadyReleased) {
		t.Errorf("system release again: err = %v, want ErrAlreadyReleased", err)
	}
}

func TestReleaseWithoutDeposit_RedeliveredEventIsAlreadyReleased(t *testing.T) {
	t.Parallel()

	// The outbox may deliver PlacedWithoutDeposit twice: the second call
	// meets an order already released and moved on, and the worker treats
	// ErrAlreadyReleased as done.
	o := testkit.NewOrder().FromStore().PlacedBeforeTheTerm().WithTerms(func(tr *order.Terms) { tr.DepositPercent = 0 }).Build(t)
	fillSourcing(t, o)
	if err := o.ReleaseWithoutDeposit(date(t, "2026-12-01"), day1); err != nil {
		t.Fatal(err)
	}
	if err := o.ReleaseWithoutDeposit(date(t, "2026-12-01"), day1); !errors.Is(err, order.ErrAlreadyReleased) {
		t.Errorf("second delivery: err = %v, want ErrAlreadyReleased", err)
	}
}

func TestAdvance_ReportsTheSystemRelease(t *testing.T) {
	t.Parallel()

	zero := func(tr *order.Terms) { tr.DepositPercent = 0 }
	tests := []struct {
		name     string
		terms    func(*order.Terms)
		to       workflow.StatusKey
		released bool
		final    workflow.StatusKey
	}{
		{"0% sent from its draft", zero, "awaiting_deposit", true, "purchasing"},
		{"0% skipping awaiting_deposit", zero, "items_arriving", true, "items_arriving"},
		{"a sinal due", func(*order.Terms) {}, "awaiting_deposit", false, "awaiting_deposit"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			o := testkit.NewOrder().WithTerms(tc.terms).Build(t)
			res, err := o.Advance(tc.to, order.Move{}, owner(t, o), date(t, "2026-12-03"), day1)
			if err != nil {
				t.Fatal(err)
			}
			if res.From.Key != "draft" || res.Moved.Key != tc.to || res.To.Key != tc.final || res.To != o.Status() || res.ReleasedBySystem != tc.released {
				t.Errorf("result = %+v, want from draft, moved to %s, ending at %s, released %v", res, tc.to, tc.final, tc.released)
			}
		})
	}
}
