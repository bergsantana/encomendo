package inventory_test

import (
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestHold(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		level inventory.Level
		qty   int
		want  bool
	}{
		{"exactly what is available", inventory.Level{OnHand: 5, Reserved: 2}, 3, true},
		{"one more than available", inventory.Level{OnHand: 5, Reserved: 2}, 4, false},
		{"nothing on hand", inventory.Level{}, 1, false},
		{"zero units", inventory.Level{OnHand: 5}, 0, false},
		{"negative units", inventory.Level{OnHand: 5}, -1, false},
		{"the most a reservation holds", inventory.Level{OnHand: 500}, 99, true},
		{"beyond the most", inventory.Level{OnHand: 500}, 100, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := inventory.Hold(tc.level, tc.qty); got != tc.want {
				t.Errorf("Hold(%+v, %d) = %v, want %v", tc.level, tc.qty, got, tc.want)
			}
		})
	}
}

func TestNewReservation_Refusals(t *testing.T) {
	t.Parallel()
	good := func() inventory.ReservationSpec {
		return inventory.ReservationSpec{
			Tenant: shared.TenantID(testkit.NextID()), ID: shared.ReservationID(testkit.NextID()),
			StockItem: stockItemID(), Order: shared.OrderID(testkit.NextID()), OrderItem: shared.OrderItemID(testkit.NextID()),
			Quantity: 2, Level: inventory.Level{OnHand: 2}, Now: at,
		}
	}
	t.Run("holds exactly what is available", func(t *testing.T) {
		t.Parallel()
		r, err := inventory.NewReservation(good())
		if err != nil || !r.Active() || r.Quantity() != 2 || r.State() != inventory.ReservationActive {
			t.Errorf("got %+v, %v", r, err)
		}
	})
	t.Run("more than is available", func(t *testing.T) {
		t.Parallel()
		s := good()
		s.Level.Reserved = 1
		if _, err := inventory.NewReservation(s); !errors.Is(err, inventory.ErrNotEnoughStock) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a quantity outside 1..99", func(t *testing.T) {
		t.Parallel()
		for _, q := range []int{0, 100} {
			s := good()
			s.Quantity = q
			_, err := inventory.NewReservation(s)
			if fieldOf(err, "quantity") != "Use uma quantidade de 1 a 99." {
				t.Errorf("quantity %d: err = %v", q, err)
			}
		}
	})
	t.Run("a missing id or time is a bug", func(t *testing.T) {
		t.Parallel()
		for name, mutate := range map[string]func(*inventory.ReservationSpec){
			"tenant":     func(s *inventory.ReservationSpec) { s.Tenant = shared.TenantID{} },
			"id":         func(s *inventory.ReservationSpec) { s.ID = shared.ReservationID{} },
			"stock item": func(s *inventory.ReservationSpec) { s.StockItem = shared.StockItemID{} },
			"order":      func(s *inventory.ReservationSpec) { s.Order = shared.OrderID{} },
			"order item": func(s *inventory.ReservationSpec) { s.OrderItem = shared.OrderItemID{} },
			"time":       func(s *inventory.ReservationSpec) { s.Now = zeroTime() },
		} {
			s := good()
			mutate(&s)
			if _, err := inventory.NewReservation(s); err == nil || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("%s: err = %v", name, err)
			}
		}
	})
}

func TestReservation_OnceOnly(t *testing.T) {
	t.Parallel()
	closers := map[string]func(*inventory.Reservation) error{
		"release": func(r *inventory.Reservation) error { return r.Release(at) },
		"consume": func(r *inventory.Reservation) error { _, err := r.Consume(10, mspec()); return err },
		"write-off": func(r *inventory.Reservation) error {
			// The last unit on hand: no other can take its place, so the
			// write-off releases the reservation.
			_, _, err := r.WriteOff(inventory.Level{OnHand: 1, Reserved: 1}, mspec())
			return err
		},
	}
	for first, closeFirst := range closers {
		for second, closeSecond := range closers {
			t.Run(first+" then "+second, func(t *testing.T) {
				t.Parallel()
				r := reserve(t, 1)
				if err := closeFirst(r); err != nil {
					t.Fatalf("%s: %v", first, err)
				}
				before := r.Record()
				err := closeSecond(r)
				if !errors.Is(err, inventory.ErrReservationClosed) || !errors.Is(err, shared.ErrConflict) {
					t.Errorf("%s after %s: err = %v, want ErrReservationClosed", second, first, err)
				}
				if r.Record() != before {
					t.Errorf("a refused %s changed the reservation", second)
				}
			})
		}
	}
}

func TestReservation_Consume(t *testing.T) {
	t.Parallel()
	t.Run("takes out the whole reservation and closes it", func(t *testing.T) {
		t.Parallel()
		r := reserve(t, 3)
		rec := r.Record()
		s := mspec() // refs and tenant of s are replaced by the reservation's
		s.Ref = "P-0231"
		m, err := r.Consume(5, s)
		if err != nil {
			t.Fatal(err)
		}
		got := m.Record()
		if got.Kind != inventory.MoveConsumption || got.Quantity != -3 || got.Ref != "P-0231" ||
			got.Tenant != rec.Tenant || got.StockItem != rec.StockItem || got.Order != rec.Order || got.OrderItem != rec.OrderItem {
			t.Errorf("movement = %+v", got)
		}
		if r.State() != inventory.ReservationConsumed || r.Active() || !r.Record().ClosedAt.Equal(s.At) {
			t.Errorf("reservation = %+v", r.Record())
		}
	})
	t.Run("not enough on hand leaves it active", func(t *testing.T) {
		t.Parallel()
		r := reserve(t, 3)
		if _, err := r.Consume(2, mspec()); !errors.Is(err, inventory.ErrNotEnoughStock) {
			t.Fatalf("err = %v", err)
		}
		if !r.Active() {
			t.Error("a refused consumption closed the reservation")
		}
	})
}

func TestReservation_WriteOff(t *testing.T) {
	t.Parallel()
	t.Run("another unit takes the defective one's place", func(t *testing.T) {
		t.Parallel()
		r := reserve(t, 3)
		m, held, err := r.WriteOff(inventory.Level{OnHand: 5, Reserved: 3}, mspec())
		if err != nil {
			t.Fatal(err)
		}
		if m.Kind() != inventory.MoveWriteOff || m.Quantity() != -1 {
			t.Errorf("movement = %+v", m.Record())
		}
		if !held || !r.Active() || r.Quantity() != 3 {
			t.Errorf("held %v, reservation %+v; want active with 3", held, r.Record())
		}
	})
	t.Run("no unit left to take its place releases it", func(t *testing.T) {
		t.Parallel()
		r := reserve(t, 2)
		_, held, err := r.WriteOff(inventory.Level{OnHand: 2, Reserved: 2}, mspec())
		if err != nil {
			t.Fatal(err)
		}
		if held || r.State() != inventory.ReservationReleased || r.Record().ClosedAt.IsZero() {
			t.Errorf("held %v, reservation %+v; want released", held, r.Record())
		}
	})
	t.Run("nothing on hand changes nothing", func(t *testing.T) {
		t.Parallel()
		r := reserve(t, 2)
		if _, _, err := r.WriteOff(inventory.Level{OnHand: 0, Reserved: 2}, mspec()); !errors.Is(err, inventory.ErrNotEnoughStock) {
			t.Fatalf("err = %v", err)
		}
		if !r.Active() || r.Quantity() != 2 {
			t.Errorf("reservation = %+v", r.Record())
		}
	})
}

func TestReservation_Release(t *testing.T) {
	t.Parallel()
	r := reserve(t, 2)
	later := at.Add(time.Hour)
	if err := r.Release(later); err != nil {
		t.Fatal(err)
	}
	if r.State() != inventory.ReservationReleased || r.Active() || !r.Record().ClosedAt.Equal(later) || r.Quantity() != 2 {
		t.Errorf("reservation = %+v", r.Record())
	}
	if r.ID().IsZero() || r.StockItem().IsZero() || r.OrderItem().IsZero() {
		t.Error("an accessor returned a zero id")
	}
}

func TestReservation_RestoreRoundTrip(t *testing.T) {
	t.Parallel()
	active := reserve(t, 4)
	released := reserve(t, 1)
	if err := released.Release(at.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	for _, r := range []*inventory.Reservation{active, released} {
		rec := r.Record()
		back, err := inventory.RestoreReservation(rec)
		if err != nil {
			t.Fatalf("%s: %v", rec.State, err)
		}
		if back.Record() != rec {
			t.Errorf("%s: round trip = %+v, want %+v", rec.State, back.Record(), rec)
		}
	}
}

func TestReservation_RestoreRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*inventory.ReservationRecord)
	}{
		{"no tenant", func(r *inventory.ReservationRecord) { r.Tenant = shared.TenantID{} }},
		{"no id", func(r *inventory.ReservationRecord) { r.ID = shared.ReservationID{} }},
		{"no stock item", func(r *inventory.ReservationRecord) { r.StockItem = shared.StockItemID{} }},
		{"no order", func(r *inventory.ReservationRecord) { r.Order = shared.OrderID{} }},
		{"no order item", func(r *inventory.ReservationRecord) { r.OrderItem = shared.OrderItemID{} }},
		{"no creation time", func(r *inventory.ReservationRecord) { r.CreatedAt = zeroTime() }},
		{"quantity 0", func(r *inventory.ReservationRecord) { r.Quantity = 0 }},
		{"quantity 100", func(r *inventory.ReservationRecord) { r.Quantity = 100 }},
		{"unknown state", func(r *inventory.ReservationRecord) { r.State = "lost" }},
		{"active with a closing time", func(r *inventory.ReservationRecord) { r.ClosedAt = at }},
		{"released without a closing time", func(r *inventory.ReservationRecord) { r.State = inventory.ReservationReleased }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := reserve(t, 2).Record()
			tc.mutate(&rec)
			_, err := inventory.RestoreReservation(rec)
			if !errors.Is(err, inventory.ErrInvalidRecord) || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalidRecord only", err)
			}
		})
	}
}
