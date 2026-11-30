package relay_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/app/relay/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type harness struct {
	store *fake.Store
	clock *sharedfake.Clock
	ids   *sharedfake.IDs
	seen  []string
	fail  error
	// panicOn is a payload the handler panics on.
	panicOn string
	// deadline is the last hand-over's deadline, from now.
	deadline time.Duration
	// cancel, when set, is called by the handler before it succeeds.
	cancel context.CancelFunc
	svc    *relay.Service
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	clock := sharedfake.NewClock(start)
	h := &harness{store: fake.NewStore(), clock: clock, ids: sharedfake.NewIDs(clock)}
	svc, err := relay.NewService(h.store, sharedfake.NewTxManager(), clock, map[string]relay.Handler{
		"order.created": func(ctx context.Context, payload json.RawMessage) error {
			if d, ok := ctx.Deadline(); ok {
				h.deadline = time.Until(d)
			}
			if string(payload) == h.panicOn {
				panic("smtp: ana@loja.com.br") // the stored text must not carry it
			}
			h.seen = append(h.seen, string(payload))
			if h.cancel != nil {
				h.cancel()
			}
			return h.fail
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	h.svc = svc
	return h
}

func (h *harness) store1(t *testing.T) shared.TenantID {
	t.Helper()
	return shared.TenantID(h.ids.NewID())
}

func asSystem(t *testing.T, tenant shared.TenantID) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestDrain_HandsOverTheStoresDueEventsOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a, b := h.store1(t), h.store1(t)
	first := h.store.Add(a, "order.created", `{"n":1}`)
	unread := h.store.Add(a, "order.advanced", `{}`)
	h.store.Add(b, "order.created", `{"n":"b"}`)
	held := h.store.Add(a, "order.created", `{"n":2}`)
	h.store.Lock(held)

	d, err := h.svc.Drain(asSystem(t, a))
	if err != nil {
		t.Fatal(err)
	}
	if d.Published != 1 || d.Skipped != 1 || d.Retried != 0 || len(h.seen) != 1 || h.seen[0] != `{"n":1}` {
		t.Errorf("drained %+v, seen %v; want store A's one created event handed over, the other marked unread", d, h.seen)
	}
	for _, id := range []int64{first, unread} {
		if r, _ := h.store.Row(id); !r.PublishedAt.Equal(start) {
			t.Errorf("event %d: published at %v, want %v", id, r.PublishedAt, start)
		}
	}
	if r, _ := h.store.Row(held); !r.PublishedAt.IsZero() {
		t.Error("an event another transaction holds was handed over")
	}
}

func TestDrain_RetriesWithBackoffThenFails(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	id := h.store.Add(a, "order.created", `{}`)
	h.fail = errors.New("smtp down: ana@loja.com.br") // the stored text must not carry it

	for attempt := 1; attempt < relay.MaxAttempts; attempt++ {
		d, err := h.svc.Drain(asSystem(t, a))
		if err != nil || d.Retried != 1 || len(d.Errors) != 1 {
			t.Fatalf("attempt %d: %+v (err %v)", attempt, d, err)
		}
		r, _ := h.store.Row(id)
		if r.Event.Attempts != attempt || !r.NextAt.Equal(h.clock.Now().Add(relay.Backoff(attempt))) || r.LastError != "the handler failed" {
			t.Fatalf("attempt %d: row %+v", attempt, r)
		}
		if d, _ := h.svc.Drain(asSystem(t, a)); d.Retried != 0 {
			t.Fatalf("attempt %d: retried before its time", attempt)
		}
		h.clock.Advance(relay.Backoff(attempt))
	}
	d, err := h.svc.Drain(asSystem(t, a))
	if err != nil || d.Failed != 1 {
		t.Fatalf("last attempt: %+v (err %v)", d, err)
	}
	if r, _ := h.store.Row(id); r.FailedAt.IsZero() || r.Event.Attempts != relay.MaxAttempts {
		t.Errorf("row after the last attempt = %+v, want failed", r)
	}
	h.clock.Advance(relay.MaxBackoff)
	if d, _ := h.svc.Drain(asSystem(t, a)); d.Failed+d.Retried+d.Published != 0 {
		t.Errorf("a failed event was handed over again: %+v", d)
	}
}

func TestBackoff_DoublesUpToAnHour(t *testing.T) {
	t.Parallel()
	for attempts, want := range map[int]time.Duration{1: time.Minute, 2: 2 * time.Minute, 3: 4 * time.Minute, 7: time.Hour, 9: time.Hour} {
		if got := relay.Backoff(attempts); got != want {
			t.Errorf("Backoff(%d) = %v, want %v", attempts, got, want)
		}
	}
}

func TestDrain_BatchesUpToTheLimit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	for i := range relay.BatchSize*relay.MaxBatches + 3 {
		h.store.Add(a, "order.created", fmt.Sprintf(`{"n":%d}`, i))
	}
	d, err := h.svc.Drain(asSystem(t, a))
	if err != nil || d.Published != relay.BatchSize*relay.MaxBatches {
		t.Fatalf("first round = %+v (err %v), want %d", d, err, relay.BatchSize*relay.MaxBatches)
	}
	if d, _ := h.svc.Drain(asSystem(t, a)); d.Published != 3 {
		t.Errorf("second round published %d, want the 3 left", d.Published)
	}
}

func TestDrain_AFailedHandOverEndsTheStoresRound(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	for i := range 3 * relay.BatchSize {
		h.store.Add(a, "order.created", fmt.Sprintf(`{"n":%d}`, i))
	}
	h.fail = errors.New("smtp down")
	d, err := h.svc.Drain(asSystem(t, a))
	if err != nil || d.Retried != relay.BatchSize || len(h.seen) != relay.BatchSize {
		t.Errorf("drained %+v (err %v), seen %d; want one batch, all of it, then the round over", d, err, len(h.seen))
	}
}

func TestDrain_AStoreFailureLeavesTheEventLeased(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	id := h.store.Add(a, "order.created", `{}`)
	h.store.Fail("MarkPublished", errors.New("db down"))
	if _, err := h.svc.Drain(asSystem(t, a)); err == nil {
		t.Fatal("Drain hid the outbox's failure")
	}
	r, _ := h.store.Row(id)
	if !r.PublishedAt.IsZero() || r.Event.Attempts != 1 || !r.NextAt.Equal(start.Add(relay.Lease)) {
		t.Errorf("row = %+v, want it unpublished, the claim's attempt counted, leased until %v", r, start.Add(relay.Lease))
	}
	h.store.Fail("MarkPublished", nil)
	if d, _ := h.svc.Drain(asSystem(t, a)); d.Published != 0 {
		t.Error("a leased event was handed over again before its lease ended")
	}
	h.clock.Advance(relay.Lease)
	if d, err := h.svc.Drain(asSystem(t, a)); err != nil || d.Published != 1 {
		t.Errorf("after the lease: %+v (err %v), want the event handed over again", d, err)
	}
}

func TestDrain_APanickingHandlerFailsOnlyItsEvent(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	before := h.store.Add(a, "order.created", `{"n":1}`)
	bad := h.store.Add(a, "order.created", `{"n":"bad"}`)
	after := h.store.Add(a, "order.created", `{"n":3}`)
	h.panicOn = `{"n":"bad"}`

	d, err := h.svc.Drain(asSystem(t, a))
	if err != nil || d.Published != 2 || d.Retried != 1 || len(d.Errors) != 1 {
		t.Fatalf("drained %+v (err %v), want two published and the panicking one retried", d, err)
	}
	for _, id := range []int64{before, after} {
		if r, _ := h.store.Row(id); r.PublishedAt.IsZero() {
			t.Errorf("event %d was not published", id)
		}
	}
	r, _ := h.store.Row(bad)
	if r.Event.Attempts != 1 || !r.NextAt.Equal(start.Add(relay.Backoff(1))) || r.LastError != "the handler failed" {
		t.Errorf("panicking event = %+v, want one attempt, a retry and no panic text", r)
	}
	if got := d.Errors[0].Err.Error(); strings.Contains(got, "ana@") {
		t.Errorf("the panic's value reached the error: %q", got)
	}
	if d, _ := h.svc.Drain(asSystem(t, a)); d.Published != 0 {
		t.Errorf("a published event was handed over again: %+v", d)
	}
}

func TestDrain_EachHandOverHasADeadline(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	h.store.Add(a, "order.created", `{}`)
	if _, err := h.svc.Drain(asSystem(t, a)); err != nil {
		t.Fatal(err)
	}
	if h.deadline <= 0 || h.deadline > relay.HandlerTimeout {
		t.Errorf("handler deadline in %v, want within %v", h.deadline, relay.HandlerTimeout)
	}
}

func TestDrain_AnEventThatNeverGotMarkedIsGivenUpUnrun(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	// MaxAttempts claims, none marked: each killed the worker.
	h.store.Put(fake.Row{Tenant: a, Event: relay.Event{ID: 1, Name: "order.created", Payload: []byte(`{}`), Attempts: relay.MaxAttempts}})
	d, err := h.svc.Drain(asSystem(t, a))
	if err != nil || d.Failed != 1 || len(h.seen) != 0 {
		t.Fatalf("drained %+v (err %v), seen %v; want it failed without running", d, err, h.seen)
	}
	if r, _ := h.store.Row(1); r.FailedAt.IsZero() || r.Event.Attempts != relay.MaxAttempts+1 {
		t.Errorf("row = %+v, want failed", r)
	}
}

func TestDrain_ShutdownStillMarksWhatWentOut(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a := h.store1(t)
	sent := h.store.Add(a, "order.created", `{"n":1}`)
	left := h.store.Add(a, "order.created", `{"n":2}`)
	ctx, cancel := context.WithCancel(asSystem(t, a))
	defer cancel()
	h.cancel = cancel // the worker is told to stop while the first email goes out

	if _, err := h.svc.Drain(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the shutdown", err)
	}
	if r, _ := h.store.Row(sent); r.PublishedAt.IsZero() {
		t.Error("the event whose email went out was not marked, so it would go out again")
	}
	if r, _ := h.store.Row(left); !r.PublishedAt.IsZero() || len(h.seen) != 1 {
		t.Errorf("row = %+v, seen %v; want the second left for after the lease", r, h.seen)
	}
}

func TestLease_OutlastsAWholeBatch(t *testing.T) {
	t.Parallel()
	if worst := relay.BatchSize * (relay.HandlerTimeout + relay.MarkTimeout); relay.Lease <= worst {
		t.Errorf("Lease %v, want more than a batch's worst case %v, or a second worker sends the same email", relay.Lease, worst)
	}
}

func TestDrainAndPurge_OnlyASystemScope(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	staff, err := shared.NewBackofficePrincipal(shared.UserID(h.ids.NewID()), h.store1(t), shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	for name, ctx := range map[string]context.Context{
		"nobody": context.Background(), "staff": authz.WithPrincipal(context.Background(), staff),
	} {
		if _, err := h.svc.Drain(ctx); err == nil {
			t.Errorf("Drain as %s: no error", name)
		}
		if _, err := h.svc.Purge(ctx); err == nil {
			t.Errorf("Purge as %s: no error", name)
		}
	}
}

func TestPurge_DeletesOnlyOldPublishedEventsOfTheStore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	a, b := h.store1(t), h.store1(t)
	old := start.Add(-relay.Retention - time.Hour)
	recent := start.Add(-relay.Retention + time.Hour)
	h.store.Put(fake.Row{Tenant: a, Event: relay.Event{ID: 1, Name: "x"}, PublishedAt: old})
	h.store.Put(fake.Row{Tenant: a, Event: relay.Event{ID: 2, Name: "x"}, PublishedAt: recent})
	h.store.Put(fake.Row{Tenant: a, Event: relay.Event{ID: 3, Name: "x"}})
	h.store.Put(fake.Row{Tenant: b, Event: relay.Event{ID: 4, Name: "x"}, PublishedAt: old})
	n, err := h.svc.Purge(asSystem(t, a))
	if err != nil || n != 1 {
		t.Fatalf("purged %d (err %v), want 1", n, err)
	}
	for id, kept := range map[int64]bool{1: false, 2: true, 3: true, 4: true} {
		if _, ok := h.store.Row(id); ok != kept {
			t.Errorf("event %d kept = %v, want %v", id, ok, kept)
		}
	}
}

func TestNewService_RefusesMissingParts(t *testing.T) {
	t.Parallel()
	tx, clock := sharedfake.NewTxManager(), sharedfake.NewClock(start)
	if _, err := relay.NewService(nil, tx, clock, nil); err == nil {
		t.Error("no store accepted")
	}
	if _, err := relay.NewService(fake.NewStore(), tx, clock, map[string]relay.Handler{"": nil}); err == nil {
		t.Error("a nameless handler accepted")
	}
}
