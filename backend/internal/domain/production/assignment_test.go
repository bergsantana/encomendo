package production

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// mayAssign and mayProduce are what the app layer would read from
// identity.Allows for each role (ADR 0017).
func mayAssign(r shared.Role) bool { return r == shared.RoleOwner || r == shared.RoleAdmin }

func mayProduce(r shared.Role) bool { return r != shared.RoleViewer }

func assignedTo(t testing.TB, user byte) *Job {
	t.Helper()
	j := newJob(t)
	if err := j.Assign(userID(user), AssignFacts{CallerMayAssign: true, TargetMayProduce: true}); err != nil {
		t.Fatalf("Assign: %v", err)
	}
	return j
}

func TestJob_Assignment(t *testing.T) {
	t.Parallel()

	roles := []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer}

	t.Run("assign needs production:assign, and a target who can produce", func(t *testing.T) {
		t.Parallel()
		for _, caller := range roles {
			for _, target := range roles {
				j := newJob(t)
				err := j.Assign(userID(9), AssignFacts{CallerMayAssign: mayAssign(caller), TargetMayProduce: mayProduce(target)})
				switch {
				case !mayAssign(caller):
					if !errors.Is(err, ErrNotAllowed) || !errors.Is(err, shared.ErrForbidden) {
						t.Errorf("%s assigns %s: err = %v, want ErrNotAllowed", caller, target, err)
					}
				case !mayProduce(target):
					if !errors.Is(err, ErrAssigneeCannotProduce) || !errors.Is(err, shared.ErrInvalid) {
						t.Errorf("%s assigns %s: err = %v, want ErrAssigneeCannotProduce", caller, target, err)
					}
					if got := fieldsOf(t, err)["assignee"]; got == "" {
						t.Errorf("%s assigns %s: no message on assignee", caller, target)
					}
				default:
					if err != nil || j.Assignee() != userID(9) {
						t.Errorf("%s assigns %s: err = %v, assignee %v", caller, target, err, j.Assignee())
					}
				}
				if err != nil && !j.Assignee().IsZero() {
					t.Errorf("%s assigns %s: refused but assignee set", caller, target)
				}
			}
		}
	})

	t.Run("assign replaces the assignee", func(t *testing.T) {
		t.Parallel()
		j := assignedTo(t, 5)
		if err := j.Assign(userID(6), AssignFacts{CallerMayAssign: true, TargetMayProduce: true}); err != nil || j.Assignee() != userID(6) {
			t.Fatalf("Assign = %v, assignee %v", err, j.Assignee())
		}
	})

	t.Run("assign to nobody is a field error", func(t *testing.T) {
		t.Parallel()
		err := newJob(t).Assign(shared.UserID{}, AssignFacts{CallerMayAssign: true, TargetMayProduce: true})
		if !errors.Is(err, shared.ErrInvalid) || fieldsOf(t, err)["assignee"] != "Escolha quem fica responsável." {
			t.Errorf("err = %v", err)
		}
	})

	t.Run("unassign needs production:assign and an assignee", func(t *testing.T) {
		t.Parallel()
		for _, caller := range roles {
			j := assignedTo(t, 5)
			err := j.Unassign(mayAssign(caller))
			if mayAssign(caller) {
				if err != nil || !j.Assignee().IsZero() {
					t.Errorf("%s unassigns: err = %v, assignee %v", caller, err, j.Assignee())
				}
				if err := j.Unassign(true); !errors.Is(err, ErrNotAssigned) {
					t.Errorf("%s unassigns twice: err = %v, want ErrNotAssigned", caller, err)
				}
				continue
			}
			if !errors.Is(err, ErrNotAllowed) || j.Assignee() != userID(5) {
				t.Errorf("%s unassigns: err = %v, assignee %v", caller, err, j.Assignee())
			}
		}
	})
}

func TestJob_Take(t *testing.T) {
	t.Parallel()

	for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			by := principal(t, 8, role)
			j := newJob(t)
			err := j.Take(by, mayProduce(role))
			if !mayProduce(role) {
				if !errors.Is(err, ErrNotAllowed) || !j.Assignee().IsZero() {
					t.Fatalf("%s takes: err = %v, assignee %v", role, err, j.Assignee())
				}
				return
			}
			if err != nil || j.Assignee() != userID(8) {
				t.Fatalf("%s takes: err = %v, assignee %v", role, err, j.Assignee())
			}
			// Taking an assigned job is refused, even the caller's own.
			if err := j.Take(by, true); !errors.Is(err, ErrAlreadyAssigned) || !errors.Is(err, shared.ErrConflict) {
				t.Errorf("%s takes twice: err = %v, want ErrAlreadyAssigned", role, err)
			}
		})
	}

	t.Run("a staff member cannot take what another holds", func(t *testing.T) {
		t.Parallel()
		j := assignedTo(t, 5)
		if err := j.Take(principal(t, 8, shared.RoleStaff), true); !errors.Is(err, ErrAlreadyAssigned) || j.Assignee() != userID(5) {
			t.Fatalf("err = %v, assignee %v", err, j.Assignee())
		}
	})

	t.Run("a client principal cannot take", func(t *testing.T) {
		t.Parallel()
		client, err := shared.NewClientPrincipal(shared.ClientAccountID(id(3)))
		if err != nil {
			t.Fatalf("NewClientPrincipal: %v", err)
		}
		if err := newJob(t).Take(client, true); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("err = %v, want ErrNotAllowed", err)
		}
	})
}

func TestJob_Drop(t *testing.T) {
	t.Parallel()

	t.Run("the assignee drops their own", func(t *testing.T) {
		t.Parallel()
		j := assignedTo(t, 8)
		if err := j.Drop(principal(t, 8, shared.RoleStaff)); err != nil || !j.Assignee().IsZero() {
			t.Fatalf("err = %v, assignee %v", err, j.Assignee())
		}
	})

	t.Run("nobody drops someone else's, an owner included", func(t *testing.T) {
		t.Parallel()
		for _, role := range []shared.Role{shared.RoleStaff, shared.RoleAdmin, shared.RoleOwner} {
			j := assignedTo(t, 5)
			err := j.Drop(principal(t, 8, role))
			if !errors.Is(err, ErrNotAssignee) || !errors.Is(err, shared.ErrForbidden) || j.Assignee() != userID(5) {
				t.Errorf("%s drops: err = %v, assignee %v", role, err, j.Assignee())
			}
		}
	})

	t.Run("a job with nobody has nothing to drop", func(t *testing.T) {
		t.Parallel()
		if err := newJob(t).Drop(principal(t, 8, shared.RoleStaff)); !errors.Is(err, ErrNotAssigned) {
			t.Errorf("err = %v, want ErrNotAssigned", err)
		}
	})

	t.Run("a client principal cannot drop", func(t *testing.T) {
		t.Parallel()
		client, err := shared.NewClientPrincipal(shared.ClientAccountID(id(3)))
		if err != nil {
			t.Fatalf("NewClientPrincipal: %v", err)
		}
		if err := assignedTo(t, 5).Drop(client); !errors.Is(err, ErrNotAssignee) {
			t.Errorf("err = %v, want ErrNotAssignee", err)
		}
	})
}

func TestJob_AssigneeSurvivesMoves(t *testing.T) {
	t.Parallel()

	l := listOf(t, "Corte", "Pintura")
	j := assignedTo(t, 5)
	if _, err := j.Start(l); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := j.Next(l); err != nil {
		t.Fatalf("Next: %v", err)
	}
	if _, err := j.Finish(l, true); err != nil {
		t.Fatalf("Finish: %v", err)
	}
	if j.Assignee() != userID(5) {
		t.Errorf("assignee = %v after the moves, want user 5", j.Assignee())
	}
}
