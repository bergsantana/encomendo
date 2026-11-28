package inventory

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// stockable reports whether the catalog item may be counted in the stock:
// it is of origin Estoque and not archived (ADR 0032).
func (c CatalogItem) stockable() bool {
	return c.Mode == catalog.ModeStock && !c.Archived
}

// splitOptions returns the item's options as the domain matches choices.
func (c CatalogItem) splitOptions() []inventory.SplitOption {
	out := make([]inventory.SplitOption, len(c.Options))
	for i, o := range c.Options {
		choices := make([]shared.ChoiceID, len(o.Choices))
		for j, ch := range o.Choices {
			choices[j] = ch.ID
		}
		out[i] = inventory.SplitOption{Name: o.Name, Splits: o.SplitsStock, Choices: choices}
	}
	return out
}

// stockKeyOf returns the choices and key that split the stock of a
// stockable catalog item, from the choices of an order line or an entry. It
// returns inventory.ErrNotStockItem for an item that is not stockable and
// inventory.ErrChoicesMismatch for choices that do not fit.
func (c CatalogItem) stockKeyOf(chosen []shared.ChoiceID) ([]shared.ChoiceID, inventory.ChoiceKey, error) {
	if !c.stockable() {
		return nil, "", inventory.ErrNotStockItem
	}
	split, err := inventory.SplitChoices(c.splitOptions(), chosen)
	if err != nil {
		return nil, "", err
	}
	return split, inventory.KeyOf(split), nil
}

// reviseReason says why a stock item no longer fits its catalog item, and
// false when it does. A catalog item the store no longer has counts as not
// of origin Estoque. Precedence: not_stock_item, archived, options_changed.
func reviseReason(si *inventory.StockItem, cat CatalogItem, found bool) (ReviseReason, bool) {
	switch {
	case !found || cat.Mode != catalog.ModeStock:
		return ReviseNotStockItem, true
	case cat.Archived:
		return ReviseArchived, true
	}
	split, err := inventory.SplitChoices(cat.splitOptions(), si.Choices())
	if err != nil || inventory.KeyOf(split) != si.Key() {
		return ReviseOptionsChanged, true
	}
	return "", false
}
