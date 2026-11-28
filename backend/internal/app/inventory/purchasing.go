package inventory

import (
	"context"
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Item returns the facts purchasing shows and sends for a stock item: its
// catalog item, name, choices with their ids and labels and the catalog
// item's main supplier (purchase:write or receiving:write). It is what "Repor
// estoque" reads, so it returns ErrStockDisabled with Estoque off: a restock
// line already in Compras keeps its own facts and needs no call. It returns
// an error matching inventory.ErrStockItemNotFound.
func (s *Service) Item(ctx context.Context, id shared.StockItemID) (PurchasingItem, error) {
	by, err := requireAny(ctx, identity.PermPurchaseWrite, identity.PermReceivingWrite)
	if err != nil {
		return PurchasingItem{}, err
	}
	if err := s.stockOn(ctx); err != nil {
		return PurchasingItem{}, err
	}
	si, err := s.d.Repo.StockItem(ctx, by.TenantID(), id)
	if err != nil {
		return PurchasingItem{}, fmt.Errorf("read stock item %s: %w", id, err)
	}
	cat, err := s.catalogItem(ctx, si.Item())
	if err != nil {
		return PurchasingItem{}, err
	}
	return PurchasingItem{
		ID: id, CatalogItem: si.Item(), Name: cat.Name, Choices: choiceViews(cat, si.Choices()),
		Supplier: cat.Supplier, SupplierName: cat.SupplierName,
	}, nil
}

// Suggest returns the quantity "Repor estoque" proposes for a stock item:
// the minimum less what is available, at least 1, and 1 with no minimum
// (purchase:write or receiving:write). It returns an error matching
// inventory.ErrStockItemNotFound.
func (s *Service) Suggest(ctx context.Context, id shared.StockItemID) (int, error) {
	by, err := requireAny(ctx, identity.PermPurchaseWrite, identity.PermReceivingWrite)
	if err != nil {
		return 0, err
	}
	si, err := s.d.Repo.StockItem(ctx, by.TenantID(), id)
	if err != nil {
		return 0, fmt.Errorf("read stock item %s: %w", id, err)
	}
	levels, err := s.d.Repo.Levels(ctx, by.TenantID(), []shared.StockItemID{id})
	if err != nil {
		return 0, fmt.Errorf("read stock level of %s: %w", id, err)
	}
	return suggested(si.Minimum(), levels[id].Available()), nil
}

// Accepts reports whether a catalog item with choices may go into the stock
// now (purchase:write or receiving:write): Estoque is on, the item is of
// origin Estoque and not archived, and the choices fit the options that
// split its stock. It is how Receber itens decides to offer "Guardar no
// estoque". Anything that does not fit answers false, not an error.
func (s *Service) Accepts(ctx context.Context, item shared.ItemID, choices []shared.ChoiceID) (bool, error) {
	if _, err := requireAny(ctx, identity.PermPurchaseWrite, identity.PermReceivingWrite); err != nil {
		return false, err
	}
	if err := s.stockOn(ctx); err != nil {
		if errors.Is(err, ErrStockDisabled) {
			return false, nil
		}
		return false, err
	}
	cats, err := s.d.Catalog.Items(ctx, []shared.ItemID{item})
	if err != nil {
		return false, fmt.Errorf("read catalog item %s: %w", item, err)
	}
	cat, ok := cats[item]
	if !ok {
		return false, nil
	}
	_, _, err = cat.stockKeyOf(choices)
	switch {
	case errors.Is(err, inventory.ErrNotStockItem), errors.Is(err, inventory.ErrChoicesMismatch):
		return false, nil
	case err != nil:
		return false, err
	}
	return true, nil
}

// Receive writes a receipt movement of in.Quantity units, 1 to 9999, with
// the pedido de compra in.Ref, to the stock item of in.CatalogItem and the
// choices that split its stock among in.Choices, creating the stock item
// when it is new (purchase:write or receiving:write). It returns the stock
// item's id.
//
// It returns ErrStockDisabled with Estoque off, inventory.ErrNotStockItem
// for an item that is not of origin Estoque or is archived,
// inventory.ErrChoicesMismatch for choices that do not fit, an error
// matching shared.ErrNotFound for an unknown catalog item, and the
// quantity's validation error.
func (s *Service) Receive(ctx context.Context, in ReceiveInput) (shared.StockItemID, error) {
	by, err := requireAny(ctx, identity.PermPurchaseWrite, identity.PermReceivingWrite)
	if err != nil {
		return shared.StockItemID{}, err
	}
	if err := s.stockOn(ctx); err != nil {
		return shared.StockItemID{}, err
	}
	cat, err := s.catalogItem(ctx, in.CatalogItem)
	if err != nil {
		return shared.StockItemID{}, err
	}
	si, err := s.stockItemFor(ctx, by.TenantID(), cat, in.Choices)
	if err != nil {
		return shared.StockItemID{}, err
	}
	m, err := inventory.NewReceipt(s.spec(by, si.ID(), "", in.Ref), in.Quantity)
	if err != nil {
		return shared.StockItemID{}, err
	}
	if err := s.d.Repo.InsertMovements(ctx, by.TenantID(), []inventory.Movement{m}); err != nil {
		return shared.StockItemID{}, fmt.Errorf("save receipt of %s: %w", si.ID(), err)
	}
	return si.ID(), nil
}
