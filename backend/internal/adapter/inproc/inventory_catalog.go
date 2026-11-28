package inproc

import (
	"context"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CatalogStockFacts is what InventoryCatalog needs of app/catalog:
// *appcatalog.Service.StockFacts.
type CatalogStockFacts interface {
	StockFacts(ctx context.Context, ids []shared.ItemID) ([]appcatalog.StockFact, error)
}

// InventoryCatalog implements appinventory.Catalog over app/catalog. It only
// translates: the catalog use case authorizes the caller (catalog:read,
// which every role has) and the caller's transaction goes through
// unchanged.
type InventoryCatalog struct{ catalog CatalogStockFacts }

var _ appinventory.Catalog = (*InventoryCatalog)(nil)

// NewInventoryCatalog returns the adapter over c.
func NewInventoryCatalog(c CatalogStockFacts) *InventoryCatalog { return &InventoryCatalog{catalog: c} }

// Items implements appinventory.Catalog.
func (a *InventoryCatalog) Items(ctx context.Context, ids []shared.ItemID) (map[shared.ItemID]appinventory.CatalogItem, error) {
	facts, err := a.catalog.StockFacts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[shared.ItemID]appinventory.CatalogItem, len(facts))
	for _, f := range facts {
		item := appinventory.CatalogItem{
			ID: f.ID, Name: f.Name, Mode: f.SourcingMode, Archived: f.Archived,
			Supplier: f.MainSupplier, SupplierName: f.MainSupplierName,
			Options: make([]appinventory.CatalogOption, len(f.Options)),
		}
		for i, o := range f.Options {
			opt := appinventory.CatalogOption{ID: o.ID, Name: o.Name, SplitsStock: o.SplitsStock, Choices: make([]appinventory.CatalogChoice, len(o.Choices))}
			for j, c := range o.Choices {
				opt.Choices[j] = appinventory.CatalogChoice{ID: c.ID, Label: c.Label}
			}
			item.Options[i] = opt
		}
		out[f.ID] = item
	}
	return out, nil
}
