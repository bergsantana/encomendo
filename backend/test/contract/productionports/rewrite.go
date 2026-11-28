package productionports

import (
	"context"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var rewriteCases = []repoCase{
	{"the first save moves the jobs of the default stage to its new id", rewriteMovesJobs},
	{"with no new id the jobs stay where they are", rewriteNeedsAnID},
	{"a rolled back save moves no job", rewriteRollback},
}

// startedInDefault stores a job already in the default stage.
func (h RepositoryHarness) startedInDefault(t *testing.T, s Store, order shared.OrderID) production.JobRecord {
	t.Helper()
	j := h.newJob(t, s, order)
	if _, err := j.Start(production.DefaultStages()); err != nil {
		t.Fatal(err)
	}
	return h.insert(t, s, j)
}

func rewriteMovesJobs(t *testing.T, h RepositoryHarness) {
	s, other := h.NewStore(t), h.NewStore(t)
	order := h.NewOrder(t, s.Tenant)
	running := h.startedInDefault(t, s, order)
	queued := h.insert(t, s, h.newJob(t, s, order))
	bystander := h.startedInDefault(t, other, h.NewOrder(t, other.Tenant))
	l := h.next(t, h.stages(t, s), true, "Corte", "Costura")
	moved := l.Stages()[0].ID

	h.save(t, s, l, moved)

	got, _ := h.job(t, s, running.OrderItem)
	if got.Stage != moved || got.State != production.JobInStage || got.Version != running.Version {
		t.Errorf("job in the default stage = %+v, want stage %v, state and version unchanged", got, moved)
	}
	if got, _ := h.job(t, s, queued.OrderItem); got != queued {
		t.Errorf("a queued job = %+v, want it untouched: %+v", got, queued)
	}
	if got, _ := h.job(t, other, bystander.OrderItem); got != bystander {
		t.Errorf("another store's job = %+v, want it untouched: %+v", got, bystander)
	}
}

func rewriteNeedsAnID(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	running := h.startedInDefault(t, s, h.NewOrder(t, s.Tenant))
	l := h.next(t, h.stages(t, s), false, "Corte")

	h.save(t, s, l, shared.StageID{})

	if got, _ := h.job(t, s, running.OrderItem); got != running {
		t.Errorf("job = %+v, want it untouched: %+v", got, running)
	}
}

func rewriteRollback(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	running := h.startedInDefault(t, s, h.NewOrder(t, s.Tenant))
	l := h.next(t, h.stages(t, s), true, "Corte")

	_ = h.try(s.Scope(), func(ctx context.Context) error {
		if err := h.Repo.SaveStages(ctx, s.Tenant, l, l.Stages()[0].ID); err != nil {
			return err
		}
		return context.Canceled // any failure after the save undoes both writes
	})

	if got, _ := h.job(t, s, running.OrderItem); got != running {
		t.Errorf("job = %+v, want it back in the default stage: %+v", got, running)
	}
}
