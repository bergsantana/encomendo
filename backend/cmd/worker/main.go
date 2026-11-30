// Command worker runs the background work of every store, as encomendo_app
// in that store's own system scope, so every RLS policy still applies:
//   - the daily Pode atrasar / Atrasada check (ADR 0032), once a day from
//     06:00 in the store's time zone, and right after it the retention
//     purges of the audit log (12 months) and the outbox (30 days, ADR 0034);
//   - the outbox relay (ADR 0034): every OUTBOX_INTERVAL it lists, as
//     encomendo_platform, the stores with due events and hands each store's
//     events to their handlers, the staff email about a store page order
//     first among them.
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
	"github.com/bergsantana/encomendo/backend/internal/adapter/notify"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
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

	mail, err := notify.NewSMTP(notify.SMTPConfig{
		Addr: cfg.SMTP.Addr, From: cfg.SMTP.From, FromName: cfg.SMTP.FromName,
		Username: cfg.SMTP.Username, Password: cfg.SMTP.Password, AdminOrigin: cfg.AdminOrigin,
		Timeout: cfg.SMTP.Timeout, RequireTLS: cfg.SMTP.RequireTLS,
	}, log)
	if err != nil {
		return err
	}
	w, err := buildWorker(db, platformDB, cache, mail, cfg.AdminOrigin, log)
	if err != nil {
		return err
	}
	log.Info("starting worker", "interval", cfg.Interval.String(), "outbox_interval", cfg.OutboxInterval.String())
	return w.loop(ctx, cfg.Interval, cfg.OutboxInterval)
}

// buildWorker wires the daily check, the relay and its handlers, and the
// purges over the application role's connection, and the store lists over
// the platform role's.
func buildWorker(db, platformDB *postgres.DB, cache *redis.Client, mail *notify.SMTP, adminOrigin string, log *slog.Logger) (worker, error) {
	checker, err := buildChecker(db, cache, log)
	if err != nil {
		return worker{}, err
	}
	notices, err := buildNotices(db, cache, mail, adminOrigin, log)
	if err != nil {
		return worker{}, err
	}
	tx, clock := postgres.NewTxManager(db), system.NewClock()
	relays, err := relay.NewService(postgres.NewOutboxRelay(), tx, clock, handlers(notices))
	if err != nil {
		return worker{}, err
	}
	audits, err := appaudit.NewPurger(postgres.NewAuditRows(), tx, clock)
	if err != nil {
		return worker{}, err
	}
	return worker{
		stores: postgres.NewPlatformStores(platformDB), checker: checker, relay: relays,
		purgers: map[string]purger{"audit": audits, "outbox": relays}, clock: clock, log: log,
	}, nil
}

// buildNotices wires the staff email of store page orders: the order read,
// the store's opted-in members through tenancy, and the SMTP mailer.
func buildNotices(db *postgres.DB, cache *redis.Client, mail *notify.SMTP, adminOrigin string, log *slog.Logger) (*apporder.StaffNotices, error) {
	tx := postgres.NewTxManager(db)
	defaults := apptenancy.NewDefaults(postgres.NewTenants(), tx)
	workflows := appworkflow.NewService(postgres.NewWorkflows(), tx, redis.NewCache(cache, log))
	tenancy, err := apptenancy.NewNotices(apptenancy.Deps{
		Tenants: postgres.NewTenants(), Notices: postgres.NewMembers(),
		Users: inproc.NewTenancyUsers(appidentity.NewDirectory(postgres.NewUsers())), Tx: tx,
	})
	if err != nil {
		return nil, err
	}
	return apporder.NewStaffNotices(apporder.NoticeDeps{
		Repo: postgres.NewOrders(system.NewIDs()), Workflows: inproc.NewOrderWorkflows(defaults, workflows),
		Audience: inproc.NewStaffRecipients(tenancy), Mail: mail, Tx: tx, AdminOrigin: adminOrigin,
	})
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
	WithPendingEvents(ctx context.Context, now time.Time) ([]shared.TenantID, error)
}

// outboxRelay drains one store's outbox in its system scope.
type outboxRelay interface {
	Drain(ctx context.Context) (relay.Drained, error)
}

// purger deletes one store's rows past their retention, in its system
// scope.
type purger interface {
	Purge(ctx context.Context) (int64, error)
}

// storeChecker checks one store in its system scope.
type storeChecker interface {
	CheckStore(ctx context.Context) (appschedule.CheckResult, error)
}

type worker struct {
	stores  storeList
	checker storeChecker
	relay   outboxRelay
	purgers map[string]purger
	clock   interface{ Now() time.Time }
	log     *slog.Logger
}

// loop runs both rounds now, then the daily round every daily and the relay
// round every relayEvery, until ctx ends. One goroutine: a slow round only
// delays the next, and never runs beside itself.
func (w worker) loop(ctx context.Context, daily, relayEvery time.Duration) error {
	dailyTick, relayTick := time.NewTicker(daily), time.NewTicker(relayEvery)
	defer dailyTick.Stop()
	defer relayTick.Stop()
	w.round(ctx)
	w.relayRound(ctx)
	for {
		select {
		case <-ctx.Done():
			w.log.Info("worker stopped")
			return nil
		case <-dailyTick.C:
			w.round(ctx)
		case <-relayTick.C:
			w.relayRound(ctx)
		}
	}
}

// relayRound drains every store with due events. One store failing never
// stops the others: its events stay due for the next round.
func (w worker) relayRound(ctx context.Context) {
	stores, err := w.stores.WithPendingEvents(ctx, w.clock.Now())
	if err != nil {
		w.log.Error("list the stores with pending events", "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		w.drain(ctx, tenant)
	}
}

// drain relays one store's events as that store's system principal. A
// handler's failure is logged by event id and name, never with its payload.
func (w worker) drain(ctx context.Context, tenant shared.TenantID) {
	defer func() {
		if r := recover(); r != nil {
			// The type only: a panic's value could hold an event's data.
			w.log.Error("outbox relay panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := w.systemContext(ctx, tenant)
	if !ok {
		return
	}
	d, err := w.relay.Drain(sctx)
	for _, f := range d.Errors {
		w.log.Error("outbox handler", "tenant", tenant.String(), "event", f.Event, "name", f.Name, "err", f.Err)
	}
	switch {
	case errors.Is(err, context.Canceled):
	case err != nil:
		w.log.Error("outbox relay", "tenant", tenant.String(), "err", err)
	case d.Published+d.Skipped+d.Retried+d.Failed > 0:
		w.log.Info("outbox relay", "tenant", tenant.String(), "published", d.Published, "skipped", d.Skipped,
			"retried", d.Retried, "failed", d.Failed)
	}
}

// systemContext is ctx with tenant's system principal, or false after
// logging why there is none.
func (w worker) systemContext(ctx context.Context, tenant shared.TenantID) (context.Context, bool) {
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		w.log.Error("system principal", "tenant", tenant.String(), "err", err)
		return nil, false
	}
	return authz.WithPrincipal(ctx, p), true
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
		w.purge(ctx, s.Tenant)
	}
}

// purge runs each retention purge of one store, after its daily check. A
// purge that fails or panics is logged and runs again on the store's next
// check; the other purges still run.
func (w worker) purge(ctx context.Context, tenant shared.TenantID) {
	sctx, ok := w.systemContext(ctx, tenant)
	if !ok {
		return
	}
	for what, p := range w.purgers {
		w.purgeOne(sctx, tenant, what, p)
	}
}

// purgeOne runs one purge, recovering its panic.
func (w worker) purgeOne(ctx context.Context, tenant shared.TenantID, what string, p purger) {
	defer func() {
		if r := recover(); r != nil {
			w.log.Error("purge panicked", "what", what, "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	n, err := p.Purge(ctx)
	switch {
	case errors.Is(err, context.Canceled):
	case err != nil:
		w.log.Error("purge", "what", what, "tenant", tenant.String(), "err", err)
	case n > 0:
		w.log.Info("purge", "what", what, "tenant", tenant.String(), "deleted", n)
	}
}

// check runs one store's check as the system principal of that store. A
// panic in one store's check is logged and ends that check only: the store
// stays due, and the stores after it are still checked.
func (w worker) check(ctx context.Context, tenant shared.TenantID) {
	defer func() {
		if r := recover(); r != nil {
			// The type only: a panic's value could hold a client's data.
			w.log.Error("daily check panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := w.systemContext(ctx, tenant)
	if !ok {
		return
	}
	res, err := w.checker.CheckStore(sctx)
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
