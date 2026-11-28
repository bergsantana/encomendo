package order

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ErrSourcingPending means a payment or a release reached a store page
// order whose sourcing the team's save has not filled yet. The app fills
// it first in every staff save (ADR 0033); reaching this is a bug, so it
// matches no sentinel and answers 500 rather than letting Compras build
// lines with no supplier (security review of PR B).
var ErrSourcingPending = errors.New("order: sourcing not filled before a payment or a release")

// markSourcingPending marks every item of a new store page order as having
// no sourcing yet (ADR 0033).
func (o *Order) markSourcingPending() {
	for li := range o.lines {
		for ii := range o.lines[li].items {
			o.lines[li].items[ii].sourcingPending = true
		}
	}
}

// HasPendingSourcing reports whether an item still waits for its sourcing
// snapshot. The app fills them, from the catalog, in the first staff save
// of a store page order, before anything else of that save (ADR 0033).
func (o *Order) HasPendingSourcing() bool {
	for _, i := range o.Items() {
		if i.sourcingPending {
			return true
		}
	}
	return false
}

// PendingSourcing returns the items that wait for their sourcing, with the
// catalog item each was sold as.
func (o *Order) PendingSourcing() map[shared.OrderItemID]shared.ItemID {
	out := map[shared.OrderItemID]shared.ItemID{}
	for _, i := range o.Items() {
		if i.sourcingPending {
			out[i.id] = i.snapshot.CatalogItem
		}
	}
	return out
}

// FillSourcing takes the sourcing snapshot of the items that wait for one,
// as the catalog gives it now: the moment the team first saves the order
// (the sinal, a release, a change) is when the store commits to it (ADR
// 0033). Every pending item must be in by, and nothing else: it returns
// shared.ErrInvalid otherwise, or for a sourcing the order's currency can't
// hold.
func (o *Order) FillSourcing(by map[shared.OrderItemID]Sourcing) error {
	if o.Closed() && len(by) > 0 {
		return ErrOrderClosed
	}
	pending := o.PendingSourcing()
	if len(by) != len(pending) {
		return fmt.Errorf("order: %d items wait for sourcing, %d given: %w", len(pending), len(by), shared.ErrInvalid)
	}
	currency := o.currency()
	for id, s := range by {
		if _, ok := pending[id]; !ok {
			return fmt.Errorf("order: item %v does not wait for sourcing: %w", id, shared.ErrInvalid)
		}
		if err := checkSourcing(s, currency); err != nil {
			return fmt.Errorf("order: item %v: %w", id, err)
		}
	}
	for li := range o.lines {
		for ii := range o.lines[li].items {
			it := &o.lines[li].items[ii]
			if s, ok := by[it.id]; ok {
				it.sourcing, it.sourcingPending = cloneSourcing(s), false
			}
		}
	}
	return nil
}
