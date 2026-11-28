//go:build integration

package postgres_test

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// workerChecker wires the daily check as cmd/worker does, over e's
// database, with the clock at noon UTC today (09:00 in São Paulo).
func workerChecker(t *testing.T, e *orderEnv) *appschedule.Checker {
	t.Helper()
	y, m, d := time.Now().UTC().Date()
	clock := sharedfake.NewClock(time.Date(y, m, d, 12, 0, 0, 0, time.UTC))
	defaults := apptenancy.NewDefaults(postgres.NewTenants(), e.tx)
	workflows := appworkflow.NewService(postgres.NewWorkflows(), e.tx, sharedfake.NewCache(clock))
	alerts, err := apporder.NewAlertChecker(apporder.AlertDeps{
		Repo: postgres.NewOrders(system.NewIDs()), Workflows: inproc.NewOrderWorkflows(defaults, workflows),
		Store: inproc.NewOrderStore(defaults), Tx: e.tx, Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err := appschedule.NewChecker(appschedule.CheckerDeps{
		Store: inproc.NewScheduleStore(defaults), Alerts: inproc.NewScheduleAlerts(alerts),
		Checks: postgres.NewDailyChecks(), Tx: e.tx, Clock: clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func systemContext(t *testing.T, tenant shared.TenantID) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

// TestDailyCheck_MarksALateItemOnceInItsOwnStore runs the whole check on
// Postgres in the worker's system scope (ADR 0032): a late item gets one
// mark and one history entry, its order's version stays, a second check
// the same day does nothing, and another store sees nothing.
func TestDailyCheck_MarksALateItemOnceInItsOwnStore(t *testing.T) {
	e := newOrderEnv(t)
	o := e.insert()
	other := e.seed.Tenant(e.seed.User())
	db := e.seed.DB()
	for _, q := range []string{
		`UPDATE orders SET release_date = current_date - 10 WHERE id = $1`,
		`UPDATE order_items SET expected_date = current_date - 2 WHERE order_id = $1`,
	} {
		if _, err := db.ExecContext(t.Context(), q, o.ID().String()); err != nil {
			t.Fatal(err)
		}
	}
	checker := workerChecker(t, e)
	got, err := checker.CheckStore(systemContext(t, e.tenant))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Ran || got.Marked != 1 {
		t.Fatalf("check = %+v, want one mark", got)
	}
	if n := e.count(`SELECT count(*) FROM order_status_history WHERE order_id = $1 AND kind = 'alert' AND by_user IS NULL`, o.ID().String()); n != 1 {
		t.Errorf("alert history entries = %d, want 1 by the system", n)
	}
	if v := e.count(`SELECT version FROM orders WHERE id = $1`, o.ID().String()); v != 1 {
		t.Errorf("order version = %d after the check, want 1", v)
	}
	if again, err := checker.CheckStore(systemContext(t, e.tenant)); err != nil || again.Ran {
		t.Errorf("a second check today = %+v, %v; want skipped", again, err)
	}
	if n := e.count(`SELECT count(*) FROM order_alert_marks WHERE tenant_id = $1`, other.String()); n != 0 {
		t.Errorf("another store has %d marks", n)
	}
	if _, err := checker.CheckStore(appshared.WithScope(systemContext(t, e.tenant), appshared.Scope{TenantID: other, System: true})); err == nil {
		t.Error("a check of one store ran in another's scope")
	}
}

// TestDailyCheck_TablesNeedTheSystemScope: a staff user, though RLS lets
// them read the marks, never writes them through the repository.
func TestDailyCheck_TablesNeedTheSystemScope(t *testing.T) {
	e := newOrderEnv(t)
	err := e.run(e.staff(), func(ctx context.Context) error {
		_, err := postgres.NewOrders(system.NewIDs()).AlertMarks(ctx, e.tenant)
		return err
	})
	if err == nil {
		t.Error("a staff scope read the alert marks through the repository")
	}
	err = e.run(e.staff(), func(ctx context.Context) error {
		return postgres.NewDailyChecks().MarkChecked(ctx, e.tenant, shared.DateOf(time.Now(), nil))
	})
	if err == nil {
		t.Error("a staff scope recorded a daily check")
	}
}

// TestPlatformStores_ListsActiveStoresWithTheirCheck reads the store list
// as encomendo_platform.
func TestPlatformStores_ListsActiveStoresWithTheirCheck(t *testing.T) {
	e := newOrderEnv(t)
	if _, err := workerChecker(t, e).CheckStore(systemContext(t, e.tenant)); err != nil {
		t.Fatal(err)
	}
	platform, err := postgres.Open(t.Context(), config.Database{
		URL: env.DSN(pgtest.Platform), MaxOpenConns: 2, MaxIdleConns: 1, ConnMaxLifetime: time.Minute,
		StatementTimeout: 5 * time.Second, SlowQueryThreshold: time.Second,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = platform.Close() })
	stores, err := postgres.NewPlatformStores(platform).Active(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range stores {
		if s.Tenant == e.tenant {
			if s.CheckedOn.IsZero() || s.TimeZone == "" {
				t.Errorf("store = %+v, want its zone and today's check", s)
			}
			return
		}
	}
	t.Error("the store is not in the platform list")
}
