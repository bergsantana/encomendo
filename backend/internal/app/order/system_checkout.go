package order

import (
	"context"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ExpiredCheckouts returns, as the system, up to limit of the store's open
// orders still awaiting their payment at checkout past their deadline,
// earliest first (ADR 0046 section 4). Nothing is written. It returns the
// errors of DueFor.
func (y *System) ExpiredCheckouts(ctx context.Context, tenant shared.TenantID, limit int) ([]shared.OrderID, error) {
	if _, err := caller(ctx, tenant); err != nil {
		return nil, err
	}
	var out []shared.OrderID
	err := y.s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		out, err = y.s.d.Repo.ExpiredCheckouts(ctx, tenant, y.s.d.Clock.Now(), limit)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("read the unpaid checkouts past their deadline: %w", err)
	}
	return out, nil
}

// ExpireCheckout cancels, as the system, an order still awaiting its
// checkout payment past its deadline (order.Order.ExpireCheckout; ADR 0046
// section 4): "O sistema cancelou o pedido: não foi pago em 24 horas." It
// publishes order.cancelled, which closes any Cobrança left open, and drops
// the order's queued Meta conversions (section 8). No message goes to the
// client or the team. An order paid, released or closed meanwhile, or not
// yet due, is left alone: nil, nothing written, so a repeat is safe. It
// returns the errors of DueFor.
func (y *System) ExpireCheckout(ctx context.Context, tenant shared.TenantID, id shared.OrderID) error {
	return y.write(ctx, tenant, id, func(ctx context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		done, err := o.ExpireCheckout(w.now)
		if err != nil || !done {
			return nil, err
		}
		if err := y.s.d.Measurements.Drop(ctx, o.ID(), w.now); err != nil {
			return nil, fmt.Errorf("drop the conversions of order %s: %w", o.ID(), err)
		}
		return []appshared.Event{order.Cancelled{Order: o.ID()}}, nil
	})
}

// ExpireCheckouts is the stores' loop's expiry, for a store whose payments
// can't be checked with Asaas (online payments off, or its account no
// longer approved): no attempt can be paid then, so each order past its
// deadline is cancelled at once (ADR 0046 section 4). It returns how many
// it cancelled, and stops at the first failure.
func (y *System) ExpireCheckouts(ctx context.Context, tenant shared.TenantID, limit int) (int, error) {
	ids, err := y.ExpiredCheckouts(ctx, tenant, limit)
	if err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		if err := y.ExpireCheckout(ctx, tenant, id); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// LatePaymentInput is what became of a payment Asaas confirmed after the
// system cancelled an unpaid checkout order (ADR 0046 section 4). Amount,
// Method and At are the refund's, with State order.LateRefunded only.
type LatePaymentInput struct {
	Tenant shared.TenantID
	Order  shared.OrderID
	State  order.LatePayment
	Amount shared.Money
	Method order.PaymentMethod
	At     time.Time
}

// NoteLatePayment records, as the system, what became of a late payment
// (order.Order.NoteLatePayment): refunding, to_refund, or refunded with the
// history entry of the system's refund. No order payment is recorded, and
// no event is published. A state already noted writes nothing. It returns
// shared.ErrInvalid for an order whose checkout did not expire, and the
// errors of DueFor.
func (y *System) NoteLatePayment(ctx context.Context, in LatePaymentInput) error {
	return y.write(ctx, in.Tenant, in.Order, func(_ context.Context, o *order.Order, w writeCtx) ([]appshared.Event, error) {
		var refund *order.LateRefund
		if in.State == order.LateRefunded {
			at, _ := y.at(in.At, w)
			refund = &order.LateRefund{Amount: in.Amount, Method: in.Method, At: at}
		}
		changed, err := o.NoteLatePayment(in.State, refund)
		if err != nil || !changed {
			return nil, err
		}
		return []appshared.Event{}, nil
	})
}
