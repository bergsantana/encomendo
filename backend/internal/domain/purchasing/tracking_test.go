package purchasing_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/purchasing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func ref(t *testing.T, carrier, code string) shipping.TrackingRef {
	t.Helper()
	r, err := shipping.NewTrackingRef(carrier, "Rápido Sul", code)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMarkInTransit_WithAndWithoutCode(t *testing.T) {
	t.Parallel()

	t.Run("with a code", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		if _, ok := o.Tracking(); ok {
			t.Fatal("a new order has a tracking code")
		}
		want := ref(t, "correios", "aa123456789br")
		if _, err := o.MarkInTransit(day1, want); err != nil {
			t.Fatal(err)
		}
		got, ok := o.Tracking()
		if !ok || got != want || got.Code() != "AA123456789BR" {
			t.Errorf("Tracking = %+v, %v", got, ok)
		}
		back, err := purchasing.Restore(o.Record())
		if err != nil {
			t.Fatal(err)
		}
		if again, ok := back.Tracking(); !ok || again != want {
			t.Errorf("restored Tracking = %+v, %v", again, ok)
		}
	})
	t.Run("without a code", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		if _, err := o.MarkInTransit(day1, shipping.TrackingRef{}); err != nil {
			t.Fatal(err)
		}
		if _, ok := o.Tracking(); ok {
			t.Error("marking in transit with no code left one")
		}
	})
	t.Run("a refused move keeps the code it had", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		first := ref(t, "jadlog", "JAD12345")
		if _, err := o.MarkInTransit(day1, first); err != nil {
			t.Fatal(err)
		}
		if _, err := o.MarkInTransit(day1, ref(t, "loggi", "LOG12345")); !errors.Is(err, purchasing.ErrNothingOpen) {
			t.Fatalf("error = %v", err)
		}
		if got, _ := o.Tracking(); got != first {
			t.Errorf("a refused move replaced the code: %+v", got)
		}
	})
	t.Run("a move with no code keeps one set before", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1), item("B", 1))
		code := ref(t, "jadlog", "JAD12345")
		if err := o.SetTracking(code); err != nil {
			t.Fatal(err)
		}
		if _, err := o.MarkInTransit(day1, shipping.TrackingRef{}); err != nil {
			t.Fatal(err)
		}
		if got, ok := o.Tracking(); !ok || got != code {
			t.Errorf("Tracking = %+v, %v", got, ok)
		}
	})
}

func TestSetTracking(t *testing.T) {
	t.Parallel()

	code := ref(t, "total", "TTL12345")
	t.Run("sent", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		if err := o.SetTracking(code); err != nil {
			t.Fatal(err)
		}
		if got, ok := o.Tracking(); !ok || got != code {
			t.Errorf("Tracking = %+v, %v", got, ok)
		}
		if err := o.SetTracking(shipping.TrackingRef{}); err != nil {
			t.Fatal(err)
		}
		if _, ok := o.Tracking(); ok {
			t.Error("the zero ref did not clear the code")
		}
	})
	t.Run("in transit", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		if _, err := o.MarkInTransit(day1, shipping.TrackingRef{}); err != nil {
			t.Fatal(err)
		}
		if err := o.SetTracking(code); err != nil {
			t.Fatalf("a code set after the order went in transit: %v", err)
		}
	})
	t.Run("received is refused", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		if _, err := o.MarkInTransit(day1, code); err != nil {
			t.Fatal(err)
		}
		for _, l := range o.Lines() {
			if _, err := o.Receive(l.ID(), purchasing.CheckOK, "", date(t, "2026-12-10")); err != nil {
				t.Fatal(err)
			}
		}
		err := o.SetTracking(ref(t, "jadlog", "JAD12345"))
		if !errors.Is(err, purchasing.ErrTrackingClosed) || !errors.Is(err, shared.ErrConflict) {
			t.Errorf("error = %v, want ErrTrackingClosed", err)
		}
		if got, _ := o.Tracking(); got != code {
			t.Error("a refused write changed the code")
		}
	})
	t.Run("undone is refused", func(t *testing.T) {
		t.Parallel()
		o := sent(t, item("A", 1))
		if _, err := o.Undo(testkit.Staff(t, o.Tenant(), shared.RoleOwner), day1); err != nil {
			t.Fatal(err)
		}
		if err := o.SetTracking(code); !errors.Is(err, purchasing.ErrUndone) {
			t.Errorf("error = %v, want ErrUndone", err)
		}
	})
}

func TestTracking_NeverMovesTheForecast(t *testing.T) {
	t.Parallel()

	// A supplier's code is information only (ADR 0031, ADR 0038): the promised
	// date, the one source of the forecast, stays exactly as it was.
	o := sent(t, item("A", 1))
	if _, err := o.RecordPromisedDate(date(t, "2026-12-20"), nil, date(t, "2026-12-01")); err != nil {
		t.Fatal(err)
	}
	before := o.Promised()
	if _, err := o.MarkInTransit(day1, ref(t, "correios", "AA123456789BR")); err != nil {
		t.Fatal(err)
	}
	if err := o.SetTracking(ref(t, "jadlog", "JAD12345")); err != nil {
		t.Fatal(err)
	}
	if o.Promised() != before {
		t.Errorf("promised = %v, want %v", o.Promised(), before)
	}
}
