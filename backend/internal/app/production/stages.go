package production

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Stages returns the store's list of stages (order:read). A store that never
// saved one has the default, "Em produção", at version 0. It answers with
// Produção off too, because Configurações shows the list before the owner
// turns Produção on.
func (s *Service) Stages(ctx context.Context) (StageListView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return StageListView{}, err
	}
	var out StageListView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		l, err := s.d.Repo.Stages(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read the stages: %w", err)
		}
		out = stageListView(l)
		return nil
	})
	return out, err
}

// SetStages replaces the store's list of stages (settings:write, the owner).
// in.Version is the version of the list the owner read; another is
// shared.ErrVersionConflict. A *shared.ValidationError lists every field
// that breaks a rule, and production.ErrStageInUse refuses leaving out a
// stage that holds a job on the board. The first save gives every stage a
// new id, and the jobs of the default stage follow it to its new id in the
// same transaction.
func (s *Service) SetStages(ctx context.Context, in StagesInput) (StageListView, error) {
	var out StageListView
	err := s.run(ctx, identity.PermSettingsWrite, func(ctx context.Context, by shared.Principal) error {
		cur, err := s.d.Repo.Stages(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("read the stages: %w", err)
		}
		if cur.Version() != in.Version {
			return fmt.Errorf("stage list is at version %d, not %d: %w", cur.Version(), in.Version, shared.ErrVersionConflict)
		}
		inUse, err := s.stagesInUse(ctx, by.TenantID())
		if err != nil {
			return err
		}
		next, err := production.NewStageList(cur, stageInputs(in.Stages), inUse, s.d.IDs)
		if err != nil {
			return err
		}
		if err := s.d.Repo.SaveStages(ctx, by.TenantID(), next, defaultStageNow(cur, in.Stages, next)); err != nil {
			return fmt.Errorf("save the stages: %w", err)
		}
		out = stageListView(next)
		return nil
	})
	return out, err
}

// stagesInUse returns the stages that hold a job of an item still in
// production. A job of an item the board no longer lists (its order was
// cancelled) holds nothing: the owner could never move it, so it must not
// keep a stage from being removed. A truncated board counts every job, since
// it may hide the item.
func (s *Service) stagesInUse(ctx context.Context, tenant shared.TenantID) (map[shared.StageID]bool, error) {
	jobs, err := s.d.Repo.JobsInStages(ctx, tenant)
	if err != nil {
		return nil, fmt.Errorf("read the jobs in stages: %w", err)
	}
	inUse := map[shared.StageID]bool{}
	if len(jobs) == 0 {
		return inUse, nil
	}
	board, err := s.d.Orders.Production(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the board: %w", err)
	}
	making := map[shared.OrderItemID]bool{}
	for _, it := range board.Items {
		making[it.Item] = it.Status == order.ItemInProduction
	}
	for _, j := range jobs {
		if board.Truncated || making[j.OrderItem] {
			inUse[j.Stage] = true
		}
	}
	return inUse, nil
}

func stageInputs(in []StageInput) []production.StageInput {
	out := make([]production.StageInput, len(in))
	for i, st := range in {
		out[i] = production.StageInput{ID: st.ID, Name: st.Name}
	}
	return out
}

// defaultStageNow returns the new id of the default stage, which a store's
// first save replaces, or zero when there is nothing to move: the list was
// saved before, or the default stage is not kept (and then no job holds it,
// or NewStageList refused). The new list's stage i is input i.
func defaultStageNow(cur production.StageList, in []StageInput, next production.StageList) shared.StageID {
	if cur.Version() != 0 {
		return shared.StageID{}
	}
	stages := next.Stages()
	for i, st := range in {
		if st.ID == production.DefaultStageID() {
			return stages[i].ID
		}
	}
	return shared.StageID{}
}
