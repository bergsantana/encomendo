package charge

import (
	"fmt"
	"slices"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PaidSpec is an attempt the provider confirmed and the order recorded.
type PaidSpec struct {
	Attempt shared.ChargeAttemptID
	// Received says the money already landed (a Pix); a card is confirmed
	// first and received later (Received).
	Received bool
	Payment  shared.PaymentID // the order.Payment it produced
}

// MarkPaid records that an attempt was paid and the order took it as a
// payment: the attempt is confirmed or received and linked to the payment,
// the charge is paid, and every other pending attempt is cancelled (ADR
// 0039 section 2). A payment that arrives on an expired or cancelled
// charge, or on one "A devolver" that the order owes again, is taken the
// same way. It returns ErrAttemptNotFound, shared.ErrInvalid without the
// payment, ErrAlreadyPaid when another attempt was paid first (the late one
// is then MarkToRefund's), and ErrInvalidMove for any other state.
func (c *Charge) MarkPaid(s PaidSpec) error {
	if s.Payment.IsZero() {
		return fmt.Errorf("charge: a paid attempt needs its order payment: %w", shared.ErrInvalid)
	}
	a, err := c.attempt(s.Attempt)
	if err != nil {
		return err
	}
	if c.paidBy(s.Attempt) {
		return ErrAlreadyPaid
	}
	to := AttemptConfirmed
	if s.Received {
		to = AttemptReceived
	}
	if !CanMoveAttempt(a.state, to) || c.state == StateContested || !CanMoveCharge(c.state, StatePaid) {
		return fmt.Errorf("%w: attempt %s, charge %s, to paid", ErrInvalidMove, a.state, c.state)
	}
	a.state, a.payment, c.state = to, s.Payment, StatePaid
	c.cancelPending(s.Attempt)
	return nil
}

// paidBy reports whether an attempt other than id produced an order
// payment.
func (c *Charge) paidBy(id shared.ChargeAttemptID) bool {
	return slices.ContainsFunc(c.attempts, func(a Attempt) bool { return a.id != id && !a.payment.IsZero() })
}

// MarkToRefund records an attempt the provider confirmed but the order
// refused, because it no longer fits what is owed (order.ErrPaymentExceedsDue,
// or a closed order): it is "A devolver", never lost (ADR 0039 section 6).
// That holds whatever the charge went through before: open, expired or
// cancelled, paid by another attempt, refunded, or lost in a chargeback.
// The charge becomes "A devolver" too, unless another attempt still counts
// on the order or is disputed (it stays paid or contested, and NeedsRefund
// says so), and every other pending attempt is cancelled. It returns
// ErrAttemptNotFound and ErrInvalidMove for an attempt that was not
// pending or cancelled.
func (c *Charge) MarkToRefund(id shared.ChargeAttemptID) error {
	a, err := c.attempt(id)
	if err != nil {
		return err
	}
	if a.state != AttemptPending && a.state != AttemptCancelled {
		return fmt.Errorf("%w: attempt %s to to_refund", ErrInvalidMove, a.state)
	}
	a.state = AttemptToRefund
	c.cancelPending(id)
	c.settle()
	return nil
}

// Received records that a confirmed card's money landed. It returns
// ErrAttemptNotFound and ErrInvalidMove.
func (c *Charge) Received(id shared.ChargeAttemptID) error {
	a, err := c.attempt(id)
	if err != nil {
		return err
	}
	if a.state != AttemptConfirmed {
		return fmt.Errorf("%w: attempt %s to received", ErrInvalidMove, a.state)
	}
	return moveAttempt(a, AttemptReceived)
}

// CancelAttempt cancels a pending attempt: its Pix code expired, or the
// client changed how to pay. It returns ErrAttemptNotFound and
// ErrInvalidMove.
func (c *Charge) CancelAttempt(id shared.ChargeAttemptID) error {
	a, err := c.attempt(id)
	if err != nil {
		return err
	}
	if a.state != AttemptPending {
		return fmt.Errorf("%w: attempt %s to cancelled", ErrInvalidMove, a.state)
	}
	return moveAttempt(a, AttemptCancelled)
}

// Cancel closes an open charge ("Cancelar cobrança", or the worker after
// the amount due changed; ADR 0039 section 6) and cancels its pending
// attempts, which the app cancels with the provider. It returns
// ErrChargeNotOpen when the charge is not open.
func (c *Charge) Cancel() error {
	if c.state != StateOpen {
		return ErrChargeNotOpen
	}
	c.state = StateCancelled
	c.cancelPending(shared.ChargeAttemptID{})
	return nil
}

// Expire closes an open staff charge whose 3 days are over at now, and its
// pending attempts. It reports whether it did.
func (c *Charge) Expire(now time.Time) bool {
	if c.state != StateOpen || c.expiresAt.IsZero() || now.Before(c.expiresAt) {
		return false
	}
	c.state = StateExpired
	c.cancelPending(shared.ChargeAttemptID{})
	return true
}

// settle derives the charge's state from its attempts after money moved: a
// chargeback open on any attempt keeps it contested; else paid while an
// attempt still counts on the order, "A devolver" while one waits for its
// refund (ADR 0039 section 6), and refunded once nothing is left. A charge
// that never held money keeps its state.
func (c *Charge) settle() {
	has := func(keep func(Attempt) bool) bool { return slices.ContainsFunc(c.attempts, keep) }
	to := StateRefunded
	switch {
	case has(func(a Attempt) bool { return a.state == AttemptContested }):
		to = StateContested
	case has(func(a Attempt) bool { return a.state.paid() }):
		to = StatePaid
	case has(func(a Attempt) bool { return a.state == AttemptToRefund }):
		to = StateToRefund
	case !has(func(a Attempt) bool { return a.state == AttemptRefunded }):
		return
	}
	if to == c.state || CanMoveCharge(c.state, to) {
		c.state = to
	}
}
