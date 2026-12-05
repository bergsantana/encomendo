package charge

import (
	"context"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AttentionKind says why an online payment is on Hoje's "Precisa de você"
// (docs/product/design-document.md, Milestone 10 screens).
type AttentionKind string

// The two reasons.
const (
	// AttentionToRefund is "A devolver": the payment arrived when it no
	// longer fit what the order owes, and the owner returns it through Asaas.
	AttentionToRefund AttentionKind = "to_refund"
	// AttentionContested is "Contestada": the client disputed the card
	// payment.
	AttentionContested AttentionKind = "contested"
)

// AttentionView is one online payment that needs the store: its order, the
// attempt to refund (for "Devolver pelo Asaas") and how much it holds. It
// carries no fee: the Taxa do Encomendo is the owner's alone and never part
// of a list the whole team reads.
type AttentionView struct {
	Charge  shared.ChargeID
	Attempt shared.ChargeAttemptID
	Order   shared.OrderID
	// Number is the order's number, "P-0231"; CustomerName its customer.
	Number, CustomerName string
	Kind                 AttentionKind
	// Amount is what the payment counts towards the order.
	Amount shared.Money
	// Since is when the attempt was made.
	Since time.Time
	// OrderCancelled says, with AttentionToRefund, that the order was
	// cancelled before the payment arrived: for an unpaid checkout order the
	// system cancelled, "Pago depois do cancelamento: a devolução automática
	// falhou. Devolva pelo Asaas." (ADR 0046).
	OrderCancelled bool
}

// Attention lists the online payments Hoje shows as "A devolver" and
// "Contestada", oldest first, less the late payments of an unpaid checkout
// order the system is refunding by itself, which Hoje shows only once Asaas
// refused the refund (ADR 0046), for staff who run orders (order:write: the
// Visualizador sees no Hoje needs). The Taxa do Encomendo is not in it.
func (s *Service) Attention(ctx context.Context) ([]AttentionView, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return nil, err
	}
	var out []AttentionView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		list, err := s.d.Charges.Attention(ctx, by.TenantID())
		if err != nil {
			return err
		}
		orders := map[shared.OrderID]OrderDue{}
		for _, c := range list {
			due, ok := orders[c.Order()]
			if !ok {
				var err error
				if due, err = s.d.Orders.DueFor(ctx, by.TenantID(), c.Order()); err != nil {
					return fmt.Errorf("read order %s: %w", c.Order(), err)
				}
				orders[c.Order()] = due
			}
			out = append(out, attentionOf(c, due)...)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read what needs attention: %w", err)
	}
	return out, nil
}

// attentionOf is the rows of one charge: an attempt "A devolver" or
// contested each.
func attentionOf(c *charge.Charge, due OrderDue) []AttentionView {
	var rows []AttentionView
	for _, a := range c.Attempts() {
		kind := AttentionKind("")
		switch a.State() {
		case charge.AttemptToRefund:
			if due.expired() && due.Checkout.Late != order.LateToRefund {
				continue // the system refunds it
			}
			kind = AttentionToRefund
		case charge.AttemptContested:
			kind = AttentionContested
		default:
			continue
		}
		rows = append(rows, AttentionView{
			Charge: c.ID(), Attempt: a.ID(), Order: c.Order(), Number: due.Number, CustomerName: due.CustomerName, Kind: kind, Amount: a.Price().Amount,
			Since: a.CreatedAt(), OrderCancelled: kind == AttentionToRefund && due.Cancelled,
		})
	}
	return rows
}
