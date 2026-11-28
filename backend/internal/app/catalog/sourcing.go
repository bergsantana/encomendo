package catalog

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SupplierSnapshot is the staff-only side of one order item: its main and
// backup suppliers with their lead days, and its cost. It is what StoreLines
// leaves out and OrderLines adds, for an order that a client placed.
type SupplierSnapshot struct {
	MainSupplier   *SupplierFact // nil for in-house items
	BackupSupplier *SupplierFact
	Cost           *shared.Money // the in-house cost or the main supplier's cost; nil when unknown
}

// Sourcing returns the supplier and cost part of OrderLines for items
// already chosen, such as the items of a store page order that StoreLines
// resolved without them. It needs order:write and reads costs whatever the
// caller's role: the order views decide who sees them (identity.SeesCosts).
// It is never cached, since it carries costs.
//
// It returns catalog.ErrItemNotFound for an id the store does not have. An
// archived item still answers: the order already holds it.
func (s *Service) Sourcing(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]SupplierSnapshot, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return nil, err
	}
	out := make(map[shared.ItemID]SupplierSnapshot, len(ids))
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, id := range distinctItemIDs(ids) {
			it, err := s.items.ByID(ctx, by.TenantID(), id)
			if err != nil {
				return fmt.Errorf("item %s: %w", id, err)
			}
			item := OrderItem{Cost: it.Cost()}
			if err := s.supplierFacts(ctx, it, &item); err != nil {
				return err
			}
			out[id] = SupplierSnapshot{MainSupplier: item.MainSupplier, BackupSupplier: item.BackupSupplier, Cost: item.Cost}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
