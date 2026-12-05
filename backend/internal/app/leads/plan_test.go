package leads_test

import (
	"errors"
	"testing"

	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Every staff use case of Interessados asks the plan right after
// authorizing, and a plan without it (Básico, an unpaid store) is refused
// with billing.ErrFeatureNotInPlan, 403 plan_feature_unavailable (ADR 0049
// section 9). Converting a lead from "Criar pedido" is one of them.
func TestStaffUseCases_RefusedWithoutInteressadosInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "Ana", Phone: "92991234567"})
	if err != nil {
		t.Fatal(err)
	}
	w.plan.Remove(storeA, billing.FeatureLeads)
	for name, call := range map[string]func() error{
		"List": func() error { _, err := w.svc.List(w.owner(), appleads.ListQuery{}, mustPage(t)); return err },
		"Get":  func() error { _, err := w.svc.Get(w.owner(), v.ID); return err },
		"Create": func() error {
			_, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "Bia", Phone: "92991234500"})
			return err
		},
		"Correct": func() error {
			_, err := w.svc.Correct(w.owner(), appleads.CorrectInput{ID: v.ID, Name: "Ana Souza", Version: v.Version})
			return err
		},
		"Move": func() error {
			_, err := w.svc.Move(w.owner(), appleads.MoveInput{ID: v.ID, Status: leads.StatusTalking, Version: v.Version})
			return err
		},
		"AddNote": func() error {
			_, err := w.svc.AddNote(w.owner(), appleads.NoteInput{ID: v.ID, Text: "Ligar"})
			return err
		},
		"ConvertForOrder": func() error {
			_, err := w.svc.ConvertForOrder(w.owner(), appleads.ConvertInput{Lead: v.ID, Order: shared.OrderID{0x0f}, Number: 1})
			return err
		},
	} {
		if err := call(); !errors.Is(err, billing.ErrFeatureNotInPlan) {
			t.Errorf("%s on Básico: %v, want ErrFeatureNotInPlan", name, err)
		}
	}
	w.plan.Restore(storeA)
	if got, err := w.svc.Get(w.owner(), v.ID); err != nil || got.Status != leads.StatusNew || got.Version != v.Version {
		t.Errorf("after the upgrade: %+v, %v", got, err)
	}
}

// "Apagar dados" works whatever the plan: a person's erasure (LGPD) does
// not wait for the store to pay (ADR 0049 section 9). The permission is
// still checked.
func TestAnonymize_WorksWithoutInteressadosInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	v, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "Ana", Phone: "92991234567"})
	if err != nil {
		t.Fatal(err)
	}
	w.plan.Remove(storeA)
	at := appleads.VersionInput{ID: v.ID, Version: v.Version}
	if _, err := w.svc.Anonymize(w.as(shared.RoleStaff, storeA), at); !errors.Is(err, shared.ErrForbidden) || errors.Is(err, billing.ErrFeatureNotInPlan) {
		t.Errorf("a staff member's erase: %v, want the plain 403", err)
	}
	got, err := w.svc.Anonymize(w.owner(), at)
	if err != nil || !got.Anonymized {
		t.Errorf("Apagar dados on Básico = %+v, %v; want the lead erased", got, err)
	}
}

// Hoje always asks: a plan without Interessados answers no entry, as with
// META_ENABLED off, and a role without order:write is still refused first.
func TestToday_NoEntryWithoutInteressadosInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	if _, err := w.svc.Create(w.owner(), appleads.NewInput{Name: "Ana", Phone: "92991234567"}); err != nil {
		t.Fatal(err)
	}
	w.plan.Remove(storeA, billing.FeatureLeads)
	if v, err := w.svc.Today(w.as(shared.RoleStaff, storeA)); err != nil || v.NewCount != 0 {
		t.Errorf("Today on Básico = %+v, %v; want no entry", v, err)
	}
	reads := w.plan.Calls()
	if _, err := w.svc.Today(w.as(shared.RoleViewer, storeA)); !errors.Is(err, shared.ErrForbidden) ||
		errors.Is(err, billing.ErrFeatureNotInPlan) || w.plan.Calls() != reads {
		t.Errorf("a viewer's Hoje: %v", err)
	}
	w.plan.Fail(errors.New("boom"))
	if _, err := w.svc.Today(w.as(shared.RoleStaff, storeA)); err == nil {
		t.Error("a plan that cannot be read answered")
	}
}

// Meta's lead webhooks are still stored without Interessados in the plan,
// so no lead is lost; the 12-month erasure still runs (ADR 0049 section 9).
func TestSystemPaths_RunWithoutInteressadosInThePlan(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.plan.Remove(storeA)
	w.form("701", "19999998888", "Maria Souza")
	if res := w.apply(); res.Applied != 1 {
		t.Fatalf("ApplyEvents on Básico = %+v", res)
	}
	if _, err := w.svc.AnonymizeDue(w.system(storeA)); err != nil {
		t.Errorf("AnonymizeDue on Básico: %v", err)
	}
	w.plan.Restore(storeA)
	if got := w.only(); got.Name != "Maria Souza" {
		t.Errorf("the stored lead = %+v", got)
	}
}
