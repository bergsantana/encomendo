package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// shippingRecorder is a fake of the shipping use cases the jobs run: it
// records each call with the store of its scope, fails for the stores in
// fail and panics for the store in panics.
type shippingRecorder struct {
	mu     sync.Mutex
	calls  []call
	fail   map[shared.TenantID]bool
	panics shared.TenantID
	count  int
	// holdPoll, when set, makes Poll wait until it is closed or its context
	// ends: a poll Melhor Envio slows down.
	holdPoll chan struct{}
}

func newShippingRecorder() *shippingRecorder {
	return &shippingRecorder{fail: map[shared.TenantID]bool{}}
}

func (r *shippingRecorder) do(ctx context.Context, what string, tenant shared.TenantID) (int, error) {
	r.mu.Lock()
	r.calls = append(r.calls, call{scope: scopeOf(ctx), tenant: tenant, what: what})
	r.mu.Unlock()
	if tenant == r.panics && !tenant.IsZero() {
		panic("a label for maria@example.com, CPF 123.456.789-09")
	}
	if r.fail[tenant] {
		return 0, errors.New("melhor envio down")
	}
	return r.count, nil
}

func scopeOf(ctx context.Context) shared.TenantID {
	tenant, err := scopeStore(ctx)
	if err != nil {
		return shared.TenantID{}
	}
	return tenant
}

func (r *shippingRecorder) ApplyEvents(ctx context.Context, tenant shared.TenantID) (int, error) {
	return r.do(ctx, "apply", tenant)
}

func (r *shippingRecorder) Poll(ctx context.Context, tenant shared.TenantID) (int, error) {
	n, err := r.do(ctx, "poll", tenant)
	if r.holdPoll != nil {
		select {
		case <-r.holdPoll:
		case <-ctx.Done():
		}
	}
	return n, err
}

func (r *shippingRecorder) RefreshDue(ctx context.Context, tenant shared.TenantID) error {
	_, err := r.do(ctx, "refresh", tenant)
	return err
}

func (r *shippingRecorder) seen(what string) []call {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []call
	for _, c := range r.calls {
		if c.what == what {
			out = append(out, c)
		}
	}
	return out
}

// shippingStores is a fake shippingStoreList.
type shippingStores struct {
	events, labels, refresh []shared.TenantID
	fail                    error
	refreshedAt             *time.Time
}

func (s shippingStores) WithTrackingEventsToApply(context.Context) ([]shared.TenantID, error) {
	return s.events, s.fail
}

func (s shippingStores) WithLabelsToPoll(context.Context) ([]shared.TenantID, error) {
	return s.labels, s.fail
}

func (s shippingStores) WithConnectionsToRefresh(_ context.Context, now time.Time) ([]shared.TenantID, error) {
	if s.refreshedAt != nil {
		*s.refreshedAt = now
	}
	return s.refresh, s.fail
}

func newShippingJobs(stores shippingStores, r *shippingRecorder, logs io.Writer) *shippingJobs {
	return &shippingJobs{stores: stores, system: r, clock: fixedClock(noon), log: slog.New(slog.NewTextHandler(logs, nil))}
}

func TestShippingRounds_EachStoreInItsOwnScope(t *testing.T) {
	t.Parallel()
	stores := []shared.TenantID{storeA, storeB, storeC}
	for _, c := range []struct {
		what  string
		stub  shippingStores
		round func(*shippingJobs, context.Context)
	}{
		{"apply", shippingStores{events: stores}, (*shippingJobs).applyRound},
		{"poll", shippingStores{labels: stores}, (*shippingJobs).pollRound},
		{"refresh", shippingStores{refresh: stores}, (*shippingJobs).refreshRound},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			var logs bytes.Buffer
			r := newShippingRecorder()
			r.fail[storeA] = true
			r.panics = storeB
			r.count = 2
			c.round(newShippingJobs(c.stub, r, &logs), context.Background())
			if got := tenantsOf(r.seen(c.what)); !slices.Equal(got, stores) {
				t.Errorf("ran for %v, want a, b and c: a failure or a panic stops no other store", got)
			}
			for _, want := range []string{"panicked", "err=\"melhor envio down\"", "tenant=" + storeA.String(), "tenant=" + storeB.String()} {
				if !strings.Contains(logs.String(), want) {
					t.Errorf("the logs lack %q: %s", want, logs.String())
				}
			}
			// A panic's value could hold a client's data: only its type is logged.
			for _, secret := range []string{"maria@example.com", "123.456.789-09"} {
				if strings.Contains(logs.String(), secret) {
					t.Errorf("a panic's value was logged: %s", logs.String())
				}
			}
		})
	}
}

func TestShippingRounds_LogWhatTheyDid(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newShippingRecorder()
	r.count = 3
	jobs := newShippingJobs(shippingStores{events: []shared.TenantID{storeA}, labels: []shared.TenantID{storeA}}, r, &logs)
	jobs.applyRound(context.Background())
	jobs.pollRound(context.Background())
	for _, want := range []string{"applied=3", "new_events=3"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("the logs lack %q: %s", want, logs.String())
		}
	}
}

func TestShippingRounds_AFailingListIsLogged(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	r := newShippingRecorder()
	jobs := newShippingJobs(shippingStores{fail: errors.New("platform down")}, r, &logs)
	jobs.applyRound(context.Background())
	jobs.pollRound(context.Background())
	jobs.refreshRound(context.Background())
	if len(r.calls) != 0 || strings.Count(logs.String(), "platform down") != 3 {
		t.Errorf("calls %v, logs %s", r.calls, logs.String())
	}
}

func TestRefreshRound_AsksForTheConnectionsDueAtNow(t *testing.T) {
	t.Parallel()
	var asked time.Time
	r := newShippingRecorder()
	newShippingJobs(shippingStores{refresh: []shared.TenantID{storeA}, refreshedAt: &asked}, r, io.Discard).refreshRound(context.Background())
	if !asked.Equal(noon) {
		t.Errorf("listed the connections due at %v, want the clock's now", asked)
	}
}

func TestRound_StopsWhenItsContextEnds(t *testing.T) {
	t.Parallel()
	r := newShippingRecorder()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	newShippingJobs(shippingStores{events: []shared.TenantID{storeA, storeB}}, r, io.Discard).applyRound(ctx)
	if len(r.calls) != 0 {
		t.Errorf("a round whose context ended still ran %v", r.calls)
	}
}

// TestShippingLoop_RunsEveryRoundAtOnceAndStopsWithItsContext: the loop runs
// the three rounds when it starts and ends with its context.
func TestShippingLoop_RunsEveryRoundAtOnceAndStopsWithItsContext(t *testing.T) {
	t.Parallel()
	r := newShippingRecorder()
	jobs := newShippingJobs(shippingStores{
		events: []shared.TenantID{storeA}, labels: []shared.TenantID{storeA}, refresh: []shared.TenantID{storeA},
	}, r, io.Discard)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- jobs.loop(ctx, time.Hour) }()
	deadline := time.After(5 * time.Second)
	for len(r.seen("apply"))+len(r.seen("poll"))+len(r.seen("refresh")) < 3 {
		select {
		case <-deadline:
			cancel()
			t.Fatalf("the loop ran %d of its 3 first rounds", len(r.calls))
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

// TestShippingLoop_APollThatHangsDoesNotDelayTheEvents: applying the webhook
// events runs on a loop of its own, so a poll Melhor Envio slows down never
// holds a post (and the hand-over it brings) back; and the loop still stops
// with its context while a poll is held.
func TestShippingLoop_APollThatHangsDoesNotDelayTheEvents(t *testing.T) {
	t.Parallel()
	r := newShippingRecorder()
	r.holdPoll = make(chan struct{})
	jobs := newShippingJobs(shippingStores{
		events: []shared.TenantID{storeA}, labels: []shared.TenantID{storeA}, refresh: []shared.TenantID{storeA},
	}, r, io.Discard)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- jobs.loop(ctx, 5*time.Millisecond) }()
	deadline := time.After(5 * time.Second)
	for len(r.seen("poll")) < 1 || len(r.seen("apply")) < 3 {
		select {
		case <-deadline:
			cancel()
			t.Fatalf("with a poll held, the loop applied %d times and polled %d", len(r.seen("apply")), len(r.seen("poll")))
		case <-time.After(2 * time.Millisecond):
		}
	}
	cancel() // the poll is still held: it ends with the context
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("loop: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not stop while a poll was held")
	}
}

// carrierCall is one ShipByCarrier or DeliverByCarrier call as the fake saw
// it.
type carrierCall struct {
	move      string // "ship" or "deliver"
	tenant    shared.TenantID
	order     shared.OrderID
	ref       shipping.TrackingRef
	confirmed bool
}

// carrierRecorder is a fake carrierMoves.
type carrierRecorder struct {
	calls []carrierCall
	err   error
}

func (c *carrierRecorder) ShipByCarrier(_ context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef, confirmed bool) error {
	c.calls = append(c.calls, carrierCall{move: "ship", tenant: tenant, order: id, ref: ref, confirmed: confirmed})
	return c.err
}

func (c *carrierRecorder) DeliverByCarrier(_ context.Context, tenant shared.TenantID, id shared.OrderID, ref shipping.TrackingRef) error {
	c.calls = append(c.calls, carrierCall{move: "deliver", tenant: tenant, order: id, ref: ref, confirmed: true})
	return c.err
}

// ShipByCarrier and DeliverByCarrier let the shared recorder stand for the
// order system in the handlers tests that build the whole table.
func (r *recorder) ShipByCarrier(ctx context.Context, tenant shared.TenantID, id shared.OrderID, _ shipping.TrackingRef, _ bool) error {
	return r.record(ctx, "ship", tenant, id.String())
}

func (r *recorder) DeliverByCarrier(ctx context.Context, tenant shared.TenantID, id shared.OrderID, _ shipping.TrackingRef) error {
	return r.record(ctx, "deliver", tenant, id.String())
}

func payload(t *testing.T, e any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestShipmentPosted_ShipsTheOrderInTheRelaysStore(t *testing.T) {
	t.Parallel()
	order := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	for _, c := range []struct {
		name      string
		event     appshipping.ShipmentPosted
		wantRef   shipping.TrackingRef
		confirmed bool
	}{
		{
			name: "confirmed, with a code",
			event: appshipping.ShipmentPosted{
				Order: order, Carrier: shipping.CarrierCorreios, CarrierName: "Correios", Code: "AA123456789BR", Confirmed: true,
			},
			wantRef: shipping.RestoreTrackingRef(shipping.CarrierCorreios, "Correios", "AA123456789BR"), confirmed: true,
		},
		{
			name:    "not confirmed, no code yet",
			event:   appshipping.ShipmentPosted{Order: order, Carrier: shipping.CarrierJadlog, CarrierName: "Jadlog"},
			wantRef: shipping.RestoreTrackingRef(shipping.CarrierJadlog, "Jadlog", ""),
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			orders := &carrierRecorder{}
			h := shipmentPosted(orders)
			if err := h(inSystem(t, storeA), payload(t, c.event)); err != nil {
				t.Fatal(err)
			}
			want := carrierCall{move: "ship", tenant: storeA, order: order, ref: c.wantRef, confirmed: c.confirmed}
			if len(orders.calls) != 1 || orders.calls[0] != want {
				t.Errorf("calls = %+v, want %+v", orders.calls, want)
			}
		})
	}
}

func TestShipmentPosted_Refusals(t *testing.T) {
	t.Parallel()
	order := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	good := payload(t, appshipping.ShipmentPosted{Order: order, Carrier: shipping.CarrierCorreios, Confirmed: true})

	orders := &carrierRecorder{}
	h := shipmentPosted(orders)
	if err := h(context.Background(), good); err == nil {
		t.Error("an event ran with no system scope")
	}
	if err := h(inSystem(t, storeA), []byte(`{"order":`)); err == nil {
		t.Error("a broken payload was accepted")
	}
	if err := h(inSystem(t, storeA), []byte(`{"carrier":"correios"}`)); err == nil {
		t.Error("an event naming no order was accepted")
	}
	if len(orders.calls) != 0 {
		t.Errorf("a refused event reached the orders: %+v", orders.calls)
	}
	// The order system's error is the handler's: the relay retries it.
	boom := errors.New("boom")
	failing := shipmentPosted(&carrierRecorder{err: boom})
	if err := failing(inSystem(t, storeA), good); !errors.Is(err, boom) {
		t.Errorf("error = %v, want the order system's", err)
	}
}

func TestHandlers_CarrierEventsAreRegisteredWhateverTheSwitchSays(t *testing.T) {
	t.Parallel()
	for name, charges := range map[string]chargeFollowUps{"asaas off": nil, "asaas on": newRecorder()} {
		h := handlers(&notifier{}, newReleaser(), charges)
		for _, event := range []string{"shipping.shipment_posted", "shipping.shipment_delivered"} {
			if _, ok := h[event]; !ok {
				t.Errorf("%s: %s has no handler", name, event)
			}
		}
	}
}

func TestShipmentDelivered_HandsTheOrderOverInTheRelaysStore(t *testing.T) {
	t.Parallel()
	order := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	orders := &carrierRecorder{}
	h := shipmentDelivered(orders)
	event := appshipping.ShipmentDelivered{Order: order, Carrier: shipping.CarrierCorreios, CarrierName: "Correios", Code: "AA123456789BR"}
	if err := h(inSystem(t, storeA), payload(t, event)); err != nil {
		t.Fatal(err)
	}
	want := carrierCall{move: "deliver", tenant: storeA, order: order, ref: shipping.RestoreTrackingRef(shipping.CarrierCorreios, "Correios", "AA123456789BR"), confirmed: true}
	if len(orders.calls) != 1 || orders.calls[0] != want {
		t.Errorf("calls = %+v, want %+v", orders.calls, want)
	}
}

// A delivery whose shipment carries no carrier yet still reaches the order,
// with no ref.
func TestShipmentDelivered_NoCarrierIsTheZeroRef(t *testing.T) {
	t.Parallel()
	order := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	orders := &carrierRecorder{}
	if err := shipmentDelivered(orders)(inSystem(t, storeA), payload(t, appshipping.ShipmentDelivered{Order: order})); err != nil {
		t.Fatal(err)
	}
	if len(orders.calls) != 1 || !orders.calls[0].ref.IsZero() || orders.calls[0].order != order {
		t.Errorf("calls = %+v, want one with the zero ref", orders.calls)
	}
}

func TestShipmentDelivered_Refusals(t *testing.T) {
	t.Parallel()
	order := shared.OrderID(shared.NewV7(9, [10]byte{9}))
	good := payload(t, appshipping.ShipmentDelivered{Order: order, Carrier: shipping.CarrierCorreios})

	orders := &carrierRecorder{}
	h := shipmentDelivered(orders)
	if err := h(context.Background(), good); err == nil {
		t.Error("an event ran with no system scope")
	}
	if err := h(inSystem(t, storeA), []byte(`{"order":`)); err == nil {
		t.Error("a broken payload was accepted")
	}
	if err := h(inSystem(t, storeA), []byte(`{"carrier":"correios"}`)); err == nil {
		t.Error("an event naming no order was accepted")
	}
	if len(orders.calls) != 0 {
		t.Errorf("a refused event reached the orders: %+v", orders.calls)
	}
	boom := errors.New("boom")
	if err := shipmentDelivered(&carrierRecorder{err: boom})(inSystem(t, storeA), good); !errors.Is(err, boom) {
		t.Errorf("error = %v, want the order system's", err)
	}
}
