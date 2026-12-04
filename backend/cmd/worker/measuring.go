package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
)

// MeasuringRoundDeadline ends a round of conversions Meta slows down; its
// stores wait for the next one.
const MeasuringRoundDeadline = 5 * time.Minute

// measuringStoreList is the platform role's list of the stores with
// conversions to send or click ids to clear (adapter/postgres.PlatformStores).
type measuringStoreList interface {
	WithMeasuringWork(ctx context.Context, now time.Time) ([]postgres.MeasuringStore, error)
}

// conversionSender sends one store's queued conversions (appads.Service).
type conversionSender interface {
	SendConversions(ctx context.Context) (appads.SendResult, error)
}

// measuringSweeper drops what Meta would refuse and clears the click ids
// past their time (appads.Measuring).
type measuringSweeper interface {
	Sweep(ctx context.Context) (appads.SweepResult, error)
}

// measuringJobs is the worker's side of measuring the stores' Meta ads (ADR
// 0043, phase 4), on a loop of its own every OUTBOX_INTERVAL: with
// META_ENABLED on, each store's queued conversions go to Meta; whatever the
// switch says, the conversions Meta would refuse are dropped, erasing their
// user agent and IP, and the click ids past their 7 days are cleared. Each
// store runs in its own system scope; one failing or panicking stops no
// other. The logs hold the store and counts only, never a hash, an IP or a
// click id.
type measuringJobs struct {
	stores measuringStoreList
	// send is nil while META_ENABLED is off.
	send  conversionSender
	sweep measuringSweeper
	clock interface{ Now() time.Time }
	log   *slog.Logger
}

// loop runs a round now and then every relayEvery, until ctx ends.
func (j *measuringJobs) loop(ctx context.Context, relayEvery time.Duration) error {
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

func (j *measuringJobs) round(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, MeasuringRoundDeadline)
	defer cancel()
	stores, err := j.stores.WithMeasuringWork(ctx, j.clock.Now())
	if err != nil {
		j.log.Error("list the stores with measuring work", "err", err)
		return
	}
	for _, s := range stores {
		if ctx.Err() != nil {
			return
		}
		j.store(ctx, s)
	}
}

// store sends one active store's conversions, then sweeps it, suspended or
// not, as its system principal, logging a panic by its type only.
func (j *measuringJobs) store(ctx context.Context, s postgres.MeasuringStore) {
	tenant := s.Tenant
	defer func() {
		if r := recover(); r != nil {
			j.log.Error("measuring panicked", "tenant", tenant.String(), "panic", fmt.Sprintf("%T", r))
		}
	}()
	sctx, ok := systemContext(ctx, j.log, tenant)
	if !ok {
		return
	}
	if j.send != nil && s.Active {
		res, err := j.send.SendConversions(sctx)
		switch {
		case err != nil && !errors.Is(err, context.Canceled):
			j.log.Error("meta conversions", "tenant", tenant.String(), "err", err)
		case res.Sent+res.Dropped+res.Waiting > 0:
			j.log.Info("meta conversions", "tenant", tenant.String(), "sent", res.Sent, "dropped", res.Dropped, "waiting", res.Waiting)
		}
	}
	res, err := j.sweep.Sweep(sctx)
	switch {
	case err != nil && !errors.Is(err, context.Canceled):
		j.log.Error("measuring sweep", "tenant", tenant.String(), "err", err)
	case res.Dropped+res.Cleared > 0:
		j.log.Info("measuring sweep", "tenant", tenant.String(), "dropped", res.Dropped, "cleared", res.Cleared)
	}
}
