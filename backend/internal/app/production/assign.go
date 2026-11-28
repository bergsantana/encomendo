package production

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// edit is a write to a job that leaves the order item where it is: it loads
// or makes the job, checks its version, lets change decide and saves it.
func (s *Service) edit(ctx context.Context, perm identity.Permission, in JobInput, statuses []order.ItemStatus,
	change func(ctx context.Context, h held) error) (JobView, error) {
	var out JobView
	err := s.run(ctx, perm, func(ctx context.Context, by shared.Principal) error {
		h, err := s.hold(ctx, by, in, statuses...)
		if err != nil {
			return err
		}
		if err := change(ctx, h); err != nil {
			return fmt.Errorf("job of item %s: %w", in.OrderItem, err)
		}
		out, err = s.save(ctx, h)
		return err
	})
	return out, err
}

// open are the statuses of an item a job may be given to: waiting or being
// made, not finished.
var open = []order.ItemStatus{order.ItemPlanned, order.ItemInProduction}

// Assign makes in.Assignee in charge of the job, replacing anyone, or takes
// whoever is in charge off it when Assignee is nil (production:assign). The
// person must be a member of the store with production:write, so a viewer
// is refused with production.ErrAssigneeCannotProduce; unassigning a job
// nobody has is production.ErrNotAssigned. Moving the job is not assigning:
// the order item stays where it is.
func (s *Service) Assign(ctx context.Context, in AssignInput) (JobView, error) {
	if in.Assignee == nil {
		return s.edit(ctx, identity.PermProductionAssign, in.JobInput, nil, func(_ context.Context, h held) error {
			return h.job.Unassign(identity.Allows(h.by.Role(), identity.PermProductionAssign))
		})
	}
	return s.edit(ctx, identity.PermProductionAssign, in.JobInput, open, func(ctx context.Context, h held) error {
		role, member, err := s.d.Members.Role(ctx, h.by.TenantID(), *in.Assignee)
		if err != nil {
			return fmt.Errorf("read the role of %s: %w", *in.Assignee, err)
		}
		// A responsável is a member whose role may work on jobs
		// (production:write), so a Visualizador is never one (ADR 0032).
		return h.job.Assign(*in.Assignee, production.AssignFacts{
			CallerMayAssign:  identity.Allows(h.by.Role(), identity.PermProductionAssign),
			TargetMayProduce: member && identity.Allows(role, identity.PermProductionWrite),
		})
	})
}

// Take makes the caller in charge of a job nobody has, "Pegar"
// (production:write). It returns production.ErrAlreadyAssigned when someone
// is in charge, the caller included.
func (s *Service) Take(ctx context.Context, in JobInput) (JobView, error) {
	return s.edit(ctx, identity.PermProductionWrite, in, open, func(_ context.Context, h held) error {
		return h.job.Take(h.by, identity.Allows(h.by.Role(), identity.PermProductionWrite))
	})
}

// Drop takes the caller off their own job, "Largar" (production:write). It
// returns production.ErrNotAssignee when the job is someone else's and
// production.ErrNotAssigned when nobody has it.
func (s *Service) Drop(ctx context.Context, in JobInput) (JobView, error) {
	return s.edit(ctx, identity.PermProductionWrite, in, nil, func(_ context.Context, h held) error {
		return h.job.Drop(h.by)
	})
}
