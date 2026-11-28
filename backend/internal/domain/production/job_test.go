package production

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewJob(t *testing.T) {
	t.Parallel()

	j := newJob(t)
	if j.State() != JobQueued || !j.Stage().IsZero() || !j.Assignee().IsZero() || j.Version() != 0 {
		t.Errorf("new job = %+v", j.Record())
	}
	if j.Tenant() != tenantID() || j.ID().IsZero() || j.Order().IsZero() || j.OrderItem().IsZero() {
		t.Errorf("new job ids = %+v", j.Record())
	}

	for _, spec := range []JobSpec{
		{},
		{Tenant: tenantID(), ID: shared.ProductionJobID(id(2)), Order: shared.OrderID(id(3))},
		{Tenant: tenantID(), ID: shared.ProductionJobID(id(2)), OrderItem: shared.OrderItemID(id(4))},
	} {
		if _, err := NewJob(spec); err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("NewJob(%+v) err = %v, want a plain error", spec, err)
		}
	}
}

func TestJob_Moves(t *testing.T) {
	t.Parallel()

	l := listOf(t, "Corte", "Pintura", "Embalagem")
	a, b, c := stageID(1), stageID(2), stageID(3)

	t.Run("the whole way and back", func(t *testing.T) {
		t.Parallel()
		j := newJob(t)
		steps := []struct {
			name  string
			do    func() (shared.StageID, error)
			state JobState
			stage shared.StageID
		}{
			{"start", func() (shared.StageID, error) { s, err := j.Start(l); return s.ID, err }, JobInStage, a},
			{"next", func() (shared.StageID, error) { s, err := j.Next(l); return s.ID, err }, JobInStage, b},
			{"next", func() (shared.StageID, error) { s, err := j.Next(l); return s.ID, err }, JobInStage, c},
			{"previous", func() (shared.StageID, error) { s, _, err := j.Previous(l); return s.ID, err }, JobInStage, b},
			{"previous", func() (shared.StageID, error) { s, _, err := j.Previous(l); return s.ID, err }, JobInStage, a},
			{"previous to the queue", func() (shared.StageID, error) { s, _, err := j.Previous(l); return s.ID, err }, JobQueued, shared.StageID{}},
		}
		for _, s := range steps {
			got, err := s.do()
			if err != nil {
				t.Fatalf("%s: %v", s.name, err)
			}
			if got != s.stage || j.Stage() != s.stage || j.State() != s.state {
				t.Fatalf("%s: stage %v, job %v/%v, want %v/%v", s.name, got, j.State(), j.Stage(), s.state, s.stage)
			}
		}
	})

	t.Run("no move past the last stage", func(t *testing.T) {
		t.Parallel()
		j := jobAt(t, l, c)
		if _, err := j.Next(l); !errors.Is(err, ErrLastStage) {
			t.Fatalf("Next at the last stage: err = %v, want ErrLastStage", err)
		}
		if j.Stage() != c {
			t.Errorf("stage moved to %v", j.Stage())
		}
	})

	t.Run("previous from the first stage goes back to the queue", func(t *testing.T) {
		t.Parallel()
		j := jobAt(t, l, a)
		s, back, err := j.Previous(l)
		if err != nil || back || s != (Stage{}) || j.State() != JobQueued || !j.Stage().IsZero() {
			t.Fatalf("Previous = %v, %v, %v; job %v", s, back, err, j.Record())
		}
		if _, err := j.Start(l); err != nil {
			t.Errorf("Start again: %v", err)
		}
	})

	t.Run("a queued job has nothing to move", func(t *testing.T) {
		t.Parallel()
		j := newJob(t)
		if _, err := j.Next(l); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Next queued: err = %v", err)
		}
		if _, _, err := j.Previous(l); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Previous queued: err = %v", err)
		}
		if _, err := j.Finish(l, true); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Finish queued: err = %v", err)
		}
	})

	t.Run("a started or done job cannot start", func(t *testing.T) {
		t.Parallel()
		single := listOf(t, "Corte")
		started := jobAt(t, single, stageID(1))
		if _, err := started.Start(single); !errors.Is(err, ErrInvalidMove) || !errors.Is(err, shared.ErrConflict) {
			t.Errorf("Start in a stage: err = %v", err)
		}
		if _, err := started.Finish(single, true); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		if _, err := started.Start(single); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Start a done job: err = %v", err)
		}
		if _, err := started.Next(single); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Next a done job: err = %v", err)
		}
	})

	t.Run("a lost stage counts as the first", func(t *testing.T) {
		t.Parallel()
		j := jobAt(t, l, stageID(9))
		s, err := j.Next(l)
		if err != nil || s.ID != b {
			t.Fatalf("Next from a lost stage = %v, %v", s, err)
		}
		lostAgain := jobAt(t, l, stageID(9))
		if _, back, err := lostAgain.Previous(l); err != nil || back || lostAgain.State() != JobQueued {
			t.Errorf("Previous from a lost stage: %v, %v, %v", back, err, lostAgain.State())
		}
	})
}

func TestJob_FinishDefectBackToFirst(t *testing.T) {
	t.Parallel()

	l := listOf(t, "Corte", "Pintura", "Embalagem")
	a, c := stageID(1), stageID(3)

	t.Run("before the last stage there is nothing to check", func(t *testing.T) {
		t.Parallel()
		j := jobAt(t, l, a)
		if _, err := j.Finish(l, true); !errors.Is(err, ErrNotLastStage) {
			t.Fatalf("err = %v, want ErrNotLastStage", err)
		}
		if j.State() != JobInStage || j.Stage() != a {
			t.Errorf("job moved: %v", j.Record())
		}
	})

	t.Run("Tudo certo makes the job done", func(t *testing.T) {
		t.Parallel()
		j := jobAt(t, l, c)
		s, err := j.Finish(l, true)
		if err != nil || s.ID != c || j.State() != JobDone || !j.Stage().IsZero() {
			t.Fatalf("Finish ok = %v, %v; job %+v", s, err, j.Record())
		}
	})

	t.Run("Com defeito goes back to the first stage", func(t *testing.T) {
		t.Parallel()
		j := jobAt(t, l, c)
		s, err := j.Finish(l, false)
		if err != nil || s.ID != a || j.State() != JobInStage || j.Stage() != a {
			t.Fatalf("Finish defect = %v, %v; job %+v", s, err, j.Record())
		}
	})

	t.Run("a single stage is the first and the last", func(t *testing.T) {
		t.Parallel()
		single := DefaultStages()
		j := newJob(t)
		if _, err := j.Start(single); err != nil {
			t.Fatalf("Start: %v", err)
		}
		if _, err := j.Next(single); !errors.Is(err, ErrLastStage) {
			t.Errorf("Next: err = %v, want ErrLastStage", err)
		}
		if _, err := j.Finish(single, false); err != nil || j.Stage() != DefaultStageID() {
			t.Errorf("Finish defect = %v, stage %v", err, j.Stage())
		}
	})
}

func TestJob_RecordRestore(t *testing.T) {
	t.Parallel()

	l := listOf(t, "Corte")
	j := jobAt(t, l, stageID(1))
	rec := j.Record()
	rec.Version = 4
	rec.Assignee = userID(7)

	got, err := Restore(rec)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if got.Record() != rec {
		t.Errorf("Record = %+v, want %+v", got.Record(), rec)
	}

	bad := map[string]func(*JobRecord){
		"no tenant":           func(r *JobRecord) { r.Tenant = shared.TenantID{} },
		"no id":               func(r *JobRecord) { r.ID = shared.ProductionJobID{} },
		"no order":            func(r *JobRecord) { r.Order = shared.OrderID{} },
		"no item":             func(r *JobRecord) { r.OrderItem = shared.OrderItemID{} },
		"unknown state":       func(r *JobRecord) { r.State = "paused" },
		"in a stage, no id":   func(r *JobRecord) { r.Stage = shared.StageID{} },
		"queued with a stage": func(r *JobRecord) { r.State = JobQueued },
		"done with a stage":   func(r *JobRecord) { r.State = JobDone },
		"version 0":           func(r *JobRecord) { r.Version = 0 },
	}
	for name, mutate := range bad {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := rec
			mutate(&r)
			if _, err := Restore(r); !errors.Is(err, ErrInvalidRecord) || errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalidRecord only", err)
			}
		})
	}

	for _, s := range []JobState{JobQueued, JobInStage, JobDone} {
		if !s.Valid() {
			t.Errorf("%q is not valid", s)
		}
	}
}

// jobAt returns a job in the stage with that id, started and moved by the
// public methods where it can be, and restored where the stage is lost.
func jobAt(t testing.TB, l StageList, stage shared.StageID) *Job {
	t.Helper()
	j := newJob(t)
	if _, ok := l.Find(stage); !ok {
		rec := j.Record()
		rec.State, rec.Stage, rec.Version = JobInStage, stage, 1
		restored, err := Restore(rec)
		if err != nil {
			t.Fatalf("Restore: %v", err)
		}
		return restored
	}
	if _, err := j.Start(l); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for j.Stage() != stage {
		if _, err := j.Next(l); err != nil {
			t.Fatalf("Next: %v", err)
		}
	}
	return j
}
