package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/notify"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// LeadsRoundDeadline ends a round of lead events Meta slows down; its stores
// wait for the next one.
const LeadsRoundDeadline = 5 * time.Minute

// errWorkerLeads is what a staff-only port of the leads context answers in
// the worker: a call would be a wiring bug.
var errWorkerLeads = fmt.Errorf("worker: the Interessados screens run in the API: %w", shared.ErrForbidden)

type noLeadCustomers struct{}

func (noLeadCustomers) ByPhone(context.Context, string) (appleads.Ref, bool, error) {
	return appleads.Ref{}, false, errWorkerLeads
}

type noLeadNames struct{}

func (noLeadNames) Members(context.Context, []shared.UserID) (map[shared.UserID]string, error) {
	return nil, errWorkerLeads
}

// buildLeads wires the leads context for the worker. The daily erasure runs
// whatever META_ENABLED says, since an Interessado kept from before the
// switch went off must still be erased on time (ADR 0043, the retention the
// privacy notice promises). forms is nil with Meta off: then no event is
// applied, and the events wait.
func buildLeads(p workerPorts, forms appleads.Forms, news appleads.News) (*appleads.Service, error) {
	d := appleads.Deps{
		Leads: postgres.NewLeads(p.ids), Plan: p.plan, Refs: postgres.NewLeadRefs(), Customers: noLeadCustomers{}, Names: noLeadNames{},
		WhatsApp: notify.NewWhatsAppLinks(), Store: inproc.NewLeadStore(p.defaults), Publisher: postgres.NewOutbox(),
		Cache: p.cache, Tx: p.tx, Clock: p.clock, IDs: p.ids, News: news,
	}
	if forms != nil {
		d.Forms, d.Events = forms, postgres.NewLeadEvents()
	}
	return appleads.NewService(d)
}

// buildLeadNotices wires the new Interessado e-mail: the lead read, the
// store's opted-in members through tenancy, and the SMTP mailer.
func buildLeadNotices(p workerPorts, mail appleads.StaffMailer, adminOrigin string) (*appleads.StaffNotices, error) {
	tenancy, err := apptenancy.NewNotices(apptenancy.Deps{
		Tenants: postgres.NewTenants(), Notices: postgres.NewMembers(),
		Users: inproc.NewTenancyUsers(appidentity.NewDirectory(postgres.NewUsers())), Tx: p.tx,
	})
	if err != nil {
		return nil, err
	}
	return appleads.NewStaffNotices(appleads.NoticeDeps{
		Leads: postgres.NewLeads(p.ids), Refs: postgres.NewLeadRefs(), Audience: inproc.NewLeadRecipients(tenancy),
		Mail: mail, Tx: p.tx, AdminOrigin: adminOrigin,
	})
}

// leadNotifier e-mails staff about a new Interessado (appleads.StaffNotices).
type leadNotifier interface {
	LeadArrived(ctx context.Context, e appleads.LeadArrived) error
}

// leadArrived hands leads.arrived to the staff notices; the store is the
// relay's scope, never a field of the payload.
func leadArrived(notices leadNotifier) relay.Handler {
	return func(ctx context.Context, payload json.RawMessage) error {
		if _, err := scopeStore(ctx); err != nil {
			return err
		}
		var e appleads.LeadArrived
		if err := json.Unmarshal(payload, &e); err != nil {
			return fmt.Errorf("decode leads.arrived: %w", err)
		}
		if e.Lead.IsZero() {
			return errors.New("leads.arrived names no lead")
		}
		return notices.LeadArrived(ctx, e)
	}
}

// leadEraser is the daily erasure as a purge (appleads.ForSystem).
type leadEraser struct {
	svc interface {
		AnonymizeDue(ctx context.Context) (int64, error)
	}
}

// Purge implements purger: the Interessados past RetentionMonths erased.
func (e leadEraser) Purge(ctx context.Context) (int64, error) { return e.svc.AnonymizeDue(ctx) }

// leadStoreList is the platform role's list of the stores with lead events
// to apply (adapter/postgres.PlatformStores).
type leadStoreList interface {
	WithLeadEventsToApply(ctx context.Context) ([]shared.TenantID, error)
}

// leadSystem applies one store's lead events (appleads.ForSystem).
type leadSystem interface {
	ApplyEvents(ctx context.Context) (appleads.ApplyResult, error)
}

// leadJobs is the worker's Interessados side with META_ENABLED on: every
// OUTBOX_INTERVAL the leadgen events Meta's webhook stored are read back from
// Meta at once, since Meta keeps a lead a limited time. It runs on a loop of
// its own; each store in its own system scope, one failing or panicking
// stopping no other. The logs name stores and counts, never a person.
type leadJobs struct {
	stores leadStoreList
	system leadSystem
	log    *slog.Logger
}

// loop applies the events now and then every relayEvery, until ctx ends.
func (j *leadJobs) loop(ctx context.Context, relayEvery time.Duration) error {
	tick := time.NewTicker(relayEvery)
	defer tick.Stop()
	j.round(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			j.round(ctx)
		}
	}
}

func (j *leadJobs) round(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, LeadsRoundDeadline)
	defer cancel()
	stores, err := j.stores.WithLeadEventsToApply(ctx)
	if err != nil {
		j.log.Error("list the stores with lead events", "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		j.apply(ctx, tenant)
	}
}

func (j *leadJobs) apply(ctx context.Context, tenant shared.TenantID) {
	defer func() {
		if r := recover(); r != nil {
			j.log.Error("lead events panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, j.log, tenant)
	if !ok {
		return
	}
	res, err := j.system.ApplyEvents(sctx)
	switch {
	case err != nil && !errors.Is(err, context.Canceled):
		j.log.Error("lead events", "tenant", tenant.String(), "err", err)
	case res.Applied+res.Failed+res.Waiting > 0:
		j.log.Info("lead events", "tenant", tenant.String(), "applied", res.Applied, "failed", res.Failed, "waiting", res.Waiting)
	}
}
