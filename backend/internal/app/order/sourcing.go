package order

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// loadForWrite is load for a staff write: a store page order's pending
// sourcing is filled first (ensureSourcing), so the domain's payment,
// release and change never meet an item without its sourcing.
func (s *Service) loadForWrite(ctx context.Context, tenant shared.TenantID, id shared.OrderID) (*order.Order, error) {
	o, err := s.load(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	if err := s.ensureSourcing(ctx, o); err != nil {
		return nil, err
	}
	return o, nil
}

// ensureSourcing fills the sourcing a store page order was placed without
// (a store page scope reads no supplier or cost), from the catalog as it is
// now, in the staff save's own transaction: the team's first save of the
// order (the sinal, a release, a change) is when the store commits to it,
// so that is the cost it takes (ADR 0033). An item the catalog gives no
// sourcing gets an empty one, as a staff order's item with no supplier and
// no cost has. An order with nothing pending is left alone.
func (s *Service) ensureSourcing(ctx context.Context, o *order.Order) error {
	if !o.HasPendingSourcing() {
		return nil
	}
	pending := o.PendingSourcing()
	var ids []shared.ItemID
	for _, item := range pending {
		if !slices.Contains(ids, item) {
			ids = append(ids, item)
		}
	}
	// Map order is random; a sorted ask keeps the call repeatable.
	slices.SortFunc(ids, func(a, b shared.ItemID) int { return cmp.Compare(a.String(), b.String()) })
	got, err := s.d.Catalog.Sourcing(ctx, ids)
	if err != nil {
		return fmt.Errorf("sourcing of order %s: %w", o.ID(), err)
	}
	fill := make(map[shared.OrderItemID]order.Sourcing, len(pending))
	for item, catalogItem := range pending {
		fill[item] = got[catalogItem]
	}
	if err := o.FillSourcing(fill); err != nil {
		return fmt.Errorf("fill the sourcing of order %s: %w", o.ID(), err)
	}
	return nil
}
