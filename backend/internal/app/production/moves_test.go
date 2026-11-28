package production_test

import (
	"errors"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestStart_WritesJobAndMovesItem(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	if _, found := w.job(it); found {
		t.Fatal("a queued item has a job before its first write")
	}

	got, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)

	if got.State != production.JobInStage || got.Version != 1 || got.OrderItem != it.Item || got.Order != it.Order {
		t.Errorf("job = %+v, want in a stage at version 1", got)
	}
	if got.Stage == nil || got.Stage.ID != production.DefaultStageID() || got.Stage.Name != "Em produção" {
		t.Errorf("stage = %+v, want the default stage", got.Stage)
	}
	rec, found := w.job(it)
	if !found || rec.State != production.JobInStage || rec.Stage != production.DefaultStageID() || rec.Version != 1 {
		t.Errorf("stored job = %+v (found %t)", rec, found)
	}
	moves := w.orders.Moves()
	if len(moves) != 1 || moves[0].Item != it.Item || moves[0].Order != it.Order ||
		moves[0].To != order.ItemInProduction || moves[0].Stage != "Em produção" || moves[0].Check != nil {
		t.Errorf("order moves = %+v, want one move to in_production in the first stage", moves)
	}
	if st := w.status(it); st != order.ItemInProduction {
		t.Errorf("item status = %s, want in_production", st)
	}
}

func TestStart_Refusals(t *testing.T) {
	w := newWorld(t)
	running := w.item("Capa", 1, order.ItemInProduction)
	ready := w.item("Alça", 1, order.ItemReady)
	gone := w.queued("Zíper")
	w.orders.Cancel(gone.Item)

	for _, tc := range []struct {
		name string
		it   appproduction.BoardItem
		want error
	}{
		{"already in production", running, production.ErrInvalidMove},
		{"already ready", ready, production.ErrInvalidMove},
		{"not on the board", gone, appproduction.ErrNotOnBoard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := w.svc.Start(w.ctx(w.staff), in(tc.it, 0))
			if !errors.Is(err, tc.want) {
				t.Errorf("Start = %v, want %v", err, tc.want)
			}
		})
	}
	if _, found := w.job(running); found {
		t.Error("a refused move wrote a job")
	}
}

func TestMoves_ThroughStagesToReady(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura", "Acabamento")
	it := w.queued("Banco de couro")
	ctx := w.ctx(w.staff)

	v, err := w.svc.Start(ctx, in(it, 0))
	ok(t, err)
	if v.Stage.Name != "Corte" {
		t.Fatalf("started in %q, want Corte", v.Stage.Name)
	}
	v, err = w.svc.Next(ctx, in(it, v.Version))
	ok(t, err)
	if v.Stage.Name != "Costura" || v.Version != 2 {
		t.Errorf("after Next: %+v", v)
	}
	if _, err := w.svc.Finish(ctx, appproduction.FinishInput{JobInput: in(it, v.Version), Check: order.CheckOK}); !errors.Is(err, production.ErrNotLastStage) {
		t.Errorf("Finish before the last stage = %v, want ErrNotLastStage", err)
	}
	v, err = w.svc.Next(ctx, in(it, v.Version))
	ok(t, err)
	if _, err := w.svc.Next(ctx, in(it, v.Version)); !errors.Is(err, production.ErrLastStage) {
		t.Errorf("Next at the last stage = %v, want ErrLastStage", err)
	}
	v, err = w.svc.Previous(ctx, in(it, v.Version))
	ok(t, err)
	if v.Stage.Name != "Costura" {
		t.Errorf("Previous went to %q, want Costura", v.Stage.Name)
	}
	v, err = w.svc.Next(ctx, in(it, v.Version))
	ok(t, err)

	v, err = w.svc.Finish(ctx, appproduction.FinishInput{JobInput: in(it, v.Version), Check: order.CheckOK})
	ok(t, err)
	if v.State != production.JobDone || v.Stage != nil {
		t.Errorf("after Tudo certo: %+v, want done with no stage", v)
	}
	if st := w.status(it); st != order.ItemReady {
		t.Errorf("item status = %s, want ready", st)
	}
	moves := w.orders.Moves()
	last := moves[len(moves)-1]
	if last.To != order.ItemReady || last.Check == nil || *last.Check != order.CheckOK || last.Stage != "" {
		t.Errorf("last move = %+v, want ready with check ok", last)
	}
	// Every stage move names its stage for the order's history.
	var stages []string
	for _, m := range moves[:len(moves)-1] {
		stages = append(stages, m.Stage)
	}
	want := []string{"Corte", "Costura", "Acabamento", "Costura", "Acabamento"}
	if len(stages) != len(want) {
		t.Fatalf("history stages = %v, want %v", stages, want)
	}
	for i := range want {
		if stages[i] != want[i] {
			t.Errorf("history stages = %v, want %v", stages, want)
			break
		}
	}
	if _, err := w.svc.Next(ctx, in(it, v.Version)); !errors.Is(err, production.ErrInvalidMove) {
		t.Errorf("Next on a ready item = %v, want ErrInvalidMove", err)
	}
}

func TestPrevious_FromFirstBackToQueue(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	ctx := w.ctx(w.staff)
	v, err := w.svc.Start(ctx, in(it, 0))
	ok(t, err)

	v, err = w.svc.Previous(ctx, in(it, v.Version))
	ok(t, err)

	if v.State != production.JobQueued || v.Stage != nil || v.Version != 2 {
		t.Errorf("job = %+v, want queued at version 2", v)
	}
	if st := w.status(it); st != order.ItemPlanned {
		t.Errorf("item status = %s, want planned (Na fila)", st)
	}
	moves := w.orders.Moves()
	if last := moves[len(moves)-1]; last.To != order.ItemPlanned || last.Stage != "" || last.Check != nil {
		t.Errorf("last move = %+v, want back to planned with no stage", last)
	}
	// It can start again, the same job.
	v, err = w.svc.Start(ctx, in(it, v.Version))
	ok(t, err)
	if v.State != production.JobInStage || v.Version != 3 {
		t.Errorf("restarted job = %+v", v)
	}
}

func TestPrevious_RefusesAQueuedItem(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	if _, err := w.svc.Previous(w.ctx(w.staff), in(it, 0)); !errors.Is(err, production.ErrInvalidMove) {
		t.Errorf("Previous on a queued item = %v, want ErrInvalidMove", err)
	}
}

func TestMoves_ItemInProductionWithNoJobIsInTheFirstStage(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.item("Banco de couro", 1, order.ItemInProduction)

	v, err := w.svc.Next(w.ctx(w.staff), in(it, 0))
	ok(t, err)

	if v.Stage == nil || v.Stage.Name != "Costura" || v.State != production.JobInStage {
		t.Errorf("job = %+v, want in Costura", v)
	}
	if moves := w.orders.Moves(); len(moves) != 1 || moves[0].Stage != "Costura" {
		t.Errorf("order moves = %+v, want one move to Costura and none for the implicit start", moves)
	}
}

func TestFinish_DefectNeedsNote(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.queued("Banco de couro")
	ctx := w.ctx(w.staff)
	v, err := w.svc.Start(ctx, in(it, 0))
	ok(t, err)
	v, err = w.svc.Next(ctx, in(it, v.Version))
	ok(t, err)
	movesBefore := len(w.orders.Moves())

	_, err = w.svc.Finish(ctx, appproduction.FinishInput{JobInput: in(it, v.Version), Check: order.CheckDefective})

	var ve *shared.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "note" {
		t.Fatalf("Finish with a defect and no note = %v, want a field error on note", err)
	}
	if rec, _ := w.job(it); rec.Version != v.Version || rec.State != production.JobInStage {
		t.Errorf("a refused defect changed the job: %+v", rec)
	}
	if len(w.orders.Moves()) != movesBefore {
		t.Error("a refused defect left a move on the order")
	}

	v, err = w.svc.Finish(ctx, appproduction.FinishInput{JobInput: in(it, v.Version), Check: order.CheckDefective, Note: "Costura soltou"})
	ok(t, err)

	if v.State != production.JobInStage || v.Stage.Name != "Corte" || v.Version != 3 {
		t.Errorf("after Com defeito: %+v, want back in the first stage", v)
	}
	if st := w.status(it); st != order.ItemInProduction {
		t.Errorf("item status = %s, want in_production again", st)
	}
	moves := w.orders.Moves()
	last := moves[len(moves)-1]
	if last.To != order.ItemReady || last.Check == nil || *last.Check != order.CheckDefective ||
		last.Note != "Costura soltou" || last.Stage != "Corte" {
		t.Errorf("defect move = %+v, want ready with check defective, the note and the first stage", last)
	}
}

func TestFinish_RefusesAnUnknownCheck(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	v, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)

	_, err = w.svc.Finish(w.ctx(w.staff), appproduction.FinishInput{JobInput: in(it, v.Version), Check: "maybe"})

	var ve *shared.ValidationError
	if !errors.As(err, &ve) || ve.Fields[0].Field != "check" {
		t.Errorf("Finish with check maybe = %v, want a field error on check", err)
	}
}

func TestJob_VersionConflict(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura", "Acabamento")
	it := w.queued("Banco de couro")
	ana, bia := w.ctx(w.staff), w.ctx(w.staff2)

	// Both read the item with no job.
	v, err := w.svc.Start(ana, in(it, 0))
	ok(t, err)
	if _, err := w.svc.Start(bia, in(it, 0)); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("second Start at version 0 = %v, want ErrVersionConflict", err)
	}

	// Both read the job at version 1; Bia moves it first.
	if _, err := w.svc.Next(bia, in(it, v.Version)); err != nil {
		t.Fatal(err)
	}
	for name, call := range map[string]func() error{
		"Next":     func() error { _, err := w.svc.Next(ana, in(it, v.Version)); return err },
		"Previous": func() error { _, err := w.svc.Previous(ana, in(it, v.Version)); return err },
		"Take":     func() error { _, err := w.svc.Take(ana, in(it, v.Version)); return err },
		"Assign": func() error {
			id := w.staff.UserID()
			_, err := w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(it, v.Version), Assignee: &id})
			return err
		},
	} {
		if err := call(); !errors.Is(err, shared.ErrVersionConflict) || !errors.Is(err, shared.ErrConflict) {
			t.Errorf("%s at a stale version = %v, want ErrVersionConflict", name, err)
		}
	}
	// A version for a job that does not exist is as stale.
	other := w.queued("Capa")
	if _, err := w.svc.Start(ana, in(other, 3)); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("Start at version 3 with no job = %v, want ErrVersionConflict", err)
	}
	if rec, _ := w.job(it); rec.Version != 2 {
		t.Errorf("job version = %d, want 2: only Bia's move was saved", rec.Version)
	}
}

func TestMove_OrderRefusalLeavesNoJob(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	boom := errors.New("order context down")
	w.orders.Fail(boom)

	_, err := w.svc.Start(w.ctx(w.staff), in(it, 0))

	if !errors.Is(err, boom) {
		t.Fatalf("Start = %v, want the order context's error", err)
	}
	w.orders.Fail(nil)
	if _, found := w.job(it); found {
		t.Error("a job was written although the order move failed")
	}
}

func TestMove_RunsInTheCallersScope(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	_, err := w.svc.Start(w.ctx(w.staff), in(it, 0))
	ok(t, err)

	scopes := w.tx.Scopes()
	if len(scopes) != 1 || scopes[0].TenantID != w.tenant || scopes[0].UserID != w.staff.UserID() {
		t.Errorf("scopes = %+v, want one transaction in the caller's store and user", scopes)
	}
}
