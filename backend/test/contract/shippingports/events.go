package shippingports

import (
	"context"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// EventCases are the contract of Events and WebhookInbox.
var EventCases = []reposCase{
	{"the inbox stores an event once per shipment, kind and time", eventInbox},
	{"the inbox knows no label that is not ours, and takes no scope", eventInboxUnknown},
	{"Pending lists the store's events oldest first, up to the limit", eventPending},
	{"MarkApplied closes an event and puts it in the shipment's history", eventMarkApplied},
	{"Drop deletes a pending event, which a later delivery may store again", eventDrop},
	{"Add stores a polled event once, whatever stored the same one before", eventAdd},
	{"an event applied through the shipment's own save is not stored twice", eventUpdateThenMark},
	{"another store's events are invisible, and a call outside a transaction is refused", eventIsolation},
}

// eventTimes returns two times a tracking event may carry, in the past of
// the harness's clock (the webhook's function refuses an event dated more
// than a day ahead of the database), the second two hours after the first.
func (h Harness) eventTimes() (at1, at2 time.Time) {
	base := h.Now().UTC().Truncate(time.Second)
	return base.Add(-3 * time.Hour), base.Add(-time.Hour)
}

// labelWithProviderID stores a generated label and returns it with its Melhor
// Envio order id.
func (h Harness) labelWithProviderID(t *testing.T, s Store) (*shipping.Shipment, string) {
	t.Helper()
	sh := h.newLabel(t, s, h.NewOrder(t, s.Tenant), 1)
	return sh, h.advance(t, s, sh.ID(), shipping.StateGenerated)
}

func (h Harness) store(t *testing.T, e shipping.WebhookEvent) appshipping.WebhookOutcome {
	t.Helper()
	out, err := h.Inbox.Store(context.Background(), e)
	if err != nil {
		t.Fatalf("Inbox.Store: %v", err)
	}
	return out
}

func (h Harness) pending(t *testing.T, s Store, limit int) []appshipping.PendingEvent {
	t.Helper()
	var list []appshipping.PendingEvent
	h.must(t, s.System(), func(ctx context.Context) error {
		var err error
		list, err = h.Events.Pending(ctx, limit)
		return err
	})
	return list
}

func (h Harness) markApplied(t *testing.T, s Store, ids ...shared.ID) {
	t.Helper()
	h.must(t, s.System(), func(ctx context.Context) error { return h.Events.MarkApplied(ctx, ids, h.Now()) })
}

func eventInbox(t *testing.T, h Harness) {
	at1, at2 := h.eventTimes()
	s := h.NewStore(t)
	sh, providerID := h.labelWithProviderID(t, s)
	e := webhookEvent(t, providerID, shipping.EventPosted, at1, "AA123456789BR")
	if got := h.store(t, e); got != appshipping.WebhookStored {
		t.Fatalf("first delivery = %q, want stored", got)
	}
	if got := h.store(t, e); got != appshipping.WebhookDuplicate {
		t.Errorf("second delivery = %q, want duplicate", got)
	}
	if got := h.store(t, webhookEvent(t, providerID, shipping.EventDelivered, at2, "")); got != appshipping.WebhookStored {
		t.Errorf("another kind = %q, want stored", got)
	}
	list := h.pending(t, s, 10)
	if len(list) != 2 || list[0].Shipment != sh.ID() || list[0].Event.Kind != shipping.EventPosted || list[0].Event.Code != "AA123456789BR" ||
		!list[0].Event.At.Equal(at1) || list[0].Event.Source != shipping.SourceWebhook {
		t.Errorf("pending = %+v", list)
	}
}

func eventInboxUnknown(t *testing.T, h Harness) {
	at1, _ := h.eventTimes()
	s := h.NewStore(t)
	h.labelWithProviderID(t, s)
	if got := h.store(t, webhookEvent(t, "ME-nobody", shipping.EventPosted, at1, "")); got != appshipping.WebhookUnknown {
		t.Errorf("an unknown label = %q, want unknown", got)
	}
	if got := h.store(t, webhookEvent(t, "", shipping.EventPosted, at1, "")); got != appshipping.WebhookUnknown {
		t.Errorf("no label id = %q, want unknown", got)
	}
	e := webhookEvent(t, "ME-1", shipping.EventPosted, at1, "")
	if _, err := h.Inbox.Store(appshared.WithScope(context.Background(), s.Staff()), e); err == nil {
		t.Error("the inbox took a call from a staff scope")
	}
	if len(h.pending(t, s, 10)) != 0 {
		t.Error("an unknown label's event was stored")
	}
}

func eventPending(t *testing.T, h Harness) {
	at1, at2 := h.eventTimes()
	s := h.NewStore(t)
	_, providerID := h.labelWithProviderID(t, s)
	h.store(t, webhookEvent(t, providerID, shipping.EventPosted, at1, ""))
	h.store(t, webhookEvent(t, providerID, shipping.EventDelivered, at2, ""))
	if got := h.pending(t, s, 100); len(got) != 2 || got[0].Event.Kind != shipping.EventPosted || got[1].Event.Kind != shipping.EventDelivered {
		t.Errorf("pending = %+v, want posted then delivered", got)
	}
	if got := h.pending(t, s, 1); len(got) != 1 || got[0].Event.Kind != shipping.EventPosted {
		t.Errorf("limit 1 = %+v", got)
	}
}

func eventMarkApplied(t *testing.T, h Harness) {
	at1, _ := h.eventTimes()
	s := h.NewStore(t)
	sh, providerID := h.labelWithProviderID(t, s)
	h.store(t, webhookEvent(t, providerID, shipping.EventPosted, at1, "AA123456789BR"))
	if got := h.byID(t, s, sh.ID()); len(got.Events()) != 0 {
		t.Fatalf("a pending event is already in the history: %+v", got.Events())
	}
	list := h.pending(t, s, 10)
	h.markApplied(t, s, list[0].ID)
	if len(h.pending(t, s, 10)) != 0 {
		t.Error("an applied event is still pending")
	}
	events := h.byID(t, s, sh.ID()).Events()
	if len(events) != 1 || events[0].Kind != shipping.EventPosted || !events[0].At.Equal(at1) {
		t.Errorf("history = %+v", events)
	}
	h.markApplied(t, s, list[0].ID) // closing again is no error
}

func eventDrop(t *testing.T, h Harness) {
	_, at2 := h.eventTimes()
	s := h.NewStore(t)
	sh, providerID := h.labelWithProviderID(t, s)
	e := webhookEvent(t, providerID, shipping.EventDelivered, at2, "")
	h.store(t, e)
	list := h.pending(t, s, 10)
	h.must(t, s.System(), func(ctx context.Context) error { return h.Events.Drop(ctx, []shared.ID{list[0].ID}) })
	if len(h.pending(t, s, 10)) != 0 || len(h.byID(t, s, sh.ID()).Events()) != 0 {
		t.Error("a dropped event is still there")
	}
	if got := h.store(t, e); got != appshipping.WebhookStored {
		t.Errorf("the same event after a drop = %q, want stored again", got)
	}
	h.markApplied(t, s, h.pending(t, s, 10)[0].ID)
	err := h.in(s.System(), func(ctx context.Context) error { return h.Events.Drop(ctx, []shared.ID{list[0].ID}) })
	if !isNotFound(err) {
		t.Errorf("dropping an event that is gone or applied = %v, want not found", err)
	}
}

func eventAdd(t *testing.T, h Harness) {
	at1, _ := h.eventTimes()
	s := h.NewStore(t)
	sh, providerID := h.labelWithProviderID(t, s)
	polled, err := shipping.NewTrackingEvent(shipping.EventPosted, at1, shipping.SourcePoll, "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	add := func() bool {
		var added bool
		h.must(t, s.System(), func(ctx context.Context) error {
			var err error
			added, err = h.Events.Add(ctx, sh.ID(), polled)
			return err
		})
		return added
	}
	if !add() || add() {
		t.Error("Add must say true once and then false")
	}
	if got := h.store(t, webhookEvent(t, providerID, shipping.EventPosted, at1, "")); got != appshipping.WebhookDuplicate {
		t.Errorf("the webhook's copy of a polled event = %q, want duplicate", got)
	}
	h.markApplied(t, s, h.pending(t, s, 10)[0].ID)
	if add() {
		t.Error("Add stored an event the shipment already applied")
	}
	err = h.in(s.System(), func(ctx context.Context) error {
		_, err := h.Events.Add(ctx, shared.ShipmentID(h.NewID()), polled)
		return err
	})
	if !isNotFound(err) {
		t.Errorf("Add for an unknown shipment = %v, want not found", err)
	}
}

// The worker applies a pending event on the aggregate, saves it, and closes
// the event: the history must show it once.
func eventUpdateThenMark(t *testing.T, h Harness) {
	at1, _ := h.eventTimes()
	s := h.NewStore(t)
	sh, providerID := h.labelWithProviderID(t, s)
	h.store(t, webhookEvent(t, providerID, shipping.EventPosted, at1, "AA123456789BR"))
	pe := h.pending(t, s, 10)[0]
	h.must(t, s.System(), func(ctx context.Context) error {
		got, err := h.Shipments.ByID(ctx, sh.ID())
		if err != nil {
			return err
		}
		if _, err := got.ApplyEvent(pe.Event); err != nil {
			return err
		}
		if err := h.Shipments.Update(ctx, got); err != nil {
			return err
		}
		return h.Events.MarkApplied(ctx, []shared.ID{pe.ID}, h.Now())
	})
	got := h.byID(t, s, sh.ID())
	if len(got.Events()) != 1 || got.State() != shipping.StatePosted || got.Ref().Code() != "AA123456789BR" {
		t.Errorf("shipment = %s %q with %d events, want posted, the code and one event", got.State(), got.Ref().Code(), len(got.Events()))
	}
	if len(h.pending(t, s, 10)) != 0 {
		t.Error("the event is still pending")
	}
}

func eventIsolation(t *testing.T, h Harness) {
	at1, _ := h.eventTimes()
	a, b := h.NewStore(t), h.NewStore(t)
	_, providerID := h.labelWithProviderID(t, a)
	h.store(t, webhookEvent(t, providerID, shipping.EventPosted, at1, ""))
	if len(h.pending(t, b, 10)) != 0 {
		t.Error("store B sees store A's pending events")
	}
	id := h.pending(t, a, 10)[0].ID
	if err := h.in(b.System(), func(ctx context.Context) error { return h.Events.MarkApplied(ctx, []shared.ID{id}, h.Now()) }); !isNotFound(err) {
		t.Errorf("store B closing store A's event = %v, want not found", err)
	}
	if err := h.in(b.System(), func(ctx context.Context) error { return h.Events.Drop(ctx, []shared.ID{id}) }); !isNotFound(err) {
		t.Errorf("store B dropping store A's event = %v, want not found", err)
	}
	if len(h.pending(t, a, 10)) != 1 {
		t.Error("store A's event was touched")
	}
	if err := h.in(a.Page(), func(ctx context.Context) error { _, err := h.Events.Pending(ctx, 10); return err }); err == nil {
		t.Error("the store page read the pending events")
	}
	if _, err := h.Events.Pending(context.Background(), 10); err == nil {
		t.Error("Pending outside a transaction succeeded")
	}
}
