package production_test

import (
	"context"
	"errors"
	"testing"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// useCase is one use case called with an item of the world.
type useCase struct {
	name string
	call func(w *world, ctx context.Context, it appproduction.BoardItem) error
}

func discard[T any](_ T, err error) error { return err }

func useCases() []useCase {
	return []useCase{
		{"Board", func(w *world, ctx context.Context, _ appproduction.BoardItem) error {
			return discard(w.svc.Board(ctx, false))
		}},
		{"Weeks", func(w *world, ctx context.Context, _ appproduction.BoardItem) error { return discard(w.svc.Weeks(ctx)) }},
		{"Stages", func(w *world, ctx context.Context, _ appproduction.BoardItem) error {
			return discard(w.svc.Stages(ctx))
		}},
		{"Today", func(w *world, ctx context.Context, _ appproduction.BoardItem) error { return discard(w.svc.Today(ctx)) }},
		{"OrderJobs", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.OrderJobs(ctx, it.Order))
		}},
		{"Start", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Start(ctx, in(it, 0)))
		}},
		{"Next", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Next(ctx, in(it, 0)))
		}},
		{"Previous", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Previous(ctx, in(it, 0)))
		}},
		{"Finish", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Finish(ctx, appproduction.FinishInput{JobInput: in(it, 0), Check: "ok"}))
		}},
		{"Take", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Take(ctx, in(it, 0)))
		}},
		{"Drop", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Drop(ctx, in(it, 0)))
		}},
		{"Assign", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			who := w.staff.UserID()
			return discard(w.svc.Assign(ctx, appproduction.AssignInput{JobInput: in(it, 0), Assignee: &who}))
		}},
		{"Unassign", func(w *world, ctx context.Context, it appproduction.BoardItem) error {
			return discard(w.svc.Assign(ctx, appproduction.AssignInput{JobInput: in(it, 0)}))
		}},
		{"SetStages", func(w *world, ctx context.Context, _ appproduction.BoardItem) error {
			return discard(w.svc.SetStages(ctx, appproduction.StagesInput{Stages: []appproduction.StageInput{{Name: "Corte"}}}))
		}},
	}
}

// TestProduction_Permissions: a use case that the role may not call answers
// ErrForbidden before anything else; one it may call never does (it may fail
// for another reason, such as a job that is not where the move needs).
func TestProduction_Permissions(t *testing.T) {
	const (
		read    = "order:read"
		write   = "production:write"
		assign  = "production:assign"
		setting = "settings:write"
	)
	needs := map[string]string{
		"Board": read, "Weeks": read, "Stages": read, "Today": read, "OrderJobs": read,
		"Start": write, "Next": write, "Previous": write, "Finish": write, "Take": write, "Drop": write,
		"Assign": assign, "Unassign": assign, "SetStages": setting,
	}
	granted := map[shared.Role]map[string]bool{
		shared.RoleOwner:  {read: true, write: true, assign: true, setting: true},
		shared.RoleAdmin:  {read: true, write: true, assign: true},
		shared.RoleStaff:  {read: true, write: true},
		shared.RoleViewer: {read: true},
	}
	for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		for _, uc := range useCases() {
			t.Run(string(role)+"/"+uc.name, func(t *testing.T) {
				w := newWorld(t)
				it := w.queued("Banco de couro")
				who := map[shared.Role]shared.Principal{
					shared.RoleOwner: w.owner, shared.RoleAdmin: w.admin, shared.RoleStaff: w.staff, shared.RoleViewer: w.viewer,
				}[role]

				err := uc.call(w, w.ctx(who), it)

				if forbidden := errors.Is(err, shared.ErrForbidden); forbidden == granted[role][needs[uc.name]] {
					t.Errorf("%s calling %s (needs %s): error = %v", role, uc.name, needs[uc.name], err)
				}
				if !granted[role][needs[uc.name]] {
					if _, found := w.job(it); found || len(w.orders.Moves()) != 0 {
						t.Error("a refused call wrote something")
					}
				}
			})
		}
	}
}

func TestProduction_RefusesCallersThatAreNotStaffOfAStore(t *testing.T) {
	w := newWorld(t)
	it := w.queued("Banco de couro")
	client, err := shared.NewClientPrincipal(shared.ClientAccountID(w.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	for _, uc := range useCases() {
		t.Run(uc.name, func(t *testing.T) {
			if err := uc.call(w, context.Background(), it); !errors.Is(err, shared.ErrUnauthenticated) {
				t.Errorf("with no caller = %v, want ErrUnauthenticated", err)
			}
			if err := uc.call(w, w.ctx(client), it); !errors.Is(err, shared.ErrForbidden) {
				t.Errorf("as a client account = %v, want ErrForbidden", err)
			}
		})
	}
}
