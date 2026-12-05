package order_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestNew_StoreOrderStartsAwaitingDeposit(t *testing.T) {
	t.Parallel()

	for _, wf := range testkit.Presets(t) {
		t.Run(wf.Key(), func(t *testing.T) { checkStoreOrderStart(t, wf) })
	}
}

func checkStoreOrderStart(t *testing.T, wf workflow.Workflow) {
	t.Helper()
	{
		o := testkit.NewOrder().WithPreset(wf.Key()).WithItems(2).FromStore().Build(t)
		if o.Phase() != workflow.PhaseAwaitingDeposit {
			t.Errorf("%s: phase = %s, want awaiting_deposit", wf.Key(), o.Phase())
		}
		if o.Origin() != order.OriginStore || !o.CreatedBy().IsZero() {
			t.Errorf("%s: origin %q, created by %v", wf.Key(), o.Origin(), o.CreatedBy())
		}
		if c, ok := o.Contact(); !ok || c.Name.String() != "Ana Cliente" {
			t.Errorf("%s: contact = %+v, %v", wf.Key(), c, ok)
		}
		h := o.PendingHistory()
		if len(h) != 1 || h[0].Kind != order.HistoryCreated || h[0].Origin != order.OriginStore || !h[0].By.IsZero() {
			t.Errorf("%s: history = %+v", wf.Key(), h)
		}
		if !o.HasPendingSourcing() || len(o.PendingSourcing()) != 2 {
			t.Errorf("%s: pending sourcing = %v", wf.Key(), o.PendingSourcing())
		}
		for _, i := range o.Items() {
			if !i.SourcingPending() || i.Sourcing().Supplier != (shared.SupplierID{}) {
				t.Errorf("%s: item %s pending %v sourcing %+v", wf.Key(), i.ID(), i.SourcingPending(), i.Sourcing())
			}
		}
	}
}

func TestNew_AdminOrderIsUnchanged(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().Build(t)
	if o.Origin() != order.OriginAdmin || o.HasPendingSourcing() {
		t.Errorf("origin %q, pending %v", o.Origin(), o.HasPendingSourcing())
	}
	if _, ok := o.Contact(); ok {
		t.Error("an admin order has a placed contact")
	}
	if got := o.PendingHistory()[0].Origin; got != order.OriginAdmin {
		t.Errorf("created entry origin = %q", got)
	}
}

func TestNew_StoreOrderNeedsContactAndNoStaff(t *testing.T) {
	t.Parallel()

	tests := map[string]func(t *testing.T, s *order.NewSpec){
		"a staff author": func(t *testing.T, s *order.NewSpec) { s.By = owner(t, testkit.NewOrder().Build(t)) },
		"no contact":     func(_ *testing.T, s *order.NewSpec) { s.Contact = nil },
		"a freight":      func(t *testing.T, s *order.NewSpec) { s.Terms.Freight = brl(t, 1000) },
		"a discount":     func(t *testing.T, s *order.NewSpec) { s.Terms.Discount = brl(t, 1000) },
		"a sourcing snapshot": func(_ *testing.T, s *order.NewSpec) {
			s.Lines[0].Items[0].Sourcing = order.Sourcing{SupplierName: "Selaria"}
		},
		"an unknown origin": func(_ *testing.T, s *order.NewSpec) { s.Origin = "app" },
	}
	for name, edit := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := testkit.NewOrder().FromStore().Spec(t)
			edit(t, &s)
			if _, err := order.New(s); !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("New = %v, want shared.ErrInvalid", err)
			}
		})
	}
	// Review of PR B: an order with no author is a store page order, never
	// an admin one, and a client token is no staff author.
	for name, by := range map[string]func(t *testing.T) shared.Principal{
		"an admin order with no author": func(*testing.T) shared.Principal { return shared.Principal{} },
		"an admin order by a client": func(t *testing.T) shared.Principal {
			p, err := shared.NewClientPrincipal(shared.ClientAccountID(testkit.NextID()))
			if err != nil {
				t.Fatal(err)
			}
			return p
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := testkit.NewOrder().Spec(t)
			s.By = by(t)
			if _, err := order.New(s); !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("New = %v, want shared.ErrInvalid", err)
			}
		})
	}
	t.Run("an admin order with a contact", func(t *testing.T) {
		t.Parallel()
		s := testkit.NewOrder().Spec(t)
		c, err := order.NewPlacedContact("Ana", "", "")
		if err != nil {
			t.Fatal(err)
		}
		s.Contact = &c
		if _, err := order.New(s); !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("New = %v, want shared.ErrInvalid", err)
		}
	})
}

func TestNewPlacedContact(t *testing.T) {
	t.Parallel()

	c, err := order.NewPlacedContact("  Ana Souza ", " Ana@Example.com ", " Portão azul ")
	if err != nil || c.Name.String() != "Ana Souza" || c.Email.Key() != "ana@example.com" || c.Note != "Portão azul" {
		t.Fatalf("NewPlacedContact = %+v, %v", c, err)
	}
	if c, err := order.NewPlacedContact("Ana", "", ""); err != nil || !c.Email.IsZero() {
		t.Errorf("no email = %+v, %v", c, err)
	}
	long := make([]rune, 501)
	for i := range long {
		long[i] = 'a'
	}
	_, err = order.NewPlacedContact(" ", "não é email", string(long))
	want := map[string]string{
		"contact.name":  "Informe seu nome.",
		"contact.email": "Confira o e-mail.",
		"contact.note":  "Use uma observação de até 500 caracteres.",
	}
	if got := fieldsOf(err); len(got) != len(want) {
		t.Fatalf("fields = %v, want %v", got, want)
	} else {
		for f, m := range want {
			if got[f] != m {
				t.Errorf("%s = %q, want %q", f, got[f], m)
			}
		}
	}
}

// The Kit Scrambler reference, placed on the store page: the promise counts
// from the day it is placed, and again from the deposit (ADR 0030), so 15 +
// 3 + 2 = day 20 both times.
func TestNew_StoreOrderKitScramblerDate(t *testing.T) {
	t.Parallel()

	spec := testkit.NewOrder().WithLine(cb500x(t)).FromStore().Spec(t)
	spec.Now = time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)
	spec.Today = date(t, "2026-11-28")
	o, err := order.New(spec)
	if err != nil {
		t.Fatal(err)
	}
	if got := o.Promise(); got != date(t, "2026-12-18") {
		t.Errorf("promise when placed = %s, want 2026-12-18", got)
	}
	fillAll(t, o)
	if confirmed, err := payOnline(t, o, order.PaymentDeposit, 125_000, "2026-12-01"); err != nil || !confirmed {
		t.Fatalf("deposit: %v, %v", confirmed, err)
	}
	if got := o.Promise(); got != date(t, "2026-12-21") {
		t.Errorf("promise after the deposit = %s, want 2026-12-21", got)
	}
}

func TestPurchasable_StoreOrderIgnoresBeforeDeposit(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().FromStore().Build(t)
	if o.Purchasable(true) || o.Purchasable(false) {
		t.Error("a store page order waiting for the sinal is purchasable")
	}
	// Nothing is paid or released before the team's save fills the
	// sourcing: Compras would get lines with no supplier.
	if _, err := payOnline(t, o, order.PaymentDeposit, o.DepositDue().Cents(), "2026-12-01"); !errors.Is(err, order.ErrSourcingPending) {
		t.Errorf("paying before the sourcing = %v, want ErrSourcingPending", err)
	}
	if err := o.Release(owner(t, o), date(t, "2026-12-01"), day1); !errors.Is(err, order.ErrSourcingPending) {
		t.Errorf("releasing before the sourcing = %v, want ErrSourcingPending", err)
	}
	if len(o.Payments()) != 0 {
		t.Error("a refused payment was recorded")
	}
	fillAll(t, o)
	if _, err := payOnline(t, o, order.PaymentDeposit, o.DepositDue().Cents(), "2026-12-01"); err != nil {
		t.Fatal(err)
	}
	if !o.Purchasable(false) {
		t.Error("a store page order with its sinal paid is not purchasable")
	}
}

// payOnline records, as the system, a Pix through Asaas of cents on today:
// the only way a store page order is paid (ADR 0048).
func payOnline(t *testing.T, o *order.Order, kind order.PaymentKind, cents int64, today string) (bool, error) {
	t.Helper()
	s := online(t, o, kind, cents)
	s.Today = date(t, today)
	return o.RecordOnlinePayment(s)
}

// fillAll fills every pending item's sourcing, as the first staff save does.
func fillAll(t *testing.T, o *order.Order) {
	t.Helper()
	by := map[shared.OrderItemID]order.Sourcing{}
	for id := range o.PendingSourcing() {
		by[id] = order.Sourcing{Supplier: shared.SupplierID(testkit.NextID()), SupplierName: "Selaria"}
	}
	if err := o.FillSourcing(by); err != nil {
		t.Fatal(err)
	}
}

func TestFillSourcing_OnlyPending(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().WithItems(2).FromStore().Build(t)
	ids := o.Items()
	one := map[shared.OrderItemID]order.Sourcing{ids[0].ID(): {SupplierName: "Selaria"}}
	if err := o.FillSourcing(one); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("filling one of two = %v, want shared.ErrInvalid", err)
	}
	stranger := map[shared.OrderItemID]order.Sourcing{ids[0].ID(): {}, shared.OrderItemID(testkit.NextID()): {}}
	if err := o.FillSourcing(stranger); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an item of no order = %v, want shared.ErrInvalid", err)
	}
	negative := brl(t, -1)
	bad := map[shared.OrderItemID]order.Sourcing{ids[0].ID(): {Cost: &negative}, ids[1].ID(): {}}
	if err := o.FillSourcing(bad); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a negative cost = %v, want shared.ErrInvalid", err)
	}
	if !o.HasPendingSourcing() {
		t.Fatal("a refused fill changed the order")
	}
	fillAll(t, o)
	if o.HasPendingSourcing() || o.Items()[0].Sourcing().SupplierName != "Selaria" {
		t.Errorf("after the fill: pending %v, sourcing %+v", o.HasPendingSourcing(), o.Items()[0].Sourcing())
	}
	if err := o.FillSourcing(map[shared.OrderItemID]order.Sourcing{ids[0].ID(): {}}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("filling a filled item = %v, want shared.ErrInvalid", err)
	}
	if err := testkit.NewOrder().Build(t).FillSourcing(nil); err != nil {
		t.Errorf("an admin order has nothing to fill, and an empty fill is fine: %v", err)
	}
}

func TestRestore_PendingSourcingOnlyForStoreOrders(t *testing.T) {
	t.Parallel()

	store := testkit.NewOrder().FromStore().Build(t)
	again := restoreAt(t, store, store.Status().Key, nil)
	if !again.HasPendingSourcing() || again.Origin() != order.OriginStore {
		t.Errorf("restored: pending %v origin %q", again.HasPendingSourcing(), again.Origin())
	}
	if c, ok := again.Contact(); !ok || c.Name.String() != "Ana Cliente" {
		t.Errorf("restored contact = %+v, %v", c, ok)
	}

	broken := map[string]func(r *order.Record){
		"pending sourcing on an admin order": func(r *order.Record) {
			r.Origin, r.Contact = order.OriginAdmin, nil
		},
		"a store order with no contact": func(r *order.Record) { r.Contact = nil },
		"an unknown origin":             func(r *order.Record) { r.Origin = "app" },
		"pending with a sourcing": func(r *order.Record) {
			r.Lines[0].Items[0].Sourcing.SupplierName = "Selaria"
		},
	}
	for name, edit := range broken {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := store.Record()
			edit(&r)
			if _, err := order.Restore(r, store.Workflow()); !errors.Is(err, order.ErrInvalidRecord) {
				t.Errorf("Restore = %v, want ErrInvalidRecord", err)
			}
		})
	}
	admin := testkit.NewOrder().Build(t)
	if old := restoreAt(t, admin, admin.Status().Key, func(r *order.Record) { r.Origin = "" }); old.Origin() != order.OriginAdmin {
		t.Errorf("a record from before M7 restores as %q", old.Origin())
	}
}

func TestClaimedAndUnlinkClient(t *testing.T) {
	t.Parallel()

	o := testkit.NewOrder().FromStore().Build(t)
	ana := shared.ClientAccountID(testkit.NextID())
	bia := shared.ClientAccountID(testkit.NextID())
	at := time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)

	newLink := shared.SecretHash{9}
	if err := o.UnlinkClient(owner(t, o), newLink, at); !errors.Is(err, order.ErrNotLinked) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("unlink with no account = %v, want ErrNotLinked", err)
	}
	if err := o.Claimed(ana, at); err != nil || o.ClientAccount() != ana {
		t.Fatalf("claim = %v, account %v", err, o.ClientAccount())
	}
	if err := o.Claimed(ana, at); err != nil {
		t.Errorf("claiming again = %v, want nil", err)
	}
	if err := o.Claimed(bia, at); !errors.Is(err, order.ErrClaimedByOther) || o.ClientAccount() != ana {
		t.Errorf("another claim = %v, account %v; the first claim wins", err, o.ClientAccount())
	}
	if err := o.Claimed(shared.ClientAccountID{}, at); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a claim with no account = %v", err)
	}
	by := owner(t, o)
	if err := o.UnlinkClient(shared.Principal{}, newLink, at); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unlink with no staff member = %v", err)
	}
	if err := o.UnlinkClient(by, shared.SecretHash{}, at); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("unlink with no new tracking token = %v", err)
	}
	if err := o.UnlinkClient(by, newLink, at); err != nil || !o.ClientAccount().IsZero() {
		t.Fatalf("unlink = %v, account %v", err, o.ClientAccount())
	}
	if o.Record().Tracking != newLink {
		t.Error("unlink kept the old tracking link, which whoever claimed by mistake holds")
	}
	var kinds []order.HistoryKind
	for _, h := range o.PendingHistory() {
		kinds = append(kinds, h.Kind)
	}
	want := []order.HistoryKind{order.HistoryCreated, order.HistoryClientLinked, order.HistoryClientUnlinked, order.HistoryTrackingLink}
	if len(kinds) != len(want) {
		t.Fatalf("history = %v, want %v", kinds, want)
	}
	for i := range want {
		if kinds[i] != want[i] {
			t.Errorf("history[%d] = %s, want %s", i, kinds[i], want[i])
		}
	}
	h := o.PendingHistory()
	if !h[1].By.IsZero() || h[2].By != by.UserID() {
		t.Errorf("authors: linked %v, unlinked %v", h[1].By, h[2].By)
	}
	if err := o.Claimed(bia, at); err != nil || o.ClientAccount() != bia {
		t.Errorf("after the unlink another account claims: %v, %v", err, o.ClientAccount())
	}
	restored := restoreAt(t, o, o.Status().Key, nil)
	if restored.ClientAccount() != bia {
		t.Errorf("restored account = %v", restored.ClientAccount())
	}
}

func TestClientStateOf_EveryStatusAndPhase(t *testing.T) {
	t.Parallel()

	released := []workflow.Phase{workflow.PhaseConfirmed, workflow.PhaseSourcing, workflow.PhaseAssembling, workflow.PhaseReady, workflow.PhaseHandedOver}
	waitingPhases := []workflow.Phase{workflow.PhaseDraft, workflow.PhaseAwaitingDeposit, workflow.PhaseCancelled}
	tests := []struct {
		status order.ItemStatus
		mode   catalog.SourcingMode
		want   order.ClientState
	}{
		{order.ItemToBuy, catalog.ModeToOrder, order.ClientWaiting},
		{order.ItemSentToSupplier, catalog.ModeToOrder, order.ClientWaiting},
		{order.ItemInTransit, catalog.ModeToOrder, order.ClientWaiting},
		{order.ItemReceived, catalog.ModeToOrder, order.ClientReady},
		{order.ItemInstalled, catalog.ModeToOrder, order.ClientReady},
		{order.ItemToBuy, catalog.ModeStock, order.ClientWaiting},
		{order.ItemInTransit, catalog.ModeStock, order.ClientWaiting},
		{order.ItemReceived, catalog.ModeStock, order.ClientReady},
		{order.ItemReserved, catalog.ModeStock, order.ClientReserved},
		{order.ItemInstalled, catalog.ModeStock, order.ClientReady},
		{order.ItemPlanned, catalog.ModeInHouse, order.ClientInProduction},
		{order.ItemInProduction, catalog.ModeInHouse, order.ClientInProduction},
		{order.ItemReady, catalog.ModeInHouse, order.ClientReady},
		{order.ItemInstalled, catalog.ModeInHouse, order.ClientReady},
	}
	for _, tt := range tests {
		for _, phase := range released {
			if got := order.ClientStateOf(tt.status, tt.mode, phase); got != tt.want {
				t.Errorf("%s %s in %s = %q, want %q", tt.mode, tt.status, phase, got, tt.want)
			}
		}
		for _, phase := range waitingPhases {
			if got := order.ClientStateOf(tt.status, tt.mode, phase); got != "" {
				t.Errorf("%s %s in %s = %q, want no word", tt.mode, tt.status, phase, got)
			}
		}
	}
}
