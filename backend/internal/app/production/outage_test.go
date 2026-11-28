package production_test

import (
	"errors"
	"strings"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestProduction_DisabledRefuses: with Produção off every use case but the
// three reads Configurações, Hoje and the order screen make answers
// ErrProductionDisabled, and nothing is written.
func TestProduction_DisabledRefuses(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	w.store.SetEnabled(false)
	answers := map[string]bool{"Stages": true, "Today": true, "OrderJobs": true}

	for _, uc := range useCases() {
		t.Run(uc.name, func(t *testing.T) {
			err := uc.call(w, w.ctx(w.owner), it)
			switch {
			case answers[uc.name] && err != nil:
				t.Errorf("%s with Produção off = %v, want an answer", uc.name, err)
			case !answers[uc.name] && !errors.Is(err, appproduction.ErrProductionDisabled):
				t.Errorf("%s with Produção off = %v, want ErrProductionDisabled", uc.name, err)
			}
		})
	}
	if !errors.Is(appproduction.ErrProductionDisabled, shared.ErrConflict) {
		t.Error("ErrProductionDisabled does not match shared.ErrConflict")
	}
	if _, found := w.job(it); found || len(w.orders.Moves()) != 0 {
		t.Error("a refused call wrote something")
	}
	jobs, err := w.svc.OrderJobs(w.ctx(w.viewer), it.Order)
	if err != nil || jobs == nil || len(jobs) != 0 {
		t.Errorf("OrderJobs with Produção off = %#v, %v, want an empty list", jobs, err)
	}
	if v, err := w.svc.Stages(w.ctx(w.viewer)); err != nil || len(v.Stages) != 1 {
		t.Errorf("Stages with Produção off = %+v, %v, want the default list", v, err)
	}
}

// TestProduction_PortFailuresReachTheCaller: a failing port is returned, not
// swallowed, by every use case that reads it.
func TestProduction_PortFailuresReachTheCaller(t *testing.T) {
	boom := errors.New("port down")
	for _, tc := range []struct {
		name   string
		fail   func(w *world)
		unused map[string]bool // use cases that never call the port
	}{
		{"repository", func(w *world) { w.repo.Fail(boom) }, map[string]bool{"Weeks": true, "Today": true}},
		{"orders", func(w *world) { w.orders.Fail(boom) }, map[string]bool{"Stages": true, "OrderJobs": true, "SetStages": true}},
	} {
		for _, uc := range useCases() {
			if tc.unused[uc.name] {
				continue
			}
			t.Run(tc.name+"/"+uc.name, func(t *testing.T) {
				w := newWorld(t)
				it := w.queued("Banco de couro")
				tc.fail(w)
				if err := uc.call(w, w.ctx(w.owner), it); !errors.Is(err, boom) {
					t.Errorf("%s with the %s down = %v, want its error", uc.name, tc.name, err)
				}
			})
		}
	}
}

func TestProduction_MembersFailureReachesTheCaller(t *testing.T) {
	boom := errors.New("team down")
	w := newWorld(t)
	assigned := w.queued("Banco de couro")
	other := w.queued("Capa")
	who := w.staff.UserID()
	_, err := w.svc.Take(w.ctx(w.staff), in(assigned, 0))
	ok(t, err)
	w.members.Fail(boom)

	if _, err := w.svc.Assign(w.ctx(w.owner), appproduction.AssignInput{JobInput: in(other, 0), Assignee: &who}); !errors.Is(err, boom) {
		t.Errorf("Assign with the team down = %v, want its error", err)
	}
	if _, found := w.job(other); found {
		t.Error("a failed assignment wrote a job")
	}
	if _, err := w.svc.Board(w.ctx(w.owner), false); !errors.Is(err, boom) {
		t.Errorf("Board with the team down = %v, want its error", err)
	}
	if _, err := w.svc.OrderJobs(w.ctx(w.owner), assigned.Order); !errors.Is(err, boom) {
		t.Errorf("OrderJobs with the team down = %v, want its error", err)
	}
}

func TestProduction_StoreFailureReachesTheCaller(t *testing.T) {
	w := newWorld(t)
	boom := errors.New("settings down")
	w.store.Fail(boom)
	for _, uc := range useCases() {
		if uc.name == "Stages" {
			continue // does not read the setting
		}
		t.Run(uc.name, func(t *testing.T) {
			if err := uc.call(w, w.ctx(w.owner), w.queued("Capa")); !errors.Is(err, boom) {
				t.Errorf("%s with the settings down = %v, want its error", uc.name, err)
			}
		})
	}
}

func TestNewService_NamesTheMissingDependency(t *testing.T) {
	w := newWorld(t)
	for name, mutate := range map[string]func(*appproduction.Deps){
		"Repo": func(d *appproduction.Deps) { d.Repo = nil }, "Orders": func(d *appproduction.Deps) { d.Orders = nil },
		"Members": func(d *appproduction.Deps) { d.Members = nil }, "Store": func(d *appproduction.Deps) { d.Store = nil },
		"Tx": func(d *appproduction.Deps) { d.Tx = nil }, "IDs": func(d *appproduction.Deps) { d.IDs = nil },
	} {
		d := w.deps()
		mutate(&d)
		svc, err := appproduction.NewService(d)
		if svc != nil || err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("NewService without %s = %v, %v, want an error naming it", name, svc, err)
		}
	}
}
