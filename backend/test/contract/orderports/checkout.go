package orderports

import (
	"context"
	"slices"
	"testing"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The checkout term (ADR 0046, every new store page order since ADR 0048): the
// worker's list of unpaid orders past their deadline, and the list's
// scopes.
var checkoutCases = []contractCase{
	{"a checkout order round-trips its term, to the client views too", checkoutRoundTrip},
	{"the expiry and a late payment are saved and read back", checkoutExpiry},
	{"ExpiredCheckouts lists the store's open unpaid orders past their deadline", checkoutExpired},
	{"active leaves unpaid checkout orders out; awaiting_payment lists them", checkoutScopes},
}

// placeAtCheckout places a store page order of s, under its checkout term
// as every new one is (ADR 0048).
func (h Harness) placeAtCheckout(t *testing.T, s store) (*order.Order, shared.Secret) {
	t.Helper()
	return h.place(t, s, atCheckout())
}

// placedBefore stores a store page order as one placed before ADR 0048:
// no checkout term (choice B). The store page can't place one any more, so
// it goes in through the staff insert.
func (h Harness) placedBefore(t *testing.T, s store) *order.Order {
	t.Helper()
	return h.insert(t, s, fromStore())
}

func checkoutRoundTrip(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, tok := h.placeAtCheckout(t, s)
	c, ok := h.load(t, s, o.ID()).Checkout()
	if !ok || c.State != order.CheckoutAwaiting || !c.ExpiresAt.Equal(epoch.Add(order.CheckoutWindow)) || c.Late != "" {
		t.Errorf("staff read %+v %v, want awaiting until a day after the placing", c, ok)
	}
	var rec apporder.ClientOrderRecord
	err := h.try(s.page(), func(ctx context.Context) error {
		var err error
		rec, err = h.Orders.ClientByToken(ctx, tok)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Checkout == nil || rec.Checkout.State != order.CheckoutAwaiting || !rec.Checkout.ExpiresAt.Equal(c.ExpiresAt) {
		t.Errorf("client read %+v, want the same term", rec.Checkout)
	}
	plain := h.placedBefore(t, s)
	if _, ok := h.load(t, s, plain.ID()).Checkout(); ok {
		t.Error("an order placed before ADR 0048 reads a term")
	}
}

func checkoutExpiry(t *testing.T, h Harness) {
	s := h.newStore(t)
	o, _ := h.placeAtCheckout(t, s)
	loaded := h.load(t, s, o.ID())
	if done, err := loaded.ExpireCheckout(epoch.Add(order.CheckoutWindow)); err != nil || !done {
		t.Fatalf("expire: %v %v", done, err)
	}
	if _, err := loaded.NoteLatePayment(order.LateRefunding, nil); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, loaded)
	back := h.load(t, s, o.ID())
	c, _ := back.Checkout()
	if reason, cancelled := back.CancelReason(); !cancelled || reason != order.CheckoutExpiredReason || c.State != order.CheckoutExpired || c.Late != order.LateRefunding {
		t.Errorf("after the expiry: %q %v %+v", reason, cancelled, c)
	}
	refund := &order.LateRefund{Amount: brl(t, 100), Method: order.MethodPix, At: epoch.Add(25 * time.Hour)}
	if _, err := back.NoteLatePayment(order.LateRefunded, refund); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, back)
	if c, _ := h.load(t, s, o.ID()).Checkout(); c.Late != order.LateRefunded {
		t.Errorf("late %q, want refunded", c.Late)
	}
}

func checkoutExpired(t *testing.T, h Harness) {
	s, other := h.newStore(t), h.newStore(t)
	first, _ := h.placeAtCheckout(t, s)
	second, _ := h.placeAtCheckout(t, s)
	cancelled, _ := h.placeAtCheckout(t, s)
	h.placeAtCheckout(t, other)
	h.placedBefore(t, s) // no term
	c := h.load(t, s, cancelled.ID())
	if err := c.Cancel("Desistiu", s.principal(t), epoch.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, s, c)
	list := func(now time.Time, limit int) []shared.OrderID {
		t.Helper()
		var out []shared.OrderID
		h.in(t, s, func(ctx context.Context) error {
			var err error
			out, err = h.Orders.ExpiredCheckouts(ctx, s.id, now, limit)
			return err
		})
		return out
	}
	deadline := epoch.Add(order.CheckoutWindow)
	if got := list(deadline.Add(-time.Second), 0); len(got) != 0 {
		t.Errorf("before the deadline: %v", got)
	}
	got := list(deadline, 0)
	slices.SortFunc(got, compareIDs)
	want := []shared.OrderID{first.ID(), second.ID()}
	slices.SortFunc(want, compareIDs)
	if !slices.Equal(got, want) {
		t.Errorf("at the deadline: %v, want the two open ones of the store", got)
	}
	if got := list(deadline, 1); len(got) != 1 {
		t.Errorf("limit 1: %v", got)
	}
}

func compareIDs(a, b shared.OrderID) int {
	return slices.Compare(a[:], b[:])
}

func checkoutScopes(t *testing.T, h Harness) {
	s := h.newStore(t)
	waiting, _ := h.placeAtCheckout(t, s)
	plain := h.placedBefore(t, s)
	ids := func(scope apporder.ListScope) []shared.OrderID {
		t.Helper()
		var out []shared.OrderID
		h.in(t, s, func(ctx context.Context) error {
			p, err := h.Orders.List(ctx, s.id, apporder.ListFilter{Scope: scope}, page(t, "", 50))
			for _, r := range p.Items {
				out = append(out, r.ID)
			}
			return err
		})
		return out
	}
	if got := ids(apporder.ScopeActive); !slices.Equal(got, []shared.OrderID{plain.ID()}) {
		t.Errorf("active = %v, want the plain order only", got)
	}
	if got := ids(apporder.ScopeAwaitingPayment); !slices.Equal(got, []shared.OrderID{waiting.ID()}) {
		t.Errorf("awaiting_payment = %v, want the unpaid one", got)
	}
	if got := ids(apporder.ScopeAll); len(got) != 2 {
		t.Errorf("all = %v", got)
	}
}
