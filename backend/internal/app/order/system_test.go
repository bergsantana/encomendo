package order_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The worker's order writes (ADR 0039): only the store's own system
// principal runs them, and they follow the staff payment and release path.

func (h *harness) orderSystem(t *testing.T) *apporder.System {
	t.Helper()
	y, err := apporder.NewSystem(apporder.SystemDeps{
		Repo: h.repo, Measurements: h.measures, Catalog: h.catalog, Stock: h.stock, Workflows: h.workflows, Store: h.facts,
		Tx: h.tx, Events: h.events, Clock: h.clock, IDs: h.ids,
	})
	if err != nil {
		t.Fatal(err)
	}
	return y
}

// asSystem is the worker's context in the store of tenant.
func asSystem(t *testing.T, tenant shared.TenantID) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

// online is a Pix sinal of amount cents for order id, from a fresh attempt.
func (h *harness) online(id shared.OrderID, kind order.PaymentKind, amount shared.Money) apporder.OnlinePaymentInput {
	return apporder.OnlinePaymentInput{
		Tenant: h.store, Order: id, Kind: kind, Amount: amount, Method: order.MethodPix,
		Charge: shared.ChargeID(h.ids.NewID()), Attempt: shared.ChargeAttemptID(h.ids.NewID()),
	}
}

// payOnline records, as the system, a Pix through Asaas of cents on order
// id, the only way a store page order is paid (ADR 0048), and returns the
// order as staff read it.
func (h *harness) payOnline(t *testing.T, id shared.OrderID, kind order.PaymentKind, cents int64) apporder.View {
	t.Helper()
	if _, err := h.orderSystem(t).RecordOnlinePayment(asSystem(t, h.store), h.online(id, kind, brl(t, cents))); err != nil {
		t.Fatalf("RecordOnlinePayment: %v", err)
	}
	v, err := h.svc.Get(h.staff(t), id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// newEvents returns the names of the events published since before.
func (h *harness) newEvents(before int) []string { return h.events.Names()[before:] }

func TestNewSystem_RefusesAMissingDependency(t *testing.T) {
	t.Parallel()
	if _, err := apporder.NewSystem(apporder.SystemDeps{}); err == nil || !strings.Contains(err.Error(), "Repo") {
		t.Errorf("err = %v, want one naming Repo", err)
	}
}

func TestSystem_OnlyTheStoresSystemPrincipal(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, nil)
	y := h.orderSystem(t)
	other := shared.TenantID(h.ids.NewID())
	calls := map[string]func(ctx context.Context) error{
		"DueFor": func(ctx context.Context) error { _, err := y.DueFor(ctx, h.store, id); return err },
		"RecordOnlinePayment": func(ctx context.Context) error {
			_, err := y.RecordOnlinePayment(ctx, h.online(id, order.PaymentDeposit, brl(t, 50_000)))
			return err
		},
		"RefundOnlinePayment": func(ctx context.Context) error {
			_, err := y.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{Tenant: h.store, Order: id, Payment: shared.PaymentID(h.ids.NewID()), Amount: brl(t, 1)})
			return err
		},
		"ReleaseWithoutDeposit": func(ctx context.Context) error { return y.ReleaseWithoutDeposit(ctx, h.store, id) },
	}
	callers := map[string]struct {
		ctx  context.Context
		want error
	}{
		"nobody":                        {context.Background(), shared.ErrUnauthenticated},
		"the owner":                     {h.owner(t), shared.ErrForbidden},
		"the store page":                {h.page(), shared.ErrUnauthenticated},
		"another store's system":        {asSystem(t, other), authz.ErrScopeMismatch},
		"a client on the store page":    {h.pageAs(t, h.account()), shared.ErrForbidden},
		"a client in Minhas encomendas": {clientArea(t, h.account()), shared.ErrForbidden},
	}
	for name, call := range calls {
		for who, c := range callers {
			if err := call(c.ctx); !errors.Is(err, c.want) {
				t.Errorf("%s by %s: %v, want %v", name, who, err, c.want)
			}
		}
	}
	if n := len(h.events.Names()); n != 1 {
		t.Errorf("events = %v, want only the order's creation", h.events.Names())
	}
}

// The staff use cases stay shut to the system principal: no grant reaches
// them.
func TestSystem_StaffUseCasesStillRefuseTheSystemPrincipal(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	_, err := h.svc.RecordPayment(asSystem(t, h.store), apporder.PaymentInput{
		Order: v.ID, Kind: order.PaymentDeposit, AmountCents: 50_000, Method: order.MethodPix, Version: v.Version, Idempotency: h.key(),
	})
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff RecordPayment as the system: %v, want forbidden", err)
	}
	if _, err := h.svc.Release(asSystem(t, h.store), apporder.VersionInput{Order: v.ID, Version: v.Version}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff Release as the system: %v, want forbidden", err)
	}
}

func TestSystem_DueFor(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	due, err := h.orderSystem(t).DueFor(asSystem(t, h.store), h.store, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := apporder.OrderDue{
		Order: v.ID, Number: v.Number, Currency: "BRL", DepositOwed: brl(t, 50_000), BalanceDue: brl(t, 100_000),
		Total: brl(t, 100_000), AwaitingDeposit: true,
	}
	if due != want {
		t.Errorf("DueFor = %+v, want %+v", due, want)
	}
	if _, err := h.orderSystem(t).DueFor(asSystem(t, h.store), h.store, shared.OrderID(h.ids.NewID())); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("an unknown order: %v, want ErrNotFound", err)
	}
}

// An online sinal on a store page order fills its sourcing, records the
// payment with its charge, releases the order and moves it on, publishing
// what a sinal recorded by hand publishes; a redelivery records nothing.
func TestSystem_RecordOnlinePayment_ReleasesAStorePageOrder(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	_, id := h.place(h.page(), t, nil)
	y, ctx := h.orderSystem(t), asSystem(t, h.store)
	in := h.online(id, order.PaymentDeposit, brl(t, 50_000))
	before := len(h.events.Names())

	got, err := y.RecordOnlinePayment(ctx, in)

	if err != nil || !got.DepositConfirmed {
		t.Fatalf("RecordOnlinePayment = %+v, %v; want the sinal confirmed", got, err)
	}
	// Every new store page order waits for its payment at checkout (ADR
	// 0048), which the sinal settles.
	want := []string{"order.payment_recorded", "order.deposit_confirmed", "order.checkout_paid", "order.advanced"}
	if names := h.newEvents(before); !slices.Equal(names, want) {
		t.Errorf("events = %v, want %v", names, want)
	}
	rec, _ := h.repo.Stored(h.store, id)
	if rec.ReleaseDate.IsZero() || rec.StatusKey != "purchasing" || rec.Lines[0].Items[0].SourcingPending {
		t.Errorf("stored: release %v, status %s, sourcing pending %v; want released, moved on, sourced",
			rec.ReleaseDate, rec.StatusKey, rec.Lines[0].Items[0].SourcingPending)
	}
	if p := rec.Payments; len(p) != 1 || p[0].ID != got.Payment || p[0].Attempt != in.Attempt || p[0].Charge != in.Charge || !p[0].By.IsZero() {
		t.Errorf("payments = %+v, want the system's, naming its attempt", p)
	}
	if h.catalog.SourcingCalls() != 1 {
		t.Errorf("sourcing calls = %d, want the store page order's first save", h.catalog.SourcingCalls())
	}

	before = len(h.events.Names())
	again, err := y.RecordOnlinePayment(ctx, in)
	if err != nil || again.Payment != got.Payment || again.DepositConfirmed || len(h.newEvents(before)) != 0 {
		t.Errorf("redelivery = %+v, %v, events %v; want the same payment and nothing new", again, err, h.newEvents(before))
	}
	if rec, _ := h.repo.Stored(h.store, id); len(rec.Payments) != 1 {
		t.Errorf("payments after the redelivery = %d, want 1", len(rec.Payments))
	}
}

// A payment above what is still to pay comes back as the domain's
// sentinel, unchanged, and writes nothing (ADR 0039 section 6).
func TestSystem_RecordOnlinePayment_AboveTheBalance(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	before := len(h.events.Names())
	_, err := h.orderSystem(t).RecordOnlinePayment(asSystem(t, h.store), h.online(v.ID, order.PaymentBalance, brl(t, 100_001)))
	if !errors.Is(err, order.ErrPaymentExceedsDue) {
		t.Fatalf("err = %v, want order.ErrPaymentExceedsDue", err)
	}
	if rec, _ := h.repo.Stored(h.store, v.ID); len(rec.Payments) != 0 || len(h.newEvents(before)) != 0 {
		t.Errorf("payments %v, events %v; want none", rec.Payments, h.newEvents(before))
	}
	card := h.online(v.ID, order.PaymentDeposit, brl(t, 50_000))
	card.Method, card.Installments = order.MethodCreditCard, 13
	var ve *shared.ValidationError
	if _, err := h.orderSystem(t).RecordOnlinePayment(asSystem(t, h.store), card); !errors.As(err, &ve) {
		t.Errorf("13 installments: %v, want a ValidationError", err)
	}
}

// The release an online sinal makes holds the stock, as a staff sinal's.
func TestSystem_RecordOnlinePayment_HoldsTheStock(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	v := h.create(h.staff(t), t, func(in *apporder.CreateInput) {
		in.Lines, in.SendToCustomer = []apporder.LineRequest{{Item: id, Quantity: 2}}, true
	}).Order
	if _, err := h.orderSystem(t).RecordOnlinePayment(asSystem(t, h.store), h.online(v.ID, order.PaymentDeposit, v.DepositDue)); err != nil {
		t.Fatal(err)
	}
	if n, held := h.stock.Held(v.Items[0].ID); !held || n != 2 {
		t.Errorf("held %d (%v), want 2", n, held)
	}
}

func TestSystem_RefundOnlinePayment(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	v := h.waiting(t)
	y, ctx := h.orderSystem(t), asSystem(t, h.store)
	paid, err := y.RecordOnlinePayment(ctx, h.online(v.ID, order.PaymentDeposit, brl(t, 50_000)))
	if err != nil {
		t.Fatal(err)
	}
	refund := func(cents int64) (bool, []string) {
		t.Helper()
		before := len(h.events.Names())
		voided, err := y.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{Tenant: h.store, Order: v.ID, Payment: paid.Payment, Amount: brl(t, cents)})
		if err != nil {
			t.Fatalf("refund %d: %v", cents, err)
		}
		return voided, h.newEvents(before)
	}
	if voided, events := refund(10_000); voided || !slices.Equal(events, []string{"order.payment_refunded"}) {
		t.Errorf("partial refund: voided %v, events %v", voided, events)
	}
	if voided, events := refund(40_000); !voided || !slices.Equal(events, []string{"order.payment_voided"}) {
		t.Errorf("full refund: voided %v, events %v", voided, events)
	}
	if voided, events := refund(40_000); !voided || len(events) != 0 {
		t.Errorf("redelivered full refund: voided %v, events %v; want true and nothing new", voided, events)
	}
	rec, _ := h.repo.Stored(h.store, v.ID)
	if p := rec.Payments[0]; p.VoidReason != order.RefundReason || p.Refunded.Cents() != 50_000 || rec.ReleaseDate.IsZero() {
		t.Errorf("payment %+v, release %v; want it refunded whole and the release kept", p, rec.ReleaseDate)
	}
	_, err = y.RefundOnlinePayment(ctx, apporder.OnlineRefundInput{Tenant: h.store, Order: v.ID, Payment: shared.PaymentID(h.ids.NewID()), Amount: brl(t, 1)})
	if !errors.Is(err, order.ErrPaymentNotFound) {
		t.Errorf("an unknown payment: %v, want ErrPaymentNotFound", err)
	}
}

// A store page order placed with no sinal due before ADR 0048 is released
// by the worker: dated today, sourced, moved on, with the events of a
// release; a redelivery and an order that asks for a sinal leave nothing
// to do.
func TestSystem_ReleaseWithoutDeposit(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	h.catalog.SetAsksDeposit(h.banco, false)
	_, id := h.placeBeforeTheTerm(h.page(), t, nil)
	y, ctx := h.orderSystem(t), asSystem(t, h.store)
	before := len(h.events.Names())
	if err := y.ReleaseWithoutDeposit(ctx, h.store, id); err != nil {
		t.Fatal(err)
	}
	if got := h.newEvents(before); !slices.Equal(got, []string{"order.released_no_deposit", "order.advanced"}) {
		t.Errorf("events = %v", got)
	}
	rec, _ := h.repo.Stored(h.store, id)
	if rec.ReleaseDate.IsZero() || !rec.ReleasedBy.IsZero() || rec.StatusKey != "purchasing" || rec.Lines[0].Items[0].SourcingPending {
		t.Errorf("stored = %+v; want released by the system, moved on and sourced", rec)
	}
	written := h.repo.Written(h.store, id)
	if e := written[len(written)-2]; e.Kind != order.HistoryReleasedNoDeposit || !e.By.IsZero() {
		t.Errorf("history = %+v, want the system's release", written)
	}
	before = len(h.events.Names())
	if err := y.ReleaseWithoutDeposit(ctx, h.store, id); err != nil || len(h.newEvents(before)) != 0 {
		t.Errorf("redelivery: %v, events %v; want nil and nothing new", err, h.newEvents(before))
	}
	h2 := storeHarness(t)
	_, withSinal := h2.placeBeforeTheTerm(h2.page(), t, nil)
	before = len(h2.events.Names())
	if err := h2.orderSystem(t).ReleaseWithoutDeposit(asSystem(t, h2.store), h2.store, withSinal); err != nil || len(h2.newEvents(before)) != 0 {
		t.Errorf("an order that asks for a sinal: %v, events %v; want nil and nothing", err, h2.newEvents(before))
	}
	if rec, _ := h2.repo.Stored(h2.store, withSinal); !rec.ReleaseDate.IsZero() {
		t.Error("an order that asks for a sinal was released")
	}
}

// The system's write fails whole when a port fails: nothing is stored and
// no event goes out.
func TestSystem_AFailingPortWritesNothing(t *testing.T) {
	t.Parallel()
	h, id := stockHarness(t, 5)
	h.catalog.AddItem(fake.CatalogItem{ID: id, Name: "Dobradiça", Mode: catalog.ModeStock, Price: brl(t, 5_000), LeadDays: 10, NoDeposit: true})
	v := h.createOf(h.owner(t), t, id, 1)
	h.stock.Fail(errors.New("stock down"))
	before := len(h.events.Names())
	if _, err := h.orderSystem(t).RecordOnlinePayment(asSystem(t, h.store), h.online(v.ID, order.PaymentBalance, brl(t, 5_000))); err == nil {
		t.Fatal("no error with the stock down")
	}
	if rec, _ := h.repo.Stored(h.store, v.ID); len(rec.Payments) != 0 || len(h.newEvents(before)) != 0 {
		t.Errorf("payments %v, events %v; want none", rec.Payments, h.newEvents(before))
	}
}
