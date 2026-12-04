package shipping

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var testShipmentID = shared.ShipmentID(shared.NewV7(4, [10]byte{4}))

func newLabel(t *testing.T) *Shipment {
	t.Helper()
	s, err := NewLabel(testTenant, testShipmentID, testOrder, meOption(), LabelPlan{Volume: 1, Volumes: meOption().Packed}, testUser, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newTyped(t *testing.T) *Shipment {
	t.Helper()
	ref, err := NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewTyped(testTenant, testShipmentID, testOrder, ref, testUser, testNow)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// atState drives a new label to state through the real steps.
func atState(t *testing.T, state ShipmentState) *Shipment {
	t.Helper()
	s := newLabel(t)
	steps := []func() error{
		func() error { return s.InCart("ME-1", "ORD-1", money(2000)) },
		s.Paid,
		s.Generated,
		func() error { _, err := s.ApplyEvent(event(t, EventPosted, 1)); return err },
		func() error { _, err := s.ApplyEvent(event(t, EventDelivered, 5)); return err },
	}
	order := []ShipmentState{StateDraft, StateCart, StatePaid, StateGenerated, StatePosted, StateDelivered}
	for i := 1; i < len(order) && s.State() != state; i++ {
		if err := steps[i-1](); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	switch state {
	case StateUndelivered:
		s = atState(t, StatePosted)
		if _, err := s.ApplyEvent(event(t, EventUndelivered, 4)); err != nil {
			t.Fatal(err)
		}
	case StateCancelled:
		s = atState(t, StateGenerated)
		if err := s.Cancel(testNow); err != nil {
			t.Fatal(err)
		}
	}
	if s.State() != state {
		t.Fatalf("state = %s, want %s", s.State(), state)
	}
	return s
}

func event(t *testing.T, kind EventKind, days int) TrackingEvent {
	t.Helper()
	e, err := NewTrackingEvent(kind, testNow.Add(time.Duration(days)*24*time.Hour), SourceWebhook, "")
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestNewTyped(t *testing.T) {
	t.Parallel()

	s := newTyped(t)
	if s.Kind() != ShipmentTyped || s.State() != StatePosted || !s.PostedAt().Equal(testNow) || s.Ref().Code() != "AA123456789BR" || !s.CanRemove() || s.Volumes() != 1 || s.Version() != 1 {
		t.Errorf("typed = %+v", s.Record())
	}
	ref, _ := NewTrackingRef("jadlog", "", "ABCD1234")
	for name, f := range map[string]func() (*Shipment, error){
		"no tenant": func() (*Shipment, error) {
			return NewTyped(shared.TenantID{}, testShipmentID, testOrder, ref, testUser, testNow)
		},
		"no id": func() (*Shipment, error) {
			return NewTyped(testTenant, shared.ShipmentID{}, testOrder, ref, testUser, testNow)
		},
		"no order": func() (*Shipment, error) {
			return NewTyped(testTenant, testShipmentID, shared.OrderID{}, ref, testUser, testNow)
		},
		"no ref": func() (*Shipment, error) {
			return NewTyped(testTenant, testShipmentID, testOrder, TrackingRef{}, testUser, testNow)
		},
		"no code": func() (*Shipment, error) {
			return NewTyped(testTenant, testShipmentID, testOrder, RestoreTrackingRef(CarrierJadlog, "Jadlog", ""), testUser, testNow)
		},
		"no time": func() (*Shipment, error) {
			return NewTyped(testTenant, testShipmentID, testOrder, ref, testUser, time.Time{})
		},
	} {
		if _, err := f(); !errors.Is(err, ErrInvalidShipment) {
			t.Errorf("%s: error = %v, want ErrInvalidShipment", name, err)
		}
	}
}

func TestNewLabel(t *testing.T) {
	t.Parallel()

	s := newLabel(t)
	if s.Kind() != ShipmentLabel || s.State() != StateDraft || s.Ref().Code() != "" || s.Ref().CarrierName() != "Correios" || s.Service() != "1" || s.ServiceName() != "PAC" || s.Volume() != 1 || s.Volumes() != 1 || s.CanRemove() {
		t.Errorf("label = %+v", s.Record())
	}
	if _, ok := s.LabelCost(); ok {
		t.Error("a draft label has a cost")
	}
	good := meOption()
	plan := LabelPlan{Volume: 1, Volumes: good.Packed}
	bad := map[string]func() (*Shipment, error){
		"table option": func() (*Shipment, error) {
			return NewLabel(testTenant, testShipmentID, testOrder, tableOption(), plan, testUser, testNow)
		},
		"no carrier": func() (*Shipment, error) {
			o := good
			o.Carrier = ""
			return NewLabel(testTenant, testShipmentID, testOrder, o, plan, testUser, testNow)
		},
		"no volumes": func() (*Shipment, error) {
			return NewLabel(testTenant, testShipmentID, testOrder, good, LabelPlan{Volume: 1}, testUser, testNow)
		},
		"volume 0": func() (*Shipment, error) {
			return NewLabel(testTenant, testShipmentID, testOrder, good, LabelPlan{Volumes: good.Packed}, testUser, testNow)
		},
		"no id": func() (*Shipment, error) {
			return NewLabel(testTenant, shared.ShipmentID{}, testOrder, good, plan, testUser, testNow)
		},
	}
	for name, f := range bad {
		if _, err := f(); !errors.Is(err, ErrInvalidShipment) {
			t.Errorf("%s: error = %v, want ErrInvalidShipment", name, err)
		}
	}
}

func TestShipment_LabelSteps(t *testing.T) {
	t.Parallel()

	// Every pair of state and step: only the step after the state works.
	steps := map[string]struct {
		do   func(*Shipment) error
		from ShipmentState
		to   ShipmentState
	}{
		"InCart":    {func(s *Shipment) error { return s.InCart("ME-1", "ORD-1", money(2000)) }, StateDraft, StateCart},
		"Paid":      {(*Shipment).Paid, StateCart, StatePaid},
		"Generated": {(*Shipment).Generated, StatePaid, StateGenerated},
	}
	states := []ShipmentState{StateDraft, StateCart, StatePaid, StateGenerated, StatePosted, StateDelivered, StateUndelivered, StateCancelled}
	for name, step := range steps {
		for _, from := range states {
			t.Run(fmt.Sprintf("%s from %s", name, from), func(t *testing.T) {
				t.Parallel()
				s := atState(t, from)
				err := step.do(s)
				if from == step.from {
					if err != nil || s.State() != step.to {
						t.Errorf("error = %v, state = %s", err, s.State())
					}
					return
				}
				if !errors.Is(err, ErrShipmentState) || !errors.Is(err, shared.ErrConflict) || s.State() != from {
					t.Errorf("error = %v, state = %s; want ErrShipmentState and no change", err, s.State())
				}
			})
		}
		t.Run(name+" on a typed shipment", func(t *testing.T) {
			t.Parallel()
			if err := step.do(newTyped(t)); !errors.Is(err, ErrNotLabel) {
				t.Errorf("error = %v, want ErrNotLabel", err)
			}
		})
	}
}

func TestShipment_InCartRecordsTheCost(t *testing.T) {
	t.Parallel()

	s := newLabel(t)
	if err := s.InCart("ME-1", "ORD-1", money(2345)); err != nil {
		t.Fatal(err)
	}
	if cost, ok := s.LabelCost(); !ok || cost.Cents() != 2345 || s.ProviderOrderID() != "ME-1" || s.Protocol() != "ORD-1" {
		t.Errorf("after InCart = %+v", s.Record())
	}
	for name, f := range map[string]func(*Shipment) error{
		"no provider id": func(s *Shipment) error { return s.InCart("", "P", money(1)) },
		"negative cost":  func(s *Shipment) error { return s.InCart("ME-1", "P", money(-1)) },
		"no currency":    func(s *Shipment) error { return s.InCart("ME-1", "P", shared.Money{}) },
	} {
		s := newLabel(t)
		if err := f(s); !errors.Is(err, ErrInvalidShipment) || s.State() != StateDraft {
			t.Errorf("%s: error = %v, state = %s", name, err, s.State())
		}
	}
}

func TestShipment_Cancel(t *testing.T) {
	t.Parallel()

	for _, from := range []ShipmentState{StateDraft, StateCart, StatePaid, StateGenerated} {
		s := atState(t, from)
		if err := s.Cancel(testNow.Add(time.Hour)); err != nil || s.State() != StateCancelled || !s.CancelledAt().Equal(testNow.Add(time.Hour)) || !s.Final() {
			t.Errorf("Cancel from %s = %v, state %s", from, err, s.State())
		}
	}
	for _, from := range []ShipmentState{StatePosted, StateDelivered, StateUndelivered, StateCancelled} {
		s := atState(t, from)
		if err := s.Cancel(testNow); !errors.Is(err, ErrShipmentState) || s.State() != from {
			t.Errorf("Cancel from %s = %v, state %s", from, err, s.State())
		}
	}
	if err := newTyped(t).Cancel(testNow); !errors.Is(err, ErrNotLabel) {
		t.Errorf("Cancel of a typed shipment = %v", err)
	}
}

func TestShipment_Lease(t *testing.T) {
	t.Parallel()

	s := newLabel(t)
	if err := s.Lease(testNow, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := s.Lease(testNow.Add(30*time.Second), time.Minute); !errors.Is(err, ErrShipmentBusy) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("a second lease = %v, want ErrShipmentBusy", err)
	}
	if err := s.Lease(testNow.Add(time.Minute), time.Minute); err != nil {
		t.Errorf("a lease at its expiry = %v", err)
	}
	s.Release()
	if !s.LeaseUntil().IsZero() {
		t.Error("Release left a lease")
	}
	if err := s.Lease(testNow, time.Minute); err != nil {
		t.Errorf("a lease after Release = %v", err)
	}
}

func TestShipment_ApplyEvent(t *testing.T) {
	t.Parallel()

	t.Run("posted then delivered, each once", func(t *testing.T) {
		t.Parallel()
		s := atState(t, StateGenerated)
		got, err := s.ApplyEvent(event(t, EventPosted, 1))
		if err != nil || got != (Applied{Recorded: true, BecamePosted: true}) || s.State() != StatePosted || !s.PostedAt().Equal(testNow.Add(24*time.Hour)) {
			t.Fatalf("posted = %+v, %v, state %s", got, err, s.State())
		}
		again, err := s.ApplyEvent(event(t, EventPosted, 1))
		if err != nil || again != (Applied{}) || len(s.Events()) != 1 {
			t.Errorf("a repeat = %+v, %v, %d events", again, err, len(s.Events()))
		}
		got, err = s.ApplyEvent(event(t, EventDelivered, 4))
		if err != nil || got != (Applied{Recorded: true, BecameDelivered: true}) || s.State() != StateDelivered || !s.DeliveredAt().Equal(testNow.Add(96*time.Hour)) || !s.Final() {
			t.Errorf("delivered = %+v, %v, state %s", got, err, s.State())
		}
	})
	t.Run("the same kind at another time is a new event", func(t *testing.T) {
		t.Parallel()
		s := atState(t, StatePosted)
		got, _ := s.ApplyEvent(event(t, EventOutForDelivery, 2))
		again, _ := s.ApplyEvent(event(t, EventOutForDelivery, 3))
		if !got.Recorded || !again.Recorded || len(s.Events()) != 3 || s.State() != StatePosted {
			t.Errorf("events = %+v, state %s", s.Events(), s.State())
		}
	})
	t.Run("out of order events keep the state forward", func(t *testing.T) {
		t.Parallel()
		s := atState(t, StateGenerated)
		if got, _ := s.ApplyEvent(event(t, EventDelivered, 4)); !got.BecamePosted || !got.BecameDelivered || s.State() != StateDelivered {
			t.Fatalf("a delivery before the posted event = %+v, state %s", got, s.State())
		}
		got, _ := s.ApplyEvent(event(t, EventPosted, 1))
		if got.BecamePosted || got.BecameDelivered || !got.Recorded || s.State() != StateDelivered {
			t.Errorf("a late posted event = %+v, state %s", got, s.State())
		}
		if got, _ := s.ApplyEvent(event(t, EventOutForDelivery, 3)); got.BecamePosted || s.State() != StateDelivered {
			t.Errorf("a late out-for-delivery = %+v, state %s", got, s.State())
		}
		ev := s.Events()
		if len(ev) != 3 || ev[0].Kind != EventPosted || ev[1].Kind != EventOutForDelivery || ev[2].Kind != EventDelivered {
			t.Errorf("events are not in time order: %+v", ev)
		}
	})
	t.Run("undelivered, then delivered replaces it; the reverse does not", func(t *testing.T) {
		t.Parallel()
		s := atState(t, StateUndelivered)
		if !s.Final() {
			t.Error("undelivered is not final")
		}
		if got, err := s.ApplyEvent(event(t, EventDelivered, 6)); err != nil || !got.BecameDelivered || s.State() != StateDelivered {
			t.Errorf("delivered after undelivered: %+v, state %s, %v", got, s.State(), err)
		}
		if got, _ := s.ApplyEvent(event(t, EventDelivered, 8)); !got.Recorded || got.BecameDelivered {
			t.Errorf("a second delivery at another time: %+v, want recorded and not delivered again", got)
		}
		if got, _ := s.ApplyEvent(event(t, EventUndelivered, 7)); !got.Recorded || s.State() != StateDelivered {
			t.Errorf("undelivered after delivered: %+v, state %s", got, s.State())
		}
	})
	t.Run("cancelled cancels a label not yet posted", func(t *testing.T) {
		t.Parallel()
		for _, from := range []ShipmentState{StateDraft, StateCart, StatePaid, StateGenerated} {
			s := atState(t, from)
			got, err := s.ApplyEvent(event(t, EventCancelled, 1))
			if err != nil || got != (Applied{Recorded: true}) || s.State() != StateCancelled {
				t.Errorf("from %s: %+v, %v, state %s", from, got, err, s.State())
			}
		}
	})
	t.Run("cancelled after posted is refused and nothing changes", func(t *testing.T) {
		t.Parallel()
		for _, from := range []ShipmentState{StatePosted, StateDelivered} {
			s := atState(t, from)
			before := len(s.Events())
			got, err := s.ApplyEvent(event(t, EventCancelled, 9))
			if err != nil || got != (Applied{}) || s.State() != from || len(s.Events()) != before {
				t.Errorf("from %s: %+v, %v, state %s, %d events", from, got, err, s.State(), len(s.Events()))
			}
		}
	})
	t.Run("a cancelled label ignores later events", func(t *testing.T) {
		t.Parallel()
		s := atState(t, StateCancelled)
		if got, err := s.ApplyEvent(event(t, EventPosted, 9)); err != nil || got != (Applied{}) || s.State() != StateCancelled {
			t.Errorf("posted after cancel = %+v, %v, state %s", got, err, s.State())
		}
	})
	t.Run("a code fills an empty code once", func(t *testing.T) {
		t.Parallel()
		s := atState(t, StateGenerated)
		e1, _ := NewTrackingEvent(EventPosted, testNow.Add(time.Hour), SourcePoll, " aa123456789br ")
		e2, _ := NewTrackingEvent(EventOutForDelivery, testNow.Add(2*time.Hour), SourcePoll, "ZZ999999999BR")
		if _, err := s.ApplyEvent(e1); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyEvent(e2); err != nil {
			t.Fatal(err)
		}
		if s.Ref().Code() != "AA123456789BR" || s.Ref().Carrier() != CarrierCorreios {
			t.Errorf("ref = %+v", s.Ref())
		}
	})
	t.Run("a typed shipment has no events", func(t *testing.T) {
		t.Parallel()
		if _, err := newTyped(t).ApplyEvent(event(t, EventPosted, 1)); !errors.Is(err, ErrNotLabel) {
			t.Errorf("error = %v, want ErrNotLabel", err)
		}
	})
}

func TestNewTrackingEvent(t *testing.T) {
	t.Parallel()

	for _, bad := range []struct {
		kind EventKind
		at   time.Time
		src  EventSource
	}{
		{"nope", testNow, SourcePoll}, {EventPosted, time.Time{}, SourcePoll}, {EventPosted, testNow, "carrier-pigeon"},
	} {
		if _, err := NewTrackingEvent(bad.kind, bad.at, bad.src, ""); !errors.Is(err, ErrInvalidShipment) {
			t.Errorf("%+v: error = %v", bad, err)
		}
	}
	// A strange code never loses the event.
	e, err := NewTrackingEvent(EventDelivered, testNow, SourceWebhook, "no way this is a code!")
	if err != nil || e.Code != "" || e.Kind != EventDelivered {
		t.Errorf("event = %+v, %v", e, err)
	}
	for kind, want := range map[EventKind]bool{EventPosted: true, EventOutForDelivery: true, EventDelivered: true, EventUndelivered: true, EventCancelled: false} {
		if kind.ForClient() != want {
			t.Errorf("%s.ForClient() = %v", kind, kind.ForClient())
		}
	}
}

func TestShipment_Final(t *testing.T) {
	t.Parallel()

	for state, want := range map[ShipmentState]bool{
		StateDraft: false, StateCart: false, StatePaid: false, StateGenerated: false, StatePosted: false,
		StateDelivered: true, StateUndelivered: true, StateCancelled: true,
	} {
		if got := atState(t, state).Final(); got != want {
			t.Errorf("%s.Final() = %v", state, got)
		}
	}
}

func TestShipment_RecordRoundTrip(t *testing.T) {
	t.Parallel()

	s := atState(t, StateDelivered)
	back, err := RestoreShipment(s.Record())
	if err != nil {
		t.Fatal(err)
	}
	got, want := back.Record(), s.Record()
	if got.State != want.State || len(got.Events) != len(want.Events) || got.LabelCost == nil || got.LabelCost.Cents() != 2000 || got.Ref != want.Ref || got.ProviderOrderID != "ME-1" {
		t.Errorf("round trip = %+v, want %+v", got, want)
	}
	if err := back.CheckVersion(1); err != nil {
		t.Error(err)
	}
	if err := back.CheckVersion(2); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("CheckVersion(2) = %v", err)
	}
	for name, mutate := range map[string]func(*ShipmentRecord){
		"no tenant":     func(r *ShipmentRecord) { r.Tenant = shared.TenantID{} },
		"no id":         func(r *ShipmentRecord) { r.ID = shared.ShipmentID{} },
		"no order":      func(r *ShipmentRecord) { r.Order = shared.OrderID{} },
		"bad kind":      func(r *ShipmentRecord) { r.Kind = "x" },
		"bad state":     func(r *ShipmentRecord) { r.State = "x" },
		"volume 0":      func(r *ShipmentRecord) { r.Volume = 0 },
		"version 0":     func(r *ShipmentRecord) { r.Version = 0 },
		"no created at": func(r *ShipmentRecord) { r.CreatedAt = time.Time{} },
	} {
		r := s.Record()
		mutate(&r)
		if _, err := RestoreShipment(r); !errors.Is(err, ErrInvalidShipment) {
			t.Errorf("%s: error = %v", name, err)
		}
	}
}

func volume(w int, products ...VolumeProduct) Volume {
	return Volume{Package: Package{weight: w, height: 10, width: 10, length: 10}, Products: products}
}

func TestPlanLabels(t *testing.T) {
	t.Parallel()

	parcels := []Parcel{
		{Ref: "item:a", Name: "A", Quantity: 3, Value: money(1000)},
		{Ref: "item:b", Name: "B", Quantity: 1, Value: money(500)},
	}
	packed := []Volume{
		volume(800, VolumeProduct{"item:a", 2}),
		volume(700, VolumeProduct{"item:a", 1}, VolumeProduct{"item:b", 1}),
	}
	t.Run("one volume per label for the Correios, a shared parcel split by quantity", func(t *testing.T) {
		t.Parallel()
		o := meOption()
		o.Packed = packed
		plans, err := PlanLabels(o, parcels)
		if err != nil || len(plans) != 2 {
			t.Fatalf("plans = %+v, %v", plans, err)
		}
		if plans[0].Volume != 1 || plans[1].Volume != 2 || len(plans[0].Volumes) != 1 || len(plans[0].Parcels) != 1 || len(plans[1].Parcels) != 2 {
			t.Fatalf("plans = %+v", plans)
		}
		a1, a2 := plans[0].Parcels[0], plans[1].Parcels[0]
		if a1.Quantity != 2 || a2.Quantity != 1 || a1.Value.Cents()+a2.Value.Cents() != 1000 || a1.Value.Cents() != 667 {
			t.Errorf("shared parcel = %+v and %+v", a1, a2)
		}
		if b := plans[1].Parcels[1]; b.Ref != "item:b" || b.Quantity != 1 || b.Value.Cents() != 500 {
			t.Errorf("parcel b = %+v", b)
		}
	})
	t.Run("one cart item with every volume for a carrier that takes them together", func(t *testing.T) {
		t.Parallel()
		o := meOption()
		o.Carrier, o.Packed = CarrierJadlog, packed
		plans, err := PlanLabels(o, parcels)
		if err != nil || len(plans) != 1 || plans[0].Volume != 1 || len(plans[0].Volumes) != 2 || len(plans[0].Parcels) != 2 {
			t.Fatalf("plans = %+v, %v", plans, err)
		}
	})
	t.Run("nothing packed", func(t *testing.T) {
		t.Parallel()
		o := meOption()
		o.Packed = nil
		if _, err := PlanLabels(o, parcels); !errors.Is(err, ErrNothingPacked) {
			t.Errorf("error = %v, want ErrNothingPacked", err)
		}
	})
	t.Run("a volume with a product the cart lacks", func(t *testing.T) {
		t.Parallel()
		o := meOption()
		o.Packed = []Volume{volume(100, VolumeProduct{"item:zzz", 1})}
		if _, err := PlanLabels(o, parcels); !errors.Is(err, ErrInvalidShipment) {
			t.Errorf("error = %v, want ErrInvalidShipment", err)
		}
	})
}

func TestDocument_IsRedacted(t *testing.T) {
	t.Parallel()

	d, err := ParseRecipientDocument("529.982.247-25")
	if err != nil {
		t.Fatal(err)
	}
	if d.Reveal() != "52998224725" || d.IsZero() {
		t.Fatalf("document = %q", d.Reveal())
	}
	r := Recipient{Name: "Ana", Document: d}
	var jsonOut strings.Builder
	enc := json.NewEncoder(&jsonOut)
	if err := enc.Encode(r); err != nil {
		t.Fatal(err)
	}
	text, _ := d.MarshalText()
	logLine := fmt.Sprintf("label recipient=%+v document=%v", r, d) // slog's text handler formats values like this
	for name, out := range map[string]string{
		"%v": fmt.Sprintf("%v", d), "%+v": fmt.Sprintf("%+v", d), "%#v": fmt.Sprintf("%#v", d), "%s": fmt.Sprintf("%s", d), "%x": fmt.Sprintf("%x", d),
		"%v recipient": fmt.Sprintf("%v", r), "%+v recipient": fmt.Sprintf("%+v", r), "%#v recipient": fmt.Sprintf("%#v", r),
		"json": jsonOut.String(), "text": string(text), "log line": logLine,
	} {
		if strings.Contains(out, "52998224725") || strings.Contains(out, "529.982") {
			t.Errorf("%s leaks the document: %s", name, out)
		}
		if !strings.Contains(out, "redacted") {
			t.Errorf("%s does not say redacted: %s", name, out)
		}
	}
}

func TestParseRecipientDocument(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{"", "529.982.247-24", "11111111111", "123", "11222333000181"} {
		_, err := ParseRecipientDocument(bad)
		assertField(t, err, "recipientDocument", "Confira o CPF de quem recebe.")
	}
	if d, err := ParseRecipientDocument("52998224725"); err != nil || d.IsZero() {
		t.Errorf("digits only = %v", err)
	}
	if !(Document{}).IsZero() {
		t.Error("the zero Document is not zero")
	}
}

func TestParseInvoiceKey(t *testing.T) {
	t.Parallel()

	key := strings.Repeat("1234", 11)
	if got, err := ParseInvoiceKey(key); err != nil || got != key {
		t.Errorf("a 44 digit key = %q, %v", got, err)
	}
	if got, err := ParseInvoiceKey(" " + key[:22] + " " + key[22:] + " "); err != nil || got != key {
		t.Errorf("a key with spaces = %q, %v", got, err)
	}
	for _, empty := range []string{"", "   "} {
		if got, err := ParseInvoiceKey(empty); err != nil || got != "" {
			t.Errorf("ParseInvoiceKey(%q) = %q, %v; want no invoice", empty, got, err)
		}
	}
	for _, bad := range []string{key[:43], key + "1", strings.Repeat("a", 44), key[:43] + "x", "1234-5678"} {
		_, err := ParseInvoiceKey(bad)
		assertField(t, err, "invoiceKey", "A chave da nota fiscal tem 44 números.")
	}
}

// A post first seen unconfirmed is remembered until Melhor Envio's own word
// confirms it, and survives a save (amendment A19).
func TestShipment_PostUnconfirmedIsKeptUntilConfirmed(t *testing.T) {
	t.Parallel()

	s := atState(t, StateGenerated)
	if s.PostUnconfirmed() || s.ConfirmPost() {
		t.Fatal("a shipment that is not posted holds an unconfirmed post")
	}
	if err := s.NoteUnconfirmedPost(); err == nil {
		t.Error("an unconfirmed post was noted before the label was posted")
	}
	posted := atState(t, StatePosted)
	if err := posted.NoteUnconfirmedPost(); err != nil {
		t.Fatal(err)
	}
	back, err := RestoreShipment(posted.Record())
	if err != nil || !back.PostUnconfirmed() || !posted.PostUnconfirmed() {
		t.Fatalf("restored = %v, %v; want the flag kept", back, err)
	}
	if !back.ConfirmPost() || back.PostUnconfirmed() || back.ConfirmPost() {
		t.Error("ConfirmPost must report true once, and clear the flag")
	}
	if back.Record().PostUnconfirmed {
		t.Error("the record still has the flag")
	}
	typed := newTyped(t)
	if err := typed.NoteUnconfirmedPost(); err == nil {
		t.Error("a typed shipment noted an unconfirmed post")
	}
}

func TestRecipientDocumentOf(t *testing.T) {
	t.Parallel()
	d, err := RecipientDocumentOf(DocumentCNPJ, "12ABC34501DE35")
	if err != nil || d.Kind() != DocumentCNPJ || d.Reveal() != "12ABC34501DE35" {
		t.Fatalf("CNPJ = %s, %v", d.Kind(), err)
	}
	if d, err := RecipientDocumentOf(DocumentCPF, "52998224725"); err != nil || d.Kind() != DocumentCPF {
		t.Fatalf("CPF = %s, %v", d.Kind(), err)
	}
	for _, bad := range []struct {
		kind  DocumentKind
		chars string
	}{{DocumentCPF, "12ABC34501DE35"}, {DocumentCNPJ, "52998224725"}, {"rg", "1"}, {DocumentCPF, "52998224726"}} {
		if _, err := RecipientDocumentOf(bad.kind, bad.chars); !errors.Is(err, ErrInvalidDocument) {
			t.Errorf("%s %s: err = %v", bad.kind, bad.chars, err)
		}
	}
	if p, _ := ParseRecipientDocument("529.982.247-25"); p.Kind() != DocumentCPF {
		t.Error("a typed CPF has no kind")
	}
}

// TestTrackOrder reads an order's trip from its shipments (ADR 0041): a
// cancelled label counts for nothing, every live label must be delivered,
// and a typed code alone is "typed".
func TestTrackOrder(t *testing.T) {
	t.Parallel()

	typed := func() *Shipment { return newTyped(t) }
	tests := []struct {
		name string
		list []*Shipment
		want OrderTracking
	}{
		{"none", nil, OrderTracking{}},
		{"a label not posted", []*Shipment{atState(t, StateGenerated)}, OrderTracking{}},
		{"a label posted", []*Shipment{atState(t, StatePosted)}, OrderTracking{HasCode: true}},
		{"a label delivered", []*Shipment{atState(t, StateDelivered)}, OrderTracking{HasCode: true, Delivered: true}},
		{"one of two delivered", []*Shipment{atState(t, StateDelivered), atState(t, StatePosted)}, OrderTracking{HasCode: true}},
		{"a cancelled label is not waited for", []*Shipment{atState(t, StateDelivered), atState(t, StateCancelled)}, OrderTracking{HasCode: true, Delivered: true}},
		{"undelivered", []*Shipment{atState(t, StateUndelivered)}, OrderTracking{HasCode: true, Undelivered: true}},
		{"typed", []*Shipment{typed()}, OrderTracking{HasCode: true, Typed: true}},
		{"typed and a live label", []*Shipment{typed(), atState(t, StatePosted)}, OrderTracking{HasCode: true}},
		{"typed and a cancelled label", []*Shipment{typed(), atState(t, StateCancelled)}, OrderTracking{HasCode: true, Typed: true}},
	}
	for _, tt := range tests {
		if got := TrackOrder(tt.list); got != tt.want {
			t.Errorf("%s: TrackOrder = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}
