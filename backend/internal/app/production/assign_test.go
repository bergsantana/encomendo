package production_test

import (
	"errors"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestTake_AlreadyAssigned(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")

	v, err := w.svc.Take(w.ctx(w.staff), in(it, 0))
	ok(t, err)

	if v.Assignee != w.staff.UserID() || v.AssigneeName != "Ana Souza" || v.State != production.JobQueued || v.Version != 1 {
		t.Errorf("job = %+v, want queued and Ana's, at version 1", v)
	}
	if len(w.orders.Moves()) != 0 || w.status(it) != order.ItemPlanned {
		t.Error("taking a job moved the order item")
	}
	for name, who := range map[string]shared.Principal{"the same person": w.staff, "someone else": w.staff2} {
		if _, err := w.svc.Take(w.ctx(who), in(it, v.Version)); !errors.Is(err, production.ErrAlreadyAssigned) {
			t.Errorf("Take by %s = %v, want ErrAlreadyAssigned", name, err)
		}
	}
	if _, err := w.svc.Drop(w.ctx(w.staff2), in(it, v.Version)); !errors.Is(err, production.ErrNotAssignee) {
		t.Errorf("Drop by someone else = %v, want ErrNotAssignee", err)
	}

	v, err = w.svc.Drop(w.ctx(w.staff), in(it, v.Version))
	ok(t, err)
	if !v.Assignee.IsZero() || v.AssigneeName != "" || v.Version != 2 {
		t.Errorf("after Drop: %+v, want nobody in charge", v)
	}
	if _, err := w.svc.Drop(w.ctx(w.staff), in(it, v.Version)); !errors.Is(err, production.ErrNotAssigned) {
		t.Errorf("Drop with nobody in charge = %v, want ErrNotAssigned", err)
	}
	if _, err := w.svc.Take(w.ctx(w.staff2), in(it, v.Version)); err != nil {
		t.Errorf("Take after Drop: %v", err)
	}
}

func TestTake_OnAnItemInProductionKeepsItInItsStage(t *testing.T) {
	w := newWorld(t)
	w.stages("Corte", "Costura")
	it := w.item("Capa", 1, order.ItemInProduction)

	v, err := w.svc.Take(w.ctx(w.staff), in(it, 0))
	ok(t, err)

	if v.State != production.JobInStage || v.Stage.Name != "Corte" || len(w.orders.Moves()) != 0 {
		t.Errorf("job = %+v with %d order moves, want in Corte and no move", v, len(w.orders.Moves()))
	}
}

func TestTake_RefusesAFinishedItem(t *testing.T) {
	w := newWorld(t)
	it := w.item("Capa", 1, order.ItemReady)
	if _, err := w.svc.Take(w.ctx(w.staff), in(it, 0)); !errors.Is(err, production.ErrInvalidMove) {
		t.Errorf("Take on a ready item = %v, want ErrInvalidMove", err)
	}
	if _, err := w.svc.Take(w.ctx(w.staff), in(w.queued("Zíper"), 0)); err != nil {
		t.Errorf("Take on a queued item: %v", err)
	}
}

func TestAssign(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	staff, viewer := w.staff.UserID(), w.viewer.UserID()
	stranger := shared.UserID(w.ids.NewID())
	var zero shared.UserID

	assign := func(who shared.Principal, to *shared.UserID, v int) (appproduction.JobView, error) {
		return w.svc.Assign(w.ctx(who), appproduction.AssignInput{JobInput: in(it, v), Assignee: to})
	}

	for name, tc := range map[string]struct {
		to   shared.UserID
		want error
	}{
		"a viewer cannot be in charge":     {viewer, production.ErrAssigneeCannotProduce},
		"someone who is not a member":      {stranger, production.ErrAssigneeCannotProduce},
		"nobody is not a person to assign": {zero, shared.ErrInvalid},
	} {
		if _, err := assign(w.owner, &tc.to, 0); !errors.Is(err, tc.want) {
			t.Errorf("%s: Assign = %v, want %v", name, err, tc.want)
		}
	}
	if _, found := w.job(it); found {
		t.Fatal("a refused assignment wrote a job")
	}

	v, err := assign(w.admin, &staff, 0)
	ok(t, err)
	if v.Assignee != staff || v.AssigneeName != "Ana Souza" || v.State != production.JobQueued || v.Version != 1 {
		t.Errorf("job = %+v, want queued with Ana in charge", v)
	}
	if len(w.orders.Moves()) != 0 {
		t.Error("assigning moved the order item")
	}

	other := w.staff2.UserID()
	v, err = assign(w.owner, &other, v.Version)
	ok(t, err)
	if v.AssigneeName != "Bia Lima" {
		t.Errorf("reassigned to %q, want Bia Lima", v.AssigneeName)
	}

	v, err = assign(w.owner, nil, v.Version)
	ok(t, err)
	if !v.Assignee.IsZero() {
		t.Errorf("unassigned job still has %v in charge", v.Assignee)
	}
	if _, err := assign(w.owner, nil, v.Version); !errors.Is(err, production.ErrNotAssigned) {
		t.Errorf("unassign with nobody in charge = %v, want ErrNotAssigned", err)
	}
}

func TestAssign_RefusesAFinishedItemButUnassignsIt(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	who := w.staff.UserID()
	v, err := w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(it, 0), Assignee: &who})
	ok(t, err)
	v, err = w.svc.Start(w.ctx(w.staff), in(it, v.Version))
	ok(t, err)
	v, err = w.svc.Finish(w.ctx(w.staff), appproduction.FinishInput{JobInput: in(it, v.Version), Check: order.CheckOK})
	ok(t, err)

	other := w.staff2.UserID()
	if _, err := w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(it, v.Version), Assignee: &other}); !errors.Is(err, production.ErrInvalidMove) {
		t.Errorf("Assign on a ready item = %v, want ErrInvalidMove", err)
	}
	v, err = w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(it, v.Version)})
	ok(t, err)
	if !v.Assignee.IsZero() || v.State != production.JobDone {
		t.Errorf("job = %+v, want done with nobody in charge", v)
	}
}

func TestAssign_AFormerMemberKeepsTheJobWithoutAName(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	who := w.staff2.UserID()
	v, err := w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(it, 0), Assignee: &who})
	ok(t, err)
	w.members.Remove(w.tenant, who)

	b, err := w.svc.Board(w.ctx(w.owner), false)
	ok(t, err)

	if len(b.Queue) != 1 || b.Queue[0].Assignee != who || b.Queue[0].AssigneeName != "" || b.Queue[0].Version != v.Version {
		t.Errorf("card = %+v, want the job kept, with no name", b.Queue)
	}
}
