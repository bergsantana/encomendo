package order

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// DueFor reads what the order id of the store page's store still owes, for
// the store page's online payment (ADR 0039 section 2): the client read
// model's amounts, which mirror the domain's, so a store page scope reads
// no order table. It needs a store page scope (authz.RequireStore); the id
// comes from a tracking token the caller already checked, and an order of
// another store, or none, is ErrNotFound. Staff and the worker read the
// same through Get and System.DueFor.
func (f *Storefront) DueFor(ctx context.Context, id shared.OrderID) (OrderDue, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return OrderDue{}, err
	}
	s := f.s
	var out OrderDue
	err := s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		rec, err := s.d.Repo.ClientOrder(ctx, id)
		if err != nil {
			return fmt.Errorf("client order %s: %w", id, err)
		}
		wf, err := s.d.Workflows.Get(ctx, rec.WorkflowID, rec.WorkflowVersion)
		if err != nil {
			return fmt.Errorf("workflow of order %s: %w", id, err)
		}
		phase, err := clientPhase(rec, wf)
		if err != nil {
			return err
		}
		a, err := clientAmountsOf(rec)
		if err != nil {
			return err
		}
		closed := phase == workflow.PhaseHandedOver || phase == workflow.PhaseCancelled
		out = OrderDue{
			Order: id, Number: rec.Number.String(), Currency: a.total.Currency(),
			DepositOwed: a.depositOwed, BalanceDue: a.balanceDue, Total: a.total, Closed: closed,
			AwaitingDeposit: !closed && phase == workflow.PhaseAwaitingDeposit && !a.depositOwed.IsZero(),
			Checkout:        recordCheckout(rec, a), Cancelled: rec.Cancelled,
		}
		return nil
	})
	return out, err
}

// recordCheckout is the checkout term of the client record rec, with
// amounts a, for a charge: as dueCheckout reads it from the aggregate.
func recordCheckout(rec ClientOrderRecord, a clientAmounts) *DueCheckout {
	c := rec.Checkout
	if c == nil {
		return nil
	}
	kind, amount := checkoutAsk(a)
	return &DueCheckout{State: c.State, Kind: kind, Amount: amount, ExpiresAt: c.ExpiresAt, Late: c.Late}
}
