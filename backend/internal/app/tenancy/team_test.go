package tenancy_test

import (
	"errors"
	"testing"

	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestTeam_NamesTheMembersAmongIDs(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	stranger := h.user(t, "Fora", "fora@ex.com")

	// A viewer reads it too: the board names who is in charge for every role.
	got, err := h.svc.Team(tm.as(t, tm.viewer, shared.RoleViewer), tm.store,
		[]shared.UserID{tm.staff, stranger, tm.owner, tm.staff})
	if err != nil {
		t.Fatal(err)
	}
	want := []apptenancy.TeamMember{{User: tm.staff, Name: "Sta", Role: shared.RoleStaff}, {User: tm.owner, Name: "Dona altarpm", Role: shared.RoleOwner}}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("team = %+v, want %+v: the stranger is left out and each member once", got, want)
	}
}

func TestTeam_AnotherStoreIsRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	otherStore, other := h.newStore(t, "outraloja")

	got, err := h.svc.Team(tm.as(t, tm.owner, shared.RoleOwner), otherStore, []shared.UserID{other})
	if !errors.Is(err, apptenancy.ErrTeamOfOtherStore) || len(got) != 0 || errors.Is(err, shared.ErrNotFound) || errors.Is(err, shared.ErrForbidden) {
		t.Errorf("team of another store = %+v, %v; want ErrTeamOfOtherStore and nobody", got, err)
	}
}

func TestTeam_RefusesWithoutAStaffCaller(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)

	if _, err := h.svc.Team(t.Context(), tm.store, []shared.UserID{tm.owner}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("err = %v, want unauthenticated", err)
	}
}
