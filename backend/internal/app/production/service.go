package production

import (
	"context"
	"fmt"
	"slices"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Deps are the Service's ports. Every one is required. No use case reads the
// time (the store's day comes with the board, and a job holds no time), so
// there is no Clock. Production publishes no events in milestone 6: its
// moves are the order context's history entries.
type Deps struct {
	Repo    Repository
	Orders  Orders
	Members Members
	Store   Store
	Tx      appshared.TxManager
	IDs     appshared.IDGenerator
}

// Service implements UseCases.
type Service struct{ d Deps }

var _ UseCases = (*Service)(nil)

// NewService returns a Service over d, or an error naming the first
// dependency that is missing.
func NewService(d Deps) (*Service, error) {
	for _, dep := range []struct {
		name    string
		missing bool
	}{
		{"Repo", d.Repo == nil}, {"Orders", d.Orders == nil}, {"Members", d.Members == nil},
		{"Store", d.Store == nil}, {"Tx", d.Tx == nil}, {"IDs", d.IDs == nil},
	} {
		if dep.missing {
			return nil, fmt.Errorf("production service: %s is required", dep.name)
		}
	}
	return &Service{d: d}, nil
}

// run authorizes perm, opens the call's one transaction, refuses it with
// ErrProductionDisabled when Produção is off and runs fn.
func (s *Service) run(ctx context.Context, perm identity.Permission, fn func(ctx context.Context, by shared.Principal) error) error {
	by, err := authz.Require(ctx, perm)
	if err != nil {
		return err
	}
	return s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		on, err := s.d.Store.ProductionEnabled(ctx)
		if err != nil {
			return fmt.Errorf("read the Produção setting: %w", err)
		}
		if !on {
			return ErrProductionDisabled
		}
		return fn(ctx, by)
	})
}

// held is a job a write is about to change, with what the change needs.
type held struct {
	by   shared.Principal
	item BoardItem
	list production.StageList
	job  *production.Job
	// fresh is true for a job made by this call, not stored yet.
	fresh bool
}

// hold loads the job of in.OrderItem, or makes it, for a write by by. The
// item must be on the board with one of statuses (any, when none is given);
// the job must be at the version the caller read. An item in a stage with no
// job, or with a job still in Na fila, is in the first stage, and the job is
// brought there before the move (ADR 0032).
func (s *Service) hold(ctx context.Context, by shared.Principal, in JobInput, statuses ...order.ItemStatus) (held, error) {
	board, err := s.d.Orders.Production(ctx)
	if err != nil {
		return held{}, fmt.Errorf("read the board: %w", err)
	}
	item, ok := findItem(board.Items, in.OrderItem)
	if !ok {
		return held{}, fmt.Errorf("item %s: %w", in.OrderItem, ErrNotOnBoard)
	}
	list, err := s.d.Repo.Stages(ctx, by.TenantID())
	if err != nil {
		return held{}, fmt.Errorf("read the stages: %w", err)
	}
	h := held{by: by, item: item, list: list}
	// The version comes before the status: a caller who read an older board
	// is told it is stale, which says more than "cannot move from here".
	if h.job, h.fresh, err = s.jobOf(ctx, by, item, in.Version); err != nil {
		return held{}, err
	}
	if len(statuses) > 0 && !slices.Contains(statuses, item.Status) {
		return held{}, fmt.Errorf("item %s is %s: %w", item.Item, item.Status, production.ErrInvalidMove)
	}
	if item.Status == order.ItemInProduction && h.job.State() == production.JobQueued {
		if _, err := h.job.Start(list); err != nil {
			return held{}, fmt.Errorf("bring job of item %s to its stage: %w", item.Item, err)
		}
	}
	return h, nil
}

// jobOf returns the stored job of item at version, or a new one when the
// item has none; a version that is not the stored one, 0 for no job, is
// shared.ErrVersionConflict.
func (s *Service) jobOf(ctx context.Context, by shared.Principal, item BoardItem, version int) (*production.Job, bool, error) {
	rec, found, err := s.d.Repo.JobByOrderItem(ctx, by.TenantID(), item.Item)
	if err != nil {
		return nil, false, fmt.Errorf("read job of item %s: %w", item.Item, err)
	}
	if !found {
		if version != 0 {
			return nil, false, fmt.Errorf("item %s has no job at version %d: %w", item.Item, version, shared.ErrVersionConflict)
		}
		j, err := production.NewJob(production.JobSpec{
			Tenant: by.TenantID(), ID: shared.ProductionJobID(s.d.IDs.NewID()), Order: item.Order, OrderItem: item.Item,
		})
		if err != nil {
			return nil, false, fmt.Errorf("new job of item %s: %w", item.Item, err)
		}
		return j, true, nil
	}
	if rec.Version != version {
		return nil, false, fmt.Errorf("job of item %s is at version %d, not %d: %w", item.Item, rec.Version, version, shared.ErrVersionConflict)
	}
	j, err := production.Restore(rec)
	if err != nil {
		return nil, false, fmt.Errorf("restore job of item %s: %w", item.Item, err)
	}
	return j, false, nil
}

// save writes the held job and returns it as stored.
func (s *Service) save(ctx context.Context, h held) (JobView, error) {
	var err error
	if h.fresh {
		err = s.d.Repo.InsertJob(ctx, h.job)
	} else {
		err = s.d.Repo.UpdateJob(ctx, h.job)
	}
	if err != nil {
		return JobView{}, fmt.Errorf("save job of item %s: %w", h.item.Item, err)
	}
	rec, found, err := s.d.Repo.JobByOrderItem(ctx, h.by.TenantID(), h.item.Item)
	if err != nil || !found {
		return JobView{}, fmt.Errorf("read back job of item %s (found %t): %w", h.item.Item, found, err)
	}
	views, err := s.jobViews(ctx, h.by.TenantID(), h.list, []production.JobRecord{rec})
	if err != nil {
		return JobView{}, err
	}
	return views[0], nil
}

// jobViews turns jobs into views, with the names of the stages and of the
// people in charge.
func (s *Service) jobViews(ctx context.Context, tenant shared.TenantID, list production.StageList, recs []production.JobRecord) ([]JobView, error) {
	names, err := s.assigneeNames(ctx, tenant, assigneesOf(recs))
	if err != nil {
		return nil, err
	}
	out := make([]JobView, len(recs))
	for i, r := range recs {
		out[i] = JobView{
			Order: r.Order, OrderItem: r.OrderItem, State: r.State,
			Assignee: r.Assignee, AssigneeName: names[r.Assignee], Version: r.Version,
		}
		if r.State == production.JobInStage {
			st, _ := list.Find(r.Stage) // a stage the owner removed shows as the first
			out[i].Stage = &StageView{ID: st.ID, Name: st.Name}
		}
	}
	return out, nil
}

func assigneesOf(recs []production.JobRecord) []shared.UserID {
	var ids []shared.UserID
	for _, r := range recs {
		if !r.Assignee.IsZero() {
			ids = append(ids, r.Assignee)
		}
	}
	return ids
}

func (s *Service) assigneeNames(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	names, err := s.d.Members.Names(ctx, tenant, ids)
	if err != nil {
		return nil, fmt.Errorf("read the names of the people in charge: %w", err)
	}
	return names, nil
}

func findItem(items []BoardItem, id shared.OrderItemID) (BoardItem, bool) {
	for _, it := range items {
		if it.Item == id {
			return it, true
		}
	}
	return BoardItem{}, false
}

func stageListView(l production.StageList) StageListView {
	stages := l.Stages()
	out := StageListView{Stages: make([]StageView, len(stages)), Version: l.Version()}
	for i, st := range stages {
		out.Stages[i] = StageView{ID: st.ID, Name: st.Name}
	}
	return out
}
