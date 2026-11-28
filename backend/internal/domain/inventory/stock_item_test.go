package inventory_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestKeyOf_OrderInsensitive(t *testing.T) {
	t.Parallel()
	a, b, c := choiceID(), choiceID(), choiceID()
	want := inventory.KeyOf([]shared.ChoiceID{a, b, c})

	t.Run("any order gives one key", func(t *testing.T) {
		t.Parallel()
		for _, perm := range [][]shared.ChoiceID{{a, c, b}, {b, a, c}, {b, c, a}, {c, a, b}, {c, b, a}} {
			if got := inventory.KeyOf(perm); got != want {
				t.Errorf("KeyOf(%v) = %q, want %q", perm, got, want)
			}
		}
	})
	t.Run("a repeated choice counts once", func(t *testing.T) {
		t.Parallel()
		if got := inventory.KeyOf([]shared.ChoiceID{c, a, b, a}); got != want {
			t.Errorf("KeyOf = %q, want %q", got, want)
		}
	})
	t.Run("different sets give different keys", func(t *testing.T) {
		t.Parallel()
		if inventory.KeyOf([]shared.ChoiceID{a, b}) == want {
			t.Error("a subset has the key of the whole set")
		}
	})
	t.Run("no choices give the empty key", func(t *testing.T) {
		t.Parallel()
		if got := inventory.KeyOf(nil); got != "" {
			t.Errorf("KeyOf(nil) = %q, want empty", got)
		}
	})
	t.Run("the input is not reordered", func(t *testing.T) {
		t.Parallel()
		in := []shared.ChoiceID{c, a, b}
		before := slices.Clone(in)
		inventory.KeyOf(in)
		if !slices.Equal(in, before) {
			t.Error("KeyOf sorted its argument in place")
		}
	})
}

func FuzzKeyOf(f *testing.F) {
	f.Add([]byte{1, 2, 3}, uint8(0))
	f.Add([]byte{}, uint8(3))
	f.Add([]byte{7, 7, 7, 9}, uint8(2))
	f.Fuzz(func(t *testing.T, seeds []byte, rot uint8) {
		ids := make([]shared.ChoiceID, len(seeds))
		for i, s := range seeds {
			ids[i] = shared.ChoiceID(shared.NewV7(1_700_000_000_000+int64(s), [10]byte{9}))
		}
		got := inventory.KeyOf(ids)
		if len(ids) > 0 {
			k := int(rot) % len(ids)
			rotated := append(slices.Clone(ids[k:]), ids[:k]...)
			slices.Reverse(rotated)
			if again := inventory.KeyOf(rotated); again != got {
				t.Fatalf("KeyOf changed with the order: %q vs %q", got, again)
			}
		}
		if twice := inventory.KeyOf(append(slices.Clone(ids), ids...)); twice != got {
			t.Fatalf("KeyOf changed with repeats: %q vs %q", got, twice)
		}
	})
}

func TestSplitChoices(t *testing.T) {
	t.Parallel()
	sizeM, sizeG := choiceID(), choiceID()
	blue := choiceID()
	engraved := choiceID()
	options := []inventory.SplitOption{
		{Name: "Tamanho", Splits: true, Choices: []shared.ChoiceID{sizeM, sizeG}},
		{Name: "Cor", Splits: true, Choices: []shared.ChoiceID{blue}},
		{Name: "Gravação", Splits: false, Choices: []shared.ChoiceID{engraved}},
	}

	t.Run("leaves out options that do not split", func(t *testing.T) {
		t.Parallel()
		got, err := inventory.SplitChoices(options, []shared.ChoiceID{engraved, blue, sizeG})
		if err != nil {
			t.Fatal(err)
		}
		if inventory.KeyOf(got) != inventory.KeyOf([]shared.ChoiceID{sizeG, blue}) {
			t.Errorf("got %v, want the size and the color only", got)
		}
	})
	tests := []struct {
		name   string
		chosen []shared.ChoiceID
		msg    string
	}{
		{"missing option", []shared.ChoiceID{sizeM}, "Escolha Cor."},
		{"two of one option", []shared.ChoiceID{sizeM, sizeG, blue}, "Escolha Tamanho."},
		{"unknown choice", []shared.ChoiceID{sizeM, blue, choiceID()}, "Esta escolha não existe neste item."},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := inventory.SplitChoices(options, tc.chosen)
			if !errors.Is(err, inventory.ErrChoicesMismatch) || !errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("err = %v, want ErrChoicesMismatch", err)
			}
			if got := fieldOf(err, "choices"); got != tc.msg {
				t.Errorf("message = %q, want %q", got, tc.msg)
			}
		})
	}
	t.Run("no splitting option needs no choice", func(t *testing.T) {
		t.Parallel()
		got, err := inventory.SplitChoices([]inventory.SplitOption{{Name: "Gravação", Choices: []shared.ChoiceID{engraved}}}, nil)
		if err != nil || len(got) != 0 {
			t.Errorf("got %v, %v; want nothing", got, err)
		}
	})
}

func TestNewStockItem(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID(testkit.NextID())
	id := shared.StockItemID(testkit.NextID())
	item := shared.ItemID(testkit.NextID())
	a, b := choiceID(), choiceID()

	t.Run("sorts and deduplicates the choices", func(t *testing.T) {
		t.Parallel()
		s, err := inventory.NewStockItem(inventory.StockItemSpec{Tenant: tenant, ID: id, Item: item, Choices: []shared.ChoiceID{b, a, b}})
		if err != nil {
			t.Fatal(err)
		}
		if len(s.Choices()) != 2 || s.Key() != inventory.KeyOf([]shared.ChoiceID{a, b}) {
			t.Errorf("choices = %v, key = %q", s.Choices(), s.Key())
		}
		if s.Version() != 1 || s.Minimum() != nil || s.Tenant() != tenant || s.ID() != id || s.Item() != item {
			t.Errorf("fields = %+v", s.Record())
		}
	})
	t.Run("the choices it returns are a copy", func(t *testing.T) {
		t.Parallel()
		s, _ := inventory.NewStockItem(inventory.StockItemSpec{Tenant: tenant, ID: id, Item: item, Choices: []shared.ChoiceID{a}})
		s.Choices()[0] = choiceID()
		if s.Key() != inventory.KeyOf([]shared.ChoiceID{a}) || s.Choices()[0] != a {
			t.Error("a caller changed the stock item's choices")
		}
	})
	t.Run("a minimum out of bounds is a field error", func(t *testing.T) {
		t.Parallel()
		_, err := inventory.NewStockItem(inventory.StockItemSpec{Tenant: tenant, ID: id, Item: item, Minimum: intp(-1)})
		if fieldOf(err, "minQuantity") == "" || !errors.Is(err, shared.ErrInvalid) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a missing id is a bug, not bad input", func(t *testing.T) {
		t.Parallel()
		for name, spec := range map[string]inventory.StockItemSpec{
			"tenant": {ID: id, Item: item},
			"id":     {Tenant: tenant, Item: item},
			"item":   {Tenant: tenant, ID: id},
			"choice": {Tenant: tenant, ID: id, Item: item, Choices: []shared.ChoiceID{{}}},
		} {
			if _, err := inventory.NewStockItem(spec); err == nil || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("%s: err = %v, want a non-input error", name, err)
			}
		}
	})
}

func TestStockItem_SetMinimum(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		min  *int
		ok   bool
	}{
		{"nil clears the warning", nil, true},
		{"zero", intp(0), true},
		{"the largest", intp(1_000_000), true},
		{"negative", intp(-1), false},
		{"above the largest", intp(1_000_001), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, err := inventory.NewStockItem(inventory.StockItemSpec{
				Tenant: shared.TenantID(testkit.NextID()), ID: stockItemID(), Item: shared.ItemID(testkit.NextID()), Minimum: intp(5),
			})
			if err != nil {
				t.Fatal(err)
			}
			err = s.SetMinimum(tc.min)
			if tc.ok {
				if err != nil {
					t.Fatalf("SetMinimum = %v", err)
				}
				if got := s.Minimum(); (got == nil) != (tc.min == nil) || (got != nil && *got != *tc.min) {
					t.Errorf("Minimum = %v, want %v", got, tc.min)
				}
				return
			}
			if fieldOf(err, "minQuantity") != "Use um mínimo de 0 a 1.000.000." {
				t.Errorf("err = %v", err)
			}
			if got := s.Minimum(); got == nil || *got != 5 {
				t.Errorf("a refused minimum changed it to %v", got)
			}
		})
	}
}

func TestStockItem_CheckVersion(t *testing.T) {
	t.Parallel()
	s, _ := inventory.NewStockItem(inventory.StockItemSpec{Tenant: shared.TenantID(testkit.NextID()), ID: stockItemID(), Item: shared.ItemID(testkit.NextID())})
	if err := s.CheckVersion(1); err != nil {
		t.Errorf("CheckVersion(1) = %v", err)
	}
	if err := s.CheckVersion(2); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("CheckVersion(2) = %v, want a version conflict", err)
	}
}

func TestStockItem_RestoreRoundTrip(t *testing.T) {
	t.Parallel()
	s, err := inventory.NewStockItem(inventory.StockItemSpec{
		Tenant: shared.TenantID(testkit.NextID()), ID: stockItemID(), Item: shared.ItemID(testkit.NextID()),
		Choices: choices(2), Minimum: intp(3),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := s.Record()
	back, err := inventory.Restore(rec)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	got := back.Record()
	if got.ID != rec.ID || got.Key != rec.Key || got.Version != 1 || *got.Minimum != 3 || !slices.Equal(got.Choices, rec.Choices) {
		t.Errorf("round trip = %+v, want %+v", got, rec)
	}
	*rec.Minimum = 99
	if *back.Minimum() != 3 {
		t.Error("the record shares the minimum with the stock item")
	}
}

func TestStockItem_RestoreRefusals(t *testing.T) {
	t.Parallel()
	good := func() inventory.StockItemRecord {
		cs := choices(2)
		return inventory.StockItemRecord{
			Tenant: shared.TenantID(testkit.NextID()), ID: stockItemID(), Item: shared.ItemID(testkit.NextID()),
			Choices: cs, Key: inventory.KeyOf(cs), Version: 4,
		}
	}
	tests := []struct {
		name   string
		mutate func(*inventory.StockItemRecord)
	}{
		{"no tenant", func(r *inventory.StockItemRecord) { r.Tenant = shared.TenantID{} }},
		{"no id", func(r *inventory.StockItemRecord) { r.ID = shared.StockItemID{} }},
		{"no item", func(r *inventory.StockItemRecord) { r.Item = shared.ItemID{} }},
		{"zero choice", func(r *inventory.StockItemRecord) { r.Choices = append(r.Choices, shared.ChoiceID{}) }},
		{"version 0", func(r *inventory.StockItemRecord) { r.Version = 0 }},
		{"minimum out of bounds", func(r *inventory.StockItemRecord) { r.Minimum = intp(1_000_001) }},
		{"key of other choices", func(r *inventory.StockItemRecord) { r.Key = inventory.KeyOf(choices(1)) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := good()
			tc.mutate(&r)
			_, err := inventory.Restore(r)
			if !errors.Is(err, inventory.ErrInvalidRecord) || errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalidRecord only", err)
			}
		})
	}
}

func TestLevel_AvailableAndLow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		level     inventory.Level
		min       *int
		available int
		low       bool
	}{
		{"nothing reserved", inventory.Level{OnHand: 10}, nil, 10, false},
		{"reserved comes off", inventory.Level{OnHand: 10, Reserved: 4}, nil, 6, false},
		{"never below zero", inventory.Level{OnHand: 2, Reserved: 5}, nil, 0, false},
		{"no minimum is never low", inventory.Level{}, nil, 0, false},
		{"exactly at the minimum is not low", inventory.Level{OnHand: 10, Reserved: 5}, intp(5), 5, false},
		{"one below the minimum is low", inventory.Level{OnHand: 10, Reserved: 6}, intp(5), 4, true},
		{"reserved can make it low", inventory.Level{OnHand: 10, Reserved: 10}, intp(1), 0, true},
		{"minimum zero is never low", inventory.Level{}, intp(0), 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.level.Available(); got != tc.available {
				t.Errorf("Available = %d, want %d", got, tc.available)
			}
			if got := tc.level.Low(tc.min); got != tc.low {
				t.Errorf("Low = %v, want %v", got, tc.low)
			}
		})
	}
}
