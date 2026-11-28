package inventory

import (
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ChoiceView is one choice that splits a stock item: its option and the
// option's name ("Tamanho"), and the choice and its label ("M"). The ids let
// a screen match a stock item to the options of its catalog item.
type ChoiceView struct {
	Option shared.OptionID
	Choice shared.ChoiceID
	Name   string
	Label  string
}

// StockItemView is one stock item with its quantities. Available is what a
// new order can take; Low says Available is below Minimum.
type StockItemView struct {
	ID        shared.StockItemID
	Item      shared.ItemID
	Name      string
	Choices   []ChoiceView
	OnHand    int
	Reserved  int
	Available int
	Minimum   *int
	Low       bool
	Version   int
}

// ReviseReason says why a stock item shows under "Revise o estoque".
type ReviseReason string

// The reasons, which are the contract's values.
const (
	// ReviseOptionsChanged: the stored choices no longer match the options
	// that split the item's stock.
	ReviseOptionsChanged ReviseReason = "options_changed"
	// ReviseNotStockItem: the catalog item is no longer of origin Estoque.
	ReviseNotStockItem ReviseReason = "not_stock_item"
	// ReviseArchived: the catalog item was archived.
	ReviseArchived ReviseReason = "archived"
)

// ReviseView is a stock item to revise: it can still be adjusted, to zero
// for one that no longer exists (ADR 0032).
type ReviseView struct {
	StockItemView
	Reason ReviseReason
}

// StockView is Estoque's list. Revise holds the stock items that do not
// fit the catalog any more; they are not in Items.
type StockView struct {
	Items  []StockItemView
	Revise []ReviseView
}

// MovementView is one line of a stock item's history. ByName is empty for
// a movement the system wrote or a member who left the store.
type MovementView struct {
	ID       shared.MovementID
	Kind     inventory.MovementKind
	Quantity int // signed
	Reason   inventory.AdjustReason
	Note     string
	Ref      string
	By       shared.UserID
	ByName   string
	At       time.Time
	// Day is the store's day the movement fell on.
	Day shared.CivilDate
}

// CountView is the answer of a Contagem: the stock items it adjusted, as
// they are now. A row with no difference is not in it.
type CountView struct {
	Items []StockItemView
}

// LowStockView is a stock item below its minimum, with the quantity
// "Repor estoque" suggests.
type LowStockView struct {
	StockItemView
	Suggested int
}

// TodayView is Hoje's stock entries: the day and the stock items below
// their minimum, fewest available first.
type TodayView struct {
	Date     shared.CivilDate
	LowStock []LowStockView
}

// PurchasingItem is what purchasing shows and sends for a stock item.
type PurchasingItem struct {
	ID          shared.StockItemID
	CatalogItem shared.ItemID
	Name        string
	Choices     []ChoiceView
	// Supplier is the catalog item's main supplier, zero with none.
	Supplier     shared.SupplierID
	SupplierName string
}
