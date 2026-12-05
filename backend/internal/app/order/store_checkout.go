package order

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrBelowMinimum means a store page cart's items add up to less than
// order.MinStoreOrderCents (ADR 0046 answer 6). Place returns it inside a
// *BelowMinimumError with the quote, nothing is saved, and the API answers
// 400 below_minimum ("O pedido mínimo é R$ 5,00.").
var ErrBelowMinimum = errors.New("order: below the store page's minimum order")

// BelowMinimumError is Place's refusal of a cart below the minimum, with
// the quote as it is now.
type BelowMinimumError struct {
	Quote StoreQuoteView
}

// Error implements error.
func (e *BelowMinimumError) Error() string { return ErrBelowMinimum.Error() }

// Unwrap makes the error match ErrBelowMinimum.
func (e *BelowMinimumError) Unwrap() error { return ErrBelowMinimum }

// StoreCheckoutDue is what a cart placed now asks at once (ADR 0046, and
// ADR 0048 section 2 for every store page order): the sinal, raised to the
// online minimum, or the whole order with the frete.
//
// Raised says the sinal was raised to the online minimum ("Sinal mínimo",
// ADR 0046 choice F) and is still less than the whole order. Whole says the
// ask is the whole order, frete included ("Pedido todo, com o frete"): with
// no sinal due, or with one when what would be left is below the online
// minimum (ADR 0048 choice D), when Kind stays the sinal's. The two never
// hold together.
type StoreCheckoutDue struct {
	Kind   order.PaymentKind
	Amount shared.Money
	Raised bool
	Whole  bool
}

// StoreCheckoutView is the payment a placed order waits for: what, how
// much, and until when ("Pague até {dia}, {hora} para confirmar o
// pedido."). Whole says the amount is the whole order, frete included, so
// the page never calls it the sinal (ADR 0048 choice D).
type StoreCheckoutView struct {
	Kind      order.PaymentKind
	Amount    shared.Money
	ExpiresAt time.Time
	Whole     bool
}

// takesOrders reports whether the store of the scope takes store page
// orders now (ADR 0048 choice I): online payments are on (the port is nil
// while ASAAS_ENABLED is off) and its Asaas account is approved, read live
// on every call, never cached. The database checks it again at commit,
// under the account's lock (0043).
func (s *Service) takesOrders(ctx context.Context) (bool, error) {
	if s.d.Online == nil {
		return false, nil
	}
	ok, err := s.d.Online.TakesOnline(ctx)
	if err != nil {
		return false, fmt.Errorf("read whether the store takes online payments: %w", err)
	}
	return ok, nil
}

// storeCheckoutDue is the quote's checkout ask of o, nil for an order that
// does not wait for one.
func storeCheckoutDue(o *order.Order) *StoreCheckoutDue {
	if _, ok := o.Checkout(); !ok {
		return nil
	}
	kind, amount := o.CheckoutKind(), o.CheckoutDue()
	whole := amount.Cents() == total(o).Cents()
	raised := kind == order.PaymentDeposit && amount.Cents() > o.DepositDue().Cents() && !whole
	return &StoreCheckoutDue{Kind: kind, Amount: amount, Raised: raised, Whole: whole}
}

// shortOfMinimum is what o's items lack to reach the store page's
// minimum, the frete left out (ADR 0046 choice E); zero when they reach it.
func shortOfMinimum(o *order.Order) shared.Money {
	sub := o.Subtotal()
	m, err := shared.NewMoney(max(order.MinStoreOrderCents-sub.Cents(), 0), sub.Currency())
	if err != nil {
		return shared.Money{}
	}
	return m
}

// placedCheckout is the confirmation's checkout, nil for an order that does
// not wait for one.
func placedCheckout(o *order.Order) *StoreCheckoutView {
	c, ok := o.Checkout()
	if !ok || c.State != order.CheckoutAwaiting {
		return nil
	}
	amount := o.CheckoutDue()
	return &StoreCheckoutView{Kind: o.CheckoutKind(), Amount: amount, ExpiresAt: c.ExpiresAt, Whole: amount.Cents() == total(o).Cents()}
}

// checkPlaced refuses a cart below the minimum, then a quote the client saw
// that is no longer the one placed now: its total, its date, or whether it
// is paid at checkout.
func checkPlaced(o *order.Order, onShelf map[shared.OrderItemID]bool, e ExpectedQuote) error {
	if o.BelowStoreMinimum() {
		return &BelowMinimumError{Quote: storeQuoteView(o, onShelf)}
	}
	_, checkout := o.Checkout()
	if total(o).Cents() != e.TotalCents || o.Promise() != e.ReadyBy || (e.Checkout != nil && *e.Checkout != checkout) {
		return &QuoteChangedError{Quote: storeQuoteView(o, onShelf)}
	}
	return nil
}

// storeMinimum is order.MinStoreOrderCents in currency. A store's currency
// is a valid code, so the zero Money stands only for the impossible case.
func storeMinimum(currency string) shared.Money {
	m, err := shared.NewMoney(order.MinStoreOrderCents, currency)
	if err != nil {
		return shared.Money{}
	}
	return m
}
