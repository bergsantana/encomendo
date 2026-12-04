package order

import (
	"context"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// tracking reads what the shipping context knows of o's packages (ADR 0041).
// It reads nothing, and answers the zero value, for an order that does not
// ship by a carrier or is closed, and with the shipping context not wired:
// none of them needs it.
func (s *Service) tracking(ctx context.Context, o *order.Order) (shipping.OrderTracking, error) {
	if s.d.Shipping == nil || o.Closed() || !o.ShipsByCarrier() {
		return shipping.OrderTracking{}, nil
	}
	t, err := s.d.Shipping.Tracking(ctx, o.ID())
	if err != nil {
		return shipping.OrderTracking{}, fmt.Errorf("read the tracking of order %s: %w", o.ID(), err)
	}
	return t, nil
}

// moveFor is how by moves o now (ADR 0041): what the shipping context knows
// of its packages, and whether by may confirm a carrier order's delivery by
// hand, which order:manage grants (the owner and the admin; answers 2 and
// 4). A Funcionário hands a carrier order over only on a delivered tracking.
func (s *Service) moveFor(ctx context.Context, o *order.Order, by shared.Principal) (order.Move, error) {
	t, err := s.tracking(ctx, o)
	if err != nil {
		return order.Move{}, err
	}
	return order.Move{
		Carrier: order.CarrierFacts{HasCode: t.HasCode, Delivered: t.Delivered},
		ByHand:  identity.Allows(by.Role(), identity.PermOrderManage),
	}, nil
}

// viewMove is the Move the view's moves are listed for: the owner and the
// admin may hand a carrier order over by hand, so the tracking is read only
// for anyone else, whose hand-over waits for a delivered tracking.
func (s *Service) viewMove(ctx context.Context, o *order.Order, by shared.Principal) (order.Move, error) {
	if identity.Allows(by.Role(), identity.PermOrderManage) {
		return order.Move{ByHand: true}, nil
	}
	return s.moveFor(ctx, o, by)
}

// shipTyped moves a carrier order in phase ready to the first status of
// phase shipped as w.by, once staff typed its code ("Informar código de
// rastreio"; ADR 0041 answer 6), as a posted label does: from ready the only
// guard on the way is the code, which it has. Any other order stays where it
// is: the code is recorded either way. It returns the events of the move,
// none when the order did not move.
func shipTyped(o *order.Order, w writeCtx) ([]appshared.Event, error) {
	if !o.ShipsByCarrier() || o.Phase() != workflow.PhaseReady {
		return nil, nil
	}
	target, ok := firstOf(o.Workflow(), workflow.PhaseShipped)
	if !ok {
		return nil, nil // a workflow version made before the shipped phase
	}
	m := order.Move{Carrier: order.CarrierFacts{HasCode: true}}
	res, err := o.Advance(target.Key, m, w.by, w.today, w.now)
	if err != nil {
		return nil, err
	}
	return advanceEvents(o, res), nil
}
