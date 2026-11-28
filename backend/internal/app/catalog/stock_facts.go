package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// StockFact is what Estoque needs of one catalog item: its name, origin,
// whether it is archived, its options with their "Separa o estoque" flags and
// its main supplier. It carries no price and no cost.
type StockFact struct {
	ID           shared.ItemID
	Name         string
	SourcingMode catalog.SourcingMode
	Archived     bool
	Options      []OptionView
	// MainSupplier is zero, and its name empty, when the item has none.
	MainSupplier     shared.SupplierID
	MainSupplierName string
}

// StockFacts returns the facts of the items in ids that the store has,
// archived ones included, in the order of ids; an id the store does not
// have is left out (catalog:read, every role). The items are read in one
// transaction and the supplier names in one call, so a stock list of many
// items does not open a transaction each.
func (s *Service) StockFacts(ctx context.Context, ids []shared.ItemID) ([]StockFact, error) {
	by, err := reader(ctx)
	if err != nil {
		return nil, err
	}
	var items []*catalog.Item
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		for _, id := range ids {
			it, err := s.items.ByID(ctx, by.TenantID(), id)
			if errors.Is(err, catalog.ErrItemNotFound) {
				continue
			}
			if err != nil {
				return fmt.Errorf("load item %s: %w", id, err)
			}
			items = append(items, it)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var supplierIDs []shared.SupplierID
	for _, it := range items {
		if si, ok := it.MainSupplier(); ok {
			supplierIDs = append(supplierIDs, si.SupplierID())
		}
	}
	names, err := s.supplierNames(ctx, supplierIDs)
	if err != nil {
		return nil, err
	}
	out := make([]StockFact, len(items))
	for i, it := range items {
		out[i] = stockFact(it, names)
	}
	return out, nil
}

func stockFact(it *catalog.Item, names map[shared.SupplierID]string) StockFact {
	f := StockFact{
		ID: it.ID(), Name: it.Name(), SourcingMode: it.SourcingMode(), Archived: it.Archived(), Options: optionViews(it.Options()),
	}
	if si, ok := it.MainSupplier(); ok {
		f.MainSupplier, f.MainSupplierName = si.SupplierID(), names[si.SupplierID()]
	}
	return f
}
