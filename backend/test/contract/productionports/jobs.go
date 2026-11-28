package productionports

import (
	"context"
	"errors"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var jobCases = []repoCase{
	{"a job reads back as written, at version 1", jobRoundTrip},
	{"an item with no job has none", noJob},
	{"jobs are listed by item, order and stage, by id", jobLists},
	{"an update stores state, stage and assignee and bumps the version", jobUpdate},
	{"an update at a stale version is a version conflict", jobStale},
	{"an update of an unknown job is not found", jobUpdateUnknown},
	{"a second job for an order item is a version conflict", jobUniqueItem},
	{"a rolled back insert leaves no job", jobRollback},
}

func jobRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	j := h.newJob(t, s, h.NewOrder(t, s.Tenant))
	if j.Version() != 0 {
		t.Fatalf("a new job is at version %d, want 0", j.Version())
	}

	got := h.insert(t, s, j)

	want := j.Record()
	want.Version = 1
	if got != want {
		t.Errorf("job = %+v, want %+v", got, want)
	}
	if got.State != production.JobQueued || !got.Stage.IsZero() || !got.Assignee.IsZero() {
		t.Errorf("a queued job reads back as %+v", got)
	}
}

func noJob(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	item := h.NewItem(t, s.Tenant, order)

	h.in(t, s, func(ctx context.Context) error {
		if _, found, err := h.Repo.JobByOrderItem(ctx, s.Tenant, item); err != nil || found {
			t.Errorf("JobByOrderItem = found %t, %v, want none", found, err)
		}
		if got, err := h.Repo.JobsOfItems(ctx, s.Tenant, []shared.OrderItemID{item}); err != nil || len(got) != 0 {
			t.Errorf("JobsOfItems = %v, %v, want none", got, err)
		}
		if got, err := h.Repo.JobsOfItems(ctx, s.Tenant, nil); err != nil || len(got) != 0 {
			t.Errorf("JobsOfItems of no item = %v, %v, want none", got, err)
		}
		if got, err := h.Repo.JobsOfOrder(ctx, s.Tenant, order); err != nil || len(got) != 0 {
			t.Errorf("JobsOfOrder = %v, %v, want none", got, err)
		}
		if got, err := h.Repo.JobsInStages(ctx, s.Tenant); err != nil || len(got) != 0 {
			t.Errorf("JobsInStages = %v, %v, want none", got, err)
		}
		return nil
	})
}

func jobLists(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	orderA, orderB := h.NewOrder(t, s.Tenant), h.NewOrder(t, s.Tenant)
	queued := h.insert(t, s, h.newJob(t, s, orderA))
	running := h.newJob(t, s, orderA)
	if _, err := running.Start(production.DefaultStages()); err != nil {
		t.Fatal(err)
	}
	runningRec := h.insert(t, s, running)
	other := h.insert(t, s, h.newJob(t, s, orderB))

	h.in(t, s, func(ctx context.Context) error {
		got, err := h.Repo.JobsOfOrder(ctx, s.Tenant, orderA)
		if err != nil || len(got) != 2 || got[0] != queued || got[1] != runningRec {
			t.Errorf("JobsOfOrder(A) = %+v, %v, want the two jobs of A by id", got, err)
		}
		got, err = h.Repo.JobsOfItems(ctx, s.Tenant, []shared.OrderItemID{other.OrderItem, queued.OrderItem})
		if err != nil || len(got) != 2 || got[0] != queued || got[1] != other {
			t.Errorf("JobsOfItems = %+v, %v, want the queued job and the other order's by id", got, err)
		}
		got, err = h.Repo.JobsInStages(ctx, s.Tenant)
		if err != nil || len(got) != 1 || got[0] != runningRec {
			t.Errorf("JobsInStages = %+v, %v, want only the job in a stage", got, err)
		}
		return nil
	})
}

func jobUpdate(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	stored := h.insert(t, s, h.newJob(t, s, h.NewOrder(t, s.Tenant)))
	j := restore(t, stored)
	stages := production.DefaultStages()
	if _, err := j.Start(stages); err != nil {
		t.Fatal(err)
	}
	if err := j.Take(s.principal(t), true); err != nil {
		t.Fatal(err)
	}

	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, j) })

	got, found := h.job(t, s, stored.OrderItem)
	if !found || got.Version != 2 || got.State != production.JobInStage || got.Stage != production.DefaultStageID() || got.Assignee != s.User {
		t.Errorf("job = %+v (found %t), want in the default stage with the user in charge at version 2", got, found)
	}
	if got.Order != stored.Order || got.OrderItem != stored.OrderItem || got.ID != stored.ID {
		t.Errorf("an update changed the job's identity: %+v", got)
	}

	// Back to Na fila clears the stage and leaves the assignee.
	back := restore(t, got)
	if _, _, err := back.Previous(stages); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, back) })
	got, _ = h.job(t, s, stored.OrderItem)
	if got.State != production.JobQueued || !got.Stage.IsZero() || got.Version != 3 {
		t.Errorf("job = %+v, want queued with no stage at version 3", got)
	}
}

func jobStale(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	stored := h.insert(t, s, h.newJob(t, s, h.NewOrder(t, s.Tenant)))
	first, second := restore(t, stored), restore(t, stored)
	if _, err := first.Start(production.DefaultStages()); err != nil {
		t.Fatal(err)
	}
	if err := second.Take(s.principal(t), true); err != nil {
		t.Fatal(err)
	}
	h.in(t, s, func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, first) })

	err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, second) })

	if !errors.Is(err, shared.ErrVersionConflict) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("UpdateJob at a stale version = %v, want ErrVersionConflict", err)
	}
	got, _ := h.job(t, s, stored.OrderItem)
	if got.State != production.JobInStage || !got.Assignee.IsZero() || got.Version != 2 {
		t.Errorf("job = %+v, want the first update only", got)
	}
}

func jobUpdateUnknown(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	stored := h.newJob(t, s, h.NewOrder(t, s.Tenant)).Record()
	stored.Version = 1
	ghost := restore(t, stored)
	if err := ghost.Take(s.principal(t), true); err != nil {
		t.Fatal(err)
	}

	err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.UpdateJob(ctx, ghost) })

	if !errors.Is(err, appproduction.ErrJobNotFound) || !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("UpdateJob of a job that was never stored = %v, want ErrJobNotFound", err)
	}
}

func jobUniqueItem(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	stored := h.insert(t, s, h.newJob(t, s, order))
	rival, err := production.NewJob(production.JobSpec{
		Tenant: s.Tenant, ID: shared.ProductionJobID(h.NewID()), Order: order, OrderItem: stored.OrderItem,
	})
	if err != nil {
		t.Fatal(err)
	}

	err = h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertJob(ctx, rival) })

	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a second job for the item = %v, want ErrVersionConflict", err)
	}
	if got, _ := h.job(t, s, stored.OrderItem); got != stored {
		t.Errorf("job = %+v, want the first one untouched: %+v", got, stored)
	}

	// The same job id again is a plain conflict on another item.
	same, err := production.NewJob(production.JobSpec{
		Tenant: s.Tenant, ID: stored.ID, Order: order, OrderItem: h.NewItem(t, s.Tenant, order),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.InsertJob(ctx, same) })
	if !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a taken job id = %v, want ErrConflict", err)
	}
}

func jobRollback(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	j := h.newJob(t, s, h.NewOrder(t, s.Tenant))
	boom := errors.New("undo")

	err := h.try(s.Scope(), func(ctx context.Context) error {
		if err := h.Repo.InsertJob(ctx, j); err != nil {
			return err
		}
		return boom
	})

	if !errors.Is(err, boom) {
		t.Fatalf("transaction = %v, want the rollback error", err)
	}
	if _, found := h.job(t, s, j.OrderItem()); found {
		t.Error("a rolled back insert left a job")
	}
	// The item can get its job afterwards.
	h.insert(t, s, j)
}
