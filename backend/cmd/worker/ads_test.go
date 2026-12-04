package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// adsRecorder is a fake of the ads poll: it records the store of each
// call's scope, fails for storeA, panics for storeB and asks storeC to wait.
type adsRecorder struct {
	mu    sync.Mutex
	calls []shared.TenantID
}

func (r *adsRecorder) Poll(ctx context.Context) (appads.PollResult, error) {
	tenant := scopeOf(ctx)
	r.mu.Lock()
	r.calls = append(r.calls, tenant)
	r.mu.Unlock()
	switch tenant {
	case storeA:
		return appads.PollResult{}, errors.New("meta down")
	case storeB:
		panic("an ad of maria@example.com")
	case storeC:
		return appads.PollResult{Read: 2, RetryAfter: 30 * time.Minute}, nil
	}
	return appads.PollResult{Read: 1, Moved: 1}, nil
}

type adsStores struct {
	list  []shared.TenantID
	fail  error
	asked *time.Time
}

func (s adsStores) WithAdsToPoll(_ context.Context, now time.Time) ([]shared.TenantID, error) {
	if s.asked != nil {
		*s.asked = now
	}
	return s.list, s.fail
}

func TestAdsRound_EachStoreInItsOwnScopeAndBusyStoresWait(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	var asked time.Time
	r := &adsRecorder{}
	now := noon
	clock := &movingClock{t: &now}
	j := &adsJobs{
		stores: adsStores{list: []shared.TenantID{storeA, storeB, storeC}, asked: &asked}, system: r, clock: clock,
		log: slog.New(slog.NewTextHandler(&logs, nil)), busyUntil: map[shared.TenantID]time.Time{},
	}
	j.round(context.Background())
	if !slices.Equal(r.calls, []shared.TenantID{storeA, storeB, storeC}) || !asked.Equal(noon) {
		t.Fatalf("polled %v at %v: a failure or a panic stops no other store", r.calls, asked)
	}
	for _, want := range []string{`err="meta down"`, "panicked", "meta asked to wait", "tenant=" + storeC.String()} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), "maria@example.com") {
		t.Error("a panic's value was logged")
	}
	now = noon.Add(20 * time.Minute)
	j.round(context.Background())
	if got := r.calls[3:]; !slices.Equal(got, []shared.TenantID{storeA, storeB}) {
		t.Errorf("within Meta's wait the busy store was polled: %v", got)
	}
	now = noon.Add(31 * time.Minute)
	j.round(context.Background())
	if got := r.calls[5:]; !slices.Contains(got, storeC) {
		t.Errorf("after Meta's wait the store was not polled: %v", got)
	}
}

type movingClock struct{ t *time.Time }

func (c *movingClock) Now() time.Time { return *c.t }

func TestAdsRound_AFailingListIsLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := &adsRecorder{}
	j := &adsJobs{stores: adsStores{fail: errors.New("db down")}, system: r, clock: fixedClock(noon),
		log: slog.New(slog.NewTextHandler(&logs, nil)), busyUntil: map[shared.TenantID]time.Time{}}
	j.round(context.Background())
	if len(r.calls) != 0 || !strings.Contains(logs.String(), "db down") {
		t.Errorf("calls %v, logs %s", r.calls, logs.String())
	}
}

func TestAdsLoop_StopsWithItsContext(t *testing.T) {
	t.Parallel()
	r := &adsRecorder{}
	ctx, cancel := context.WithCancel(context.Background())
	j := &adsJobs{stores: adsStores{list: []shared.TenantID{storeQuiet}}, system: r, clock: fixedClock(noon),
		log: slog.New(slog.DiscardHandler), busyUntil: map[shared.TenantID]time.Time{}}
	done := make(chan error, 1)
	go func() { done <- j.loop(ctx) }()
	deadline := time.After(5 * time.Second)
	for r.count() == 0 {
		select {
		case <-deadline:
			cancel()
			t.Fatal("the loop never ran its first round")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("loop: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not stop with its context")
	}
}

// storeQuiet is a store whose poll reads and moves one ad.
var storeQuiet = shared.TenantID(shared.NewV7(1, [10]byte{9}))

func (r *adsRecorder) count() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.calls) }

// The worker's ads context runs only the poll: every staff-only port
// refuses, and a bad setting fails the start.
func TestBuildAds_WorkerPorts(t *testing.T) {
	t.Parallel()
	if _, err := buildAds(config.Meta{GraphBaseURL: "nonsense"}, workerPorts{}, nil, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("a bad Graph URL was accepted")
	}
	ctx := context.Background()
	refusals := []error{}
	_, err := noAdsAccess{}.AccessIn(ctx, shared.TenantID{}, shared.UserID{})
	refusals = append(refusals, err)
	_, err = noAdsCatalog{}.Targets(ctx, nil)
	refusals = append(refusals, err)
	_, err = noAdsPhotos{}.Read(ctx, "k")
	refusals = append(refusals, err)
	_, _, err = noAdsPhotos{}.SignGet(ctx, "k", time.Minute)
	refusals = append(refusals, err)
	_, err = noAdsNames{}.Members(ctx, nil)
	refusals = append(refusals, err)
	_, err = adsZone{}.Facts(ctx)
	refusals = append(refusals, err)
	_, _, err = adsZone{}.City(ctx)
	refusals = append(refusals, err)
	for i, err := range refusals {
		if !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("port %d: %v", i, err)
		}
	}
}
