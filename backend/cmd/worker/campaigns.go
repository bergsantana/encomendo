package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// CampaignsRoundDeadline ends a round of WhatsApp events and sends Meta
// slows down; its stores wait for the next one.
const CampaignsRoundDeadline = 5 * time.Minute

// errWorkerCampaigns is what a staff-only port of the campaigns context
// answers in the worker: a call would be a wiring bug.
var errWorkerCampaigns = fmt.Errorf("worker: the campaigns screens run in the API: %w", shared.ErrForbidden)

type noCampaignsAccess struct{}

func (noCampaignsAccess) MayConnect(context.Context, shared.TenantID, shared.UserID) (bool, error) {
	return false, errWorkerCampaigns
}

type noCampaignsCatalog struct{}

func (noCampaignsCatalog) Targets(context.Context, []ads.Target) (map[shared.ID]appcampaigns.TargetFacts, error) {
	return nil, errWorkerCampaigns
}

// noVault is the worker's vault with META_ENABLED off: nothing is sealed or
// opened then, and the erasure needs no token.
type noVault struct{}

func (noVault) Seal([]byte, []byte) ([]byte, string, error) { return nil, "", errWorkerCampaigns }

func (noVault) Open([]byte, string, []byte) ([]byte, error) { return nil, errWorkerCampaigns }

// buildCampaigns wires the campaigns context for the worker. It is built
// whatever META_ENABLED says: the erasure of the recipients' numbers 30 days
// after a campaign ends must run on time, and the Interessados' erasure
// closes their aceites. Meta's WhatsApp is reached only while campaigns are
// served (ADR 0043, phase 5).
func buildCampaigns(cfg config.Meta, p workerPorts, cache *redis.Client, log *slog.Logger) (*appcampaigns.Service, error) {
	cents := cfg.WhatsAppRateCents
	if cents <= 0 {
		// META_ENABLED off reads no setting: the erasure still needs a rate.
		cents = config.DefaultWhatsAppRateCents
	}
	rate, err := shared.NewMoney(cents, "BRL")
	if err != nil {
		return nil, err
	}
	d := appcampaigns.Deps{
		Config: appcampaigns.Config{AppID: cfg.AppID, ConfigID: cfg.WhatsAppConfigID, APIVersion: cfg.APIVersion, Rate: rate},
		Plan:   p.plan, StorePlan: p.plan, Vault: noVault{}, Accounts: postgres.NewWhatsAppAccounts(), Consents: postgres.NewConsents(),
		Templates: postgres.NewMessageTemplates(), Campaigns: postgres.NewCampaigns(), Recipients: postgres.NewCampaignRecipients(p.ids),
		Audience: postgres.NewCampaignAudience(), Events: postgres.NewWhatsAppEvents(),
		Store: inproc.NewCampaignsStore(p.defaults, nil), Cache: p.cache, IDs: p.ids, Tx: p.tx, Clock: p.clock,
	}
	if !cfg.CampaignsServed() {
		return appcampaigns.NewService(d)
	}
	client, err := meta.New(meta.Options{
		GraphBaseURL: cfg.GraphBaseURL, DialogBaseURL: cfg.DialogBaseURL, APIVersion: cfg.APIVersion, AppID: cfg.AppID,
		AppSecret: cfg.AppSecret, LoginConfigID: cfg.LoginConfigID, RedirectURL: cfg.RedirectURL, Log: log,
	})
	if err != nil {
		return nil, fmt.Errorf("meta client: %w", err)
	}
	vault, err := secretbox.New(cfg.TokenKeys.Keys(), cfg.TokenKeys.CurrentID())
	if err != nil {
		return nil, fmt.Errorf("meta token keys: %w", err)
	}
	d.WhatsApp, d.Vault, d.States = meta.NewWhatsApp(client), vault, redis.NewWhatsAppSignupStates(cache)
	d.Access, d.Catalog, d.People, d.Names = noCampaignsAccess{}, noCampaignsCatalog{}, postgres.NewCampaignPeople(), noLeadNames{}
	d.Idempotency, d.Secrets = postgres.NewIdempotency(), auth.NewSecrets()
	return appcampaigns.NewService(d)
}

// addCampaigns builds the campaigns context and, while campaigns are
// served, gives w its loop.
func addCampaigns(d workerDeps, ports workerPorts, w *worker) (*appcampaigns.Service, error) {
	campaigns, err := buildCampaigns(d.cfg.Meta, ports, d.cache, d.log)
	if err != nil {
		return nil, err
	}
	w.campaigns = &campaignJobs{
		stores: postgres.NewPlatformStores(d.platformDB), system: campaigns, clock: ports.clock, log: d.log,
		events: d.cfg.Meta.Enabled, send: d.cfg.Meta.CampaignsServed(),
	}
	return campaigns, nil
}

// accountRefresher is the daily read of each store's WhatsApp account from
// Meta, run with the purges (a purger that erases nothing).
type accountRefresher struct {
	svc interface {
		RefreshAccount(ctx context.Context) error
	}
}

// Purge implements purger.
func (r accountRefresher) Purge(ctx context.Context) (int64, error) {
	return 0, r.svc.RefreshAccount(ctx)
}

// campaignStoreList is the platform role's list of the stores with WhatsApp
// events to apply, a campaign to send or recipients to erase
// (adapter/postgres.PlatformStores).
type campaignStoreList interface {
	WithWhatsAppEventsToApply(ctx context.Context) ([]shared.TenantID, error)
	WithCampaignsToSend(ctx context.Context, now time.Time) ([]shared.TenantID, error)
	WithRecipientsToErase(ctx context.Context, before time.Time) ([]shared.TenantID, error)
	WithCampaignsToCancel(ctx context.Context, before time.Time) ([]shared.TenantID, error)
}

// campaignSystem applies one store's events and sends its campaign
// (appcampaigns.ForSystem).
type campaignSystem interface {
	ApplyEvents(ctx context.Context) (appcampaigns.ApplyResult, error)
	SendDue(ctx context.Context) (appcampaigns.SendResult, error)
	EraseRecipients(ctx context.Context) (int64, error)
	CancelStalled(ctx context.Context) (bool, error)
}

// campaignJobs is the worker's Campanhas de WhatsApp side, on a loop of its
// own every OUTBOX_INTERVAL:
//   - with META_ENABLED on, the WhatsApp events Meta's webhook stored are
//     applied (statuses, reviews, stops, quality), served or not, so a
//     "Parar" always closes its aceite;
//   - while campaigns are served, each store's sending campaign goes on as
//     far as its hours and Meta's limit allow;
//   - whatever the switches and the store's state say, a campaign that made
//     no progress for 30 days is cancelled, so its people reach the erasure;
//   - whatever the switches and the store's state say, the numbers and
//     first names of the people of campaigns that ended 30 days ago are
//     erased, a suspended store's included.
//
// Each store runs in its own system scope; one failing or panicking stops
// no other. The logs hold stores and counts, never a number.
type campaignJobs struct {
	stores campaignStoreList
	system campaignSystem
	clock  interface{ Now() time.Time }
	log    *slog.Logger
	// events and send are the two switches above.
	events, send bool
}

// loop runs a round now and then every relayEvery, until ctx ends.
func (j *campaignJobs) loop(ctx context.Context, relayEvery time.Duration) error {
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

// round applies the events first, so a stop reaches its aceite before the
// sender checks it, then sends, then cancels the stalled campaigns, then
// erases.
func (j *campaignJobs) round(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, CampaignsRoundDeadline)
	defer cancel()
	if j.events {
		j.each(ctx, "whatsapp events", j.stores.WithWhatsAppEventsToApply, func(ctx context.Context) (string, error) {
			res, err := j.system.ApplyEvents(ctx)
			return fmt.Sprintf("applied=%d failed=%d", res.Applied, res.Failed), err
		})
	}
	if j.send {
		j.each(ctx, "campaign send", func(ctx context.Context) ([]shared.TenantID, error) {
			return j.stores.WithCampaignsToSend(ctx, j.clock.Now())
		}, func(ctx context.Context) (string, error) {
			res, err := j.system.SendDue(ctx)
			return fmt.Sprintf("sent=%d failed=%d skipped=%d held=%s", res.Sent, res.Failed, res.Skipped, res.Held), err
		})
	}
	j.each(ctx, "campaign stalled", func(ctx context.Context) ([]shared.TenantID, error) {
		return j.stores.WithCampaignsToCancel(ctx, j.clock.Now().Add(-campaigns.StalledAfter))
	}, func(ctx context.Context) (string, error) {
		cancelled, err := j.system.CancelStalled(ctx)
		return fmt.Sprintf("cancelled=%t", cancelled), err
	})
	j.each(ctx, "campaign recipients erased", func(ctx context.Context) ([]shared.TenantID, error) {
		return j.stores.WithRecipientsToErase(ctx, j.clock.Now().Add(-campaigns.RecipientsKeptFor))
	}, func(ctx context.Context) (string, error) {
		n, err := j.system.EraseRecipients(ctx)
		return fmt.Sprintf("erased=%d", n), err
	})
}

// each runs do for every store list names, each in its own system scope.
func (j *campaignJobs) each(ctx context.Context, what string, list func(context.Context) ([]shared.TenantID, error), do func(context.Context) (string, error)) {
	stores, err := list(ctx)
	if err != nil {
		j.log.Error("list the stores", "what", what, "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		j.one(ctx, what, tenant, do)
	}
}

func (j *campaignJobs) one(ctx context.Context, what string, tenant shared.TenantID, do func(context.Context) (string, error)) {
	defer func() {
		if r := recover(); r != nil {
			j.log.Error(what+" panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, j.log, tenant)
	if !ok {
		return
	}
	counts, err := do(sctx)
	if err != nil && !errors.Is(err, context.Canceled) {
		j.log.Error(what, "tenant", tenant.String(), "err", err)
		return
	}
	j.log.Info(what, "tenant", tenant.String(), "counts", counts)
}
