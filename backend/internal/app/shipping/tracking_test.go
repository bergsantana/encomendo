package shipping_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// postedAt and deliveredAt are when the fake carrier posts and delivers.
var (
	postedAt    = start.Add(time.Hour)
	deliveredAt = start.Add(48 * time.Hour)
)

// webhook delivers a verified event of the label to the inbox, as the
// handler does: in an empty scope.
func (w *world) webhook(rec shipping.ShipmentRecord, kind shipping.EventKind, at time.Time, code string) appshipping.WebhookOutcome {
	w.t.Helper()
	e, err := shipping.NewTrackingEvent(kind, at, shipping.SourceWebhook, code)
	if err != nil {
		w.t.Fatal(err)
	}
	out, err := w.store.Inbox().Store(context.Background(), shipping.WebhookEvent{ProviderOrderID: rec.ProviderOrderID, Event: e})
	if err != nil {
		w.t.Fatalf("Inbox.Store: %v", err)
	}
	return out
}

func (w *world) apply() (int, error) {
	return w.svc.ApplyEvents(w.as(w.system), w.tenant)
}

// postAndApply posts the label at the fake carrier, delivers the webhook and
// applies it.
func (w *world) postAndApply(rec shipping.ShipmentRecord, code string) {
	w.t.Helper()
	w.provider.Post(rec.ProviderOrderID, code, postedAt)
	if got := w.webhook(rec, shipping.EventPosted, postedAt, code); got != appshipping.WebhookStored {
		w.t.Fatalf("webhook = %q", got)
	}
	if n, err := w.apply(); err != nil || n != 1 {
		w.t.Fatalf("ApplyEvents = %d, %v", n, err)
	}
}

func (w *world) deliverAndApply(rec shipping.ShipmentRecord) {
	w.t.Helper()
	w.provider.Deliver(rec.ProviderOrderID, deliveredAt)
	w.webhook(rec, shipping.EventDelivered, deliveredAt, "")
	if n, err := w.apply(); err != nil || n != 1 {
		w.t.Fatalf("ApplyEvents = %d, %v", n, err)
	}
}

func (w *world) shipment(rec shipping.ShipmentRecord) *shipping.Shipment {
	w.t.Helper()
	for _, s := range w.shipments(rec.Order) {
		if s.ID() == rec.ID {
			return s
		}
	}
	w.t.Fatalf("shipment %s is gone", rec.ID)
	return nil
}

func (w *world) posted() []appshipping.ShipmentPosted {
	var out []appshipping.ShipmentPosted
	for _, ev := range w.events.Published() {
		if p, ok := ev.(appshipping.ShipmentPosted); ok {
			out = append(out, p)
		}
	}
	return out
}

func TestApplyEvents_PostedPublishesOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	w.postAndApply(rec, "aa123456789br")
	sh := w.shipment(rec)
	if sh.State() != shipping.StatePosted || sh.Ref().Code() != "AA123456789BR" || !sh.PostedAt().Equal(postedAt) {
		t.Errorf("shipment = %s %q at %v", sh.State(), sh.Ref().Code(), sh.PostedAt())
	}
	got := w.posted()
	if len(got) != 1 {
		t.Fatalf("ShipmentPosted events = %d, want 1", len(got))
	}
	p := got[0]
	if p.Order != req.Order || p.Shipment != rec.ID || p.Code != "AA123456789BR" || p.Carrier != shipping.CarrierCorreios || !p.Confirmed || !p.PostedAt.Equal(postedAt) {
		t.Errorf("event = %+v", p)
	}
	if names := w.events.Names(); names[len(names)-1] != "shipping.shipment_posted" {
		t.Errorf("event names = %v", names)
	}
	// The same webhook again, and the poll's copy of it: nothing more.
	if out := w.webhook(rec, shipping.EventPosted, postedAt, ""); out != appshipping.WebhookDuplicate {
		t.Errorf("repeated webhook = %q, want duplicate", out)
	}
	if n, err := w.apply(); err != nil || n != 0 || len(w.posted()) != 1 {
		t.Errorf("second apply = %d, %v, %d events", n, err, len(w.posted()))
	}
}

// A label of several volumes is handed over when every live label is posted
// (amendment A18): the first one posted tells the order nothing, the last one
// does, and a cancelled label is not waited for.
func TestApplyEvents_MultiVolumeHandsOverWhenEveryLiveLabelIsPosted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	got, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
	if err != nil || len(got) != 2 {
		t.Fatalf("BuyLabel = %d shipments, %v", len(got), err)
	}
	first, second := got[0], got[1]
	w.postAndApply(first, "AA123456789BR")
	if n := len(w.posted()); n != 0 {
		t.Fatalf("one of two labels posted published %d ShipmentPosted events, want none", n)
	}
	if w.shipment(first).State() != shipping.StatePosted {
		t.Error("the first label is not recorded as posted")
	}
	w.provider.Post(second.ProviderOrderID, "BB123456789BR", postedAt.Add(time.Hour))
	w.webhook(second, shipping.EventPosted, postedAt.Add(time.Hour), "BB123456789BR")
	if n, err := w.apply(); err != nil || n != 1 {
		t.Fatalf("ApplyEvents = %d, %v", n, err)
	}
	events := w.posted()
	if len(events) != 1 || events[0].Order != first.Order || events[0].Shipment != second.ID || !events[0].Confirmed {
		t.Fatalf("events = %+v, want one confirmed ShipmentPosted, for the label that completed the order", events)
	}
}

func TestApplyEvents_MultiVolumeIgnoresACancelledLabel(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	got, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
	if err != nil || len(got) != 2 {
		t.Fatalf("BuyLabel = %d shipments, %v", len(got), err)
	}
	if _, err := w.svc.CancelLabel(w.as(w.admin), got[0].Order, got[1].ID); err != nil {
		t.Fatalf("CancelLabel: %v", err)
	}
	w.postAndApply(got[0], "AA123456789BR")
	if events := w.posted(); len(events) != 1 || events[0].Shipment != got[0].ID {
		t.Fatalf("events = %+v, want one: the only live label is posted", events)
	}
}

// A post first seen when Melhor Envio could not be asked is only noted; once
// the store can be asked again, the poll confirms it and the order is handed
// over then (amendment A19).
func TestPoll_ConfirmsAPostFirstSeenUnconfirmed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")
	if n, err := w.apply(); err != nil || n != 1 {
		t.Fatalf("ApplyEvents = %d, %v", n, err)
	}
	if got := w.posted(); len(got) != 1 || got[0].Confirmed {
		t.Fatalf("events = %+v, want one unconfirmed ShipmentPosted", got)
	}
	if n, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil || n != 0 || len(w.posted()) != 1 {
		t.Fatalf("Poll while disconnected = %d, %v, %d events; want nothing", n, err, len(w.posted()))
	}
	w.connect()
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	got := w.posted()
	if len(got) != 2 || !got[1].Confirmed || got[1].Shipment != rec.ID || got[1].Code != "AA123456789BR" || !got[1].PostedAt.Equal(postedAt) {
		t.Fatalf("events = %+v, want the unconfirmed one and then a confirmed one", got)
	}
	// Once only: the next rounds find nothing to promote.
	for range 2 {
		if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
			t.Fatal(err)
		}
	}
	if n := len(w.posted()); n != 2 {
		t.Errorf("ShipmentPosted events = %d after more polls, want 2", n)
	}
}

// A later webhook that Melhor Envio confirms promotes the post too: it is the
// proof the unconfirmed one lacked.
func TestApplyEvents_ALaterConfirmedEventPromotesAnUnconfirmedPost(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	w.connect()
	w.deliverAndApply(rec)
	got := w.posted()
	if len(got) != 2 || got[0].Confirmed || !got[1].Confirmed || got[1].Shipment != rec.ID {
		t.Fatalf("events = %+v, want unconfirmed, then confirmed after the delivered event", got)
	}
}

// Two labels: one post confirmed and one not leaves the order only noted,
// until the unconfirmed one is confirmed too.
func TestApplyEvents_MultiVolumeWaitsForEveryPostToBeConfirmed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	got, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
	if err != nil || len(got) != 2 {
		t.Fatalf("BuyLabel = %d shipments, %v", len(got), err)
	}
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	w.provider.Post(got[0].ProviderOrderID, "AA123456789BR", postedAt)
	w.webhook(got[0], shipping.EventPosted, postedAt, "AA123456789BR")
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	w.connect()
	w.postAndApply(got[1], "BB123456789BR")
	events := w.posted()
	if len(events) != 1 || events[0].Confirmed {
		t.Fatalf("events = %+v, want one ShipmentPosted, unconfirmed: the first label's post is not", events)
	}
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
		t.Fatal(err)
	}
	events = w.posted()
	if len(events) != 2 || !events[1].Confirmed {
		t.Fatalf("events = %+v, want a confirmed one once the poll confirms the first label", events)
	}
}

// The worker applies events on one loop while the poll, on another, applies
// the events it found: two runs for one store never fight over a shipment's
// version, so none fails and a post is published once.
func TestApplyEvents_ConcurrentRunsForOneStoreDoNotConflict(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")
	const runs = 8
	errs := make(chan error, runs)
	start := make(chan struct{})
	for range runs {
		go func() {
			<-start
			_, err := w.apply()
			errs <- err
		}()
	}
	close(start)
	for range runs {
		if err := <-errs; err != nil {
			t.Errorf("a concurrent ApplyEvents failed: %v", err)
		}
	}
	if n := len(w.posted()); n != 1 {
		t.Errorf("ShipmentPosted events = %d, want 1", n)
	}
}

// The in-process lock does not reach another worker: each event is recorded
// under the store's database lock (Events.LockApply), one per event applied,
// so a run in another process waits and then reads what this one committed.
func TestApplyEvents_RecordsEachEventUnderTheStoresLock(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.provider.Deliver(rec.ProviderOrderID, deliveredAt)
	w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")
	w.webhook(rec, shipping.EventDelivered, deliveredAt, "")
	if got := w.store.ApplyLocks(); len(got) != 0 {
		t.Fatalf("locks before applying = %v", got)
	}

	if n, err := w.apply(); err != nil || n != 2 {
		t.Fatalf("ApplyEvents = %d, %v, want 2", n, err)
	}

	if got := w.store.ApplyLocks(); !slices.Equal(got, []shared.TenantID{w.tenant, w.tenant}) {
		t.Errorf("locks = %v, want the store's, once per event", got)
	}
}

// A failed lock records nothing: the event stays pending for the next run.
func TestApplyEvents_ALockThatFailsLeavesTheEventPending(t *testing.T) {
	t.Parallel()
	w := newWorldWith(t, func(d *appshipping.Deps) { d.Events = lockFails{d.Events} })
	w.setup()
	_, rec := w.bought(w.sedex())
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")

	if _, err := w.apply(); !errors.Is(err, errLockDown) {
		t.Fatalf("ApplyEvents error = %v, want the lock's", err)
	}
	if got := w.shipment(rec).State(); got != shipping.StateGenerated {
		t.Errorf("state = %s, want generated: nothing is recorded without the lock", got)
	}
	if pending := w.pending(); pending != 1 {
		t.Errorf("pending = %d, want 1", pending)
	}
}

var errLockDown = errors.New("advisory lock down")

// lockFails is an Events whose LockApply fails.
type lockFails struct{ appshipping.Events }

func (lockFails) LockApply(context.Context) error { return errLockDown }

func TestApplyEvents_ConfirmedAndContradicted(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	// Melhor Envio still says "generated": a delivered or a posted webhook is false.
	w.webhook(rec, shipping.EventDelivered, deliveredAt, "")
	w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")
	n, err := w.apply()
	if err != nil || n != 0 {
		t.Fatalf("ApplyEvents = %d, %v, want the two contradicted events dropped", n, err)
	}
	sh := w.shipment(rec)
	if sh.State() != shipping.StateGenerated || len(sh.Events()) != 0 || sh.Ref().Code() != "" || len(w.posted()) != 0 {
		t.Errorf("shipment = %s events %d code %q: a contradicted event changed it", sh.State(), len(sh.Events()), sh.Ref().Code())
	}
	if pending := w.pending(); pending != 0 {
		t.Errorf("%d events still pending: a contradicted one is closed, not retried forever", pending)
	}
	// A cancelled webhook for a label Melhor Envio still has is dropped too.
	w.webhook(rec, shipping.EventCancelled, postedAt, "")
	if n, _ := w.apply(); n != 0 || w.shipment(rec).State() != shipping.StateGenerated {
		t.Errorf("a false cancelled event applied (%d)", n)
	}
	// Once Melhor Envio says delivered, the delivered event is the truth.
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.provider.Deliver(rec.ProviderOrderID, deliveredAt)
	w.webhook(rec, shipping.EventDelivered, deliveredAt, "")
	if n, err := w.apply(); err != nil || n != 1 {
		t.Fatalf("confirmed delivered = %d, %v", n, err)
	}
	if got := w.shipment(rec).State(); got != shipping.StateDelivered {
		t.Errorf("state = %s", got)
	}
}

func (w *world) pending() int {
	var n int
	err := w.tx.WithinTx(w.as(w.system), func(ctx context.Context) error {
		list, err := w.store.Events().Pending(ctx, 100)
		n = len(list)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return n
}

func TestApplyEvents_ForAnUnknownLabelIsDroppedAtTheInbox(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	rec.ProviderOrderID = "ME-unknown"
	if out := w.webhook(rec, shipping.EventPosted, postedAt, ""); out != appshipping.WebhookUnknown {
		t.Errorf("outcome = %q, want unknown", out)
	}
	e, _ := shipping.NewTrackingEvent(shipping.EventPosted, postedAt, shipping.SourceWebhook, "")
	if _, err := w.store.Inbox().Store(w.as(w.owner), shipping.WebhookEvent{ProviderOrderID: "ME-1", Event: e}); err == nil {
		t.Error("the inbox accepted a call from a staff scope")
	}
}

// A store that cannot be asked records the event and never hands the order
// over: the event says so (security review, M4).
func TestApplyEvents_DisconnectedStoreRecordsButDoesNotConfirm(t *testing.T) {
	t.Parallel()
	for name, cut := range map[string]func(*world){
		"disconnected": func(w *world) {
			if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
				w.t.Fatal(err)
			}
		},
		"token expired": func(w *world) { w.clock.Advance(31 * 24 * time.Hour) },
		"token refused": func(w *world) { w.provider.Revoke(true) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.setup()
			_, rec := w.bought(w.sedex())
			cut(w)
			w.webhook(rec, shipping.EventPosted, postedAt, "AA123456789BR")
			before := w.provider.Calls("OrderStatus")
			n, err := w.apply()
			if err != nil || n != 1 {
				t.Fatalf("ApplyEvents = %d, %v", n, err)
			}
			if name != "token refused" && w.provider.Calls("OrderStatus") != before {
				t.Error("Melhor Envio was asked without a usable token")
			}
			got := w.posted()
			if len(got) != 1 || got[0].Confirmed {
				t.Fatalf("events = %+v, want one ShipmentPosted with Confirmed false", got)
			}
			if w.shipment(rec).State() != shipping.StatePosted {
				t.Error("the event was not recorded on the shipment")
			}
		})
	}
}

func TestApplyEvents_OutageLeavesEventsPending(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.webhook(rec, shipping.EventPosted, postedAt, "")
	w.provider.Fail("OrderStatus", appshipping.ErrProviderUnavailable)
	n, err := w.apply()
	if !isMatch(err, appshipping.ErrProviderUnavailable) || n != 0 || w.pending() != 1 {
		t.Fatalf("outage: %d, %v, pending %d", n, err, w.pending())
	}
	w.provider.Fail("OrderStatus", nil)
	if n, err := w.apply(); err != nil || n != 1 {
		t.Errorf("after the outage = %d, %v", n, err)
	}
}

func TestApplyEvents_ARefusedTokenMarksReconnect(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	w.webhook(rec, shipping.EventPosted, postedAt, "")
	w.provider.Revoke(true)
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	if v, _ := w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateNeedsReconnect {
		t.Errorf("connection = %q, want needs_reconnect", v.Summary.State)
	}
}

func TestApplyEvents_ARemovedShipmentClosesItsEvent(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	order := shared.OrderID(w.ids.NewID())
	typed := w.typed(order, "AA123456789BR")
	e, _ := shipping.NewTrackingEvent(shipping.EventPosted, postedAt, shipping.SourcePoll, "")
	err := w.inTx(w.system, func(ctx context.Context) error {
		_, err := w.store.Events().Add(ctx, typed.ID, e)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.svc.RemoveTyped(w.as(w.staff), order, typed.ID); err != nil {
		t.Fatal(err)
	}
	if n, err := w.apply(); err != nil || n != 0 || w.pending() != 0 {
		t.Errorf("apply = %d, %v, pending %d", n, err, w.pending())
	}
}

func TestSystemUseCases_NeedTheStoresSystemPrincipal(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	other, _ := shared.NewSystemPrincipal(shared.TenantID(w.ids.NewID()))
	for name, ctx := range map[string]context.Context{
		"owner": w.as(w.owner), "anonymous": context.Background(), "another store's job": w.as(other), "the store page": w.page(),
	} {
		if _, err := w.svc.ApplyEvents(ctx, w.tenant); err == nil {
			t.Errorf("%s ran ApplyEvents", name)
		}
		if _, err := w.svc.Poll(ctx, w.tenant); err == nil {
			t.Errorf("%s ran Poll", name)
		}
		if err := w.svc.RefreshDue(ctx, w.tenant); err == nil {
			t.Errorf("%s ran RefreshDue", name)
		}
	}
	otherStore := shared.TenantID(w.ids.NewID())
	if _, err := w.svc.ApplyEvents(w.as(w.system), otherStore); !isForbidden(err) {
		t.Errorf("a job naming another store = %v, want forbidden", err)
	}
}

func TestPoll_AddsEventsOnceAndStopsAtFinal(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.provider.Deliver(rec.ProviderOrderID, deliveredAt)
	statusCalls := w.provider.Calls("OrderStatus")
	n, err := w.svc.Poll(w.as(w.system), w.tenant)
	if err != nil || n != 2 {
		t.Fatalf("Poll = %d, %v, want the posted and delivered events", n, err)
	}
	sh := w.shipment(rec)
	if sh.State() != shipping.StateDelivered || len(sh.Events()) != 2 || sh.Ref().Code() != "AA123456789BR" {
		t.Errorf("shipment = %s, %d events, %q", sh.State(), len(sh.Events()), sh.Ref().Code())
	}
	if got := w.posted(); len(got) != 1 || !got[0].Confirmed || got[0].Order != req.Order {
		t.Errorf("ShipmentPosted = %+v, want one, confirmed (the poll reads Melhor Envio itself)", got)
	}
	if w.provider.Calls("OrderStatus") != statusCalls {
		t.Error("a polled event was confirmed again")
	}
	tracks := w.provider.Calls("Track")
	if n, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil || n != 0 {
		t.Errorf("second Poll = %d, %v", n, err)
	}
	if w.provider.Calls("Track") != tracks {
		t.Error("a delivered label is polled again")
	}
}

func TestPoll_UndeliveredTakesThePostingTimeSoItNeverRepeats(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	_, rec := w.bought(w.sedex())
	w.provider.Post(rec.ProviderOrderID, "AA123456789BR", postedAt)
	w.provider.Undeliver(rec.ProviderOrderID)
	for range 3 {
		if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
			t.Fatal(err)
		}
	}
	sh := w.shipment(rec)
	if sh.State() != shipping.StateUndelivered || len(sh.Events()) != 2 {
		t.Errorf("shipment = %s with %d events, want undelivered with posted and undelivered once each", sh.State(), len(sh.Events()))
	}
}

func TestPoll_ReadsInGroupsOf50(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	order := shared.OrderID(w.ids.NewID())
	for i := range 120 {
		rec := shipping.ShipmentRecord{
			Tenant: w.tenant, ID: shared.ShipmentID(w.ids.NewID()), Order: order, Kind: shipping.ShipmentLabel, State: shipping.StateGenerated,
			Ref: shipping.RestoreTrackingRef(shipping.CarrierCorreios, "Correios", ""), Volume: i + 1, Volumes: 1,
			ProviderOrderID: "ME-x" + time.Duration(i).String(), CreatedAt: start, Version: 1,
		}
		sh, err := shipping.RestoreShipment(rec)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.inTx(w.owner, func(ctx context.Context) error { return w.store.Shipments().Insert(ctx, sh) }); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
		t.Fatal(err)
	}
	if got := w.provider.Calls("Track"); got != 3 {
		t.Errorf("Track calls = %d, want 3 (50, 50 and 20)", got)
	}
}

func TestPoll_NothingToDoWithoutAConnection(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.bought(w.sedex())
	if err := w.svc.Disconnect(w.as(w.owner)); err != nil {
		t.Fatal(err)
	}
	if n, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil || n != 0 || w.provider.Calls("Track") != 0 {
		t.Errorf("Poll = %d, %v, tracks %d", n, err, w.provider.Calls("Track"))
	}
}

func TestPoll_RefusedTokenAndOutage(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	w.bought(w.sedex())
	w.provider.Fail("Track", appshipping.ErrProviderUnavailable)
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); !isMatch(err, appshipping.ErrProviderUnavailable) {
		t.Errorf("outage = %v, want unavailable", err)
	}
	w.provider.Fail("Track", nil)
	w.provider.Revoke(true)
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); !isMatch(err, appshipping.ErrReconnect) {
		t.Errorf("refused token = %v, want ErrReconnect", err)
	}
	if v, _ := w.svc.Connection(w.as(w.owner)); v.Summary.State != appshipping.StateNeedsReconnect {
		t.Errorf("connection = %q, want needs_reconnect", v.Summary.State)
	}
}
