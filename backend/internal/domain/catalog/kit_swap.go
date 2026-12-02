package catalog

import (
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Swap is one change a client makes to a kit: the kit item it removes and
// the listed alternative that takes its place, in the same quantity. A kit
// item cannot be removed without a replacement (ADR 0025).
type Swap struct {
	Item shared.ItemID
	With shared.ItemID
}

// swapped checks swaps against the kit and returns what each one removes and
// adds, plus the kit's lines after all of them. The checks, in order for
// each swap: the item is in the kit (ErrSwapNotInKit), it is not swapped
// twice (ErrSwapRepeated), it is swappable (ErrSwapNotAllowed), With is one
// of its listed alternatives (ErrSwapNotListed), and With is not another
// member of the kit (ErrSwapNotAllowed). An alternative that was
// archived since the kit was saved gives an *ArchivedItemsError, and one
// marked on request ErrPriceOnRequest.
func (k *Kit) swapped(lookup ItemLookup, swaps []Swap) (lines, removed, added []line, err error) {
	lines = k.lines()
	done := make(map[shared.ItemID]struct{}, len(swaps))
	for _, sw := range swaps {
		i := slices.IndexFunc(k.items, func(ki KitItem) bool { return ki.Item == sw.Item })
		if err := k.checkSwap(i, sw, done); err != nil {
			return nil, nil, nil, err
		}
		with, err := lookup.facts(sw.With)
		if err != nil {
			return nil, nil, nil, err
		}
		if with.Archived {
			return nil, nil, nil, &ArchivedItemsError{Items: []shared.ItemID{sw.With}}
		}
		if with.PriceOnRequest {
			return nil, nil, nil, fmt.Errorf("swap of %v for %v in kit %v: %w", sw.Item, sw.With, k.id, ErrPriceOnRequest)
		}
		done[sw.Item] = struct{}{}
		removed = append(removed, line{sw.Item, k.items[i].Quantity})
		added = append(added, line{sw.With, k.items[i].Quantity})
		lines[i] = line{sw.With, k.items[i].Quantity}
	}
	return lines, removed, added, nil
}

// checkSwap applies the swap rules that need only the kit; i is the index of
// the swap's item in the kit, or -1.
func (k *Kit) checkSwap(i int, sw Swap, done map[shared.ItemID]struct{}) error {
	if i < 0 {
		return fmt.Errorf("swap of %v in kit %v: %w", sw.Item, k.id, ErrSwapNotInKit)
	}
	if _, twice := done[sw.Item]; twice {
		return fmt.Errorf("swap of %v in kit %v: %w", sw.Item, k.id, ErrSwapRepeated)
	}
	ki := k.items[i]
	if !ki.Swappable {
		return fmt.Errorf("swap of %v in kit %v: %w", sw.Item, k.id, ErrSwapNotAllowed)
	}
	if !slices.Contains(ki.Alternatives, sw.With) {
		return fmt.Errorf("swap of %v for %v in kit %v: %w", sw.Item, sw.With, k.id, ErrSwapNotListed)
	}
	// The kit must not end up holding the same item in two places.
	if slices.ContainsFunc(k.items, func(other KitItem) bool { return other.Item == sw.With }) {
		return fmt.Errorf("swap of %v for %v, already in kit %v: %w", sw.Item, sw.With, k.id, ErrSwapNotAllowed)
	}
	return nil
}

// PriceWithSwaps returns what the client pays for the kit after swaps, using
// single-item prices times quantity (ADR 0023, ADR 0025). With no swaps the
// price is the kit's price, whatever the mode. With swaps it follows the
// kit's SwapMode:
//   - SwapKeepDiscount: kit price − each removed item × quantity + each new
//     item × quantity, so the kit's discount stays;
//   - SwapLoseDiscount: the sum of the resulting items' single-item prices ×
//     quantity.
//
// It returns ErrPriceOnRequest for a kit on request, which has no price
// (ADR 0037), or a swap to an alternative on request; ErrSwapNotInKit,
// ErrSwapNotAllowed, ErrSwapNotListed or ErrSwapRepeated for a swap that
// breaks the rules (see Swap),
// ErrSwapPriceNotPositive when keeping the discount would leave a price of
// zero or less (the owner's discount makes that swap impossible), an
// *ArchivedItemsError for an archived alternative, ErrItemMissing when the
// lookup lacks an item, and shared.ErrCurrencyMismatch when an item is priced
// in another currency than the kit, in either mode.
func (k *Kit) PriceWithSwaps(lookup ItemLookup, swaps []Swap) (shared.Money, error) {
	if k.onRequest {
		return shared.Money{}, fmt.Errorf("price of kit %v: %w", k.id, ErrPriceOnRequest)
	}
	lines, removed, added, err := k.swapped(lookup, swaps)
	if err != nil {
		return shared.Money{}, err
	}
	if len(swaps) == 0 {
		return k.price, nil
	}
	var price shared.Money
	if k.swapMode == SwapLoseDiscount {
		price, err = k.singleTotal(lines, lookup)
	} else {
		price, err = k.keepPrice(lookup, removed, added)
	}
	if err != nil {
		return shared.Money{}, err
	}
	if price.Cents() <= 0 {
		return shared.Money{}, fmt.Errorf("swapped kit %v would cost %v: %w", k.id, price, ErrSwapPriceNotPositive)
	}
	return price, nil
}

// keepPrice is the price − removed + added of SwapKeepDiscount.
func (k *Kit) keepPrice(lookup ItemLookup, removed, added []line) (shared.Money, error) {
	out := k.price
	for _, step := range []struct {
		lines []line
		sign  int
	}{{removed, -1}, {added, 1}} {
		if len(step.lines) == 0 {
			continue
		}
		total, err := k.singleTotal(step.lines, lookup)
		if err != nil {
			return shared.Money{}, err
		}
		if step.sign < 0 {
			out, err = out.Sub(total)
		} else {
			out, err = out.Add(total)
		}
		if err != nil {
			return shared.Money{}, err
		}
	}
	return out, nil
}

// DaysWithSwaps returns the kit's days after swaps: the slowest of the
// resulting items' ready days + assembly + margin, as Days does with the kit's
// own overrides. Errors are those of PriceWithSwaps and Days.
func (k *Kit) DaysWithSwaps(lookup ItemLookup, swaps []Swap, defaultAssembly, defaultMargin int) (KitDays, error) {
	lines, _, _, err := k.swapped(lookup, swaps)
	if err != nil {
		return KitDays{}, err
	}
	assembly, margin := k.effectiveDays(defaultAssembly, defaultMargin)
	return daysOf(lines, lookup, assembly, margin)
}
