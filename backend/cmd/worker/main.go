// Command worker runs the daily Pode atrasar / Atrasada check of every
// store (ADR 0032). It wakes every WORKER_INTERVAL, lists the active stores
// as encomendo_platform, and checks each store that is due, once a day from
// 06:00 in its own time zone, as encomendo_app in that store's own system
// scope, so every RLS policy still applies. The outbox relay comes with its
// first event handler (milestone 8).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/internal/platform/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.LoadWorker(os.Getenv)
	if err != nil {
		return err
	}
	log := logger.New(os.Stdout, cfg.Log, "worker")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := postgres.Open(ctx, cfg.Database, log)
	if err != nil {
		return err
	}
	defer closeAndLog(log, "postgres", db.Close)
	platformDB, err := postgres.Open(ctx, cfg.PlatformDatabase, log)
	if err != nil {
		return fmt.Errorf("platform database: %w", err)
	}
	defer closeAndLog(log, "platform postgres", platformDB.Close)
	if err := checkRoles(ctx, db, platformDB); err != nil {
		return err
	}
	cache, err := redis.Open(cfg.Redis)
	if err != nil {
		return err
	}
	defer closeAndLog(log, "redis", cache.Close)

	checker, err := buildChecker(db, cache, log)
	if err != nil {
		return err
	}
	w := worker{stores: postgres.NewPlatformStores(platformDB), checker: checker, clock: system.NewClock(), log: log}
	log.Info("starting worker", "interval", cfg.Interval.String())
	return w.loop(ctx, cfg.Interval)
}

// buildChecker wires the daily check over the application role's
// connection. It needs only the order repository, the workflow versions
// and the store's defaults: none of them asks for a staff caller.
func buildChecker(db *postgres.DB, cache *redis.Client, log *slog.Logger) (*appschedule.Checker, error) {
	tx, clock := postgres.NewTxManager(db), system.NewClock()
	defaults := apptenancy.NewDefaults(postgres.NewTenants(), tx)
	workflows := appworkflow.NewService(postgres.NewWorkflows(), tx, redis.NewCache(cache, log))
	alerts, err := apporder.NewAlertChecker(apporder.AlertDeps{
		Repo: postgres.NewOrders(system.NewIDs()), Workflows: inproc.NewOrderWorkflows(defaults, workflows),
		Store: inproc.NewOrderStore(defaults), Tx: tx, Clock: clock,
	})
	if err != nil {
		return nil, err
	}
	return appschedule.NewChecker(appschedule.CheckerDeps{
		Store: inproc.NewScheduleStore(defaults), Alerts: inproc.NewScheduleAlerts(alerts),
		Checks: postgres.NewDailyChecks(), Tx: tx, Clock: clock,
	})
}

// checkRoles refuses to start unless each pool connected as its own role.
// Swapped or wrong URLs would otherwise fail quietly: the app role's URL
// as the platform one lists no store (its policies are TO
// encomendo_platform), and a superuser as the app one skips RLS, the third
// isolation layer (docs/architecture.md section 5).
func checkRoles(ctx context.Context, app, platform roleReader) error {
	for _, c := range []struct {
		db   roleReader
		env  string
		want string
	}{{app, "DATABASE_URL", "encomendo_app"}, {platform, "PLATFORM_DATABASE_URL", "encomendo_platform"}} {
		got, err := c.db.CurrentUser(ctx)
		if err != nil {
			return fmt.Errorf("%s: %w", c.env, err)
		}
		if got != c.want {
			return fmt.Errorf("%s connects as %q, want %q", c.env, got, c.want)
		}
	}
	return nil
}

// roleReader names the role a pool connects as.
type roleReader interface {
	CurrentUser(ctx context.Context) (string, error)
}

// storeList is the platform role's list of stores.
type storeList interface {
	Active(ctx context.Context) ([]postgres.DueStore, error)
}

// storeChecker checks one store in its system scope.
type storeChecker interface {
	CheckStore(ctx context.Context) (appschedule.CheckResult, error)
}

type worker struct {
	stores  storeList
	checker storeChecker
	clock   interface{ Now() time.Time }
	log     *slog.Logger
}

// loop runs a round now and on every tick, until ctx ends.
func (w worker) loop(ctx context.Context, every time.Duration) error {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		w.round(ctx)
		select {
		case <-ctx.Done():
			w.log.Info("worker stopped")
			return nil
		case <-tick.C:
		}
	}
}

// round checks every store that is due. One store failing never stops the
// others: it is logged and stays due for the next round.
func (w worker) round(ctx context.Context) {
	stores, err := w.stores.Active(ctx)
	if err != nil {
		w.log.Error("list the stores", "err", err)
		return
	}
	// Logged on every round, so a worker that lists no store is seen.
	w.log.Info("worker round", "stores", len(stores))
	for _, s := range stores {
		if ctx.Err() != nil {
			return
		}
		if !due(s, w.clock.Now()) {
			continue
		}
		w.check(ctx, s.Tenant)
	}
}

// check runs one store's check as the system principal of that store. A
// panic in one store's check is logged and ends that check only: the store
// stays due, and the stores after it are still checked.
func (w worker) check(ctx context.Context, tenant shared.TenantID) {
	defer func() {
		if r := recover(); r != nil {
			w.log.Error("daily check panicked", "tenant", tenant.String(), "panic", fmt.Sprint(r))
		}
	}()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		w.log.Error("system principal", "tenant", tenant.String(), "err", err)
		return
	}
	res, err := w.checker.CheckStore(authz.WithPrincipal(ctx, p))
	switch {
	case errors.Is(err, context.Canceled):
	case err != nil:
		w.log.Error("daily check", "tenant", tenant.String(), "err", err)
	case res.Ran:
		w.log.Info("daily check", "tenant", tenant.String(), "day", res.Day.String(), "marked", res.Marked, "cleared", res.Cleared)
	}
}

// due reports whether a store is worth a check now, from what the store
// list says: from 06:00 in its zone, not yet checked today. CheckStore
// decides again in the store's own transaction, so a wrong answer here only
// costs a round trip.
func due(s postgres.DueStore, now time.Time) bool {
	loc, err := time.LoadLocation(s.TimeZone)
	if err != nil {
		return true // let CheckStore report the bad zone
	}
	local := now.In(loc)
	if local.Hour() < appschedule.CheckHour {
		return false
	}
	return s.CheckedOn.IsZero() || s.CheckedOn.Before(shared.DateOf(local, loc))
}

func closeAndLog(log *slog.Logger, what string, close func() error) {
	if err := close(); err != nil {
		log.Error("close "+what, "err", err)
	}
}
