// Package fake holds hand-written fakes of app/production's driven ports,
// for use case tests. The repository passes its contract suite
// (test/contract/productionports).
package fake

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type jobKey struct {
	tenant shared.TenantID
	id     shared.ProductionJobID
}

// Repository is an in-memory appproduction.Repository. Like adapter/postgres
// it refuses calls outside a fake transaction, shows rows only in a staff
// scope of their store, keeps one job per order item, checks versions, and a
// failed transaction undoes its writes.
type Repository struct {
	mu    sync.Mutex
	lists map[shared.TenantID]production.StageListRecord
	jobs  map[jobKey]production.JobRecord
	fail  error
}

var _ appproduction.Repository = (*Repository)(nil)

// NewRepository returns an empty repository.
func NewRepository() *Repository {
	return &Repository{lists: map[shared.TenantID]production.StageListRecord{}, jobs: map[jobKey]production.JobRecord{}}
}

// Fail makes every later call return err; nil heals it.
func (r *Repository) Fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.fail = err
}

// enter checks the call and returns with r.mu held on success.
func (r *Repository) enter(ctx context.Context, tenant shared.TenantID) error {
	if !sharedfake.InTx(ctx) {
		return appshared.ErrNoTransaction
	}
	r.mu.Lock()
	if r.fail != nil {
		r.mu.Unlock()
		return r.fail
	}
	if appshared.ScopeFrom(ctx).TenantID != tenant || appshared.ScopeFrom(ctx).UserID.IsZero() {
		r.mu.Unlock()
		return errors.New("fake: new row violates row-level security policy")
	}
	return nil
}

// Stages implements appproduction.Repository.
func (r *Repository) Stages(ctx context.Context, tenant shared.TenantID) (production.StageList, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return production.StageList{}, err
	}
	defer r.mu.Unlock()
	rec, ok := r.lists[tenant]
	if !ok {
		return production.DefaultStages(), nil
	}
	return production.RestoreStageList(rec)
}

// SaveStages implements appproduction.Repository.
func (r *Repository) SaveStages(ctx context.Context, tenant shared.TenantID, l production.StageList, defaultTo shared.StageID) error {
	if err := r.enter(ctx, tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	if have := r.lists[tenant].Version; l.Version() != have+1 {
		return fmt.Errorf("fake: stage list version %d over stored %d: %w", l.Version(), have, shared.ErrVersionConflict)
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.lists, tenant)
	r.lists[tenant] = l.Record()
	if defaultTo.IsZero() {
		return nil
	}
	for k, j := range r.jobs {
		if k.tenant == tenant && j.State == production.JobInStage && j.Stage == production.DefaultStageID() {
			sharedfake.KeepOnRollback(ctx, &r.mu, r.jobs, k)
			j.Stage = defaultTo
			r.jobs[k] = j
		}
	}
	return nil
}

// JobByOrderItem implements appproduction.Repository.
func (r *Repository) JobByOrderItem(ctx context.Context, tenant shared.TenantID, item shared.OrderItemID) (production.JobRecord, bool, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return production.JobRecord{}, false, err
	}
	defer r.mu.Unlock()
	for _, j := range r.jobs {
		if j.Tenant == tenant && j.OrderItem == item {
			return j, true, nil
		}
	}
	return production.JobRecord{}, false, nil
}

// JobsOfItems implements appproduction.Repository.
func (r *Repository) JobsOfItems(ctx context.Context, tenant shared.TenantID, items []shared.OrderItemID) ([]production.JobRecord, error) {
	return r.list(ctx, tenant, func(j production.JobRecord) bool { return slices.Contains(items, j.OrderItem) })
}

// JobsOfOrder implements appproduction.Repository.
func (r *Repository) JobsOfOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]production.JobRecord, error) {
	return r.list(ctx, tenant, func(j production.JobRecord) bool { return j.Order == order })
}

// JobsInStages implements appproduction.Repository.
func (r *Repository) JobsInStages(ctx context.Context, tenant shared.TenantID) ([]production.JobRecord, error) {
	return r.list(ctx, tenant, func(j production.JobRecord) bool { return j.State == production.JobInStage })
}

// list returns the store's jobs that match, ordered by id.
func (r *Repository) list(ctx context.Context, tenant shared.TenantID, match func(production.JobRecord) bool) ([]production.JobRecord, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	var out []production.JobRecord
	for _, j := range r.jobs {
		if j.Tenant == tenant && match(j) {
			out = append(out, j)
		}
	}
	slices.SortFunc(out, func(a, b production.JobRecord) int { return bytes.Compare(a.ID[:], b.ID[:]) })
	return out, nil
}

// InsertJob implements appproduction.Repository.
func (r *Repository) InsertJob(ctx context.Context, j *production.Job) error {
	if err := r.enter(ctx, j.Tenant()); err != nil {
		return err
	}
	defer r.mu.Unlock()
	rec := j.Record()
	k := jobKey{rec.Tenant, rec.ID}
	if _, taken := r.jobs[k]; taken {
		return fmt.Errorf("fake: job %s taken: %w", rec.ID, shared.ErrConflict)
	}
	for _, have := range r.jobs {
		if have.Tenant == rec.Tenant && have.OrderItem == rec.OrderItem {
			return fmt.Errorf("fake: item %s already has a job: %w", rec.OrderItem, shared.ErrVersionConflict)
		}
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.jobs, k)
	rec.Version = 1
	r.jobs[k] = rec
	return nil
}

// UpdateJob implements appproduction.Repository.
func (r *Repository) UpdateJob(ctx context.Context, j *production.Job) error {
	if err := r.enter(ctx, j.Tenant()); err != nil {
		return err
	}
	defer r.mu.Unlock()
	k := jobKey{j.Tenant(), j.ID()}
	have, ok := r.jobs[k]
	if !ok {
		return fmt.Errorf("fake: job %s: %w", j.ID(), appproduction.ErrJobNotFound)
	}
	if have.Version != j.Version() {
		return fmt.Errorf("fake: job %s at version %d, not %d: %w", j.ID(), have.Version, j.Version(), shared.ErrVersionConflict)
	}
	sharedfake.KeepOnRollback(ctx, &r.mu, r.jobs, k)
	// Only what a job changes is stored, as Postgres grants.
	have.State, have.Stage, have.Assignee = j.State(), j.Stage(), j.Assignee()
	have.Version++
	r.jobs[k] = have
	return nil
}
