package shipping_test

import (
	"testing"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

func (w *world) delivered() []appshipping.ShipmentDelivered {
	var out []appshipping.ShipmentDelivered
	for _, ev := range w.events.Published() {
		if d, ok := ev.(appshipping.ShipmentDelivered); ok {
			out = append(out, d)
		}
	}
	return out
}

func (w *world) tracking(order shared.OrderID) shipping.OrderTracking {
	w.t.Helper()
	got, err := w.svc.Tracking(w.as(w.staff), order)
	if err != nil {
		w.t.Fatalf("Tracking: %v", err)
	}
	return got
}

// A confirmed delivery of the order's only label publishes
// ShipmentDelivered once (ADR 0041); a repeat publishes nothing.
func TestApplyEvents_DeliveredPublishesOnce(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	w.postAndApply(rec, "AA123456789BR")
	if got := w.tracking(req.Order); got != (shipping.OrderTracking{HasCode: true}) {
		t.Errorf("tracking after the post = %+v", got)
	}
	w.deliverAndApply(rec)
	got := w.delivered()
	if len(got) != 1 {
		t.Fatalf("ShipmentDelivered events = %d, want 1", len(got))
	}
	d := got[0]
	if d.Order != req.Order || d.Shipment != rec.ID || d.Code != "AA123456789BR" || d.Carrier != shipping.CarrierCorreios || !d.DeliveredAt.Equal(deliveredAt) {
		t.Errorf("event = %+v", d)
	}
	if names := w.events.Names(); names[len(names)-1] != "shipping.shipment_delivered" {
		t.Errorf("event names = %v", names)
	}
	if got := w.tracking(req.Order); got != (shipping.OrderTracking{HasCode: true, Delivered: true}) {
		t.Errorf("tracking after the delivery = %+v", got)
	}
	// The poll's copy of the delivery, and the webhook again: nothing more.
	w.webhook(rec, shipping.EventDelivered, deliveredAt, "")
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
		t.Fatal(err)
	}
	if n := len(w.delivered()); n != 1 {
		t.Errorf("ShipmentDelivered events after a repeat = %d, want 1", n)
	}
}

// An order of two labels is delivered when the second one is.
func TestApplyEvents_MultiVolumeDeliveredWhenEveryLiveLabelIs(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	got, err := w.svc.BuyLabel(w.as(w.admin), w.labelRequest(w.pac()))
	if err != nil || len(got) != 2 {
		t.Fatalf("BuyLabel = %d shipments, %v", len(got), err)
	}
	first, second := got[0], got[1]
	w.postAndApply(first, "AA123456789BR")
	w.provider.Post(second.ProviderOrderID, "BB123456789BR", postedAt.Add(time.Hour))
	w.webhook(second, shipping.EventPosted, postedAt.Add(time.Hour), "BB123456789BR")
	if _, err := w.apply(); err != nil {
		t.Fatal(err)
	}
	w.deliverAndApply(first)
	if n := len(w.delivered()); n != 0 {
		t.Fatalf("one of two labels delivered published %d ShipmentDelivered events, want none", n)
	}
	w.deliverAndApply(second)
	if d := w.delivered(); len(d) != 1 || d[0].Shipment != second.ID || d[0].Order != first.Order {
		t.Fatalf("events = %+v, want one, for the label that completed the order", d)
	}
}

// A delivery Melhor Envio could not be asked about is dropped and changes
// nothing (M4): the label stays posted, and the poll, once the store can be
// asked again, reads the delivery itself and publishes it.
func TestApplyEvents_AnUnconfirmedDeliveryWaitsForThePoll(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, rec := w.bought(w.sedex())
	w.postAndApply(rec, "AA123456789BR")
	w.provider.Deliver(rec.ProviderOrderID, deliveredAt)
	w.provider.Revoke(true)
	w.webhook(rec, shipping.EventDelivered, deliveredAt, "")
	if n, err := w.apply(); err != nil || n != 0 {
		t.Fatalf("ApplyEvents = %d, %v; want the unconfirmed delivery dropped", n, err)
	}
	if sh := w.shipment(rec); sh.State() != shipping.StatePosted || len(w.delivered()) != 0 || w.pending() != 0 {
		t.Fatalf("shipment %s, %d delivered events, %d pending: an unconfirmed delivery changed something",
			sh.State(), len(w.delivered()), w.pending())
	}
	if got := w.tracking(req.Order); got.Delivered {
		t.Error("an unconfirmed delivery counts as delivered")
	}
	w.provider.Revoke(false)
	w.connect()
	if _, err := w.svc.Poll(w.as(w.system), w.tenant); err != nil {
		t.Fatalf("Poll: %v", err)
	}
	if d := w.delivered(); len(d) != 1 || d[0].Order != req.Order {
		t.Errorf("after the poll: events %+v, want the delivery", d)
	}
}

func TestTracking_NeedsOrderRead(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.setup()
	req, _ := w.bought(w.sedex())
	if _, err := w.svc.Tracking(w.as(w.viewer), req.Order); err != nil {
		t.Errorf("a viewer reads the tracking: %v", err)
	}
	if _, err := w.svc.Tracking(w.page(), req.Order); err == nil {
		t.Error("the store page read the order's tracking")
	}
	typed := w.typed(shared.OrderID(w.ids.NewID()), "CC123456789BR")
	if got := w.tracking(typed.Order); got != (shipping.OrderTracking{HasCode: true, Typed: true}) {
		t.Errorf("a typed code = %+v", got)
	}
}
