// Package productionports holds the contract suite of app/production's
// Repository port. The in-memory fake passes it in this package; the Postgres
// adapter passes it in test/integration/postgres (step 6.10). A fake that
// fails the suite is a bug.
package productionports

import (
	"context"
	"errors"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Store is one store of the suite with a staff user.
type Store struct {
	Tenant shared.TenantID
	User   shared.UserID
}

// Scope returns the staff scope of the store.
func (s Store) Scope() appshared.Scope {
	return appshared.Scope{TenantID: s.Tenant, UserID: s.User}
}

// RepositoryHarness is the production repository with what the suite needs
// to use it. Orders and their items are seeded by the harness, because
// Postgres has foreign keys from a job to its order and item.
type RepositoryHarness struct {
	Repo appproduction.Repository
	Tx   appshared.TxManager
	// NewID returns a fresh id.
	NewID func() shared.ID
	// NewStore returns a new store with a staff user.
	NewStore func(t *testing.T) Store
	// NewOrder returns an order of the store.
	NewOrder func(t *testing.T, tenant shared.TenantID) shared.OrderID
	// NewItem returns an in-house item of the order.
	NewItem func(t *testing.T, tenant shared.TenantID, order shared.OrderID) shared.OrderItemID
}

type repoCase struct {
	name string
	run  func(*testing.T, RepositoryHarness)
}

// RunRepositoryContract checks appproduction.Repository: the stage list and
// its versions, the default stage's rewrite, jobs and their versions, the
// one job per order item, and isolation between stores. Every case runs on a
// harness of its own.
func RunRepositoryContract(t *testing.T, newHarness func(t *testing.T) RepositoryHarness) {
	t.Helper()
	groups := []struct {
		name  string
		cases []repoCase
	}{
		{"stages", stageCases},
		{"jobs", jobCases},
		{"default stage rewrite", rewriteCases},
		{"isolation", isolationCases},
	}
	for _, g := range groups {
		t.Run(g.name, func(t *testing.T) {
			for _, c := range g.cases {
				t.Run(c.name, func(t *testing.T) { c.run(t, newHarness(t)) })
			}
		})
	}
}

func (h RepositoryHarness) try(s appshared.Scope, fn func(ctx context.Context) error) error {
	return h.Tx.WithinTx(appshared.WithScope(context.Background(), s), fn)
}

func (h RepositoryHarness) in(t *testing.T, s Store, fn func(ctx context.Context) error) {
	t.Helper()
	if err := h.try(s.Scope(), fn); err != nil {
		t.Fatal(err)
	}
}

// idSource gives the domain the harness's ids.
type idSource func() shared.ID

func (f idSource) NewID() shared.ID { return f() }

// next builds the stage list after cur with the named stages. A name that
// starts a stage of cur at the same position keeps its id; the default stage
// is kept as the first when keepDefault is set.
func (h RepositoryHarness) next(t *testing.T, cur production.StageList, keepDefault bool, names ...string) production.StageList {
	t.Helper()
	in := make([]production.StageInput, len(names))
	for i, n := range names {
		in[i].Name = n
	}
	if keepDefault {
		in[0].ID = production.DefaultStageID()
	} else if stages := cur.Stages(); len(stages) > 0 && cur.Version() > 0 {
		for i := range in {
			if i < len(stages) {
				in[i].ID = stages[i].ID
			}
		}
	}
	l, err := production.NewStageList(cur, in, nil, idSource(h.NewID))
	if err != nil {
		t.Fatalf("NewStageList: %v", err)
	}
	return l
}

// newJob builds a queued job of a new item of the order.
func (h RepositoryHarness) newJob(t *testing.T, s Store, order shared.OrderID) *production.Job {
	t.Helper()
	j, err := production.NewJob(production.JobSpec{
		Tenant: s.Tenant, ID: shared.ProductionJobID(h.NewID()), Order: order, OrderItem: h.NewItem(t, s.Tenant, order),
	})
	if err != nil {
		t.Fatal(err)
	}
	return j
}

// insert stores a job and returns it as stored.
func (h RepositoryHarness) insert(t *testing.T, s Store, j *production.Job) production.JobRecord {
	t.Helper()
	var rec production.JobRecord
	h.in(t, s, func(ctx context.Context) error {
		if err := h.Repo.InsertJob(ctx, j); err != nil {
			return err
		}
		var found bool
		var err error
		rec, found, err = h.Repo.JobByOrderItem(ctx, s.Tenant, j.OrderItem())
		if err == nil && !found {
			err = errors.New("the job just inserted is not there")
		}
		return err
	})
	return rec
}

// restore rebuilds a stored job.
func restore(t *testing.T, rec production.JobRecord) *production.Job {
	t.Helper()
	j, err := production.Restore(rec)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	return j
}

// save stores the list in a transaction of its own.
func (h RepositoryHarness) save(t *testing.T, s Store, l production.StageList, defaultTo shared.StageID) {
	t.Helper()
	h.in(t, s, func(ctx context.Context) error { return h.Repo.SaveStages(ctx, s.Tenant, l, defaultTo) })
}

// stages reads the store's list.
func (h RepositoryHarness) stages(t *testing.T, s Store) production.StageList {
	t.Helper()
	var l production.StageList
	h.in(t, s, func(ctx context.Context) error {
		var err error
		l, err = h.Repo.Stages(ctx, s.Tenant)
		return err
	})
	return l
}

// job reads a job of the store by its item, or false.
func (h RepositoryHarness) job(t *testing.T, s Store, item shared.OrderItemID) (production.JobRecord, bool) {
	t.Helper()
	var rec production.JobRecord
	var found bool
	h.in(t, s, func(ctx context.Context) error {
		var err error
		rec, found, err = h.Repo.JobByOrderItem(ctx, s.Tenant, item)
		return err
	})
	return rec, found
}

func sameStages(t *testing.T, what string, got, want []production.Stage) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s = %+v, want %+v", what, got, want)
		return
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%s = %+v, want %+v", what, got, want)
			return
		}
	}
}
