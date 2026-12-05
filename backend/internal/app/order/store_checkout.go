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

// StoreCheckoutDue is what a cart placed now under "Pagar ao fazer o
// pedido" asks at once (ADR 0046): the sinal, raised to the online minimum,
// or the whole order with the frete.
//
// Raised says the sinal was raised to the online minimum ("Sinal mínimo",
// choice F).
type StoreCheckoutDue struct {
	Kind   order.PaymentKind
	Amount shared.Money
	Raised bool
}

// StoreCheckoutView is the payment a placed order waits for: what, how
// much, and until when ("Pague até {dia}, {hora} para confirmar o
// pedido.").
type StoreCheckoutView struct {
	Kind      order.PaymentKind
	Amount    shared.Money
	ExpiresAt time.Time
}

// checkoutActive reports whether a store page order placed now takes "Pagar
// ao fazer o pedido": the store chose it, online payments are on, and its
// Asaas account is approved (ADR 0046 section 1). A stored choice stays
// while the account is not approved; the option is then paused.
func (s *Service) checkoutActive(ctx context.Context, f StoreFacts) (bool, error) {
	if s.d.Online == nil || f.PaysAtCheckout == nil || !*f.PaysAtCheckout {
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
	return &StoreCheckoutDue{Kind: kind, Amount: amount, Raised: kind == order.PaymentDeposit && amount.Cents() > o.DepositDue().Cents()}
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
	return &StoreCheckoutView{Kind: o.CheckoutKind(), Amount: o.CheckoutDue(), ExpiresAt: c.ExpiresAt}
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
