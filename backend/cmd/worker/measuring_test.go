package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type measuringList struct{ stores []postgres.MeasuringStore }

func (l measuringList) WithMeasuringWork(context.Context, time.Time) ([]postgres.MeasuringStore, error) {
	return l.stores, nil
}

// measuringSpy records the scopes it ran in.
type measuringSpy struct {
	sent, swept []shared.TenantID
	err         error
}

func (s *measuringSpy) SendConversions(ctx context.Context) (appads.SendResult, error) {
	sc := appshared.ScopeFrom(ctx)
	if !sc.System {
		return appads.SendResult{}, errors.New("not a system scope")
	}
	s.sent = append(s.sent, sc.TenantID)
	return appads.SendResult{Sent: 1}, s.err
}

func (s *measuringSpy) Sweep(ctx context.Context) (appads.SweepResult, error) {
	sc := appshared.ScopeFrom(ctx)
	s.swept = append(s.swept, sc.TenantID)
	if s.err != nil {
		panic("boom") // one store failing stops no other
	}
	return appads.SweepResult{}, nil
}

func TestMeasuringJobs_EachStoreInItsSystemScope(t *testing.T) {
	t.Parallel()
	a, b := shared.TenantID{0x01}, shared.TenantID{0x02}
	spy := &measuringSpy{}
	var logs bytes.Buffer
	j := &measuringJobs{stores: measuringList{[]postgres.MeasuringStore{{Tenant: a, Active: true}, {Tenant: b, Active: true}}}, send: spy, sweep: spy, clock: fixedClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)),
		log: slog.New(slog.NewTextHandler(&logs, nil))}
	j.round(context.Background())
	if len(spy.sent) != 2 || len(spy.swept) != 2 || spy.sent[0] != a || spy.swept[1] != b {
		t.Errorf("sent %v, swept %v", spy.sent, spy.swept)
	}

	// META_ENABLED off: only the sweep runs; a panic is logged by type.
	off := &measuringSpy{err: errors.New("x")}
	logs.Reset()
	j = &measuringJobs{stores: measuringList{[]postgres.MeasuringStore{{Tenant: a, Active: true}, {Tenant: b}}}, sweep: off, clock: fixedClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)),
		log: slog.New(slog.NewTextHandler(&logs, nil))}
	j.round(context.Background())
	if len(off.sent) != 0 || len(off.swept) != 2 || !strings.Contains(logs.String(), "measuring panicked") || strings.Contains(logs.String(), "boom") {
		t.Errorf("off: sent %v, swept %v, logs %s", off.sent, off.swept, logs.String())
	}

	// A suspended store sends nothing, but is swept: nothing personal
	// outlives its week.
	spy = &measuringSpy{}
	j = &measuringJobs{stores: measuringList{[]postgres.MeasuringStore{{Tenant: a}}}, send: spy, sweep: spy,
		clock: fixedClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)), log: slog.New(slog.DiscardHandler)}
	j.round(context.Background())
	if len(spy.sent) != 0 || len(spy.swept) != 1 {
		t.Errorf("suspended: sent %v, swept %v", spy.sent, spy.swept)
	}
}
