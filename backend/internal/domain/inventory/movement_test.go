package inventory_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestNewEntryAndReceipt(t *testing.T) {
	t.Parallel()
	builders := map[string]struct {
		build func(inventory.MovementSpec, int) (inventory.Movement, error)
		kind  inventory.MovementKind
	}{
		"entry":   {inventory.NewEntry, inventory.MoveEntry},
		"receipt": {inventory.NewReceipt, inventory.MoveReceipt},
	}
	tests := []struct {
		name string
		qty  int
		msg  string // "" when accepted
	}{
		{"one", 1, ""},
		{"the most", 9999, ""},
		{"zero", 0, "Informe uma quantidade maior que zero."},
		{"negative", -3, "Informe uma quantidade maior que zero."},
		{"above the most", 10_000, "Use uma quantidade de até 9.999."},
	}
	for name, b := range builders {
		for _, tc := range tests {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				s := mspec()
				s.Ref, s.Note = "C-0012", "caixa 3"
				m, err := b.build(s, tc.qty)
				if tc.msg != "" {
					if got := fieldOf(err, "quantity"); got != tc.msg || !errors.Is(err, shared.ErrInvalid) {
						t.Errorf("err = %v, want %q on quantity", err, tc.msg)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if m.Kind() != b.kind || m.Quantity() != tc.qty || m.Ref() != "C-0012" || m.Note() != "caixa 3" ||
					m.StockItem() != s.StockItem || m.ID() != s.ID || !m.At().Equal(at) || m.Reason() != "" {
					t.Errorf("movement = %+v", m.Record())
				}
			})
		}
	}
}

func TestNewMovement_SpecRefusals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(*inventory.MovementSpec)
		field  bool // a field error, otherwise a bug in the caller
	}{
		{"no tenant", func(s *inventory.MovementSpec) { s.Tenant = shared.TenantID{} }, false},
		{"no id", func(s *inventory.MovementSpec) { s.ID = shared.MovementID{} }, false},
		{"no stock item", func(s *inventory.MovementSpec) { s.StockItem = shared.StockItemID{} }, false},
		{"no time", func(s *inventory.MovementSpec) { s.At = zeroTime() }, false},
		{"ref over 20 bytes", func(s *inventory.MovementSpec) { s.Ref = strings.Repeat("C", 21) }, false},
		{"note over 500 characters", func(s *inventory.MovementSpec) { s.Note = strings.Repeat("á", 501) }, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := mspec()
			tc.mutate(&s)
			_, err := inventory.NewEntry(s, 1)
			if err == nil {
				t.Fatal("want a refusal")
			}
			if tc.field {
				if fieldOf(err, "note") != "Use até 500 caracteres." {
					t.Errorf("err = %v", err)
				}
				return
			}
			if errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want a bug error, not a 400", err)
			}
		})
	}
	t.Run("500 characters are fine", func(t *testing.T) {
		t.Parallel()
		s := mspec()
		s.Note = strings.Repeat("á", 500)
		if _, err := inventory.NewEntry(s, 1); err != nil {
			t.Errorf("err = %v", err)
		}
	})
}

func TestNewAdjustment_Refusals(t *testing.T) {
	t.Parallel()
	level := inventory.Level{OnHand: 10, Reserved: 4}
	tests := []struct {
		name   string
		mutate func(*inventory.AdjustmentSpec)
		field  string
		msg    string
	}{
		{"no reason", func(s *inventory.AdjustmentSpec) { s.Reason = "" }, "reason", "Escolha o motivo."},
		{"unknown reason", func(s *inventory.AdjustmentSpec) { s.Reason = "theft" }, "reason", "Escolha o motivo."},
		{"same quantity", func(s *inventory.AdjustmentSpec) { s.NewOnHand = 10 }, "onHand", "A quantidade é a mesma de agora."},
		{"below the reserved", func(s *inventory.AdjustmentSpec) { s.NewOnHand = 3 }, "onHand", "A quantidade não pode ficar abaixo do reservado (4)."},
		{"negative", func(s *inventory.AdjustmentSpec) { s.NewOnHand = -1 }, "onHand", "Use uma quantidade de 0 a 1.000.000."},
		{"above the most", func(s *inventory.AdjustmentSpec) { s.NewOnHand = 1_000_001 }, "onHand", "Use uma quantidade de 0 a 1.000.000."},
		{"long note", func(s *inventory.AdjustmentSpec) { s.Note = strings.Repeat("x", 501) }, "note", "Use até 500 caracteres."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := inventory.AdjustmentSpec{MovementSpec: mspec(), Level: level, NewOnHand: 12, Reason: inventory.ReasonLoss}
			tc.mutate(&s)
			_, err := inventory.NewAdjustment(s)
			if got := fieldOf(err, tc.field); got != tc.msg || !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want %q on %q", err, tc.msg, tc.field)
			}
		})
	}
	t.Run("a spec with no id is a bug", func(t *testing.T) {
		t.Parallel()
		s := inventory.AdjustmentSpec{MovementSpec: mspec(), Level: level, NewOnHand: 12, Reason: inventory.ReasonLoss}
		s.ID = shared.MovementID{}
		if _, err := inventory.NewAdjustment(s); err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestNewAdjustment_Difference(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		level inventory.Level
		to    int
		want  int
	}{
		{"up", inventory.Level{OnHand: 10}, 15, 5},
		{"down", inventory.Level{OnHand: 10}, 4, -6},
		{"down to the reserved", inventory.Level{OnHand: 10, Reserved: 4}, 4, -6},
		{"to zero", inventory.Level{OnHand: 3}, 0, -3},
		{"from zero to the most", inventory.Level{}, 1_000_000, 1_000_000},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := mspec()
			m, err := inventory.NewAdjustment(inventory.AdjustmentSpec{MovementSpec: s, Level: tc.level, NewOnHand: tc.to, Reason: inventory.ReasonDamage})
			if err != nil {
				t.Fatal(err)
			}
			if m.Kind() != inventory.MoveAdjustment || m.Quantity() != tc.want || m.Reason() != inventory.ReasonDamage {
				t.Errorf("movement = %+v, want %+d", m.Record(), tc.want)
			}
		})
	}
}

func TestNewConsumption_NotEnough(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		onHand, want int
		err          error
	}{
		{"exactly what is on hand", 3, 3, nil},
		{"more than enough", 10, 3, nil},
		{"one short", 2, 3, inventory.ErrNotEnoughStock},
		{"nothing on hand", 0, 1, inventory.ErrNotEnoughStock},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m, err := inventory.NewConsumption(ospec(), tc.onHand, tc.want)
			if tc.err != nil {
				if !errors.Is(err, tc.err) || !errors.Is(err, shared.ErrConflict) {
					t.Errorf("err = %v, want %v", err, tc.err)
				}
				return
			}
			if err != nil || m.Kind() != inventory.MoveConsumption || m.Quantity() != -tc.want {
				t.Errorf("got %+v, %v; want a consumption of -%d", m.Record(), err, tc.want)
			}
		})
	}
	t.Run("a quantity outside 1..99 or no order item is a bug", func(t *testing.T) {
		t.Parallel()
		for _, q := range []int{0, 100} {
			if _, err := inventory.NewConsumption(ospec(), 1000, q); err == nil || errors.Is(err, inventory.ErrNotEnoughStock) {
				t.Errorf("quantity %d: err = %v", q, err)
			}
		}
		if _, err := inventory.NewConsumption(mspec(), 10, 1); err == nil {
			t.Error("a consumption with no order item was accepted")
		}
	})
}

func TestNewWriteOff(t *testing.T) {
	t.Parallel()
	t.Run("is exactly minus one", func(t *testing.T) {
		t.Parallel()
		m, err := inventory.NewWriteOff(ospec(), 5)
		if err != nil || m.Kind() != inventory.MoveWriteOff || m.Quantity() != -1 {
			t.Errorf("got %+v, %v", m.Record(), err)
		}
	})
	t.Run("needs a unit on hand", func(t *testing.T) {
		t.Parallel()
		if _, err := inventory.NewWriteOff(ospec(), 0); !errors.Is(err, inventory.ErrNotEnoughStock) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("needs an order item", func(t *testing.T) {
		t.Parallel()
		if _, err := inventory.NewWriteOff(mspec(), 5); err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a bad spec is refused first", func(t *testing.T) {
		t.Parallel()
		s := ospec()
		s.Tenant = shared.TenantID{}
		if _, err := inventory.NewWriteOff(s, 5); err == nil {
			t.Error("want a refusal")
		}
	})
}

func TestMovement_RestoreRoundTrip(t *testing.T) {
	t.Parallel()
	adj, err := inventory.NewAdjustment(inventory.AdjustmentSpec{
		MovementSpec: mspec(), Level: inventory.Level{OnHand: 5}, NewOnHand: 2, Reason: inventory.ReasonCount,
	})
	if err != nil {
		t.Fatal(err)
	}
	cons, err := inventory.NewConsumption(ospec(), 5, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []inventory.Movement{adj, cons} {
		rec := m.Record()
		back, err := inventory.RestoreMovement(rec)
		if err != nil {
			t.Fatalf("%s: %v", rec.Kind, err)
		}
		if back.Record() != rec {
			t.Errorf("%s: round trip = %+v, want %+v", rec.Kind, back.Record(), rec)
		}
	}
}

func TestMovement_RestoreRefusals(t *testing.T) {
	t.Parallel()
	good := func() inventory.MovementRecord {
		e, err := inventory.NewEntry(mspec(), 3)
		if err != nil {
			t.Fatal(err)
		}
		return e.Record()
	}
	tests := []struct {
		name   string
		mutate func(*inventory.MovementRecord)
	}{
		{"no tenant", func(r *inventory.MovementRecord) { r.Tenant = shared.TenantID{} }},
		{"no id", func(r *inventory.MovementRecord) { r.ID = shared.MovementID{} }},
		{"no stock item", func(r *inventory.MovementRecord) { r.StockItem = shared.StockItemID{} }},
		{"no time", func(r *inventory.MovementRecord) { r.At = zeroTime() }},
		{"unknown kind", func(r *inventory.MovementRecord) { r.Kind = "gift" }},
		{"entry of zero", func(r *inventory.MovementRecord) { r.Quantity = 0 }},
		{"entry negative", func(r *inventory.MovementRecord) { r.Quantity = -1 }},
		{"entry above 9999", func(r *inventory.MovementRecord) { r.Quantity = 10_000 }},
		{"receipt negative", func(r *inventory.MovementRecord) { r.Kind, r.Quantity = inventory.MoveReceipt, -2 }},
		{"adjustment of zero", func(r *inventory.MovementRecord) {
			r.Kind, r.Quantity, r.Reason = inventory.MoveAdjustment, 0, inventory.ReasonLoss
		}},
		{"adjustment without a reason", func(r *inventory.MovementRecord) { r.Kind, r.Quantity = inventory.MoveAdjustment, 2 }},
		{"adjustment with an unknown reason", func(r *inventory.MovementRecord) {
			r.Kind, r.Quantity, r.Reason = inventory.MoveAdjustment, 2, "theft"
		}},
		{"entry with a reason", func(r *inventory.MovementRecord) { r.Reason = inventory.ReasonLoss }},
		{"consumption positive", func(r *inventory.MovementRecord) { r.Kind, r.Quantity = inventory.MoveConsumption, 1 }},
		{"consumption beyond 99", func(r *inventory.MovementRecord) { r.Kind, r.Quantity = inventory.MoveConsumption, -100 }},
		{"write-off of two", func(r *inventory.MovementRecord) { r.Kind, r.Quantity = inventory.MoveWriteOff, -2 }},
		{"long note", func(r *inventory.MovementRecord) { r.Note = strings.Repeat("x", 501) }},
		{"long ref", func(r *inventory.MovementRecord) { r.Ref = strings.Repeat("x", 21) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := good()
			tc.mutate(&r)
			_, err := inventory.RestoreMovement(r)
			if !errors.Is(err, inventory.ErrInvalidRecord) || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalidRecord only", err)
			}
		})
	}
}

func TestMovementKindAndReason_Valid(t *testing.T) {
	t.Parallel()
	for _, k := range []inventory.MovementKind{inventory.MoveEntry, inventory.MoveReceipt, inventory.MoveAdjustment, inventory.MoveConsumption, inventory.MoveWriteOff} {
		if !k.Valid() {
			t.Errorf("%q is not valid", k)
		}
	}
	for _, r := range []inventory.AdjustReason{inventory.ReasonCount, inventory.ReasonLoss, inventory.ReasonDamage, inventory.ReasonCorrection} {
		if !r.Valid() {
			t.Errorf("%q is not valid", r)
		}
	}
	if inventory.MovementKind("").Valid() || inventory.AdjustReason("").Valid() {
		t.Error("the empty value is valid")
	}
}
