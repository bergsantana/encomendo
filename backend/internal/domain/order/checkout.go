package order

import (
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// MinStoreOrderCents is the store page's minimum order: its items, the frete
// left out, must add up to R$ 5,00 (ADR 0046 answer 6 and choice E). Staff
// orders have none. It is the same value as Asaas's online minimum
// (charge.MinOnlineCents, which domain/charge tests against it), so every
// checkout amount can be paid online.
const MinStoreOrderCents int64 = 500

// CheckoutWindow is how long an order placed under "Pagar ao fazer o
// pedido" waits for its payment before the system cancels it (ADR 0046
// answer 3).
const CheckoutWindow = 24 * time.Hour

// CheckoutExpiredReason is the reason the system's cancel of an unpaid
// checkout order records (ADR 0046 section 4).
const CheckoutExpiredReason = "Não foi pago em 24 horas."

// ErrAwaitingCheckout means the order waits for its client's payment at
// checkout: staff may only cancel it, release it without the payment (the
// owner) or send it a new link (ADR 0046 choice J). The API answers 409
// awaiting_checkout_payment.
var ErrAwaitingCheckout = errors.New("order: awaiting the client's payment at checkout")

// CheckoutState is where an order's checkout term stands (ADR 0046 choice
// A). The values are part of the API contract and of orders.checkout_state.
type CheckoutState string

// The checkout states. The state moves only forward, from awaiting.
const (
	CheckoutAwaiting CheckoutState = "awaiting" // placed, not paid
	CheckoutPaid     CheckoutState = "paid"     // the system recorded the payment from Asaas
	CheckoutReleased CheckoutState = "released" // the owner chose "Liberar sem o pagamento"
	CheckoutExpired  CheckoutState = "expired"  // the system cancelled it after 24 hours
)

// Valid reports whether s is a known state.
func (s CheckoutState) Valid() bool {
	switch s {
	case CheckoutAwaiting, CheckoutPaid, CheckoutReleased, CheckoutExpired:
		return true
	}
	return false
}

// LatePayment is what became of a payment Asaas confirmed after the system
// cancelled an unpaid checkout order (ADR 0046 section 4). The values are
// part of the API contract and of orders.checkout_late_payment.
type LatePayment string

// The late payment states; the zero value is none.
const (
	LateRefunding LatePayment = "refunding" // the system asked Asaas to refund it
	LateRefunded  LatePayment = "refunded"  // Asaas confirmed the refund
	LateToRefund  LatePayment = "to_refund" // Asaas refused for good: "A devolver" for the owner
)

// Valid reports whether l is a known state, the zero value included.
func (l LatePayment) Valid() bool {
	switch l {
	case "", LateRefunding, LateRefunded, LateToRefund:
		return true
	}
	return false
}

// Checkout is the term of a store page order placed under "Pagar ao fazer
// o pedido" (ADR 0046 section 3): its state, its deadline and, once expired,
// what became of a late payment. It is a term on the order, never a status.
type Checkout struct {
	State     CheckoutState
	ExpiresAt time.Time
	Late      LatePayment
}

// Checkout returns the order's checkout term, and false for an order placed
// without one (every staff order, and every store page order placed while
// the option was off, which never gets one after the fact: ADR 0048 choice
// B).
func (o *Order) Checkout() (Checkout, bool) {
	if o.checkout == nil {
		return Checkout{}, false
	}
	return *o.checkout, true
}

// AwaitsCheckout reports whether the order is open and waits for its
// payment at checkout ("Aguardando pagamento"). Until it is paid or
// released, nothing is bought, reserved or produced for it, and no work
// view lists it (ADR 0046 section 3).
func (o *Order) AwaitsCheckout() bool {
	return o.checkout != nil && o.checkout.State == CheckoutAwaiting && !o.Closed()
}

// CheckoutKind is what the checkout payment pays: the sinal when one is
// due, else the whole order (ADR 0046 section 3).
func (o *Order) CheckoutKind() PaymentKind {
	if o.DepositDue().IsZero() {
		return PaymentBalance
	}
	return PaymentDeposit
}

// CheckoutDue is what the client pays at checkout: CheckoutAmount of the
// order's total and DepositDue. What goes beyond the sinal counts towards
// the balance.
func (o *Order) CheckoutDue() shared.Money {
	return CheckoutAmount(o.total(), o.DepositDue())
}

// CheckoutAmount is the checkout amount of an order whose total is total
// and whose sinal due is deposit, in total's currency (ADR 0046 choices D
// and F): with a sinal due, the larger of the sinal (the frete outside it)
// and MinStoreOrderCents, never above the total; with none, the total,
// frete included. It is the total, too, whenever what would be left is
// above zero and below MinStoreOrderCents (ADR 0048 choice D). The client
// read model uses it as well, so what the store page asks is always what
// settles the term.
func CheckoutAmount(total, deposit shared.Money) shared.Money {
	t, d := total.Cents(), deposit.Cents()
	if d == 0 {
		return total
	}
	due := min(max(d, MinStoreOrderCents), t)
	if left := t - due; left > 0 && left < MinStoreOrderCents {
		// A saldo below Asaas's online minimum could be paid neither online
		// nor by hand on a store page order, so the checkout takes it too.
		due = t
	}
	return mustMoney(due, total.Currency())
}

// BelowStoreMinimum reports whether a store page order's items add up to
// less than MinStoreOrderCents (ADR 0046 choice E). A staff order is never
// below it.
func (o *Order) BelowStoreMinimum() bool {
	return o.origin == OriginStore && o.Subtotal().Cents() < MinStoreOrderCents
}

// newCheckout is the term of a store page order placed now under the
// option.
func newCheckout(now time.Time) *Checkout {
	return &Checkout{State: CheckoutAwaiting, ExpiresAt: now.Add(CheckoutWindow)}
}

// settleCheckout marks an awaiting checkout paid when its payments cover
// CheckoutDue, before the payment is added, so the move it sets off passes
// the guard. It reports whether it did.
func (o *Order) settleCheckout(amount shared.Money) bool {
	if !o.AwaitsCheckout() || o.Paid().Cents()+amount.Cents() < o.CheckoutDue().Cents() {
		return false
	}
	o.checkout.State = CheckoutPaid
	return true
}

// releaseCheckout releases an order whose checkout was just paid with no
// sinal due (the total): a sinal releases it by itself. The history reads
// as for any online payment, then the system's move (ADR 0046 section 3).
func (o *Order) releaseCheckout(today shared.CivilDate, at time.Time) {
	if !o.releaseDate.IsZero() {
		return
	}
	o.release(today)
	o.moveOnFromDeposit(at)
}

// ExpireCheckout cancels, as the system, an order still awaiting its
// checkout payment past its deadline (ADR 0046 section 4): the term becomes
// expired, the order cancelled with CheckoutExpiredReason, and the history
// entry has no user. Nothing was bought, reserved or produced, so nothing
// is released. It reports whether it did: an order paid, released or
// closed meanwhile, or not yet due, is left as it is. It returns
// shared.ErrInvalid without now.
func (o *Order) ExpireCheckout(now time.Time) (bool, error) {
	if now.IsZero() {
		return false, fmt.Errorf("order: an expiry needs the time: %w", shared.ErrInvalid)
	}
	if !o.AwaitsCheckout() || now.Before(o.checkout.ExpiresAt) {
		return false, nil
	}
	from := o.status
	o.checkout.State = CheckoutExpired
	o.cancelledFrom = from
	o.status, o.cancelledAt, o.cancelReason = workflow.Cancelled, now, CheckoutExpiredReason
	o.addHistory(HistoryEntry{Kind: HistoryCancelled, At: now, From: from, To: o.status, Reason: CheckoutExpiredReason, Checkout: true})
	return true, nil
}

// LateRefund is the refund of a late payment Asaas confirmed: the amount
// that went back towards the order and how it had been paid.
type LateRefund struct {
	Amount shared.Money
	Method PaymentMethod
	At     time.Time
}

// NoteLatePayment records, as the system, what became of a payment Asaas
// confirmed after the system's cancel (ADR 0046 section 4): refunding,
// to_refund, or refunded with the refund, which writes the history entry
// "O sistema devolveu o pagamento de R$ {valor} (Pix, Asaas), feito depois
// do cancelamento" (payment_refunded, no user, no payment). No order
// payment is ever recorded for it, and the order stays cancelled. It
// reports whether anything changed: a state already noted, or a refunded
// one, is left as it is. It returns shared.ErrInvalid for an order whose
// checkout did not expire, an unknown state, and refunded without its
// refund.
func (o *Order) NoteLatePayment(l LatePayment, refund *LateRefund) (bool, error) {
	if o.checkout == nil || o.checkout.State != CheckoutExpired || l == "" || !l.Valid() {
		return false, fmt.Errorf("order: a late payment needs an expired checkout: %w", shared.ErrInvalid)
	}
	if o.checkout.Late == l || o.checkout.Late == LateRefunded {
		return false, nil
	}
	if l == LateRefunded {
		if refund == nil || refund.At.IsZero() || refund.Amount.Currency() != o.currency() {
			return false, fmt.Errorf("order: a refunded late payment needs its refund: %w", shared.ErrInvalid)
		}
		o.addHistory(HistoryEntry{
			Kind: HistoryPaymentRefunded, At: refund.At, Amount: refund.Amount, PaymentMethod: refund.Method,
			Online: true, Checkout: true,
		})
	}
	o.checkout.Late = l
	return true, nil
}

// checkCheckoutRecord checks a stored term: a known state and late payment,
// a deadline, a store page order, and an expired term only on a cancelled
// order with the late payment only there.
func checkCheckoutRecord(c *Checkout, origin Origin, cancelled bool) bool {
	switch {
	case c == nil:
		return true
	case !c.State.Valid(), !c.Late.Valid(), c.ExpiresAt.IsZero(), origin != OriginStore:
		return false
	case c.State == CheckoutExpired && !cancelled:
		return false
	}
	return c.Late == "" || c.State == CheckoutExpired
}
