package charge

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Refund records a refund the provider confirmed for one attempt, towards
// the order, and returns the part of the Taxa do Encomendo it gave back
// (FeeRefundFor; ADR 0039 section 14). A refund of everything left makes
// the attempt refunded, and the charge too once no attempt holds money; a
// partial one leaves the attempt partially refunded. A card in
// installments, and an attempt "A devolver" (it never counted on the
// order), go back whole. It returns ErrAttemptNotFound,
// ErrRefundExceeds for an amount not above zero or above what is left,
// ErrPartialInstallmentRefund, and ErrInvalidMove for an attempt that holds
// no money.
func (c *Charge) Refund(id shared.ChargeAttemptID, amount shared.Money) (shared.Money, error) {
	a, err := c.attempt(id)
	if err != nil {
		return shared.Money{}, err
	}
	left := a.price.Amount.Cents() - a.refunded.Cents()
	if amount.Currency() != a.price.Amount.Currency() || amount.Cents() <= 0 || amount.Cents() > left {
		return shared.Money{}, ErrRefundExceeds
	}
	whole := amount.Cents() == left
	if !whole && a.method == MethodCard && a.installments > 1 {
		return shared.Money{}, ErrPartialInstallmentRefund
	}
	to := AttemptPartiallyRefunded
	if whole {
		to = AttemptRefunded
	}
	if !CanMoveAttempt(a.state, to) || a.state == AttemptContested {
		return shared.Money{}, fmt.Errorf("%w: attempt %s to %s", ErrInvalidMove, a.state, to)
	}
	fee := a.FeeRefundFor(amount)
	a.state = to
	a.refunded = money(a.refunded.Cents()+amount.Cents(), amount.Currency())
	a.feeRefunded = money(a.feeRefunded.Cents()+fee.Cents(), fee.Currency())
	c.settle()
	return fee, nil
}

// Contest records a chargeback the client opened on an attempt ("Contestada";
// ADR 0039 section 7): the attempt and the charge are contested until the
// provider decides. It returns ErrAttemptNotFound and ErrInvalidMove.
func (c *Charge) Contest(id shared.ChargeAttemptID) error {
	a, err := c.attempt(id)
	if err != nil {
		return err
	}
	if !CanMoveAttempt(a.state, AttemptContested) || !CanMoveCharge(c.state, StateContested) {
		return fmt.Errorf("%w: attempt %s, charge %s, to contested", ErrInvalidMove, a.state, c.state)
	}
	a.state, c.state = AttemptContested, StateContested
	return nil
}

// ContestResult is the provider's decision on a chargeback.
type ContestResult struct {
	Attempt shared.ChargeAttemptID
	Won     bool         // the store kept the money
	FeeBack shared.Money // the fee the provider reversed when the store lost; capped at the fee left
}

// ResolveContest applies the provider's decision on a chargeback. Won, the
// attempt is received again and the charge paid, or both "A devolver" when
// the order never recorded it. Lost, everything left goes back: the attempt
// and the charge are refunded, and when the attempt produced an order
// payment the app voids it as the system (order.RefundPayment); the store
// is liable, not Encomendo (ADR 0039 section 7). Either way the charge
// follows all its attempts, so a late payment "A devolver" stays visible.
// It reports whether the
// order payment must be voided. It returns ErrAttemptNotFound and
// ErrInvalidMove for an attempt that is not contested.
func (c *Charge) ResolveContest(r ContestResult) (voidPayment bool, err error) {
	a, err := c.attempt(r.Attempt)
	if err != nil {
		return false, err
	}
	if a.state != AttemptContested {
		return false, fmt.Errorf("%w: attempt %s is not contested", ErrInvalidMove, a.state)
	}
	_, recorded := a.OrderPayment()
	switch {
	case r.Won && recorded:
		a.state = AttemptReceived
	case r.Won:
		a.state = AttemptToRefund
	default:
		feeLeft := a.price.Fee.Cents() - a.feeRefunded.Cents()
		back := clamp(r.FeeBack.Cents(), 0, feeLeft)
		a.state, a.refunded = AttemptRefunded, a.price.Amount
		a.feeRefunded = money(a.feeRefunded.Cents()+back, a.price.Fee.Currency())
	}
	// Another attempt may still count or wait for its refund: the charge
	// follows its attempts, never forced to refunded.
	c.settle()
	return !r.Won && recorded, nil
}
