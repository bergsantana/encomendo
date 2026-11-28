package productionports

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var stageCases = []repoCase{
	{"a store with no list has the default one at version 0", defaultList},
	{"a saved list reads back with its ids, order and version", listRoundTrip},
	{"each save must be the next version", listVersions},
	{"a rolled back save leaves the list as it was", listRollback},
}

func defaultList(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)

	got := h.stages(t, s)

	if got.Version() != 0 {
		t.Errorf("version = %d, want 0", got.Version())
	}
	sameStages(t, "stages", got.Stages(), production.DefaultStages().Stages())
	if first := got.First(); first.ID != production.DefaultStageID() || first.Name != "Em produção" {
		t.Errorf("first stage = %+v, want the default", first)
	}
}

func listRoundTrip(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l := h.next(t, h.stages(t, s), true, "Corte", "Costura", "Acabamento")
	defaultTo := l.Stages()[0].ID

	h.save(t, s, l, defaultTo)

	got := h.stages(t, s)
	if got.Version() != 1 {
		t.Errorf("version = %d, want 1", got.Version())
	}
	sameStages(t, "stages", got.Stages(), l.Stages())
	if _, found := got.Find(production.DefaultStageID()); found {
		t.Error("the default stage's id is stored")
	}
}

func listVersions(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	v1 := h.next(t, h.stages(t, s), true, "Corte", "Costura")
	h.save(t, s, v1, v1.Stages()[0].ID)
	v2 := h.next(t, h.stages(t, s), false, "Corte", "Costura", "Acabamento")
	h.save(t, s, v2, shared.StageID{})
	v3 := h.next(t, v2, false, "Corte", "Costura", "Acabamento", "Embalagem")
	v4 := h.next(t, v3, false, "Corte", "Costura", "Acabamento", "Embalagem", "Revisão")

	for name, l := range map[string]production.StageList{
		"the same version again": v2,
		"an older version":       v1,
		"a version skipped":      v4,
	} {
		err := h.try(s.Scope(), func(ctx context.Context) error { return h.Repo.SaveStages(ctx, s.Tenant, l, shared.StageID{}) })
		if !errors.Is(err, shared.ErrVersionConflict) {
			t.Errorf("saving %s = %v, want ErrVersionConflict", name, err)
		}
	}
	if got := h.stages(t, s); got.Version() != 2 {
		t.Errorf("version after refused saves = %d, want 2", got.Version())
	}
	h.save(t, s, v3, shared.StageID{})
	if got := h.stages(t, s); got.Version() != 3 || len(got.Stages()) != 4 {
		t.Errorf("after the next version: version %d with %d stages, want 3 with 4", got.Version(), len(got.Stages()))
	}
}

func listRollback(t *testing.T, h RepositoryHarness) {
	s := h.NewStore(t)
	l := h.next(t, h.stages(t, s), true, "Corte")
	boom := errors.New("undo")

	err := h.try(s.Scope(), func(ctx context.Context) error {
		if err := h.Repo.SaveStages(ctx, s.Tenant, l, l.Stages()[0].ID); err != nil {
			return err
		}
		return boom
	})

	if !errors.Is(err, boom) {
		t.Fatalf("transaction = %v, want the rollback error", err)
	}
	if got := h.stages(t, s); got.Version() != 0 {
		t.Errorf("version = %d after a rolled back save, want 0", got.Version())
	}
}
