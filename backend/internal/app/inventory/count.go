package inventory

import (
	"context"
	"fmt"
	"slices"
	"strings"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

const msgNoLines = "Informe ao menos um item."

// Count saves a Contagem (inventory:adjust): one adjustment, with the
// reason "Contagem", for each line whose counted quantity differs from what
// is on hand, all with one count id. It is whole or nothing: a line that
// moved since the caller read it refuses the lot with ErrStockMoved, naming
// the ids. The Idempotency-Key is checked after the permission; a replay
// answers the stock items the first save adjusted, found by the count id
// the key remembered, as they are now. A line with no difference is not
// in the answer.
//
// It returns ErrIdempotencyKeyRequired, appshared.ErrIdempotencyKeyReused,
// ErrStockDisabled, ErrStockMoved, inventory.ErrStockItemNotFound, and the
// domain's validation errors on "lines[i].counted" (outside 0 to 1.000.000
// or below what orders have reserved) and "lines[i].stockItemId" (twice).
func (s *Service) Count(ctx context.Context, in CountInput) (CountView, error) {
	by, err := authz.Require(ctx, identity.PermInventoryAdjust)
	if err != nil {
		return CountView{}, err
	}
	if in.Idempotency.IsZero() {
		return CountView{}, ErrIdempotencyKeyRequired
	}
	var out CountView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.stockOn(ctx); err != nil {
			return err
		}
		replayed, ok, err := s.replayCount(ctx, by, in.Idempotency)
		if err != nil || ok {
			out = replayed
			return err
		}
		out, err = s.count(ctx, by, in)
		return err
	})
	return out, err
}

// count is the write of Count, inside its transaction.
func (s *Service) count(ctx context.Context, by shared.Principal, in CountInput) (CountView, error) {
	if len(in.Lines) == 0 {
		return CountView{}, shared.NewValidationError(shared.FieldError{Field: "lines", Message: msgNoLines})
	}
	tenant := by.TenantID()
	items, levels, err := s.lockLines(ctx, tenant, in.Lines)
	if err != nil {
		return CountView{}, err
	}
	lines, err := s.countLines(ctx, in.Lines, items, levels)
	if err != nil {
		return CountView{}, err
	}
	specs, err := inventory.Count(lines)
	if err != nil {
		return CountView{}, err
	}
	countID := s.d.IDs.NewID()
	moves := make([]inventory.Movement, len(specs))
	for i, sp := range specs {
		sp.MovementSpec = s.spec(by, sp.StockItem, "", "")
		sp.Count = countID
		if moves[i], err = inventory.NewAdjustment(sp); err != nil {
			return CountView{}, err
		}
	}
	if len(moves) > 0 {
		if err := s.d.Repo.InsertMovements(ctx, tenant, moves); err != nil {
			return CountView{}, fmt.Errorf("save count %s: %w", countID, err)
		}
	}
	if err := s.d.Idempotency.Remember(ctx, in.Idempotency, countID.String(), idempotencyTTL); err != nil {
		return CountView{}, fmt.Errorf("remember idempotency key: %w", err)
	}
	return s.adjustedBy(ctx, tenant, moves)
}

// lockLines locks the stock items of lines and reads them. It returns
// inventory.ErrStockItemNotFound for a line of a stock item the store does
// not have and *StockMoved, listing every one, when a line's version is
// not the stock item's.
func (s *Service) lockLines(ctx context.Context, tenant shared.TenantID, lines []CountLineInput) (map[shared.StockItemID]*inventory.StockItem, map[shared.StockItemID]inventory.Level, error) {
	ids := make([]shared.StockItemID, len(lines))
	for i, l := range lines {
		ids[i] = l.StockItem
	}
	ids = sortedIDs(ids)
	levels, err := s.d.Repo.LockLevels(ctx, tenant, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("lock stock items: %w", err)
	}
	stored, err := s.d.Repo.StockItemsByID(ctx, tenant, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("read stock items: %w", err)
	}
	items := make(map[shared.StockItemID]*inventory.StockItem, len(stored))
	for _, si := range stored {
		items[si.ID()] = si
	}
	var moved []shared.StockItemID
	for _, l := range lines {
		si, ok := items[l.StockItem]
		if _, locked := levels[l.StockItem]; !ok || !locked {
			return nil, nil, fmt.Errorf("stock item %s: %w", l.StockItem, inventory.ErrStockItemNotFound)
		}
		if si.CheckVersion(l.Version) != nil && !slices.Contains(moved, l.StockItem) {
			moved = append(moved, l.StockItem)
		}
	}
	if len(moved) > 0 {
		return nil, nil, &StockMoved{IDs: moved}
	}
	return items, levels, nil
}

// countLines turns the lines into the domain's, labelled with the item's
// name and choices for the refusal messages.
func (s *Service) countLines(ctx context.Context, lines []CountLineInput, items map[shared.StockItemID]*inventory.StockItem, levels map[shared.StockItemID]inventory.Level) ([]inventory.CountLine, error) {
	list := make([]*inventory.StockItem, 0, len(items))
	for _, si := range items {
		list = append(list, si)
	}
	cats, err := s.catalogOf(ctx, list)
	if err != nil {
		return nil, err
	}
	out := make([]inventory.CountLine, len(lines))
	for i, l := range lines {
		si := items[l.StockItem]
		out[i] = inventory.CountLine{
			StockItem: l.StockItem, Label: label(cats[si.Item()], si), Level: levels[l.StockItem], Counted: l.Counted,
		}
	}
	return out, nil
}

// label names a stock item for a message: "Capacete · Tamanho: M".
func label(cat CatalogItem, si *inventory.StockItem) string {
	parts := []string{cat.Name}
	for _, c := range choiceViews(cat, si.Choices()) {
		parts = append(parts, c.Name+": "+c.Label)
	}
	return strings.Join(parts, " · ")
}

// replayCount answers a key already used: the stock items the count adjusted,
// as they are now. A key that made anything else was reused for another
// request.
func (s *Service) replayCount(ctx context.Context, by shared.Principal, k appshared.IdempotencyKey) (CountView, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, k)
	if err != nil || !ok {
		return CountView{}, false, err
	}
	countID, err := shared.ParseID(resource)
	if err != nil {
		return CountView{}, false, appshared.ErrIdempotencyKeyReused
	}
	moves, err := s.d.Repo.MovementsOfCount(ctx, by.TenantID(), countID)
	if err != nil {
		return CountView{}, false, fmt.Errorf("read movements of count %s: %w", countID, err)
	}
	v, err := s.adjustedBy(ctx, by.TenantID(), moves)
	return v, err == nil, err
}

// adjustedBy returns the stock items moves changed, as they are now, once
// each, in the order of the moves.
func (s *Service) adjustedBy(ctx context.Context, tenant shared.TenantID, moves []inventory.Movement) (CountView, error) {
	var ids []shared.StockItemID
	for _, m := range moves {
		if !slices.Contains(ids, m.StockItem()) {
			ids = append(ids, m.StockItem())
		}
	}
	out := CountView{Items: []StockItemView{}}
	if len(ids) == 0 {
		return out, nil
	}
	items, err := s.d.Repo.StockItemsByID(ctx, tenant, ids)
	if err != nil {
		return CountView{}, fmt.Errorf("read adjusted stock items: %w", err)
	}
	views, err := s.viewsOf(ctx, tenant, items)
	if err != nil {
		return CountView{}, err
	}
	out.Items = views
	return out, nil
}
