package order_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// checkoutHarness is a store page harness with its Asaas account approved
// (ADR 0046, ADR 0048); asks says whether the store asks for a sinal.
func checkoutHarness(t *testing.T, asks bool) (*harness, *fake.Online) {
	t.Helper()
	h := storeHarness(t)
	h.facts.Edit(func(f *apporder.StoreFacts) { f.AsksDeposit = asks })
	return h, h.approval
}

// cheap is a published item under the store page's minimum.
func (h *harness) cheap(t *testing.T, cents int64) shared.ItemID {
	t.Helper()
	id := shared.ItemID(h.ids.NewID())
	h.catalog.AddItem(fake.CatalogItem{ID: id, Name: "Adesivo", Mode: catalog.ModeToOrder, Price: brl(t, cents), LeadDays: 2})
	h.catalog.PublishItem(id)
	return id
}

func TestStoreQuote_CheckoutAndMinimum(t *testing.T) {
	t.Parallel()
	h, online := checkoutHarness(t, false)
	q := h.quote(h.page(), t, h.cart(1))
	if q.PayNow == nil || q.PayNow.Kind != order.PaymentBalance || q.PayNow.Amount != q.Total {
		t.Errorf("no sinal: PayNow = %+v, want the total %s", q.PayNow, q.Total.PtBR())
	}
	if q.Minimum.Cents() != order.MinStoreOrderCents || q.BelowMinimum {
		t.Errorf("minimum %s below %v", q.Minimum.PtBR(), q.BelowMinimum)
	}
	online.Set(h.store, false)
	// ADR 0048: the quote asks the same; Place is what the account refuses.
	if q := h.quote(h.page(), t, h.cart(1)); q.PayNow == nil || q.PayNow.Amount != q.Total || !q.PayNow.Whole {
		t.Errorf("account no longer approved: PayNow = %+v, want the same ask", q.PayNow)
	}
	low := h.quote(h.page(), t, []apporder.LineRequest{{Item: h.cheap(t, 300), Quantity: 1}})
	if !low.BelowMinimum || low.ShortOfMinimum.Cents() != 200 {
		t.Errorf("a R$ 3,00 cart: below %v, short %s; want R$ 2,00 short", low.BelowMinimum, low.ShortOfMinimum.PtBR())
	}
	if q.ShortOfMinimum.Cents() != 0 || q.PayNow.Raised {
		t.Error("a cart above the minimum lacks something, or a total was raised")
	}
	raised, _ := checkoutHarness(t, true)
	raised.facts.Edit(func(f *apporder.StoreFacts) { f.DepositPercent = 20 })
	small := raised.quote(raised.page(), t, []apporder.LineRequest{{Item: raised.cheap(t, 1_500), Quantity: 1}})
	if small.PayNow == nil || !small.PayNow.Raised || small.PayNow.Whole || small.PayNow.Amount.Cents() != 500 || small.Deposit.Cents() != 300 {
		t.Errorf("a R$ 3,00 sinal: PayNow %+v, want raised to R$ 5,00, not the whole order", small.PayNow)
	}
	// ADR 0048 choice D: R$ 8,00 at 50% would leave a R$ 3,00 saldo nobody
	// could pay, so the checkout asks the total.
	whole, _ := checkoutHarness(t, true)
	eight := whole.quote(whole.page(), t, []apporder.LineRequest{{Item: whole.cheap(t, 800), Quantity: 1}})
	// The page says "Pedido todo, com o frete", never "Sinal mínimo".
	if eight.PayNow == nil || eight.PayNow.Kind != order.PaymentDeposit || eight.PayNow.Amount.Cents() != 800 || eight.Deposit.Cents() != 400 ||
		!eight.PayNow.Whole || eight.PayNow.Raised {
		t.Errorf("R$ 8,00 at 50%%: PayNow %+v, want the whole order R$ 8,00, not raised", eight.PayNow)
	}

	sinal, _ := checkoutHarness(t, true)
	if q := sinal.quote(sinal.page(), t, sinal.cart(1)); q.PayNow == nil || q.PayNow.Kind != order.PaymentDeposit || q.PayNow.Amount != q.Deposit ||
		q.PayNow.Raised || q.PayNow.Whole {
		t.Errorf("with a sinal: PayNow = %+v, want the sinal %s", q.PayNow, q.Deposit.PtBR())
	}
}

// A store page takes orders only while online payments are on and its
// Asaas account is approved, read on every Place (ADR 0048 answer 4,
// choice I); otherwise Place refuses before it builds anything: no
// customer, no number, no order and no event. The quote still answers.
func TestStorePlace_StoreNotTakingOrdersSavesNothing(t *testing.T) {
	t.Parallel()
	readFails := errors.New("account read failed")
	for name, tc := range map[string]struct {
		online func(h *harness) apporder.OnlineAccount
		want   error
	}{
		"payments off on the server": {online: func(*harness) apporder.OnlineAccount { return nil }, want: apporder.ErrStoreNotTakingOrders},
		"account not approved": {online: func(h *harness) apporder.OnlineAccount {
			h.approval.Set(h.store, false)
			return h.approval
		}, want: apporder.ErrStoreNotTakingOrders},
		"the account read fails": {online: func(h *harness) apporder.OnlineAccount {
			h.approval.Fail(readFails)
			return h.approval
		}, want: readFails},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := storeHarness(t)
			h.rebuild(t, func(d *apporder.Deps) { d.Online = tc.online(h) })
			if q := h.quote(h.page(), t, h.cart(1)); q.PayNow == nil {
				t.Errorf("quote PayNow = nil, want the ask shown either way")
			}
			customers := h.customers.Count()
			_, err := h.svc.Storefront().Place(h.page(), h.placeIn(h.page(), t, h.cart(1), nil))
			if !errors.Is(err, tc.want) {
				t.Fatalf("Place = %v, want %v", err, tc.want)
			}
			if errors.Is(tc.want, apporder.ErrStoreNotTakingOrders) && !errors.Is(err, shared.ErrConflict) {
				t.Errorf("Place = %v, want it to match shared.ErrConflict", err)
			}
			list, _ := h.svc.List(h.owner(t), apporder.ListFilter{Scope: apporder.ScopeAll}, shared.PageRequest{})
			if len(list.Items) != 0 || len(h.events.Names()) != 0 || h.customers.Count() != customers {
				t.Errorf("a refused order saved %d orders, %d events, %d customers", len(list.Items), len(h.events.Names()), h.customers.Count()-customers)
			}
		})
	}
	// The approval is read live: approved again, the same store takes one.
	h := storeHarness(t)
	h.approval.Set(h.store, false)
	if _, err := h.svc.Storefront().Place(h.page(), h.placeIn(h.page(), t, h.cart(1), nil)); !errors.Is(err, apporder.ErrStoreNotTakingOrders) {
		t.Fatalf("not approved: %v", err)
	}
	h.approval.Set(h.store, true)
	if v, _ := h.place(h.page(), t, nil); v.PaymentTerm == nil {
		t.Error("approved again: the order has no checkout term")
	}
}

func TestStorePlace_CheckoutOrderWaitsForItsPayment(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	before := len(h.events.Names())
	v, id := h.place(h.page(), t, nil)
	if v.PaymentTerm == nil || v.PaymentTerm.Kind != order.PaymentBalance || v.PaymentTerm.Amount != v.Total ||
		!v.PaymentTerm.ExpiresAt.Equal(start.Add(order.CheckoutWindow)) {
		t.Fatalf("PaymentTerm = %+v, want the total until 24 hours from now", v.PaymentTerm)
	}
	if got := h.newEvents(before); !slices.Equal(got, []string{"order.created"}) {
		t.Errorf("events %v: an unpaid checkout order is not released by the worker", got)
	}
	got, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Checkout == nil || got.Checkout.State != order.CheckoutAwaiting || len(got.Moves) != 0 {
		t.Errorf("staff view checkout %+v moves %d", got.Checkout, len(got.Moves))
	}
	token := tokenOf(t, v.TrackingURL)
	track, err := h.svc.Storefront().Track(h.page(), token)
	if err != nil {
		t.Fatal(err)
	}
	if track.PaymentTerm == nil || track.PaymentTerm.State != order.CheckoutAwaiting || track.DeliveryDate != nil || track.AwaitingDeposit {
		t.Errorf("tracking: term %+v date %v awaiting sinal %v", track.PaymentTerm, track.DeliveryDate, track.AwaitingDeposit)
	}
}

func TestStorePlace_BelowTheMinimumSavesNothing(t *testing.T) {
	t.Parallel()
	h := storeHarness(t)
	lines := []apporder.LineRequest{{Item: h.cheap(t, 499), Quantity: 1}}
	in := h.placeIn(h.page(), t, lines, nil)
	_, err := h.svc.Storefront().Place(h.page(), in)
	var below *apporder.BelowMinimumError
	if !errors.As(err, &below) || !errors.Is(err, apporder.ErrBelowMinimum) || !below.Quote.BelowMinimum {
		t.Fatalf("Place = %v, want BelowMinimumError with the quote", err)
	}
	list, _ := h.svc.List(h.owner(t), apporder.ListFilter{Scope: apporder.ScopeAll}, shared.PageRequest{})
	if len(list.Items) != 0 {
		t.Errorf("%d orders saved", len(list.Items))
	}
}

func TestStorePlace_CheckoutTheClientDidNotSeeIsAQuoteChange(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	no := false
	in := h.placeIn(h.page(), t, h.cart(1), func(in *apporder.StorePlaceInput) { in.Expected.Checkout = &no })
	_, err := h.svc.Storefront().Place(h.page(), in)
	var changed *apporder.QuoteChangedError
	if !errors.As(err, &changed) || changed.Quote.PayNow == nil {
		t.Errorf("Place = %v, want QuoteChangedError with the payment now", err)
	}
}

func TestCheckoutOrder_StaffMayOnlyCancelReleaseOrSendTheLink(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	_, id := h.place(h.page(), t, nil)
	v, err := h.svc.Get(h.owner(t), id)
	if err != nil {
		t.Fatal(err)
	}
	next := v.Workflow.Statuses[2].Key
	if _, err := h.svc.Advance(h.owner(t), apporder.AdvanceInput{Order: id, To: workflow.StatusKey(next), Version: v.Version}); !errors.Is(err, order.ErrAwaitingCheckout) {
		t.Errorf("Advance = %v, want ErrAwaitingCheckout", err)
	}
	pay := apporder.PaymentInput{Order: id, Kind: order.PaymentBalance, AmountCents: v.Total.Cents(), Method: order.MethodPix, Version: v.Version, Idempotency: h.key()}
	if _, err := h.svc.RecordPayment(h.owner(t), pay); !errors.Is(err, order.ErrAwaitingCheckout) {
		t.Errorf("RecordPayment = %v, want ErrAwaitingCheckout", err)
	}
	if _, err := h.svc.SendChargeLink(h.owner(t), id, apporder.ChargeAsk{Kind: order.PaymentBalance, Amount: v.Total}); !errors.Is(err, order.ErrAwaitingCheckout) {
		t.Errorf("SendChargeLink = %v, want ErrAwaitingCheckout", err)
	}
	if _, err := h.svc.SendTrackingLink(h.owner(t), id); err != nil {
		t.Errorf("SendTrackingLink = %v, want a new link", err)
	}
	v, _ = h.svc.Get(h.owner(t), id)
	released, err := h.svc.Release(h.owner(t), apporder.VersionInput{Order: id, Version: v.Version})
	if err != nil || released.Checkout == nil || released.Checkout.State != order.CheckoutReleased {
		t.Fatalf("Release = %+v, %v; want released without the payment", released.Checkout, err)
	}
}

func TestCheckoutOrder_ListsAndHoje(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	_, id := h.place(h.page(), t, nil)
	scope := func(s apporder.ListScope) []apporder.SummaryView {
		t.Helper()
		p, err := h.svc.List(h.owner(t), apporder.ListFilter{Scope: s}, shared.PageRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return p.Items
	}
	if len(scope(apporder.ScopeActive)) != 0 {
		t.Error(`"active" lists an order awaiting its payment (ADR 0046 answer 8)`)
	}
	waiting := scope(apporder.ScopeAwaitingPayment)
	if len(waiting) != 1 || waiting[0].ID != id || !waiting[0].AwaitingPayment {
		t.Errorf("awaiting_payment = %+v", waiting)
	}
	if all := scope(apporder.ScopeAll); len(all) != 1 {
		t.Errorf("all = %d orders", len(all))
	}
	today, err := h.svc.Today(h.owner(t))
	if err != nil {
		t.Fatal(err)
	}
	if today.Counts.Active != 0 || today.Counts.AwaitingDeposit != 0 || len(today.NeedsYou) != 0 || len(today.Upcoming) != 0 {
		t.Errorf("Hoje = %+v, want nothing of an unpaid order", today)
	}
}

func TestSystem_CheckoutPaymentReleasesAndPublishesThePaidEvent(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	v, id := h.place(h.page(), t, nil)
	y := h.orderSystem(t)
	ctx := asSystem(t, h.store)
	due, err := y.DueFor(ctx, h.store, id)
	if err != nil || due.Checkout == nil || due.Checkout.Amount != v.Total || due.Checkout.Kind != order.PaymentBalance {
		t.Fatalf("DueFor = %+v, %v", due.Checkout, err)
	}
	before := len(h.events.Names())
	if _, err := y.RecordOnlinePayment(ctx, h.online(id, order.PaymentBalance, v.Total)); err != nil {
		t.Fatal(err)
	}
	if got := h.newEvents(before); !slices.Contains(got, "order.checkout_paid") || !slices.Contains(got, "order.advanced") {
		t.Errorf("events %v, want the paid event and the system's move", got)
	}
	got, _ := h.svc.Get(h.owner(t), id)
	if got.Checkout.State != order.CheckoutPaid || got.ReleaseDate == nil {
		t.Errorf("after the payment: %+v released %v", got.Checkout, got.ReleaseDate)
	}
	if list, _ := h.svc.List(h.owner(t), apporder.ListFilter{}, shared.PageRequest{}); len(list.Items) != 1 {
		t.Error("a paid checkout order is not active")
	}
}

func TestSystem_ExpireCheckouts(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	_, id := h.place(h.page(), t, nil)
	y := h.orderSystem(t)
	ctx := asSystem(t, h.store)
	if ids, err := y.ExpiredCheckouts(ctx, h.store, 10); err != nil || len(ids) != 0 {
		t.Fatalf("before the deadline: %v %v", ids, err)
	}
	h.clock.Advance(order.CheckoutWindow + time.Minute)
	before := len(h.events.Names())
	n, err := y.ExpireCheckouts(ctx, h.store, 10)
	if err != nil || n != 1 {
		t.Fatalf("ExpireCheckouts = %d, %v", n, err)
	}
	if got := h.newEvents(before); !slices.Equal(got, []string{"order.cancelled"}) {
		t.Errorf("events %v", got)
	}
	v, _ := h.svc.Get(h.owner(t), id)
	if v.CancelReason != order.CheckoutExpiredReason || v.Checkout.State != order.CheckoutExpired {
		t.Errorf("after the expiry: reason %q term %+v", v.CancelReason, v.Checkout)
	}
	if n, _ := y.ExpireCheckouts(ctx, h.store, 10); n != 0 {
		t.Error("a second run expired it again")
	}
	if err := y.NoteLatePayment(ctx, apporder.LatePaymentInput{Tenant: h.store, Order: id, State: order.LateRefunding}); err != nil {
		t.Fatal(err)
	}
	refunded := apporder.LatePaymentInput{Tenant: h.store, Order: id, State: order.LateRefunded, Amount: v.Total, Method: order.MethodPix}
	if err := y.NoteLatePayment(ctx, refunded); err != nil {
		t.Fatal(err)
	}
	v, _ = h.svc.Get(h.owner(t), id)
	if v.Checkout.Late != order.LateRefunded {
		t.Errorf("late %q, want refunded", v.Checkout.Late)
	}
}

func TestSystem_ExpireCheckoutDropsTheQueuedConversions(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	_, id := h.place(h.page(), t, nil)
	c := order.Conversion{ID: h.ids.NewID(), Order: id, Kind: order.ConversionPurchase, At: start, Value: brl(t, 100_000), UserAgent: "UA", IP: "10.0.0.1", SourceURL: "https://altarpm.example/"}
	ctx := asSystem(t, h.store)
	err := h.tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := h.measures.AddSource(ctx, order.AdSource{Order: id, Via: order.AdViaStorePage, ConsentAt: start}); err != nil {
			return err
		}
		_, err := h.measures.Enqueue(ctx, c)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(order.CheckoutWindow)
	if _, err := h.orderSystem(t).ExpireCheckouts(ctx, h.store, 0); err != nil {
		t.Fatal(err)
	}
	q := h.measures.Queued(h.store, id)
	if len(q) != 1 || !q[0].Dropped || q[0].UserAgent != "" || q[0].IP != "" {
		t.Errorf("queued %+v, want the Purchase dropped and erased", q)
	}
}

func TestStaffNotices_CheckoutOrderIsNewsOnlyOncePaid(t *testing.T) {
	t.Parallel()
	h, _ := checkoutHarness(t, false)
	_, id := h.place(h.page(), t, nil)
	k := h.noticeKit(t, recipient(t, "dona@altarpm.com"))
	n, mail := k.svc, k.mail
	ctx := asSystem(t, h.store)
	if err := n.StoreOrderPlaced(ctx, id); err != nil || len(mail.Sent()) != 0 {
		t.Fatalf("at placement: %v, %d sent; want none", err, len(mail.Sent()))
	}
	if err := n.StoreOrderPaid(ctx, id); err != nil || len(mail.Sent()) != 0 {
		t.Fatalf("unpaid, on the paid event: %v, %d sent; want none", err, len(mail.Sent()))
	}
	v, _ := h.svc.Get(h.owner(t), id)
	if _, err := h.orderSystem(t).RecordOnlinePayment(ctx, h.online(id, order.PaymentBalance, v.Total)); err != nil {
		t.Fatal(err)
	}
	if err := n.StoreOrderPaid(ctx, id); err != nil || len(mail.Sent()) == 0 {
		t.Errorf("once paid: %v, %d sent; want the notice", err, len(mail.Sent()))
	}
}

// TestClientCheckout_MatchesTheDomain: the client read model's checkout ask
// (what the store page charges) is the domain's CheckoutDue and CheckoutKind,
// raised and capped cases included, so a paid order is never left awaiting.
func TestClientCheckout_MatchesTheDomain(t *testing.T) {
	t.Parallel()
	for _, percent := range []int{0, 10, 50, 100} {
		for _, price := range []int64{500, 600, 2_000, 200_000} {
			for _, freight := range []int64{0, 1_500} {
				b := testkit.NewOrder().FromStore().PaidAtCheckout().WithItem(testkit.ItemOpts{Price: price, LeadDays: 5}).
					WithTerms(func(tr *order.Terms) { tr.DepositPercent = percent })
				if freight > 0 {
					b = b.WithShipping(freight)
				}
				o := b.Build(t)
				rec, err := fake.ClientRecordOf(o.Record(), o.Workflow(), apporder.ClientStore{Name: "Alta RPM", Slug: "altarpm"})
				if err != nil {
					t.Fatal(err)
				}
				v, err := apporder.NewClientOrderView(rec, o.Workflow())
				if err != nil {
					t.Fatal(err)
				}
				if v.PaymentTerm == nil || v.PaymentTerm.Amount != o.CheckoutDue() || v.PaymentTerm.Kind != o.CheckoutKind() {
					t.Errorf("%d%% of %d + %d: client %+v, domain %s %s", percent, price, freight, v.PaymentTerm, o.CheckoutKind(), o.CheckoutDue().PtBR())
				}
				// The whole order is never called the sinal after the order is placed either (ADR 0048 choice D).
				if want := o.CheckoutDue().Cents() == v.Total.Cents(); v.PaymentTerm != nil && v.PaymentTerm.Whole != want {
					t.Errorf("%d%% of %d + %d: Whole = %v, want %v (asked %s of %s)", percent, price, freight, v.PaymentTerm.Whole, want, o.CheckoutDue().PtBR(), v.Total.PtBR())
				}
			}
		}
	}
}
