package schedule_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
	"github.com/bergsantana/encomendo/backend/internal/app/schedule/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type checkHarness struct {
	checker *appschedule.Checker
	alerts  *fake.Alerts
	checks  *fake.Checks
	clock   *sharedfake.Clock
	store   shared.TenantID
}

func newCheckHarness(t *testing.T, zone string, now time.Time) *checkHarness {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	h := &checkHarness{alerts: &fake.Alerts{Marked: 2}, checks: fake.NewChecks(), clock: sharedfake.NewClock(now),
		store: shared.TenantID(shared.NewV7(7, [10]byte{7}))}
	h.checker, err = appschedule.NewChecker(appschedule.CheckerDeps{
		Store: fake.NewStore(loc), Alerts: h.alerts, Checks: h.checks, Tx: sharedfake.NewTxManager(), Clock: h.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *checkHarness) system(t *testing.T) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(h.store)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestNewChecker_NamesTheMissingPort(t *testing.T) {
	t.Parallel()
	if _, err := appschedule.NewChecker(appschedule.CheckerDeps{}); err == nil {
		t.Error("a checker with no ports was made")
	}
}

func TestCheckStore_RequiresSystem(t *testing.T) {
	t.Parallel()
	h := newCheckHarness(t, "America/Sao_Paulo", time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	if _, err := h.checker.CheckStore(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("err = %v, want unauthenticated", err)
	}
	if h.alerts.Calls != 0 {
		t.Error("an unauthorized call ran the check")
	}
}

// TestCheckStore_OncePerLocalDay: the check runs once a day from 06:00 in
// the store's own zone.
func TestCheckStore_OncePerLocalDay(t *testing.T) {
	t.Parallel()
	// 10:00 UTC is 06:00 in Manaus (UTC-4), 07:00 in São Paulo.
	h := newCheckHarness(t, "America/Manaus", time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	got, err := h.checker.CheckStore(h.system(t))
	if err != nil || !got.Ran || got.Marked != 2 || got.Day.String() != "2026-12-02" {
		t.Fatalf("first check = %+v, %v; want it ran on 2026-12-02", got, err)
	}
	if again, err := h.checker.CheckStore(h.system(t)); err != nil || again.Ran {
		t.Errorf("a second check the same day = %+v, %v; want skipped", again, err)
	}
	h.clock.Set(time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC))
	if next, err := h.checker.CheckStore(h.system(t)); err != nil || !next.Ran {
		t.Errorf("the next day = %+v, %v; want it ran", next, err)
	}
	if h.alerts.Calls != 2 {
		t.Errorf("alerts ran %d times, want 2", h.alerts.Calls)
	}
}

func TestCheckStore_Before6Skips(t *testing.T) {
	t.Parallel()
	// 09:59 UTC is 05:59 in Manaus.
	h := newCheckHarness(t, "America/Manaus", time.Date(2026, 12, 2, 9, 59, 0, 0, time.UTC))
	if got, err := h.checker.CheckStore(h.system(t)); err != nil || got.Ran || h.alerts.Calls != 0 {
		t.Errorf("before 06:00 = %+v, %v; want skipped", got, err)
	}
}

// TestCheckStore_AFailedCheckRunsAgain: the day is recorded only with the
// marks, so a failure leaves the store due.
func TestCheckStore_AFailedCheckRunsAgain(t *testing.T) {
	t.Parallel()
	h := newCheckHarness(t, "America/Sao_Paulo", time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	h.alerts.Err = errors.New("boom")
	if _, err := h.checker.CheckStore(h.system(t)); err == nil {
		t.Fatal("the failure was swallowed")
	}
	h.alerts.Err = nil
	if got, err := h.checker.CheckStore(h.system(t)); err != nil || !got.Ran {
		t.Errorf("after a failure = %+v, %v; want it ran", got, err)
	}
}
