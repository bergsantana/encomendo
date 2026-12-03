package shipping

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Parcel is one product line of a cart as Melhor Envio sees it: a kit with
// its own package (one box), or one catalog item. Value is the part of the
// line price this parcel carries, for "Declarar o valor dos produtos".
type Parcel struct {
	Ref      string       // "kit:{uuid}" or "item:{uuid}"; Melhor Envio's product id
	Name     string       // for the label's content declaration and "Sem peso e medidas: {itens}"
	Package  *Package     // nil when the product has none
	Quantity int          // 1..99
	Value    shared.Money // the whole parcel's value (not per unit)
}

// LineShape is what LineParcels needs of a cart or order line.
type LineShape struct {
	KitRef     string // "kit:{uuid}"; empty for a loose item
	KitName    string
	KitPackage *Package // the kit's own "Peso e medidas"; nil to ship it as its items
	Price      shared.Money
	Items      []ItemShape
}

// ItemShape is one item of a line.
type ItemShape struct {
	Ref       string // "item:{uuid}"
	Name      string
	Package   *Package
	Quantity  int
	UnitPrice shared.Money // the single-item price, to split a kit line's price
}

// LineParcels turns one line into parcels (ADR 0038 answer 14): a kit with
// its own package is one parcel of quantity 1 carrying the whole line price;
// a kit without one is one parcel per kit item, the line price split across
// them in proportion to UnitPrice × Quantity (SplitValue, largest remainder,
// so the parts add up to the line price); a loose item is one parcel of its
// quantity carrying the line price. Catalog (quotes) and order (labels) both
// call it, so a label packs what the quote priced.
func LineParcels(l LineShape) []Parcel {
	if l.KitRef != "" && l.KitPackage != nil {
		pkg := *l.KitPackage
		return []Parcel{{Ref: l.KitRef, Name: l.KitName, Package: &pkg, Quantity: 1, Value: l.Price}}
	}
	weights := make([]int64, len(l.Items))
	for i, it := range l.Items {
		weights[i] = it.UnitPrice.Cents() * int64(it.Quantity)
	}
	values := SplitValue(l.Price, weights)
	parcels := make([]Parcel, 0, len(l.Items))
	for i, it := range l.Items {
		var pkg *Package
		if it.Package != nil {
			p := *it.Package
			pkg = &p
		}
		parcels = append(parcels, Parcel{Ref: it.Ref, Name: it.Name, Package: pkg, Quantity: it.Quantity, Value: values[i]})
	}
	return parcels
}

// SplitValue splits total across len(weights) parts in proportion to the
// weights, by the largest remainder, so the parts always add up to total and
// none is negative. A negative total counts as zero and a negative weight as
// zero; weights that are all zero split equally. The leftover cents go to the
// biggest remainders, the earlier part first on a tie.
func SplitValue(total shared.Money, weights []int64) []shared.Money {
	n := len(weights)
	parts := make([]shared.Money, n)
	if n == 0 {
		return parts
	}
	cur := total.Currency()
	t := max(total.Cents(), 0)
	w := make([]*big.Int, n)
	sum := new(big.Int)
	for i, v := range weights {
		w[i] = big.NewInt(max(v, 0))
		sum.Add(sum, w[i])
	}
	if sum.Sign() == 0 {
		for i := range w {
			w[i] = big.NewInt(1)
		}
		sum = big.NewInt(int64(n))
	}
	floors := make([]int64, n)
	rems := make([]*big.Int, n)
	var given int64
	for i := range w {
		num := new(big.Int).Mul(big.NewInt(t), w[i])
		q, r := new(big.Int).QuoRem(num, sum, new(big.Int))
		floors[i], rems[i] = q.Int64(), r
		given += floors[i]
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return rems[b].Cmp(rems[a]) })
	for _, i := range order[:int(t-given)] {
		floors[i]++
	}
	for i, c := range floors {
		parts[i], _ = shared.NewMoney(c, cur) // an error only for the zero Money (no currency), whose parts are then the zero Money too
	}
	return parts
}

// Cart is what a quote prices.
type Cart struct {
	Parcels []Parcel
	Value   shared.Money // the items' total
}

// Quotable reports whether every parcel has a package, and the names of those
// that do not.
func (c Cart) Quotable() (bool, []string) {
	var missing []string
	for _, p := range c.Parcels {
		if p.Package == nil || p.Package.IsZero() {
			missing = append(missing, p.Name)
		}
	}
	return len(missing) == 0, missing
}

// Fingerprint is the cart's cache key part: SHA-256 hex of the cart's value,
// the declare switch and the parcels sorted by Ref, each with its package,
// quantity and, when declare is on, its value. The cart's value is always in,
// because "Grátis acima de" of a table rule depends on it whether or not the
// products declare theirs (code design section 11, M1). A price, a package or
// the switch changing makes a new key; the order of the lines does not.
func (c Cart) Fingerprint(declare bool) string {
	parcels := slices.Clone(c.Parcels)
	line := func(p Parcel) string {
		var b strings.Builder
		fmt.Fprintf(&b, "%s|%d|", p.Ref, p.Quantity)
		if p.Package != nil {
			fmt.Fprintf(&b, "%d,%d,%d,%d", p.Package.weight, p.Package.height, p.Package.width, p.Package.length)
		}
		if declare {
			fmt.Fprintf(&b, "|%s", p.Value)
		}
		return b.String()
	}
	lines := make([]string, len(parcels))
	for i, p := range parcels {
		lines[i] = line(p)
	}
	slices.Sort(lines)
	h := sha256.New()
	fmt.Fprintf(h, "v1|declare=%t|value=%s\n", declare, c.Value)
	for _, l := range lines {
		fmt.Fprintln(h, l)
	}
	return hex.EncodeToString(h.Sum(nil))
}
