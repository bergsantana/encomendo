package order_test

import (
	"slices"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The optional sinal in the app layer (ADR 0039 section 9).

// capa adds a published loose item that asks for no sinal ("Pede sinal"
// off).
func (h *harness) capa(t *testing.T) shared.ItemID {
	t.Helper()
	id := shared.ItemID(h.ids.NewID())
	h.catalog.AddItem(fake.CatalogItem{
		ID: id, Name: "Capa", Mode: catalog.ModeToOrder, Price: brl(t, 20_000), LeadDays: 5, Published: true, NoDeposit: true,
	})
	return id
}

// The quote of a new order, staff and store page alike, asks for the
// store's percent when "Pedir sinal" is on and any line asks, and for none
// otherwise: all or nothing (ADR 0039, the user's answer 9, choice C).
func TestQuote_TheSinalFollowsTheSwitches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		storeAsks  bool
		withBanco  bool // a line that asks
		wantPct    int
		wantNoSnal bool
	}{
		{"a line asks", true, true, 50, false},
		{"no line asks", true, false, 0, true},
		{"the store asks for none", false, true, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			h := storeHarness(t)
			h.facts.Edit(func(f *apporder.StoreFacts) { f.AsksDeposit = c.storeAsks })
			lines := []apporder.LineRequest{{Item: h.capa(t), Quantity: 1}}
			if c.withBanco {
				lines = append(lines, h.bancoLine())
			}
			staff, err := h.svc.Quote(h.staff(t), apporder.QuoteInput{Lines: lines, Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
			if err != nil {
				t.Fatal(err)
			}
			if staff.DepositPercent != c.wantPct || staff.NoDepositDue != c.wantNoSnal || staff.DepositDue.IsZero() != c.wantNoSnal {
				t.Errorf("staff quote: %d%%, no sinal %v, due %v; want %d%% and %v", staff.DepositPercent, staff.NoDepositDue, staff.DepositDue, c.wantPct, c.wantNoSnal)
			}
			page := h.quote(h.page(), t, lines)
			if page.DepositPercent != c.wantPct || page.NoDepositDue != c.wantNoSnal || page.Deposit.IsZero() != c.wantNoSnal {
				t.Errorf("store page quote: %d%%, no sinal %v, sinal %v; want %d%% and %v", page.DepositPercent, page.NoDepositDue, page.Deposit, c.wantPct, c.wantNoSnal)
			}
		})
	}
}

// A store page order with no sinal due is no longer released by the
// worker: since ADR 0048 (section 2, ADR 0039 choice E amended) it waits
// for its payment at checkout, the whole order, and Place publishes only
// order.created; so does one with a sinal.
func TestStorefrontPlace_NoSinalWaitsForTheCheckoutPayment(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	h.catalog.SetAsksDeposit(h.banco, false)
	placed, id := h.place(h.page(), t, nil)
	if !placed.NoDepositDue || !placed.Deposit.IsZero() || placed.PaymentTerm == nil ||
		placed.PaymentTerm.Kind != order.PaymentBalance || placed.PaymentTerm.Amount != placed.Total {
		t.Errorf("placed = %+v, want no sinal due and the whole order asked at checkout", placed)
	}
	if got := h.events.Names(); !slices.Equal(got, []string{"order.created"}) {
		t.Fatalf("events = %v, want only order.created", got)
	}
	rec, _ := h.repo.Stored(h.store, id)
	if !rec.ReleaseDate.IsZero() || rec.StatusKey != "awaiting_deposit" || rec.Checkout == nil {
		t.Errorf("stored at %s released %v term %v; want it waiting for its payment", rec.StatusKey, rec.ReleaseDate, rec.Checkout)
	}

	h2 := storeHarness(t)
	placed, _ = h2.place(h2.page(), t, nil)
	if placed.NoDepositDue || h2.events.Names()[len(h2.events.Names())-1] != "order.created" {
		t.Errorf("an order with a sinal: %+v, events %v", placed, h2.events.Names())
	}
}

// "Salvar e enviar ao cliente" with no sinal due releases the order as the
// system and moves it on (ADR 0039 section 9), dated after the shelf and
// the plan were read, and the release holds its stock in the same call.
func TestCreate_SentWithNoSinalIsReleasedAndHoldsItsStock(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	h.catalog.SetAsksDeposit(id, false)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) {
		in.Lines, in.SendToCustomer = []apporder.LineRequest{{Item: id, Quantity: 2}}, true
	}).Order
	it := itemView(t, v)
	if v.Status.Key != "purchasing" || it.Status != order.ItemReserved {
		t.Errorf("sent: status %s, item %s; want purchasing with the item reserved", v.Status.Key, it.Status)
	}
	if n, held := h.stock.Held(it.ID); !held || n != 2 {
		t.Errorf("held %d (%v), want 2", n, held)
	}
	rec, _ := h.repo.Stored(h.store, v.ID)
	if v.Version != rec.Version || rec.ReleaseDate != shared.DateOf(start, time.UTC) {
		t.Errorf("view version %d, stored %d, release %v; want them equal and released today", v.Version, rec.Version, rec.ReleaseDate)
	}
	want := []string{"order.created", "order.advanced", "order.released_no_deposit", "order.advanced"}
	if got := h.events.Names(); !slices.Equal(got, want) {
		t.Errorf("events = %v, want %v", got, want)
	}
	if got, err := h.svc.Get(h.staff(t), v.ID); err != nil || got.Version != v.Version {
		t.Errorf("Get = version %d, %v; want the created view's %d", got.Version, err, v.Version)
	}
}

// A change that moves what is still to pay publishes
// order.amount_due_changed, so the worker cancels the open charges (ADR
// 0039 section 6); one that leaves it publishes nothing more. An owner's
// 0% on an order waiting for its sinal releases it as the system.
func TestChange_PublishesTheAmountDueAndTheSystemsRelease(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	change := func(qty int, terms apporder.TermsInput) apporder.View {
		t.Helper()
		out, err := h.svc.Change(h.owner(t), apporder.ChangeInput{
			Order: v.ID, Lines: []apporder.LineRequest{{Item: h.banco, Quantity: qty}}, Terms: terms, Version: v.Version,
		})
		if err != nil {
			t.Fatalf("Change: %v", err)
		}
		return out.Order
	}
	pickup := apporder.TermsInput{Handover: order.HandoverPickup}
	before := len(h.events.Names())
	v = change(1, pickup)
	if got := h.events.Names()[before:]; !slices.Equal(got, []string{"order.changed"}) {
		t.Errorf("an unchanged basket: events %v, want only order.changed", got)
	}
	before = len(h.events.Names())
	v = change(2, pickup)
	if got := h.events.Names()[before:]; !slices.Equal(got, []string{"order.changed", "order.amount_due_changed"}) {
		t.Errorf("a second banco: events %v", got)
	}
	before = len(h.events.Names())
	zero := 0
	v = change(2, apporder.TermsInput{Handover: order.HandoverPickup, DepositPercent: &zero})
	want := []string{"order.changed", "order.amount_due_changed", "order.released_no_deposit", "order.advanced"}
	if got := h.events.Names()[before:]; !slices.Equal(got, want) || v.Status.Key != "purchasing" {
		t.Errorf("0%% while waiting: events %v at %s, want %v at purchasing", got, v.Status.Key, want)
	}
}

// An open order keeps its sinal when the owner turns "Pedir sinal" off
// (ADR 0039, choice D): nothing recomputes the percent.
func TestChange_AnOpenOrderKeepsItsSinal(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	h.facts.Edit(func(f *apporder.StoreFacts) { f.AsksDeposit = false })
	out, err := h.svc.Change(h.staff(t), apporder.ChangeInput{
		Order: v.ID, Lines: []apporder.LineRequest{{Item: h.banco, Quantity: 2}},
		Terms: apporder.TermsInput{Handover: order.HandoverPickup}, Version: v.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Order.Terms.DepositPercent != 50 || out.Order.Status.Key != "awaiting_deposit" {
		t.Errorf("after the switch: %d%% at %s, want 50%% still waiting", out.Order.Terms.DepositPercent, out.Order.Status.Key)
	}
}

// The tracking page of an order with no sinal due never says "Aguardando o
// sinal", even in the moment before the worker releases it: the client sees
// "Pedido confirmado" with nothing due (ADR 0039 section 9).
func TestTrack_NoSinalAwaitsNothing(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	h.catalog.SetAsksDeposit(h.banco, false)
	placed, _ := h.place(h.page(), t, nil)
	v, err := h.svc.Storefront().Track(h.page(), tokenOf(t, placed.TrackingURL))
	if err != nil {
		t.Fatal(err)
	}
	if v.AwaitingDeposit || !v.DepositDue.IsZero() {
		t.Errorf("tracking = awaiting %v, sinal due %v; want an order that awaits nothing", v.AwaitingDeposit, v.DepositDue)
	}
}
