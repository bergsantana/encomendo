package shipping

import (
	"testing"
)

func TestSplitValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		total   int64
		weights []int64
		want    []int64
	}{
		{"exact", 1000, []int64{1, 1}, []int64{500, 500}},
		{"a remainder goes to the first of a tie", 100, []int64{1, 1, 1}, []int64{34, 33, 33}},
		{"largest remainder wins", 100, []int64{2, 3, 5}, []int64{20, 30, 50}},
		{"largest remainder with leftovers", 10, []int64{1, 2, 4}, []int64{1, 3, 6}},
		{"proportional", 9990, []int64{3000, 6000}, []int64{3330, 6660}},
		{"a zero weight gets nothing", 100, []int64{0, 5}, []int64{0, 100}},
		{"all zero weights split equally", 100, []int64{0, 0, 0}, []int64{34, 33, 33}},
		{"a negative weight counts as zero", 100, []int64{-5, 5}, []int64{0, 100}},
		{"one part", 777, []int64{3}, []int64{777}},
		{"zero total", 0, []int64{1, 2}, []int64{0, 0}},
		{"negative total counts as zero", -50, []int64{1, 2}, []int64{0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := SplitValue(money(tt.total), tt.weights)
			if len(got) != len(tt.want) {
				t.Fatalf("parts = %v", got)
			}
			for i, w := range tt.want {
				if got[i].Cents() != w || got[i].Currency() != "BRL" {
					t.Errorf("parts = %v, want %v", got, tt.want)
					break
				}
			}
		})
	}
	if got := SplitValue(money(100), nil); len(got) != 0 {
		t.Errorf("no weights = %v", got)
	}
}

// FuzzSplitValue checks that the parts add up to the total, are never
// negative, and that huge weights do not overflow.
func FuzzSplitValue(f *testing.F) {
	f.Add(int64(100), int64(1), int64(1), int64(1))
	f.Add(int64(9223372036854775807), int64(9223372036854775807), int64(9223372036854775807), int64(1))
	f.Add(int64(-5), int64(0), int64(0), int64(0))
	f.Fuzz(func(t *testing.T, total, a, b, c int64) {
		parts := SplitValue(money(total), []int64{a, b, c})
		if len(parts) != 3 {
			t.Fatalf("%d parts", len(parts))
		}
		var sum int64
		for _, p := range parts {
			if p.IsNegative() {
				t.Fatalf("negative part in %v", parts)
			}
			sum += p.Cents()
		}
		if want := max(total, 0); sum != want {
			t.Fatalf("parts %v add up to %d, want %d", parts, sum, want)
		}
	})
}

func TestLineParcels(t *testing.T) {
	t.Parallel()

	boxed := Package{weight: 2000, height: 20, width: 30, length: 40}
	small := Package{weight: 300, height: 5, width: 5, length: 5}
	items := []ItemShape{
		{Ref: "item:a", Name: "Escapamento", Package: &small, Quantity: 1, UnitPrice: money(1000)},
		{Ref: "item:b", Name: "Retrovisor", Package: nil, Quantity: 2, UnitPrice: money(500)},
		{Ref: "item:c", Name: "Manopla", Package: &small, Quantity: 1, UnitPrice: money(1000)},
	}

	t.Run("a kit with its own package is one box carrying the line price", func(t *testing.T) {
		t.Parallel()
		got := LineParcels(LineShape{KitRef: "kit:k", KitName: "Kit Cruiser", KitPackage: &boxed, Price: money(2700), Items: items})
		if len(got) != 1 || got[0].Ref != "kit:k" || got[0].Quantity != 1 || got[0].Value.Cents() != 2700 || *got[0].Package != boxed || got[0].Name != "Kit Cruiser" {
			t.Fatalf("parcels = %+v", got)
		}
		*got[0].Package = Package{}
		if boxed.IsZero() {
			t.Error("the parcel shares the kit's package")
		}
	})
	t.Run("a kit without a package is its items, the price split with a remainder", func(t *testing.T) {
		t.Parallel()
		got := LineParcels(LineShape{KitRef: "kit:k", KitName: "Kit", Price: money(2999), Items: items})
		if len(got) != 3 {
			t.Fatalf("parcels = %+v", got)
		}
		var sum int64
		for _, p := range got {
			sum += p.Value.Cents()
		}
		if sum != 2999 {
			t.Errorf("values %v add up to %d, want 2999", got, sum)
		}
		// weights 1000:1000:1000 of 2999: floors 999 each, two cents left to the first two.
		if got[0].Value.Cents() != 1000 || got[1].Value.Cents() != 1000 || got[2].Value.Cents() != 999 {
			t.Errorf("values = %v", []int64{got[0].Value.Cents(), got[1].Value.Cents(), got[2].Value.Cents()})
		}
		if got[1].Quantity != 2 || got[1].Package != nil || got[0].Package == nil || got[0].Ref != "item:a" {
			t.Errorf("parcels = %+v", got)
		}
	})
	t.Run("a kit with a zero package is not a package", func(t *testing.T) {
		t.Parallel()
		got := LineParcels(LineShape{KitRef: "kit:k", KitPackage: nil, Price: money(100), Items: items[:1]})
		if len(got) != 1 || got[0].Ref != "item:a" {
			t.Errorf("parcels = %+v", got)
		}
	})
	t.Run("a loose item is one parcel of its quantity with the line price", func(t *testing.T) {
		t.Parallel()
		got := LineParcels(LineShape{Price: money(1000), Items: []ItemShape{{Ref: "item:b", Name: "Retrovisor", Quantity: 2, UnitPrice: money(500)}}})
		if len(got) != 1 || got[0].Quantity != 2 || got[0].Value.Cents() != 1000 || got[0].Ref != "item:b" {
			t.Errorf("parcels = %+v", got)
		}
	})
	t.Run("a line without items has no parcels", func(t *testing.T) {
		t.Parallel()
		if got := LineParcels(LineShape{Price: money(1000)}); len(got) != 0 {
			t.Errorf("parcels = %+v", got)
		}
	})
}

func TestCart_Quotable(t *testing.T) {
	t.Parallel()

	pkg := goodPackage(t)
	ok := Cart{Parcels: []Parcel{{Ref: "item:a", Name: "A", Package: pkg, Quantity: 1}}}
	if good, missing := ok.Quotable(); !good || len(missing) != 0 {
		t.Errorf("Quotable = %v, %v", good, missing)
	}
	bad := Cart{Parcels: []Parcel{
		{Ref: "item:a", Name: "A", Package: pkg, Quantity: 1},
		{Ref: "item:b", Name: "B", Quantity: 1},
		{Ref: "item:c", Name: "C", Package: &Package{}, Quantity: 1},
	}}
	if good, missing := bad.Quotable(); good || len(missing) != 2 || missing[0] != "B" || missing[1] != "C" {
		t.Errorf("Quotable = %v, %v", good, missing)
	}
}

func TestCart_Fingerprint(t *testing.T) {
	t.Parallel()

	pkg := goodPackage(t)
	other := Package{weight: 600, height: 10, width: 20, length: 30}
	a := Parcel{Ref: "item:a", Name: "A", Package: pkg, Quantity: 1, Value: money(1000)}
	b := Parcel{Ref: "item:b", Name: "B", Package: pkg, Quantity: 2, Value: money(500)}
	base := Cart{Parcels: []Parcel{a, b}, Value: money(1500)}

	for _, declare := range []bool{true, false} {
		fp := base.Fingerprint(declare)
		if len(fp) != 64 {
			t.Fatalf("fingerprint %q is not a SHA-256 hex", fp)
		}
		if got := (Cart{Parcels: []Parcel{b, a}, Value: money(1500)}).Fingerprint(declare); got != fp {
			t.Errorf("declare=%v: the order of the lines changed the key", declare)
		}
		if got := (Cart{Parcels: []Parcel{a, b}, Value: money(1501)}).Fingerprint(declare); got == fp {
			t.Errorf("declare=%v: a cart value change kept the key (the free-above of a table rule needs it)", declare)
		}
		b2 := b
		b2.Package = &other
		if got := (Cart{Parcels: []Parcel{a, b2}, Value: money(1500)}).Fingerprint(declare); got == fp {
			t.Errorf("declare=%v: a package change kept the key", declare)
		}
		b3 := b
		b3.Quantity = 3
		if got := (Cart{Parcels: []Parcel{a, b3}, Value: money(1500)}).Fingerprint(declare); got == fp {
			t.Errorf("declare=%v: a quantity change kept the key", declare)
		}
	}
	if base.Fingerprint(true) == base.Fingerprint(false) {
		t.Error("the declare switch kept the key")
	}
	// A line price moving with the total unchanged only matters when products declare it.
	a2 := a
	a2.Value = money(900)
	b4 := b
	b4.Value = money(600)
	moved := Cart{Parcels: []Parcel{a2, b4}, Value: money(1500)}
	if moved.Fingerprint(true) == base.Fingerprint(true) {
		t.Error("declare on: a parcel value change kept the key")
	}
	if moved.Fingerprint(false) != base.Fingerprint(false) {
		t.Error("declare off: a parcel value change moved the key although nothing declared it")
	}
	// A name is not part of the quote.
	renamed := a
	renamed.Name = "Outro nome"
	if (Cart{Parcels: []Parcel{renamed, b}, Value: money(1500)}).Fingerprint(true) != base.Fingerprint(true) {
		t.Error("a name change moved the key")
	}
}
