package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	"github.com/bergsantana/encomendo/backend/internal/adapter/secretbox"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// The Melhor Envio jobs' timing and bounds (ADR 0038, code design section
// 5.8).
const (
	// PollEvery is how often each store's open labels are read from Melhor
	// Envio: the safety net under the webhook, which is retried only five
	// times.
	PollEvery = 6 * time.Hour
	// RefreshEvery is how often each connection is checked for tokens about
	// to expire. The access token lives a month and the refresh window is a
	// week (shipping.RefreshWindow), so a day never misses it.
	RefreshEvery = 24 * time.Hour
	// The rounds' deadlines: a round that Melhor Envio slows down ends, and
	// its work waits for the next one.
	ApplyRoundDeadline   = 5 * time.Minute
	PollRoundDeadline    = 30 * time.Minute
	RefreshRoundDeadline = 30 * time.Minute
)

// shippingStoreList is the platform role's lists of the stores with Melhor
// Envio work (adapter/postgres.PlatformStores).
type shippingStoreList interface {
	WithTrackingEventsToApply(ctx context.Context) ([]shared.TenantID, error)
	WithLabelsToPoll(ctx context.Context) ([]shared.TenantID, error)
	WithConnectionsToRefresh(ctx context.Context, now time.Time) ([]shared.TenantID, error)
}

// shippingSystem is the shipping context's system use cases the jobs run
// (appshipping.ForSystem).
type shippingSystem interface {
	ApplyEvents(ctx context.Context, tenant shared.TenantID) (int, error)
	Poll(ctx context.Context, tenant shared.TenantID) (int, error)
	RefreshDue(ctx context.Context, tenant shared.TenantID) error
}

// shippingJobs is the worker's Melhor Envio side, built only when
// MELHOR_ENVIO_ENABLED is on. It runs on loops of its own, beside the daily
// check, the outbox relay and the Asaas jobs, so a Melhor Envio outage never
// holds up a release or a staff email. Every job runs per store, as that
// store's system principal, and one store failing or panicking stops no
// other:
//   - applyRound, every OUTBOX_INTERVAL: the tracking events the webhook
//     stored, which the use case confirms with Melhor Envio before they act
//     (security review of the design, M4);
//   - pollRound, every PollEvery: the open labels are read from Melhor Envio
//     itself, for the events a lost webhook never brought;
//   - refreshRound, every RefreshEvery: the connections whose tokens are
//     about to expire are renewed.
//
// Each round has a deadline, and each use case is safe to repeat. The logs
// name stores, counts and the use case's error, which holds no token or
// document (shipping.Secret and the masked refusals).
type shippingJobs struct {
	stores shippingStoreList
	system shippingSystem
	clock  interface{ Now() time.Time }
	log    *slog.Logger
}

// loop runs two loops beside each other until ctx ends: applying the stored
// events every relayEvery, and the slow jobs (poll, refresh) on their own
// tickers. A poll Melhor Envio slows down then never holds back the events
// that carry a post, and the hand-over they bring. Each loop runs its rounds
// at once when it starts.
func (j *shippingJobs) loop(ctx context.Context, relayEvery time.Duration) error {
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() error { return j.applyLoop(ctx, relayEvery) })
	g.Go(func() error { return j.slowLoop(ctx) })
	return g.Wait()
}

// applyLoop applies the stored tracking events every relayEvery.
func (j *shippingJobs) applyLoop(ctx context.Context, relayEvery time.Duration) error {
	tick := time.NewTicker(relayEvery)
	defer tick.Stop()
	j.applyRound(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			j.applyRound(ctx)
		}
	}
}

// slowLoop runs the poll and the token refresh, each on its own ticker. One
// goroutine: a slow poll only delays the next refresh, which waits a day.
func (j *shippingJobs) slowLoop(ctx context.Context) error {
	pollTick, refreshTick := time.NewTicker(PollEvery), time.NewTicker(RefreshEvery)
	defer pollTick.Stop()
	defer refreshTick.Stop()
	j.pollRound(ctx)
	j.refreshRound(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-pollTick.C:
			j.pollRound(ctx)
		case <-refreshTick.C:
			j.refreshRound(ctx)
		}
	}
}

// guard runs fn for tenant in its system scope, logging a panic by its type
// only (its value could hold a client's data) and an error unless the
// context ended.
func (j *shippingJobs) guard(ctx context.Context, what string, tenant shared.TenantID, fn func(ctx context.Context) error) {
	defer func() {
		if r := recover(); r != nil {
			j.log.Error(what+" panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, j.log, tenant)
	if !ok {
		return
	}
	if err := fn(sctx); err != nil && !errors.Is(err, context.Canceled) {
		j.log.Error(what, "tenant", tenant.String(), "err", err)
	}
}

// eachStore lists the stores with list within deadline and runs one use case
// for each, logging a failing list.
func (j *shippingJobs) eachStore(ctx context.Context, deadline time.Duration, what string,
	list func(ctx context.Context) ([]shared.TenantID, error), run func(ctx context.Context, tenant shared.TenantID) error,
) {
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	stores, err := list(ctx)
	if err != nil {
		j.log.Error("list the stores with "+what, "err", err)
		return
	}
	for _, tenant := range stores {
		if ctx.Err() != nil {
			return
		}
		j.guard(ctx, "melhor envio "+what, tenant, func(ctx context.Context) error { return run(ctx, tenant) })
	}
}

// applyRound applies the stored tracking events of every store that has any.
func (j *shippingJobs) applyRound(ctx context.Context) {
	j.eachStore(ctx, ApplyRoundDeadline, "tracking events", j.stores.WithTrackingEventsToApply,
		func(ctx context.Context, tenant shared.TenantID) error {
			n, err := j.system.ApplyEvents(ctx, tenant)
			if n > 0 {
				j.log.Info("melhor envio tracking events", "tenant", tenant.String(), "applied", n)
			}
			return err
		})
}

// pollRound reads the open labels of every store that has any.
func (j *shippingJobs) pollRound(ctx context.Context) {
	j.eachStore(ctx, PollRoundDeadline, "labels to poll", j.stores.WithLabelsToPoll,
		func(ctx context.Context, tenant shared.TenantID) error {
			n, err := j.system.Poll(ctx, tenant)
			if n > 0 {
				j.log.Info("melhor envio poll", "tenant", tenant.String(), "new_events", n)
			}
			return err
		})
}

// refreshRound renews the connections whose tokens are about to expire.
func (j *shippingJobs) refreshRound(ctx context.Context) {
	list := func(ctx context.Context) ([]shared.TenantID, error) {
		return j.stores.WithConnectionsToRefresh(ctx, j.clock.Now())
	}
	j.eachStore(ctx, RefreshRoundDeadline, "connections to refresh", list,
		func(ctx context.Context, tenant shared.TenantID) error { return j.system.RefreshDue(ctx, tenant) })
}

// buildShipping wires the shipping context for the worker over the Melhor
// Envio client and the token vault of cfg: it runs only the system use cases
// (appshipping.ForSystem). Only built when MELHOR_ENVIO_ENABLED is on.
func buildShipping(cfg config.Shipping, p workerPorts, cache *redis.Client, log *slog.Logger) (*appshipping.Service, error) {
	provider, err := melhorenvio.New(melhorenvio.Options{
		BaseURL: cfg.BaseURL, AuthorizeBaseURL: cfg.AuthorizeBaseURL, ClientID: cfg.ClientID, ClientSecret: cfg.ClientSecret,
		RedirectURL: cfg.RedirectURL, Contact: cfg.Contact, Log: log,
	})
	if err != nil {
		return nil, fmt.Errorf("melhor envio client: %w", err)
	}
	vault, err := secretbox.New(cfg.TokenKeys.Keys(), cfg.TokenKeys.CurrentID())
	if err != nil {
		return nil, fmt.Errorf("shipping token vault: %w", err)
	}
	budget, err := redis.NewProviderBudget(redis.NewRateLimiter(cache, p.clock, log))
	if err != nil {
		return nil, err
	}
	// NewService takes every port, Freights included, though the worker never
	// reads an order's frete: it only applies events, polls and refreshes.
	return appshipping.NewService(appshipping.Deps{
		Provider: provider, Vault: vault, Settings: postgres.NewShippingSettings(), Connections: postgres.NewShippingConnections(),
		Shipments: postgres.NewShippingShipments(p.ids), Events: postgres.NewShippingEvents(p.ids),
		StoreSource: postgres.NewShippingStoreSource(), StoreRules: postgres.NewShippingStoreRules(), Freights: postgres.NewShippingFreights(),
		ClientReads: postgres.NewShippingClientReads(), OAuth: redis.NewOAuthStates(cache), Budget: budget,
		Access: noStaffAccess{}, Secrets: auth.NewSecrets(), Tx: p.tx, Clock: p.clock, IDs: p.ids,
		Publisher: postgres.NewOutbox(), Cache: p.cache,
	})
}

// noStaffAccess stands for the OAuth callback's access check, which the
// worker never runs: connecting is a request of the API. A call would be a
// wiring bug, so it is refused rather than answered.
type noStaffAccess struct{}

func (noStaffAccess) AccessIn(context.Context, shared.TenantID, shared.UserID) (appshipping.Access, error) {
	return appshipping.Access{}, fmt.Errorf("worker: the connect callback runs in the API: %w", shared.ErrForbidden)
}
