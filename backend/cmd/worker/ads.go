package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// The Meta jobs' timing (ADR 0043, phase 2).
const (
	// AdsPollEvery is how often each store's ads are read from Meta: their
	// review, a change made in Ads Manager, the account's issue and the
	// results of yesterday and today. Ended ads are read once a day for a
	// week (appads.PollEndedEvery, appads.PollEndedFor).
	AdsPollEvery = time.Hour
	// AdsRoundDeadline ends a round Meta slows down; its stores wait for the
	// next one.
	AdsRoundDeadline = 45 * time.Minute
)

// adsStoreList is the platform role's list of the stores with ads to read
// (adapter/postgres.PlatformStores).
type adsStoreList interface {
	WithAdsToPoll(ctx context.Context, now time.Time) ([]shared.TenantID, error)
}

// adsSystem is the ads context's system use case (appads.ForSystem).
type adsSystem interface {
	Poll(ctx context.Context) (appads.PollResult, error)
}

// adsJobs is the worker's Meta side, built only when META_ENABLED is on. It
// runs on a loop of its own, so a slow Meta never holds up the relay or the
// daily check. Each store is read in its own system scope; one failing or
// panicking stops no other. A store Meta called busy is left alone until
// the wait Meta asked for has passed (busyUntil, touched by the loop's own
// goroutine only). The logs name stores and counts, never a token.
type adsJobs struct {
	stores    adsStoreList
	system    adsSystem
	clock     interface{ Now() time.Time }
	log       *slog.Logger
	busyUntil map[shared.TenantID]time.Time
}

// loop reads every store's ads now and then every AdsPollEvery, until ctx
// ends.
func (j *adsJobs) loop(ctx context.Context) error {
	tick := time.NewTicker(AdsPollEvery)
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

// round reads the ads of every store that has some, but those Meta asked to
// wait.
func (j *adsJobs) round(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, AdsRoundDeadline)
	defer cancel()
	stores, err := j.stores.WithAdsToPoll(ctx, j.clock.Now())
	if err != nil {
		j.log.Error("list the stores with ads to read", "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		if until, busy := j.busyUntil[tenant]; busy && j.clock.Now().Before(until) {
			continue
		}
		delete(j.busyUntil, tenant)
		j.poll(ctx, tenant)
	}
}

// poll reads one store's ads as its system principal, logging a panic by its
// type only.
func (j *adsJobs) poll(ctx context.Context, tenant shared.TenantID) {
	defer func() {
		if r := recover(); r != nil {
			j.log.Error("meta ads poll panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, j.log, tenant)
	if !ok {
		return
	}
	res, err := j.system.Poll(sctx)
	if res.RetryAfter > 0 {
		j.busyUntil[tenant] = j.clock.Now().Add(res.RetryAfter)
		j.log.Warn("meta asked to wait", "tenant", tenant.String(), "wait", res.RetryAfter.String())
	}
	switch {
	case err != nil && !errors.Is(err, context.Canceled):
		j.log.Error("meta ads poll", "tenant", tenant.String(), "err", err)
	case res.Read+res.Moved > 0:
		j.log.Info("meta ads poll", "tenant", tenant.String(), "read", res.Read, "moved", res.Moved, "ended", res.Ended)
	}
}

// buildAds wires the ads context for the worker over the Graph client and the
// token vault of cfg: it runs only the system poll (appads.ForSystem) and
// sends the measured orders' conversions (ADR 0043, phase 4). The
// ports of the staff use cases (the catalog, the store page, the photos,
// names, the OAuth callback) are never reached here and refuse if they were.
func buildAds(cfg config.Meta, p workerPorts, cache *redis.Client, log *slog.Logger) (*appads.Service, error) {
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
	return appads.NewService(appads.Deps{
		Connector: client, Publisher: client, Reporter: client, Locator: client, Leads: client,
		Conversions: client, Queue: postgres.NewConversionQueue(), TestEventCode: cfg.TestEventCode,
		Plan: p.plan, Vault: vault, Connections: postgres.NewMetaConnections(), Settings: postgres.NewAdsSettings(),
		OAuth:  redis.NewMetaOAuthStates(cache),
		Access: noAdsAccess{}, Ads: postgres.NewAds(), Catalog: noAdsCatalog{}, Store: adsZone{defaults: p.defaults},
		Photos: noAdsPhotos{}, Names: noAdsNames{}, Idempotency: postgres.NewIdempotency(), Cache: p.cache,
		Secrets: auth.NewSecrets(), IDs: p.ids, Tx: p.tx, Clock: p.clock,
	})
}

// errWorkerAds is what a staff-only port answers in the worker: a call
// would be a wiring bug.
var errWorkerAds = fmt.Errorf("worker: the ads screens run in the API: %w", shared.ErrForbidden)

type noAdsAccess struct{}

func (noAdsAccess) AccessIn(context.Context, shared.TenantID, shared.UserID) (appads.Access, error) {
	return appads.Access{}, errWorkerAds
}

type noAdsCatalog struct{}

func (noAdsCatalog) Targets(context.Context, []ads.Target) (map[shared.ID]appads.TargetFacts, error) {
	return nil, errWorkerAds
}

type noAdsPhotos struct{}

func (noAdsPhotos) Read(context.Context, string) ([]byte, error) { return nil, errWorkerAds }

func (noAdsPhotos) SignGet(context.Context, string, time.Duration) (string, time.Time, error) {
	return "", time.Time{}, errWorkerAds
}

type noAdsNames struct{}

func (noAdsNames) Members(context.Context, []shared.UserID) (map[shared.UserID]string, error) {
	return nil, errWorkerAds
}

// zoneReader reads the store's defaults (*apptenancy.Defaults).
type zoneReader interface {
	StoreDefaults(ctx context.Context) (apptenancy.StoreDefaultsView, error)
}

// adsZone is the worker's appads.Store: the store's time zone, which the
// poll needs to tell when a schedule is over; the page's facts and the
// city are the staff screens'.
type adsZone struct{ defaults zoneReader }

func (z adsZone) Facts(context.Context) (appads.StoreFacts, error) {
	return appads.StoreFacts{}, errWorkerAds
}

func (z adsZone) City(context.Context) (string, string, error) { return "", "", errWorkerAds }

func (z adsZone) Location(ctx context.Context) (*time.Location, error) {
	d, err := z.defaults.StoreDefaults(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the store's defaults: %w", err)
	}
	return d.TimeZone.Location()
}
