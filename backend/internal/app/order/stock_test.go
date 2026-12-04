package order_test

import (
	"context"
	"errors"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// stockHarness is a store with Estoque on and a stock item, Dobradiça
// (R$ 50,00, 10 days from its supplier), with units on the shelf.
func stockHarness(t *testing.T, units int) (*harness, shared.ItemID) {
	t.Helper()
	h := newHarness(t)
	h.facts.Edit(func(f *apporder.StoreFacts) { f.StockEnabled = true })
	id := shared.ItemID(h.ids.NewID())
	h.catalog.AddItem(fake.CatalogItem{
		ID: id, Name: "Dobradiça", Mode: catalog.ModeStock, Price: brl(t, 5_000), LeadDays: 10,
		Sourcing: order.Sourcing{Supplier: shared.SupplierID(h.ids.NewID()), SupplierName: "Ferragens Sul"},
	})
	if units > 0 {
		h.stock.Stock(id, nil, units)
	}
	return h, id
}

func (h *harness) createOf(ctx context.Context, t *testing.T, item shared.ItemID, qty int) apporder.View {
	t.Helper()
	return h.create(ctx, t, func(in *apporder.CreateInput) {
		in.Lines = []apporder.LineRequest{{Item: item, Quantity: qty}}
	}).Order
}

func itemView(t *testing.T, v apporder.View) apporder.ItemView {
	t.Helper()
	if len(v.Items) != 1 {
		t.Fatalf("%d items, want 1", len(v.Items))
	}
	return v.Items[0]
}

func TestStock_ReservesWhenComprasStarts(t *testing.T) {
	t.Parallel()
	t.Run("the deposit", func(t *testing.T) {
		t.Parallel()
		h, id := stockHarness(t, 5)
		v := h.createOf(h.owner(t), t, id, 2)
		if _, held := h.stock.Held(v.Items[0].ID); held {
			t.Fatal("a draft holds stock")
		}
		v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
		it := itemView(t, v)
		if n, held := h.stock.Held(it.ID); !held || n != 2 || it.Status != order.ItemReserved || it.Stock != order.StockReserved {
			t.Errorf("after the deposit: held %d (%v), item %s %s; want 2 reserved", n, held, it.Status, it.Stock)
		}
		if it.Expected != testDay(t, "2026-12-01") {
			t.Errorf("expected = %v, want ready on the release day", it.Expected)
		}
	})
	t.Run("the owner's release", func(t *testing.T) {
		t.Parallel()
		h, id := stockHarness(t, 5)
		v := h.createOf(h.owner(t), t, id, 1)
		v, err := h.svc.Release(h.owner(t), apporder.VersionInput{Order: v.ID, Version: v.Version})
		if err != nil {
			t.Fatal(err)
		}
		if _, held := h.stock.Held(v.Items[0].ID); !held {
			t.Error("a released order holds no stock")
		}
	})
	t.Run("leaving the draft when buying before the deposit", func(t *testing.T) {
		t.Parallel()
		h, id := stockHarness(t, 5)
		h.facts.SetPurchaseBeforeDeposit(true)
		v := h.createOf(h.owner(t), t, id, 1)
		v, err := h.svc.Advance(h.owner(t), apporder.AdvanceInput{Order: v.ID, To: "awaiting_deposit", Version: v.Version})
		if err != nil {
			t.Fatal(err)
		}
		if _, held := h.stock.Held(v.Items[0].ID); !held {
			t.Error("an order past its draft, buying before the deposit, holds no stock")
		}
	})
}

func TestStock_QuoteReadsTheShelfAndHoldsNothing(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	q, err := h.svc.Quote(h.owner(t), apporder.QuoteInput{Lines: []apporder.LineRequest{{Item: id, Quantity: 2}},
		Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	// On the shelf: ready today, then 3 assembly and 2 margin.
	if q.DeliveryDate != testDay(t, "2026-12-06") {
		t.Errorf("quote delivery = %v, want 2026-12-06 with the stock on the shelf", q.DeliveryDate)
	}
	short, id2 := stockHarness(t, 1)
	q, err = short.svc.Quote(short.owner(t), apporder.QuoteInput{Lines: []apporder.LineRequest{{Item: id2, Quantity: 2}},
		Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	if q.DeliveryDate != testDay(t, "2026-12-16") {
		t.Errorf("short quote delivery = %v, want 10 + 3 + 2 days", q.DeliveryDate)
	}
}

func TestStock_ShortItemIsBoughtWhole(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 1)
	v := h.createOf(h.owner(t), t, id, 2)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	it := itemView(t, v)
	if it.Status != order.ItemToBuy || it.Stock != order.StockOutOfStock {
		t.Errorf("item = %s %s, want to buy, Sem estoque", it.Status, it.Stock)
	}
	buy, err := h.svc.ToBuy(h.admin(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(buy.Items) != 1 || buy.Items[0].Item != it.ID || !buy.Items[0].OutOfStock {
		t.Errorf("A comprar = %+v, want the short item, Sem estoque", buy.Items)
	}
}

func TestStock_EstoqueOffUsesNone(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	h.facts.Edit(func(f *apporder.StoreFacts) { f.StockEnabled = false })
	v := h.createOf(h.owner(t), t, id, 1)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	it := itemView(t, v)
	if _, held := h.stock.Held(it.ID); held || it.Stock != order.StockNotUsed || it.Status != order.ItemToBuy {
		t.Errorf("held %v, item %s %s; want not used, to buy", held, it.Status, it.Stock)
	}
}

func TestStock_CancelReleasesAndInstallConsumes(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.createOf(h.owner(t), t, id, 2)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	item := v.Items[0].ID
	v, err := h.svc.MoveItem(h.staff(t), apporder.MoveItemInput{Order: v.ID, Item: item, To: order.ItemInstalled, Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	if consumed, _ := h.stock.Consumed(item); consumed != 2 {
		t.Errorf("installed: consumed %d, want 2", consumed)
	}

	other := h.createOf(h.owner(t), t, id, 3)
	other = h.pay(h.staff(t), t, other, order.PaymentDeposit, other.DepositDue.Cents())
	if _, err := h.svc.Cancel(h.admin(t), apporder.CancelInput{Order: other.ID, Reason: "Desistiu", Version: other.Version}); err != nil {
		t.Fatal(err)
	}
	if _, held := h.stock.Held(other.Items[0].ID); held {
		t.Error("a cancelled order still holds its stock")
	}
}

func TestStock_HoldRollsBackWithTheOrder(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.createOf(h.owner(t), t, id, 1)
	h.repo.ConcurrentWriteBeforeNextUpdate()
	_, err := h.svc.RecordPayment(h.staff(t), apporder.PaymentInput{Order: v.ID, Kind: order.PaymentDeposit,
		AmountCents: v.DepositDue.Cents(), Method: order.MethodPix, Version: v.Version, Idempotency: h.key()})
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Fatalf("err = %v, want a version conflict", err)
	}
	if _, held := h.stock.Held(v.Items[0].ID); held {
		t.Error("a failed write kept its reservation")
	}
}

func TestRecordStockDefect(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		units  int
		status order.ItemStatus
	}{
		"another unit takes its place": {3, order.ItemReserved},
		"none left: bought whole":      {1, order.ItemToBuy},
	} {
		h, id := stockHarness(t, c.units)
		v := h.createOf(h.owner(t), t, id, 1)
		v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
		in := apporder.ItemNoteInput{Order: v.ID, Item: v.Items[0].ID, Note: "Veio torta", Version: v.Version}
		if _, err := h.svc.RecordStockDefect(h.staff(t), in); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: staff err = %v, want forbidden (order:manage)", name, err)
		}
		got, err := h.svc.RecordStockDefect(h.admin(t), in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if it := itemView(t, got); it.Status != c.status {
			t.Errorf("%s: status = %s, want %s", name, it.Status, c.status)
		}
		if _, off := h.stock.Consumed(in.Item); off != 1 {
			t.Errorf("%s: written off %d, want 1", name, off)
		}
	}
}

func TestRecordStockDefect_OnlyAReservedItem(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.create(h.owner(t), t, nil).Order
	_, err := h.svc.RecordStockDefect(h.admin(t), apporder.ItemNoteInput{Order: v.ID, Item: v.Items[0].ID, Note: "x", Version: v.Version})
	if !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("err = %v, want ErrInvalidItemMove", err)
	}
}

func testDay(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestStock_AFailingReserverFailsTheCall(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.createOf(h.owner(t), t, id, 1)
	boom := errors.New("boom")
	h.stock.Fail(boom)
	_, err := h.svc.RecordPayment(h.staff(t), apporder.PaymentInput{Order: v.ID, Kind: order.PaymentDeposit,
		AmountCents: v.DepositDue.Cents(), Method: order.MethodPix, Version: v.Version, Idempotency: h.key()})
	if !errors.Is(err, boom) {
		t.Errorf("pay: err = %v, want the reserver's", err)
	}
	if _, err := h.svc.Get(h.staff(t), v.ID); !errors.Is(err, boom) {
		t.Errorf("get: err = %v, want the reserver's (the shelf is read)", err)
	}
	if _, err := h.svc.Cancel(h.admin(t), apporder.CancelInput{Order: v.ID, Reason: "x", Version: v.Version}); err != nil {
		// A draft holds nothing, but its stock item still asks Hold to release.
		if !errors.Is(err, boom) {
			t.Errorf("cancel: err = %v, want the reserver's", err)
		}
	}
}

// TestStock_NotWiredBuysAsBefore: until step 6.11 wires the reserver, a
// stock item stays undecided and is bought, as before milestone 6.
func TestStock_NotWiredBuysAsBefore(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	svc, err := apporder.NewService(apporder.Deps{
		Repo: h.repo, Measurements: fake.NewMeasurements(), Catalog: h.catalog, Customers: h.customers, Workflows: h.workflows, Store: h.facts,
		Tracking: fake.Tracking{}, WhatsApp: fake.WhatsApp{}, Idempotency: sharedfake.NewIdempotency(h.clock),
		Secrets: sharedfake.NewSecrets(), Tx: h.tx, Events: h.events, Clock: h.clock, IDs: h.ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	v := h.createOf(h.owner(t), t, id, 1)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	if it := itemView(t, v); it.Status != order.ItemToBuy || it.Stock != "" {
		t.Errorf("item = %s %q, want to buy, undecided", it.Status, it.Stock)
	}
	_, err = svc.RecordStockDefect(h.admin(t), apporder.ItemNoteInput{Order: v.ID, Item: v.Items[0].ID, Note: "x", Version: v.Version})
	if !errors.Is(err, order.ErrInvalidItemMove) {
		t.Errorf("defect: err = %v, want ErrInvalidItemMove", err)
	}
}

// TestStock_HandoverConsumesTheRestAndHoldsNothing: a handed-over order
// consumes what it still had reserved, and holds nothing after; with no
// spare stock the handover still goes through (review of PR D).
func TestStock_HandoverConsumesTheRestAndHoldsNothing(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 2)
	v := h.createOf(h.owner(t), t, id, 2)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	item := v.Items[0].ID
	v, err := h.svc.Advance(h.staff(t), apporder.AdvanceInput{Order: v.ID, To: "ready", Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	v = h.pay(h.staff(t), t, v, order.PaymentBalance, v.BalanceDue.Cents())
	pickup := order.HandoverPickup
	if _, err := h.svc.Advance(h.staff(t), apporder.AdvanceInput{Order: v.ID, To: "delivered", Handover: &pickup, Version: v.Version}); err != nil {
		t.Fatalf("handover with no spare stock: %v", err)
	}
	if consumed, _ := h.stock.Consumed(item); consumed != 2 {
		t.Errorf("consumed %d, want 2", consumed)
	}
	if n, held := h.stock.Held(item); held {
		t.Errorf("still holds %d after the handover", n)
	}
}

// TestStock_RemovingTheLastStockItemReleasesIt (review of PR D).
func TestStock_RemovingTheLastStockItemReleasesIt(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.createOf(h.owner(t), t, id, 2)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	item := v.Items[0].ID
	if _, err := h.svc.Change(h.admin(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, CustomerApproved: true,
		Lines: []apporder.LineRequest{h.bancoLine()}, Terms: apporder.TermsInput{Handover: order.HandoverPickup}}); err != nil {
		t.Fatal(err)
	}
	if n, held := h.stock.Held(item); held {
		t.Errorf("a removed item still holds %d", n)
	}
}

// TestStock_AChangeOfQuantityHoldsAgain: more units are asked again, whole.
func TestStock_AChangeOfQuantityHoldsAgain(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 3)
	v := h.createOf(h.owner(t), t, id, 2)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	got, err := h.svc.Change(h.admin(t), apporder.ChangeInput{Order: v.ID, Version: v.Version, CustomerApproved: true,
		Lines: []apporder.LineRequest{{Item: id, Quantity: 3}}, Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	it := itemView(t, got.Order)
	if n, held := h.stock.Held(it.ID); !held || n != 3 || it.Status != order.ItemReserved {
		t.Errorf("held %d (%v), status %s; want 3 reserved", n, held, it.Status)
	}
	got, err = h.svc.Change(h.admin(t), apporder.ChangeInput{Order: v.ID, Version: got.Order.Version, CustomerApproved: true,
		Lines: []apporder.LineRequest{{Item: id, Quantity: 4}}, Terms: apporder.TermsInput{Handover: order.HandoverPickup}})
	if err != nil {
		t.Fatal(err)
	}
	if it := itemView(t, got.Order); it.Status != order.ItemToBuy || it.Stock != order.StockOutOfStock {
		t.Errorf("4 of 3: %s %s, want bought whole", it.Status, it.Stock)
	}
}

// TestStock_ADepositVoidedAndPaidAgainHoldsOnce.
func TestStock_ADepositVoidedAndPaidAgainHoldsOnce(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 2)
	v := h.createOf(h.owner(t), t, id, 2)
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	v, err := h.svc.VoidPayment(h.owner(t), apporder.VoidPaymentInput{Order: v.ID, Payment: v.Payments[0].ID, Reason: "Errado", Version: v.Version})
	if err != nil {
		t.Fatal(err)
	}
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	if n, held := h.stock.Held(v.Items[0].ID); !held || n != 2 || itemView(t, v).Status != order.ItemReserved {
		t.Errorf("held %d (%v); want the same 2, reserved once", n, held)
	}
}

// TestStock_APurchasingWriteKeepsTheReservation: Compras saves the order
// too, and the reserved item stays held (review of PR D).
func TestStock_APurchasingWriteKeepsTheReservation(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.create(h.owner(t), t, func(in *apporder.CreateInput) {
		in.Lines = []apporder.LineRequest{h.bancoLine(), {Item: id, Quantity: 2}}
	}).Order
	v = h.pay(h.staff(t), t, v, order.PaymentDeposit, v.DepositDue.Cents())
	var banco, dobradica shared.OrderItemID
	for _, it := range v.Items {
		if it.CatalogItem == id {
			dobradica = it.ID
		} else {
			banco = it.ID
		}
	}
	err := h.svc.MovePurchased(h.admin(t), []apporder.PurchaseMoveInput{
		{Order: v.ID, Move: order.PurchaseMove{Item: banco, To: order.ItemSentToSupplier, Ref: "C-0001"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, held := h.stock.Held(dobradica); !held || n != 2 {
		t.Errorf("after a purchasing write: held %d (%v), want 2", n, held)
	}
}

// TestStock_AVisualizadorReadsOrdersWithUndecidedStock: a draft's stock
// item asks the stock on every read, and a Visualizador's reads (the
// order, the list, Hoje) still answer (review of milestone 6).
func TestStock_AVisualizadorReadsOrdersWithUndecidedStock(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.createOf(h.owner(t), t, id, 2)
	if _, err := h.svc.Get(h.viewer(t), v.ID); err != nil {
		t.Errorf("Get: %v", err)
	}
	if _, err := h.svc.List(h.viewer(t), apporder.ListFilter{}, shared.PageRequest{}); err != nil {
		t.Errorf("List: %v", err)
	}
	if _, err := h.svc.Today(h.viewer(t)); err != nil {
		t.Errorf("Today: %v", err)
	}
}
