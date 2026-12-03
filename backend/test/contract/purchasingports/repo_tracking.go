package purchasingports

import (
	"testing"
	"time"

	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The carrier and code a supplier gave (ADR 0038): kept on the supplier order,
// read back whole, and joined to every line the order holds.
var trackingCases = []repoCase{
	{"a code given with Marcar como em trânsito reads back on the order and its lines", trackingFromInTransit},
	{"a code set afterwards is changed and cleared, and the lines follow", trackingSetAndCleared},
	{"a carrier of the Outra kind keeps the name typed", trackingOtherCarrier},
	{"marking in transit with no code keeps the one already set", trackingKeptOnInTransit},
}

func ref(t *testing.T, carrier, name, code string) shipping.TrackingRef {
	t.Helper()
	r, err := shipping.NewTrackingRef(carrier, name, code)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// joined asserts every line of the order carries want as its supplier order's
// tracking, in the open-lines read and in the order's own read.
func (h RepositoryHarness) joined(t *testing.T, w world, b Bought, want shipping.TrackingRef) {
	t.Helper()
	for what, lines := range map[string][]apppurchasing.StoredLine{"OpenLines": h.openLines(t, w.s), "LinesOfOrder": h.linesOf(t, w.s, b.Order)} {
		found := false
		for _, l := range lines {
			if l.Item.OrderItem != b.Item {
				continue
			}
			found = true
			if l.Tracking != want {
				t.Errorf("%s: tracking = %+v, want %+v", what, l.Tracking, want)
			}
		}
		if !found {
			t.Errorf("%s: no line for the item", what)
		}
	}
}

func trackingFromInTransit(t *testing.T, h RepositoryHarness) {
	w := h.world(t)
	a, b := h.item(t, w), h.item(t, w)
	sent := h.send(t, w.s, w.supplier, epoch, a, b)
	if got := h.stored(t, w.s, sent.ID()); !got.Tracking.IsZero() {
		t.Fatalf("a new order has tracking %+v", got.Tracking)
	}
	code := ref(t, "correios", "", "AA123456789BR")
	so := h.restore(t, w.s, sent.ID())
	if _, err := so.MarkInTransit(epoch.Add(time.Hour), code); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, w.s, so)
	got := h.stored(t, w.s, sent.ID())
	sameRecord(t, "order with tracking", got, versioned(so.Record(), 2))
	if got.Tracking != code {
		t.Errorf("tracking = %+v, want %+v", got.Tracking, code)
	}
	h.joined(t, w, a, code)
	h.joined(t, w, b, code)
	if tr, ok := h.restore(t, w.s, sent.ID()).Tracking(); !ok || tr != code {
		t.Errorf("restored tracking = %+v, %v", tr, ok)
	}
}

func trackingSetAndCleared(t *testing.T, h RepositoryHarness) {
	w := h.world(t)
	b := h.item(t, w)
	sent := h.send(t, w.s, w.supplier, epoch, b)
	first, second := ref(t, "jadlog", "", "JD0012345678"), ref(t, "correios", "", "BB123456789BR")
	version := 1
	for _, step := range []struct {
		name string
		next shipping.TrackingRef
	}{{"set", first}, {"changed", second}, {"cleared", shipping.TrackingRef{}}} {
		name, next := step.name, step.next
		so := h.restore(t, w.s, sent.ID())
		if err := so.SetTracking(next); err != nil {
			t.Fatal(err)
		}
		h.mustUpdate(t, w.s, so)
		version++
		got := h.stored(t, w.s, sent.ID())
		if got.Tracking != next || got.Version != version {
			t.Errorf("%s: tracking %+v at version %d, want %+v at %d", name, got.Tracking, got.Version, next, version)
		}
		h.joined(t, w, b, next)
	}
}

func trackingOtherCarrier(t *testing.T, h RepositoryHarness) {
	w := h.world(t)
	b := h.item(t, w)
	sent := h.send(t, w.s, w.supplier, epoch, b)
	other := ref(t, "other", "Rodonaves", "RN-998877")
	so := h.restore(t, w.s, sent.ID())
	if err := so.SetTracking(other); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, w.s, so)
	got := h.stored(t, w.s, sent.ID())
	if got.Tracking != other || got.Tracking.CarrierName() != "Rodonaves" {
		t.Errorf("tracking = %+v, want %+v", got.Tracking, other)
	}
	h.joined(t, w, b, other)
}

func trackingKeptOnInTransit(t *testing.T, h RepositoryHarness) {
	w := h.world(t)
	b := h.item(t, w)
	sent := h.send(t, w.s, w.supplier, epoch, b)
	code := ref(t, "loggi", "", "LG445566")
	so := h.restore(t, w.s, sent.ID())
	if err := so.SetTracking(code); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, w.s, so)
	so = h.restore(t, w.s, sent.ID())
	if _, err := so.MarkInTransit(epoch.Add(time.Hour), shipping.TrackingRef{}); err != nil {
		t.Fatal(err)
	}
	h.mustUpdate(t, w.s, so)
	if got := h.stored(t, w.s, sent.ID()); got.Tracking != code {
		t.Errorf("tracking = %+v after marking in transit with none, want the earlier %+v", got.Tracking, code)
	}
	h.joined(t, w, b, code)
}

// versioned returns rec as it reads back after one update.
func versioned(rec purchasing.Record, v int) purchasing.Record {
	rec.Version = v
	return rec
}
