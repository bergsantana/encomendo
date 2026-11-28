package dto

import (
	"fmt"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// maxCountLines is the contract's bound on the rows of one Contagem.
const maxCountLines = 1000

// maxEntryChoices is the contract's bound on the choices of an Entrada.
const maxEntryChoices = 20

// StockChoice is the StockChoice schema.
type StockChoice struct {
	OptionID shared.OptionID `json:"optionId"`
	ChoiceID shared.ChoiceID `json:"choiceId"`
	Name     string          `json:"name"`
	Label    string          `json:"label"`
}

// StockItem is the StockItem schema. Staff data: no client view has it.
type StockItem struct {
	ID          shared.StockItemID `json:"id"`
	CatalogItem shared.ItemID      `json:"catalogItemId"`
	Name        string             `json:"name"`
	Choices     []StockChoice      `json:"choices"`
	OnHand      int                `json:"onHand"`
	Reserved    int                `json:"reserved"`
	Available   int                `json:"available"`
	MinQuantity *int               `json:"minQuantity"`
	Low         bool               `json:"low"`
	Version     int                `json:"version"`
}

// NewStockItem maps a stock item.
func NewStockItem(v appinventory.StockItemView) StockItem {
	out := StockItem{
		ID: v.ID, CatalogItem: v.Item, Name: v.Name, Choices: make([]StockChoice, 0, len(v.Choices)),
		OnHand: v.OnHand, Reserved: v.Reserved, Available: v.Available, MinQuantity: v.Minimum, Low: v.Low, Version: v.Version,
	}
	for _, c := range v.Choices {
		out.Choices = append(out.Choices, StockChoice{OptionID: c.Option, ChoiceID: c.Choice, Name: c.Name, Label: c.Label})
	}
	return out
}

// StockReview is the StockReview schema.
type StockReview struct {
	StockItem StockItem                 `json:"stockItem"`
	Reason    appinventory.ReviseReason `json:"reason"`
}

// StockList is the StockList schema.
type StockList struct {
	Items  []StockItem   `json:"items"`
	Review []StockReview `json:"review"`
}

// NewStockList maps Estoque's list.
func NewStockList(v appinventory.StockView) StockList {
	out := StockList{Items: make([]StockItem, 0, len(v.Items)), Review: make([]StockReview, 0, len(v.Revise))}
	for _, it := range v.Items {
		out.Items = append(out.Items, NewStockItem(it))
	}
	for _, r := range v.Revise {
		out.Review = append(out.Review, StockReview{StockItem: NewStockItem(r.StockItemView), Reason: r.Reason})
	}
	return out
}

// StockMovement is the StockMovement schema: only the fields its kind uses
// are written.
type StockMovement struct {
	ID       shared.MovementID      `json:"id"`
	Kind     inventory.MovementKind `json:"kind"`
	Quantity int                    `json:"quantity"`
	Reason   inventory.AdjustReason `json:"reason,omitempty"`
	Note     string                 `json:"note,omitempty"`
	Ref      string                 `json:"ref,omitempty"`
	At       time.Time              `json:"at"`
	By       *Actor                 `json:"by"`
}

// NewStockMovement maps a movement; one the system wrote has no actor.
func NewStockMovement(v appinventory.MovementView) StockMovement {
	out := StockMovement{
		ID: v.ID, Kind: v.Kind, Quantity: v.Quantity, Reason: v.Reason, Note: v.Note, Ref: v.Ref, At: v.At.UTC(),
	}
	if !v.By.IsZero() {
		out.By = &Actor{ID: v.By, Name: v.ByName}
	}
	return out
}

// StockCountResult is the StockCountResult schema.
type StockCountResult struct {
	Adjusted []StockItem `json:"adjusted"`
}

// NewStockCountResult maps the stock items a Contagem adjusted.
func NewStockCountResult(v appinventory.CountView) StockCountResult {
	out := StockCountResult{Adjusted: make([]StockItem, 0, len(v.Items))}
	for _, it := range v.Items {
		out.Adjusted = append(out.Adjusted, NewStockItem(it))
	}
	return out
}

// InventoryToday is the InventoryToday schema. The suggested quantity of
// "Repor estoque" is not in it: the restock line suggests its own.
type InventoryToday struct {
	Low []StockItem `json:"low"`
}

// NewInventoryToday maps Hoje's "Estoque baixo".
func NewInventoryToday(v appinventory.TodayView) InventoryToday {
	out := InventoryToday{Low: make([]StockItem, 0, len(v.LowStock))}
	for _, l := range v.LowStock {
		out.Low = append(out.Low, NewStockItem(l.StockItemView))
	}
	return out
}

// StockEntryRequest is POST /inventory/entries.
type StockEntryRequest struct {
	CatalogItemID *string  `json:"catalogItemId"`
	ChoiceIDs     []string `json:"choiceIds"`
	Quantity      *int     `json:"quantity"`
	Note          string   `json:"note"`
}

// Input returns the use case's input with the call's Idempotency-Key, or a
// ValidationError. The ranges of the quantity and the note are the domain's.
func (r StockEntryRequest) Input(key appshared.IdempotencyKey) (appinventory.EntryInput, error) {
	var f fields
	choices := needList(&f, r.ChoiceIDs, "choiceIds")
	if len(choices) > maxEntryChoices {
		f.add("choiceIds", "Use até 20 escolhas.")
	}
	in := appinventory.EntryInput{
		Item: needID[shared.ItemID](&f, r.CatalogItemID, "catalogItemId"), Choices: parseIDs[shared.ChoiceID](&f, choices, "choiceIds"),
		Quantity: need(&f, r.Quantity, "quantity"), Note: r.Note, Idempotency: key,
	}
	return in, f.err()
}

// StockAdjustmentRequest is POST /inventory/stock/{stockItemId}/adjustments.
type StockAdjustmentRequest struct {
	OnHand  *int    `json:"onHand"`
	Reason  *string `json:"reason"`
	Note    string  `json:"note"`
	Version *int    `json:"version"`
}

// Input returns the use case's input for the stock item, or a
// ValidationError.
func (r StockAdjustmentRequest) Input(id shared.StockItemID) (appinventory.AdjustInput, error) {
	var f fields
	in := appinventory.AdjustInput{
		ID: id, NewOnHand: need(&f, r.OnHand, "onHand"), Reason: inventory.AdjustReason(need(&f, r.Reason, "reason")),
		Note: r.Note, Version: needVersion(&f, r.Version),
	}
	return in, f.err()
}

// StockMinimumRequest is PUT /inventory/stock/{stockItemId}/minimum: the key
// is required, and null removes the warning.
type StockMinimumRequest struct {
	MinQuantity Optional[int] `json:"minQuantity"`
	Version     *int          `json:"version"`
}

// Input returns the use case's input for the stock item, or a
// ValidationError.
func (r StockMinimumRequest) Input(id shared.StockItemID) (appinventory.MinimumInput, error) {
	var f fields
	needKey(&f, r.MinQuantity, "minQuantity")
	in := appinventory.MinimumInput{ID: id, Version: needVersion(&f, r.Version)}
	if v, ok := nullable(r.MinQuantity); ok {
		in.Minimum = &v
	}
	return in, f.err()
}

// StockCountLineRequest is one counted row of a Contagem.
type StockCountLineRequest struct {
	StockItemID *string `json:"stockItemId"`
	Counted     *int    `json:"counted"`
	Version     *int    `json:"version"`
}

// StockCountRequest is POST /inventory/counts.
type StockCountRequest struct {
	Lines []StockCountLineRequest `json:"lines"`
}

// Input returns the use case's input with the call's Idempotency-Key, or a
// ValidationError naming each row that is incomplete.
func (r StockCountRequest) Input(key appshared.IdempotencyKey) (appinventory.CountInput, error) {
	var f fields
	lines := needList(&f, r.Lines, "lines")
	if len(lines) > maxCountLines {
		f.add("lines", "Use até 1.000 itens por contagem.")
	}
	in := appinventory.CountInput{Idempotency: key}
	for i, l := range lines {
		in.Lines = append(in.Lines, appinventory.CountLineInput{
			StockItem: needID[shared.StockItemID](&f, l.StockItemID, fmt.Sprintf("lines[%d].stockItemId", i)),
			Counted:   need(&f, l.Counted, fmt.Sprintf("lines[%d].counted", i)),
			Version:   needAtLeastOne(&f, l.Version, fmt.Sprintf("lines[%d].version", i)),
		})
	}
	return in, f.err()
}
