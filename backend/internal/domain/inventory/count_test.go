package inventory_test

import (
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func line(label string, onHand, reserved, counted int) inventory.CountLine {
	return inventory.CountLine{
		StockItem: stockItemID(), Label: label,
		Level: inventory.Level{OnHand: onHand, Reserved: reserved}, Counted: counted,
	}
}

func TestCount_OnlyDifferences(t *testing.T) {
	t.Parallel()
	t.Run("no difference gives no adjustment", func(t *testing.T) {
		t.Parallel()
		got, err := inventory.Count([]inventory.CountLine{line("A", 5, 0, 5), line("B", 0, 0, 0)})
		if err != nil || len(got) != 0 {
			t.Errorf("got %v, %v; want nothing", got, err)
		}
	})
	t.Run("no rows gives no adjustment", func(t *testing.T) {
		t.Parallel()
		if got, err := inventory.Count(nil); err != nil || len(got) != 0 {
			t.Errorf("got %v, %v", got, err)
		}
	})
	t.Run("one adjustment per row that differs, in order", func(t *testing.T) {
		t.Parallel()
		a, b, c, d := line("A", 5, 0, 7), line("B", 4, 0, 4), line("C", 9, 2, 3), line("D", 1, 0, 0)
		got, err := inventory.Count([]inventory.CountLine{a, b, c, d})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 3 {
			t.Fatalf("got %d adjustments, want 3", len(got))
		}
		for i, want := range []inventory.CountLine{a, c, d} {
			if got[i].StockItem != want.StockItem || got[i].NewOnHand != want.Counted ||
				got[i].Level != want.Level || got[i].Reason != inventory.ReasonCount {
				t.Errorf("adjustment %d = %+v, want the row of %s", i, got[i], want.Label)
			}
		}
	})
	t.Run("its adjustments are valid once completed", func(t *testing.T) {
		t.Parallel()
		got, err := inventory.Count([]inventory.CountLine{line("A", 5, 0, 8)})
		if err != nil {
			t.Fatal(err)
		}
		s := got[0]
		full := mspec()
		full.StockItem = s.StockItem
		s.MovementSpec = full
		m, err := inventory.NewAdjustment(s)
		if err != nil || m.Quantity() != 3 || m.Reason() != inventory.ReasonCount {
			t.Errorf("got %+v, %v", m.Record(), err)
		}
	})
}

func TestCount_BelowReserved(t *testing.T) {
	t.Parallel()
	t.Run("a row below its reserved is refused with its item", func(t *testing.T) {
		t.Parallel()
		got, err := inventory.Count([]inventory.CountLine{line("Capacete · Tamanho: M", 8, 5, 4)})
		if got != nil {
			t.Errorf("got %v, want no adjustments", got)
		}
		want := "Capacete · Tamanho: M tem 5 reservado para pedidos. Confira a contagem."
		if fieldOf(err, "lines[0].counted") != want || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("err = %v, want %q on lines[0].counted", err, want)
		}
	})
	t.Run("exactly the reserved is fine", func(t *testing.T) {
		t.Parallel()
		got, err := inventory.Count([]inventory.CountLine{line("A", 8, 5, 5)})
		if err != nil || len(got) != 1 {
			t.Errorf("got %v, %v", got, err)
		}
	})
	t.Run("every bad row is reported, and the good ones write nothing", func(t *testing.T) {
		t.Parallel()
		dup := line("D", 3, 0, 1)
		got, err := inventory.Count([]inventory.CountLine{
			line("A", 8, 5, 4), line("B", 2, 0, 3), line("C", 1, 0, 1_000_001), dup, dup,
		})
		if got != nil || err == nil {
			t.Fatalf("got %v, %v", got, err)
		}
		if fieldOf(err, "lines[0].counted") == "" || fieldOf(err, "lines[1].counted") != "" ||
			fieldOf(err, "lines[2].counted") != "Use uma quantidade de 0 a 1.000.000." ||
			fieldOf(err, "lines[4].stockItemId") != "Este item já está na contagem." {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a negative count is refused", func(t *testing.T) {
		t.Parallel()
		if _, err := inventory.Count([]inventory.CountLine{line("A", 8, 0, -1)}); fieldOf(err, "lines[0].counted") == "" {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a row with no stock item is a bug", func(t *testing.T) {
		t.Parallel()
		l := line("A", 1, 0, 2)
		l.StockItem = shared.StockItemID{}
		if _, err := inventory.Count([]inventory.CountLine{l}); err == nil || errors.Is(err, shared.ErrInvalid) {
			t.Errorf("err = %v", err)
		}
	})
}
