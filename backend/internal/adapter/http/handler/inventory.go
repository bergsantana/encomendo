package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// InventoryDeps is what the Estoque handlers need.
type InventoryDeps struct {
	UseCases appinventory.UseCases
	Log      *slog.Logger
}

// Inventory serves /api/v1/admin/inventory/*: Estoque. The router puts authn
// and the suspended-store check in front, and the use cases authorize
// (order:read to look, inventory:adjust to change) and answer 409
// stock_disabled when the store has Estoque off. Every answer is staff data:
// a store page, tracking or client view never has a stock field (ADR 0032).
// A handler decodes, calls one use case, maps and answers.
type Inventory struct {
	uc  appinventory.UseCases
	log *slog.Logger
}

// NewInventory returns the Estoque handlers, or an error when a dependency
// is missing.
func NewInventory(d InventoryDeps) (*Inventory, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the Estoque handlers need use cases and a logger")
	}
	return &Inventory{uc: d.UseCases, log: d.Log}, nil
}

// stockItemID reads {stockItemId} from the path.
func (h *Inventory) stockItemID(w http.ResponseWriter, r *http.Request) (shared.StockItemID, bool) {
	return idParam[shared.StockItemID](w, r, h.log, "stockItemId")
}

// ListStock is GET /api/v1/admin/inventory/stock: q filters by name and low
// keeps what is below its minimum.
func (h *Inventory) ListStock(w http.ResponseWriter, r *http.Request) {
	f, err := readStockFilter(r)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	v, err := h.uc.Stock(r.Context(), f)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewStockList(v) })
}

// readStockFilter reads the search text and the low flag of the list.
func readStockFilter(r *http.Request) (appinventory.StockFilter, error) {
	q, err := readListQuery(r, false)
	if err != nil {
		return appinventory.StockFilter{}, err
	}
	low, err := boolQuery(r, "low")
	return appinventory.StockFilter{Query: q.text, LowOnly: low}, err
}

// boolQuery reads a true or false query flag; absent is false. Any other
// value is 400 invalid on the flag.
func boolQuery(r *http.Request, name string) (bool, error) {
	switch r.URL.Query().Get(name) {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	default:
		return false, shared.NewValidationError(shared.FieldError{Field: name, Message: "Use true ou false."})
	}
}

// ListStockMovements is GET
// /api/v1/admin/inventory/stock/{stockItemId}/movements: one page, newest
// first.
func (h *Inventory) ListStockMovements(w http.ResponseWriter, r *http.Request) {
	id, ok := h.stockItemID(w, r)
	if !ok {
		return
	}
	page, err := pageRequest(r)
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	p, err := h.uc.Movements(r.Context(), id, page)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewPage(p, dto.NewStockMovement) })
}

// RecordStockEntry is POST /api/v1/admin/inventory/entries: 201, also for a
// replay of the same Idempotency-Key and body. A missing key is 400
// idempotency_key_required, after the permission check.
func (h *Inventory) RecordStockEntry(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeKeyed(w, r, h.log, dto.StockEntryRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.Entry(r.Context(), in)
	reply(w, r, h.log, http.StatusCreated, err, func() any { return dto.NewStockItem(v) })
}

// AdjustStock is POST
// /api/v1/admin/inventory/stock/{stockItemId}/adjustments.
func (h *Inventory) AdjustStock(w http.ResponseWriter, r *http.Request) {
	id, ok := h.stockItemID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.StockAdjustmentRequest) (appinventory.AdjustInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.Adjust(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewStockItem(v) })
}

// SetStockMinimum is PUT /api/v1/admin/inventory/stock/{stockItemId}/minimum.
func (h *Inventory) SetStockMinimum(w http.ResponseWriter, r *http.Request) {
	id, ok := h.stockItemID(w, r)
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.StockMinimumRequest) (appinventory.MinimumInput, error) { return req.Input(id) })
	if !ok {
		return
	}
	v, err := h.uc.SetMinimum(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewStockItem(v) })
}

// RecordStockCount is POST /api/v1/admin/inventory/counts: 200, also for a
// replay of the same Idempotency-Key and body. It is whole or nothing: a row
// that moved since it was read is 409 stock_moved and nothing is saved.
func (h *Inventory) RecordStockCount(w http.ResponseWriter, r *http.Request) {
	in, ok := decodeKeyed(w, r, h.log, dto.StockCountRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.Count(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewStockCountResult(v) })
}

// Today is GET /api/v1/admin/inventory/today: Hoje's "Estoque baixo". With
// Estoque off it answers no entries.
func (h *Inventory) Today(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Today(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewInventoryToday(v) })
}
