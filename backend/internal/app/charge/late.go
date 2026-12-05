package charge

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The automatic refund of a payment Asaas confirmed after the system
// cancelled its unpaid checkout order (ADR 0046 section 4, choice H): no
// order payment is recorded, the attempt is "A devolver" while the worker
// asks Asaas to refund it whole through ADR 0039's refund path, with the
// Taxa do Encomendo, and the order notes what became of it. Only a refund
// Asaas refuses for good is left to the owner.

// toRefundClosed handles a paid attempt whose order is closed: "A devolver"
// as ADR 0039 has it, and the automatic refund when the system cancelled
// the order unpaid at checkout.
func (s *Service) toRefundClosed(ctx context.Context, c *charge.Charge, a charge.Attempt) (Outcome, error) {
	if err := c.MarkToRefund(a.ID()); err != nil {
		return OutcomeUnchanged, err
	}
	due, err := s.d.Orders.DueFor(ctx, c.TenantID(), c.Order())
	if err != nil {
		return OutcomeUnchanged, fmt.Errorf("read the closed order: %w", err)
	}
	if !due.expired() {
		return OutcomeToRefund, nil
	}
	if due.Checkout.Late == "" {
		if err := s.noteLate(ctx, c, order.LateRefunding); err != nil {
			return OutcomeUnchanged, err
		}
	}
	return OutcomeLateRefund, nil
}

// lateAgain asks again for the refund of a late payment still "A devolver"
// whose request never reached Asaas (an outage, or a crash after the save):
// the order says refunding and no note of the system names the attempt.
// Any other attempt "A devolver" is the owner's.
func (s *Service) lateAgain(ctx context.Context, c *charge.Charge, a charge.Attempt) (Outcome, error) {
	due, err := s.d.Orders.DueFor(ctx, c.TenantID(), c.Order())
	if err != nil {
		return OutcomeUnchanged, fmt.Errorf("read the order: %w", err)
	}
	if !due.expired() || due.Checkout.Late != order.LateRefunding {
		return OutcomeUnchanged, nil
	}
	asked, err := s.refundAsked(ctx, c, a.ID())
	if err != nil || asked {
		return OutcomeUnchanged, err
	}
	return OutcomeLateRefund, nil
}

// refundAsked reports whether the system already asked the refund of the
// attempt.
func (s *Service) refundAsked(ctx context.Context, c *charge.Charge, id shared.ChargeAttemptID) (bool, error) {
	notes, err := s.d.Charges.Notes(ctx, c.TenantID(), c.Order())
	if err != nil {
		return false, fmt.Errorf("read the charge notes: %w", err)
	}
	for _, n := range notes {
		if n.Kind == NoteRefundRequested && n.Attempt == id && n.By.IsZero() {
			return true, nil
		}
	}
	return false, nil
}

// noteLate records on c's order what became of its late payment.
func (s *Service) noteLate(ctx context.Context, c *charge.Charge, l order.LatePayment) error {
	err := s.d.Orders.NoteLatePayment(ctx, LateNote{Tenant: c.TenantID(), Order: c.Order(), State: l})
	if err != nil {
		return fmt.Errorf("note the late payment: %w", err)
	}
	return nil
}

// lateRefunded records on an expired order the refund Asaas confirmed of an
// attempt that never counted on it: "O sistema devolveu o pagamento de R$
// {valor} (Pix, Asaas), feito depois do cancelamento." An attempt of any
// other order is the owner's "A devolver", refunded with nothing to note.
func (s *Service) lateRefunded(ctx context.Context, c *charge.Charge, a charge.Attempt, amount shared.Money) error {
	due, err := s.d.Orders.DueFor(ctx, c.TenantID(), c.Order())
	if err != nil {
		return fmt.Errorf("read the order: %w", err)
	}
	if !due.expired() {
		return nil
	}
	method := order.MethodPix
	if a.Method() == charge.MethodCard {
		method = order.MethodCreditCard
	}
	n := LateNote{Tenant: c.TenantID(), Order: c.Order(), State: order.LateRefunded, Amount: amount, Method: method, At: s.d.Clock.Now()}
	if err := s.d.Orders.NoteLatePayment(ctx, n); err != nil {
		return fmt.Errorf("note the late refund: %w", err)
	}
	return nil
}

// refundLate asks Asaas, outside any transaction, to refund the whole late
// attempt of res, then records the request: a note with no author naming
// the attempt and charge.refund_requested. Asaas unavailable is returned,
// so the event waits and retries; any other failure is a refusal for good,
// and the order's late payment becomes to_refund, "A devolver" for the
// owner (Hoje lists it).
func (s *Service) refundLate(ctx context.Context, tenant shared.TenantID, res ApplyResult, key Secret) (ApplyResult, error) {
	plan := refundPlan{key: key}
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		c, err := s.d.Charges.ByID(ctx, tenant, res.Charge)
		if err != nil {
			return err
		}
		a, ok := attemptOf(c, res.Attempt)
		if !ok {
			return charge.ErrAttemptNotFound
		}
		plan.charge, plan.attempt = c, a
		return s.checkRefund(c, a, shared.Money{}, &plan)
	})
	if err != nil {
		return res, err
	}
	err = s.askRefund(ctx, tenant, plan)
	switch {
	case errors.Is(err, ErrProviderUnavailable):
		return res, err
	case err != nil:
		res.Outcome = OutcomeToRefund
		return res, s.d.Tx.WithinTx(ctx, func(ctx context.Context) error { return s.noteLate(ctx, plan.charge, order.LateToRefund) })
	}
	res.Outcome = OutcomeLateRefunding
	return res, s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		n := Note{Charge: plan.charge.ID(), Kind: NoteRefundRequested, Amount: plan.amount, Attempt: plan.attempt.ID()}
		if err := s.note(ctx, n); err != nil {
			return err
		}
		return s.d.Events.Publish(ctx, RefundRequested{
			Charge: plan.charge.ID(), Attempt: plan.attempt.ID(), Order: plan.charge.Order(), Amount: plan.amount,
		})
	})
}
