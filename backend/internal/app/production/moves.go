package production

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// orderMove is what a job's move asks of the order item; the order and item
// ids come from the job.
type orderMove struct {
	to    order.ItemStatus
	check *order.Check
	note  string
	stage string
}

// step applies one move to the job and says how the order item follows.
type step func(j *production.Job, l production.StageList) (orderMove, error)

// Start moves an item from Na fila to the first stage: the job is written on
// this first write, and the item goes planned → in_production (production:write).
// It returns production.ErrInvalidMove for an item that already started and
// ErrNotOnBoard for one the order context does not list.
func (s *Service) Start(ctx context.Context, in JobInput) (JobView, error) {
	return s.move(ctx, in, order.ItemPlanned, func(j *production.Job, l production.StageList) (orderMove, error) {
		st, err := j.Start(l)
		return orderMove{to: order.ItemInProduction, stage: st.Name}, err
	})
}

// Next moves an item to the next stage (production:write). It returns
// production.ErrLastStage at the last stage, where the item finishes.
func (s *Service) Next(ctx context.Context, in JobInput) (JobView, error) {
	return s.move(ctx, in, order.ItemInProduction, func(j *production.Job, l production.StageList) (orderMove, error) {
		st, err := j.Next(l)
		return orderMove{to: order.ItemInProduction, stage: st.Name}, err
	})
}

// Previous moves an item to the stage before its own; from the first stage
// it goes back to Na fila and the item back to planned (production:write).
func (s *Service) Previous(ctx context.Context, in JobInput) (JobView, error) {
	return s.move(ctx, in, order.ItemInProduction, func(j *production.Job, l production.StageList) (orderMove, error) {
		st, more, err := j.Previous(l)
		if err != nil || !more {
			return orderMove{to: order.ItemPlanned}, err
		}
		return orderMove{to: order.ItemInProduction, stage: st.Name}, nil
	})
}

// Finish checks an item at the last stage (production:write). "Tudo certo"
// makes it ready. "Com defeito" needs a note, which the order context
// checks, and sends it back to the first stage, still in production; the
// order keeps the note in its history. It returns production.ErrNotLastStage
// before the last stage and a *shared.ValidationError on "check" for a
// check that is neither ok nor defective.
func (s *Service) Finish(ctx context.Context, in FinishInput) (JobView, error) {
	return s.move(ctx, in.JobInput, order.ItemInProduction, func(j *production.Job, l production.StageList) (orderMove, error) {
		if !in.Check.Valid() {
			return orderMove{}, invalid("check", msgCheck)
		}
		check := in.Check
		st, err := j.Finish(l, check == order.CheckOK)
		if check == order.CheckOK {
			return orderMove{to: order.ItemReady, check: &check}, err
		}
		return orderMove{to: order.ItemReady, check: &check, note: in.Note, stage: st.Name}, err
	})
}

// move is every write that moves the order item: in one transaction it loads
// or makes the job, checks its version, applies the domain move to the job,
// moves the order item and saves the job. The job is saved last, so a
// refusal of the order context leaves nothing behind.
func (s *Service) move(ctx context.Context, in JobInput, want order.ItemStatus, apply step) (JobView, error) {
	var out JobView
	err := s.run(ctx, identity.PermProductionWrite, func(ctx context.Context, by shared.Principal) error {
		h, err := s.hold(ctx, by, in, want)
		if err != nil {
			return err
		}
		m, err := apply(h.job, h.list)
		if err != nil {
			return fmt.Errorf("move item %s: %w", in.OrderItem, err)
		}
		err = s.d.Orders.MoveMade(ctx, []ItemMove{{
			Order: h.item.Order, Item: h.item.Item, To: m.to, Check: m.check, Note: m.note, Stage: m.stage,
		}})
		if err != nil {
			return fmt.Errorf("move item %s of order %s: %w", h.item.Item, h.item.Order, err)
		}
		out, err = s.save(ctx, h)
		return err
	})
	return out, err
}
