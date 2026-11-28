package production_test

import (
	"errors"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func names(v appproduction.StageListView) []string {
	out := make([]string, len(v.Stages))
	for i, s := range v.Stages {
		out[i] = s.Name
	}
	return out
}

func TestStages_DefaultThenSaved(t *testing.T) {
	w := newWorld(t)

	v, err := w.svc.Stages(w.ctx(w.viewer))
	ok(t, err)
	if v.Version != 0 || len(v.Stages) != 1 || v.Stages[0].ID != production.DefaultStageID() || v.Stages[0].Name != "Em produção" {
		t.Errorf("default list = %+v", v)
	}

	saved := w.stages("Corte", "Costura")
	if saved.Version != 1 || len(saved.Stages) != 2 || saved.Stages[0].Name != "Corte" {
		t.Errorf("saved list = %+v", saved)
	}
	if saved.Stages[0].ID == production.DefaultStageID() {
		t.Error("the first save kept the default stage's id")
	}
	again, err := w.svc.Stages(w.ctx(w.staff))
	ok(t, err)
	if again.Version != 1 || again.Stages[1].ID != saved.Stages[1].ID {
		t.Errorf("read back = %+v, want %+v", again, saved)
	}
}

func TestSetStages_RewritesTheDefaultStageOnTheFirstSave(t *testing.T) {
	for _, tc := range []struct {
		name      string
		in        func(def shared.StageID) []appproduction.StageInput
		wantStage string
	}{
		{"kept first", func(def shared.StageID) []appproduction.StageInput {
			return []appproduction.StageInput{{ID: def, Name: "Corte"}, {Name: "Costura"}}
		}, "Corte"},
		{"kept after a new one", func(def shared.StageID) []appproduction.StageInput {
			return []appproduction.StageInput{{Name: "Corte"}, {ID: def, Name: "Costura"}}
		}, "Costura"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			running := w.queued("Banco de couro")
			waiting := w.queued("Capa")
			v, err := w.svc.Start(w.ctx(w.staff), in(running, 0))
			ok(t, err)
			if v.Stage.ID != production.DefaultStageID() {
				t.Fatalf("job started in %v, want the default stage", v.Stage.ID)
			}

			list, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: 0, Stages: tc.in(production.DefaultStageID())})
			ok(t, err)

			rec, _ := w.job(running)
			var want shared.StageID
			for _, s := range list.Stages {
				if s.Name == tc.wantStage {
					want = s.ID
				}
			}
			if rec.Stage != want || rec.Stage == production.DefaultStageID() {
				t.Errorf("job stage = %v, want the new id of %s (%v)", rec.Stage, tc.wantStage, want)
			}
			b, err := w.svc.Board(w.ctx(w.staff), false)
			ok(t, err)
			for _, c := range b.Columns {
				if (c.Stage.Name == tc.wantStage) != (len(c.Cards) == 1) {
					t.Errorf("column %s holds %d cards", c.Stage.Name, len(c.Cards))
				}
			}
			if len(b.Queue) != 1 || b.Queue[0].OrderItem != waiting.Item {
				t.Errorf("queue = %+v, want the waiting item untouched", b.Queue)
			}
		})
	}
}

func TestSetStages_InUseRefused(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.queued("Banco de couro")
	v, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)
	cur, err := w.svc.Stages(w.ctx(w.owner))
	ok(t, err)
	onlySewing := []appproduction.StageInput{{ID: cur.Stages[1].ID, Name: "Costura"}}

	_, err = w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: onlySewing})

	var ve *shared.ValidationError
	if !errors.Is(err, production.ErrStageInUse) || !errors.As(err, &ve) {
		t.Fatalf("SetStages removing Corte, which holds a job = %v, want ErrStageInUse as a field error", err)
	}
	if after, _ := w.svc.Stages(w.ctx(w.owner)); after.Version != cur.Version {
		t.Errorf("a refused save changed the list to version %d", after.Version)
	}

	// Renaming a stage that holds a job is allowed.
	renamed := []appproduction.StageInput{{ID: cur.Stages[0].ID, Name: "Corte a laser"}, {ID: cur.Stages[1].ID, Name: "Costura"}}
	next, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: renamed})
	ok(t, err)

	// Once the job moves on, the stage can go.
	_, err = w.svc.Next(w.ctx(w.staff), in(it, v.Version))
	ok(t, err)
	onlySewing[0].ID = next.Stages[1].ID
	if _, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: next.Version, Stages: onlySewing}); err != nil {
		t.Errorf("SetStages after the job moved on: %v", err)
	}
}

func TestSetStages_AJobOfACancelledOrderHoldsNothing(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.queued("Banco de couro")
	_, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)
	w.orders.Cancel(it.Item)
	cur, _ := w.svc.Stages(w.ctx(w.owner))
	only := []appproduction.StageInput{{ID: cur.Stages[1].ID, Name: "Costura"}}

	if _, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: only}); err != nil {
		t.Errorf("SetStages with only a cancelled order's job in Corte: %v", err)
	}
}

func TestSetStages_ATruncatedBoardCountsEveryJob(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.queued("Banco de couro")
	_, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)
	w.orders.Cancel(it.Item)
	w.orders.SetTruncated(true)
	cur, _ := w.svc.Stages(w.ctx(w.owner))
	only := []appproduction.StageInput{{ID: cur.Stages[1].ID, Name: "Costura"}}

	_, err = w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: only})

	if !errors.Is(err, production.ErrStageInUse) {
		t.Errorf("SetStages on a truncated board = %v, want ErrStageInUse", err)
	}
}

func TestSetStages_Refusals(t *testing.T) {
	w := newWorld(t)
	cur, err := w.svc.Stages(w.ctx(w.owner))
	ok(t, err)

	t.Run("stale version", func(t *testing.T) {
		_, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: 4, Stages: []appproduction.StageInput{{Name: "Corte"}}})
		if !errors.Is(err, shared.ErrVersionConflict) {
			t.Errorf("SetStages at version 4 = %v, want ErrVersionConflict", err)
		}
	})
	t.Run("field errors", func(t *testing.T) {
		_, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: []appproduction.StageInput{{Name: ""}, {Name: "Corte"}, {Name: "corte"}}})
		var ve *shared.ValidationError
		if !errors.As(err, &ve) || len(ve.Fields) != 2 {
			t.Errorf("SetStages with an empty and a repeated name = %v, want two field errors", err)
		}
	})
	t.Run("a stage id the owner never read", func(t *testing.T) {
		stray := shared.StageID(w.ids.NewID())
		_, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: []appproduction.StageInput{{ID: stray, Name: "Corte"}}})
		if !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("SetStages with a stray id = %v, want invalid", err)
		}
	})
	if after, _ := w.svc.Stages(w.ctx(w.owner)); after.Version != 0 {
		t.Errorf("refused saves changed the list to version %d", after.Version)
	}
}

func TestSetStages_RemovingTheUnusedDefault(t *testing.T) {
	w := newWorld(t)
	v, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: 0, Stages: []appproduction.StageInput{{Name: "Corte"}, {Name: "Costura"}}})
	ok(t, err)
	if got := names(v); len(got) != 2 || got[0] != "Corte" {
		t.Errorf("list = %v", got)
	}
	it := w.item("Capa", 1, order.ItemInProduction)
	b, err := w.svc.Board(w.ctx(w.staff), false)
	ok(t, err)
	if len(b.Columns[0].Cards) != 1 || b.Columns[0].Cards[0].OrderItem != it.Item {
		t.Errorf("an item with no job should sit in the first column: %+v", b.Columns)
	}
}
