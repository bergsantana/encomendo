package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func day(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestDue(t *testing.T) {
	t.Parallel()
	// 10:30 UTC on 12-02 is 06:30 in Manaus and 07:30 in São Paulo; 09:30 UTC
	// is 05:30 in Manaus.
	at, early := time.Date(2026, 12, 2, 10, 30, 0, 0, time.UTC), time.Date(2026, 12, 2, 9, 30, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		s    postgres.DueStore
		now  time.Time
		want bool
	}{
		"never checked":      {postgres.DueStore{TimeZone: "America/Manaus"}, at, true},
		"checked yesterday":  {postgres.DueStore{TimeZone: "America/Manaus", CheckedOn: day(t, "2026-12-01")}, at, true},
		"checked today":      {postgres.DueStore{TimeZone: "America/Manaus", CheckedOn: day(t, "2026-12-02")}, at, false},
		"before 06:00 there": {postgres.DueStore{TimeZone: "America/Manaus"}, early, false},
		"an unknown zone":    {postgres.DueStore{TimeZone: "Mars/Olympus"}, at, true},
	} {
		if got := due(c.s, c.now); got != c.want {
			t.Errorf("%s: due = %v, want %v", name, got, c.want)
		}
	}
}

type stores []postgres.DueStore

func (s stores) Active(context.Context) ([]postgres.DueStore, error) { return s, nil }

type checks struct {
	seen  []shared.TenantID
	fail  shared.TenantID
	panic shared.TenantID
}

func (c *checks) CheckStore(ctx context.Context) (appschedule.CheckResult, error) {
	p, err := authz.RequireSystem(ctx)
	if err != nil {
		return appschedule.CheckResult{}, err
	}
	c.seen = append(c.seen, p.TenantID())
	if p.TenantID() == c.panic {
		panic("a stored record no restore expected")
	}
	if p.TenantID() == c.fail {
		return appschedule.CheckResult{}, errors.New("boom")
	}
	return appschedule.CheckResult{Ran: true}, nil
}

type fixedClock time.Time

func (c fixedClock) Now() time.Time { return time.Time(c) }

// TestRound_ChecksEachDueStoreInItsOwnScope: each store is checked as its
// own system principal, and one failing never stops the others.
func TestRound_ChecksEachDueStoreInItsOwnScope(t *testing.T) {
	t.Parallel()
	a, b, c := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.TenantID(shared.NewV7(2, [10]byte{2})), shared.TenantID(shared.NewV7(3, [10]byte{3}))
	list := stores{
		{Tenant: a, TimeZone: "America/Sao_Paulo"},
		{Tenant: b, TimeZone: "America/Sao_Paulo", CheckedOn: day(t, "2026-12-02")},
		{Tenant: c, TimeZone: "America/Sao_Paulo"},
	}
	ck := &checks{fail: a}
	w := worker{stores: list, checker: ck, clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)),
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w.round(context.Background())
	if len(ck.seen) != 2 || ck.seen[0] != a || ck.seen[1] != c {
		t.Errorf("checked %v, want a then c (b was checked today, a's failure stops nothing)", ck.seen)
	}
}

// TestRound_APanicInOneStoreChecksTheRest: a panicking check is logged and
// the stores after it are still checked.
func TestRound_APanicInOneStoreChecksTheRest(t *testing.T) {
	t.Parallel()
	a, b := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.TenantID(shared.NewV7(2, [10]byte{2}))
	var logs bytes.Buffer
	ck := &checks{panic: a}
	w := worker{stores: stores{{Tenant: a, TimeZone: "America/Sao_Paulo"}, {Tenant: b, TimeZone: "America/Sao_Paulo"}},
		checker: ck, clock: fixedClock(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)), log: slog.New(slog.NewTextHandler(&logs, nil))}
	w.round(context.Background())
	if len(ck.seen) != 2 || ck.seen[1] != b {
		t.Errorf("checked %v, want a then b", ck.seen)
	}
	if !strings.Contains(logs.String(), "daily check panicked") {
		t.Errorf("the panic was not logged: %s", logs.String())
	}
}

type role string

func (r role) CurrentUser(context.Context) (string, error) {
	if r == "" {
		return "", errors.New("down")
	}
	return string(r), nil
}

func TestCheckRoles(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		app, platform role
		ok            bool
	}{
		"each pool as its role":   {"encomendo_app", "encomendo_platform", true},
		"the URLs swapped":        {"encomendo_platform", "encomendo_app", false},
		"a superuser as the app":  {"postgres", "encomendo_platform", false},
		"the app as the platform": {"encomendo_app", "encomendo_app", false},
		"a pool that fails":       {"encomendo_app", "", false},
	} {
		if err := checkRoles(context.Background(), c.app, c.platform); (err == nil) != c.ok {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
