// Command worker runs the background work of every store, as encomendo_app
// in that store's own system scope, so every RLS policy still applies:
//   - the daily Pode atrasar / Atrasada check (ADR 0032), once a day from
//     06:00 in the store's time zone, and right after it the retention
//     purges of the audit log (12 months) and the outbox (30 days, ADR 0034);
//   - the outbox relay (ADR 0034): every OUTBOX_INTERVAL it lists, as
//     encomendo_platform, the stores with due events and hands each store's
//     events to their handlers, the staff email about a store page order
//     first among them, and the release of a store page order placed with
//     no sinal due (ADR 0039 section 9); right after it, the unpaid orders
//     of "Pagar ao fazer o pedido" past their 24 hours are cancelled for the
//     stores whose payments Asaas can't check (ADR 0046);
//   - with ASAAS_ENABLED on (ADR 0039 sections 5, 6 and 12): the charge
//     follow-ups among the relay's handlers, and on a loop of their own, so
//     an Asaas outage never holds up the relay, the Asaas webhook inbox,
//     every 15 minutes the read-back of lost webhooks, the expiry of staff
//     Cobranças and of the unpaid checkouts of approved stores (ADR 0046),
//     and once a day each account's refresh and the
//     read-back of the payments a refund or a chargeback may still change.
//     With it off none of these run;
//   - with MELHOR_ENVIO_ENABLED on (ADR 0038), on a loop of its own: every
//     OUTBOX_INTERVAL the tracking events the webhook stored are confirmed
//     with Melhor Envio and applied, every 6 hours the open labels are
//     polled, and once a day the connections about to expire are renewed.
//     The relay's moves of an order the carrier posted or delivered
//     (shipping.shipment_posted, shipping.shipment_delivered; ADR 0041) run
//     whatever the switch says;
//   - with META_ENABLED on (ADR 0043), on a loop of its own: every hour each
//     store's ads are read from Meta (review, changes made in Ads Manager,
//     the account's issue, the results of the last days), ended ads once a
//     day for a week, and an ad past its end date is ended. A store Meta
//     calls busy is left alone for the wait Meta asks. On another loop, every
//     OUTBOX_INTERVAL, the leadgen events Meta's webhook stored are read back
//     from Meta and become Interessados, and the relay e-mails the members
//     who asked about a new one (leads.arrived);
//   - whatever META_ENABLED says, the daily erasure of the Interessados that
//     never became an order, 12 months after their last activity, runs with
//     the retention purges (ADR 0043, phase 3), closing their aceites de
//     novidades; on the campaigns' own loop, every OUTBOX_INTERVAL and for
//     suspended stores too, the numbers and first names of the people of
//     campaigns that ended 30 days ago are erased (phase 5);
//   - with META_ENABLED on, on that loop, the WhatsApp events Meta's webhook
//     stored are applied (message statuses, template reviews, "Parar",
//     quality); with Campanhas de WhatsApp served too (META_WHATSAPP_CONFIG_ID;
//     ADR 0043, phase 5), each store's sending campaign goes on from 9h to
//     20h in its time zone within Meta's limit, and once a day, with the
//     purges, each WhatsApp account is read from Meta again;
//   - with BILLING_ENABLED on (ADR 0049 section 11), on a loop of its own:
//     the parent account's webhook registered at start, every
//     OUTBOX_INTERVAL the billing webhook inbox, every 15 minutes Advance
//     for the stores whose next billing step is due (trials started from
//     BILLING_LIVE_SINCE included), and daily at 09:00 in Brazil's time the
//     dated e-mails (Remind). Among the relay's handlers, whatever the
//     switch says: each new store's subscription row
//     (tenancy.tenant_created, C26), Reconcile (billing.subscription_changed,
//     C22) and the e-mails to the Dono, once each (billing_notices). The
//     Asaas jobs above keep the unpaid stores, so a client's payment
//     confirmed after the store stopped paying is still credited (C27).
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/notify"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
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
	w, err := buildWorker(workerDeps{db: db, platformDB: platformDB, cache: cache, mail: mail, cfg: cfg, log: log})
	if err != nil {
		return err
	}
	log.Info("starting worker", "interval", cfg.Interval.String(), "outbox_interval", cfg.OutboxInterval.String(),
		"asaas", cfg.Payments.Enabled, "billing", cfg.Billing.Enabled, "melhor_envio", cfg.Shipping.Enabled, "meta", cfg.Meta.Enabled)
	return w.loop(ctx, cfg.Interval, cfg.OutboxInterval)
}

// workerDeps is what buildWorker wires from.
type workerDeps struct {
	db, platformDB *postgres.DB
	cache          *redis.Client
	mail           *notify.SMTP
	cfg            config.Worker
	log            *slog.Logger
}

// buildWorker wires the daily check, the relay and its handlers, the
// purges and, with their switches on, the Asaas, Melhor Envio, Meta and
// billing jobs over the application role's connection, and the store lists
// over the platform role's.
func buildWorker(d workerDeps) (worker, error) {
	docs, err := secretbox.New(d.cfg.PersonalDataKeys.Keys(), d.cfg.PersonalDataKeys.CurrentID())
	if err != nil {
		return worker{}, fmt.Errorf("personal data keys: %w", err)
	}
	checker, err := buildChecker(d.db, d.cache, docs, d.log)
	if err != nil {
		return worker{}, err
	}
	notices, err := buildNotices(d.db, d.cache, d.mail, docs, d.cfg.AdminOrigin, d.log)
	if err != nil {
		return worker{}, err
	}
	ports, billing, err := portsWithBilling(d, docs)
	if err != nil {
		return worker{}, err
	}
	orders, err := buildOrderSystem(ports)
	if err != nil {
		return worker{}, err
	}
	stores := postgres.NewPlatformStores(d.platformDB)
	w := worker{stores: stores, checker: checker, clock: ports.clock, log: d.log,
		measuring: &measuringJobs{stores: stores, clock: ports.clock, log: d.log},
		checkouts: &checkoutJobs{stores: stores, orders: orders, clock: ports.clock, log: d.log}}
	charges, err := d.addPayments(ports, orders, stores, &w)
	if err != nil {
		return worker{}, err
	}
	if err := d.addShipping(ports, stores, &w); err != nil {
		return worker{}, err
	}
	campaigns, err := addCampaigns(d, ports, &w)
	if err != nil {
		return worker{}, err
	}
	meta, err := buildMetaJobs(d, ports, &w, campaigns)
	if err != nil {
		return worker{}, err
	}
	consumers := handlers(notices, orders, charges)
	maps.Copy(consumers, planHandlers(meta.ads, campaigns))
	if err := d.addBilling(ports, billing, &w, consumers); err != nil {
		return worker{}, err
	}
	relays, err := buildRelay(d, ports, consumers)
	if err != nil {
		return worker{}, err
	}
	w.relay = relays
	if err := addPurgers(ports, &w, relays, purgedContexts{leads: meta.leads, campaigns: campaigns}); err != nil {
		return worker{}, err
	}
	return w, nil
}

// addPayments gives w, with ASAAS_ENABLED on, its Asaas jobs and the
// charges that expire a suspended store's unpaid checkouts (ADR 0046), and
// returns the charge follow-ups of the relay; nil with it off.
func (d workerDeps) addPayments(ports workerPorts, orders *apporder.System, stores *postgres.PlatformStores, w *worker) (chargeFollowUps, error) {
	if !d.cfg.Payments.Enabled {
		return nil, nil
	}
	svc, inbox, err := buildCharges(d.cfg.Payments, ports, orders, d.log)
	if err != nil {
		return nil, err
	}
	w.checkouts.charges = svc
	w.payments = &paymentJobs{stores: stores, inbox: inbox, charges: svc, clock: ports.clock, log: d.log}
	return svc, nil
}

// addShipping gives w, with MELHOR_ENVIO_ENABLED on, its Melhor Envio
// jobs (ADR 0038).
func (d workerDeps) addShipping(ports workerPorts, stores *postgres.PlatformStores, w *worker) error {
	if !d.cfg.Shipping.Enabled {
		return nil
	}
	svc, err := buildShipping(d.cfg.Shipping, ports, d.cache, d.log)
	if err != nil {
		return err
	}
	w.shipping = &shippingJobs{stores: stores, system: svc, clock: ports.clock, log: d.log}
	return nil
}

// addPurgers gives w its retention purges, run after each store's daily
// check: the audit log, the outbox, the Interessados never converted, and
// the measuring's sweep, which the measuring loop also runs (ADR 0043,
// phase 4).
func addPurgers(ports workerPorts, w *worker, relays *relay.Service, c purgedContexts) error {
	audits, err := appaudit.NewPurger(postgres.NewAuditRows(), ports.tx, ports.clock)
	if err != nil {
		return err
	}
	measuring, err := appads.NewMeasuring(appads.MeasuringDeps{
		Reads: postgres.NewMeasuringReads(), Queue: postgres.NewConversionQueue(), Plan: ports.plan, Cache: ports.cache,
		Tx: ports.tx, Clock: ports.clock,
	})
	if err != nil {
		return err
	}
	w.measuring.sweep = measuring
	w.purgers = map[string]purger{
		"audit": audits, "outbox": relays, "leads": leadEraser{svc: c.leads}, "measuring": measuring,
	}
	if w.campaigns != nil && w.campaigns.send {
		// The daily read of each WhatsApp account, while campaigns are
		// served.
		w.purgers["whatsapp_account"] = accountRefresher{svc: c.campaigns}
	}
	return nil
}

// purgedContexts are the contexts with a daily retention job of their own.
type purgedContexts struct {
	leads     *appleads.Service
	campaigns *appcampaigns.Service
}

// buildRelay wires the outbox relay over consumers, with the new
// Interessado e-mail among them (leads.arrived).
func buildRelay(d workerDeps, ports workerPorts, consumers map[string]relay.Handler) (*relay.Service, error) {
	leadNotices, err := buildLeadNotices(ports, d.mail, d.cfg.AdminOrigin)
	if err != nil {
		return nil, err
	}
	consumers["leads.arrived"] = leadArrived(leadNotices)
	return relay.NewService(postgres.NewOutboxRelay(), ports.tx, ports.clock, consumers)
}

// metaContexts are the Meta contexts the relay and the purges reach: the
// leads context, always, and the ads one, nil with META_ENABLED off.
type metaContexts struct {
	leads *appleads.Service
	ads   adsPauser
}

// buildMetaJobs wires, with META_ENABLED on, the ads poll and the lead
// events onto w, and returns the leads context, built whatever the switch
// says for the daily erasure, with the ads one when it is on.
func buildMetaJobs(d workerDeps, ports workerPorts, w *worker, news appleads.News) (metaContexts, error) {
	if !d.cfg.Meta.Enabled {
		leads, err := buildLeads(ports, nil, news)
		return metaContexts{leads: leads}, err
	}
	ads, err := buildAds(d.cfg.Meta, ports, d.cache, d.log)
	if err != nil {
		return metaContexts{}, err
	}
	stores := postgres.NewPlatformStores(d.platformDB)
	w.measuring.send = ads
	w.ads = &adsJobs{stores: stores, system: ads, clock: ports.clock, log: d.log, busyUntil: map[shared.TenantID]time.Time{}}
	leads, err := buildLeads(ports, inproc.NewLeadForms(ads), news)
	if err != nil {
		return metaContexts{}, err
	}
	w.leads = &leadJobs{stores: stores, system: leads, log: d.log}
	return metaContexts{leads: leads, ads: ads}, nil
}

// buildNotices wires the staff email of store page orders: the order read,
// the store's opted-in members through tenancy, and the SMTP mailer.
func buildNotices(db *postgres.DB, cache *redis.Client, mail *notify.SMTP, docs postgres.DocumentBox, adminOrigin string, log *slog.Logger) (*apporder.StaffNotices, error) {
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
		Repo: postgres.NewOrders(system.NewIDs(), docs), Workflows: inproc.NewOrderWorkflows(defaults, workflows),
		Audience: inproc.NewStaffRecipients(tenancy), Mail: mail, Tx: tx, AdminOrigin: adminOrigin,
	})
}

// buildChecker wires the daily check over the application role's
// connection. It needs only the order repository, the workflow versions
// and the store's defaults: none of them asks for a staff caller.
func buildChecker(db *postgres.DB, cache *redis.Client, docs postgres.DocumentBox, log *slog.Logger) (*appschedule.Checker, error) {
	tx, clock := postgres.NewTxManager(db), system.NewClock()
	defaults := apptenancy.NewDefaults(postgres.NewTenants(), tx)
	workflows := appworkflow.NewService(postgres.NewWorkflows(), tx, redis.NewCache(cache, log))
	alerts, err := apporder.NewAlertChecker(apporder.AlertDeps{
		Repo: postgres.NewOrders(system.NewIDs(), docs), Workflows: inproc.NewOrderWorkflows(defaults, workflows),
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
	// payments is the Asaas side; nil while ASAAS_ENABLED is off.
	payments *paymentJobs
	// shipping is the Melhor Envio side; nil while MELHOR_ENVIO_ENABLED is off.
	shipping *shippingJobs
	// ads and leads are the Meta side; nil while META_ENABLED is off.
	ads   *adsJobs
	leads *leadJobs
	// measuring sends and sweeps the measured orders' conversions; it runs
	// whatever META_ENABLED says (it then only sweeps).
	measuring *measuringJobs
	// campaigns is nil unless Campanhas de WhatsApp are served.
	campaigns *campaignJobs
	// billing is the billing loop; nil while BILLING_ENABLED is off.
	billing *billingJobs
	// checkouts expires the unpaid checkouts Asaas can't check (ADR 0046);
	// nil in tests that do not need it.
	checkouts *checkoutJobs
	clock     interface{ Now() time.Time }
	log       *slog.Logger
}

// loop runs the stores' loop and, with Asaas on, the Asaas jobs' loop
// beside it, until ctx ends: an Asaas outage slows only its own jobs, never
// a release or a staff email of the relay (security review of step 10.6,
// M2).
func (w worker) loop(ctx context.Context, daily, relayEvery time.Duration) error {
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return w.storesLoop(ctx, daily, relayEvery) })
	if w.payments != nil {
		g.Go(func() error { return w.payments.loop(ctx, relayEvery) })
	}
	if w.shipping != nil {
		g.Go(func() error { return w.shipping.loop(ctx, relayEvery) })
	}
	if w.ads != nil {
		g.Go(func() error { return w.ads.loop(ctx) })
	}
	if w.leads != nil {
		g.Go(func() error { return w.leads.loop(ctx, relayEvery) })
	}
	if w.measuring != nil {
		g.Go(func() error { return w.measuring.loop(ctx, relayEvery) })
	}
	if w.campaigns != nil {
		g.Go(func() error { return w.campaigns.loop(ctx, relayEvery) })
	}
	if w.billing != nil {
		g.Go(func() error { return w.billing.loop(ctx, relayEvery) })
	}
	err := g.Wait()
	w.log.Info("worker stopped")
	return err
}

// storesLoop runs both rounds now, then the daily round every daily and the
// relay round every relayEvery, until ctx ends. One goroutine: a slow round
// only delays the next, and never runs beside itself.
func (w worker) storesLoop(ctx context.Context, daily, relayEvery time.Duration) error {
	dailyTick, relayTick := time.NewTicker(daily), time.NewTicker(relayEvery)
	defer dailyTick.Stop()
	defer relayTick.Stop()
	w.round(ctx)
	w.relayRound(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-dailyTick.C:
			w.round(ctx)
		case <-relayTick.C:
			w.relayRound(ctx)
			w.checkoutRound(ctx)
		}
	}
}

// checkoutRound expires the unpaid checkouts the stores' loop owns.
func (w worker) checkoutRound(ctx context.Context) {
	if w.checkouts != nil {
		w.checkouts.round(ctx)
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
	return systemContext(ctx, w.log, tenant)
}

// systemContext is ctx with tenant's system principal, which sets that
// store's system scope, or false after logging why there is none.
func systemContext(ctx context.Context, log *slog.Logger, tenant shared.TenantID) (context.Context, bool) {
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		log.Error("system principal", "tenant", tenant.String(), "err", err)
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
