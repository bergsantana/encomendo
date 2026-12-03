package order

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// keyLine is the part of a line a frete depends on.
type keyLine struct {
	kit   shared.KitID
	price shared.Money
	items []keyItem
}

type keyItem struct {
	item     shared.ItemID
	quantity int
	choices  []shared.ChoiceID
}

// LinesKey returns the key of what a frete was quoted for: SHA-256 hex over
// the lines in order, each with its kit id (none for a loose item), its price
// and, for every item, its catalog id, quantity and chosen option choices
// (ADR 0038). The app stamps it on a new shipping.Choice; ShippingStale
// compares it with the order's own, so a change of lines offers "Os itens
// mudaram. Recalcular frete?". Names, statuses and dates are not in it.
func LinesKey(specs []LineSpec) string {
	lines := make([]keyLine, 0, len(specs))
	for _, s := range specs {
		l := keyLine{price: s.Price}
		if s.Kit != nil {
			l.kit = s.Kit.Kit
		}
		for _, it := range s.Items {
			l.items = append(l.items, keyItemOf(it.Snapshot))
		}
		lines = append(lines, l)
	}
	return hashLines(lines)
}

// LinesKey returns the key of the order's lines, as the package function
// does for specs.
func (o *Order) LinesKey() string {
	lines := make([]keyLine, 0, len(o.lines))
	for _, l := range o.lines {
		kl := keyLine{price: l.price}
		if l.kit != nil {
			kl.kit = l.kit.Kit
		}
		for _, it := range l.items {
			kl.items = append(kl.items, keyItemOf(it.snapshot))
		}
		lines = append(lines, kl)
	}
	return hashLines(lines)
}

func keyItemOf(s ItemSnapshot) keyItem {
	k := keyItem{item: s.CatalogItem, quantity: s.Quantity}
	for _, o := range s.Options {
		k.choices = append(k.choices, o.Choice)
	}
	return k
}

func hashLines(lines []keyLine) string {
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "L|%s|%s\n", l.kit, l.price)
		for _, it := range l.items {
			fmt.Fprintf(&b, "I|%s|%d", it.item, it.quantity)
			for _, c := range it.choices {
				fmt.Fprintf(&b, "|%s", c)
			}
			b.WriteByte('\n')
		}
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// ShippingStale reports a quoted frete that no longer matches the order: the
// lines it was quoted for changed, or the delivery address moved to another
// CEP. The frete itself stays; the screens offer "Os itens mudaram. Recalcular
// frete?" and a new one follows the price-lock rules (ADR 0038). An order
// with no quoted option is never stale.
func (o *Order) ShippingStale() bool {
	c := o.terms.Shipping
	if c == nil {
		return false
	}
	if c.LinesKey != o.LinesKey() {
		return true
	}
	if o.terms.Address == nil {
		return true
	}
	cep, ok := shared.NormalizeCEP(o.terms.Address.CEP)
	return !ok || cep != c.PostalCode
}
