package inventory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Stock lists the stock items with what is on hand, reserved and available
// (order:read). The ones that no longer fit the catalog item are listed
// apart, in Revise, with the reason: the options that split the stock
// changed, the item is no longer of origin Estoque, or it was archived
// (ADR 0032). Both lists are sorted by item name. It returns
// ErrStockDisabled with Estoque off.
func (s *Service) Stock(ctx context.Context, f StockFilter) (StockView, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return StockView{}, err
	}
	out := StockView{Items: []StockItemView{}, Revise: []ReviseView{}}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.stockOn(ctx); err != nil {
			return err
		}
		rows, err := s.rows(ctx, by.TenantID())
		if err != nil {
			return err
		}
		for _, r := range rows {
			switch {
			case !f.keeps(r.StockItemView):
			case r.revise:
				out.Revise = append(out.Revise, ReviseView{StockItemView: r.StockItemView, Reason: r.reason})
			default:
				out.Items = append(out.Items, r.StockItemView)
			}
		}
		sortViews(out.Items, func(v StockItemView) StockItemView { return v })
		sortViews(out.Revise, func(v ReviseView) StockItemView { return v.StockItemView })
		return nil
	})
	return out, err
}

// row is a stock item's view with the catalog's verdict on it.
type row struct {
	StockItemView
	revise bool
	reason ReviseReason
}

// rows reads every stock item of the store with its level and whether it
// still fits the catalog.
func (s *Service) rows(ctx context.Context, tenant shared.TenantID) ([]row, error) {
	items, err := s.d.Repo.StockItems(ctx, tenant)
	if err != nil {
		return nil, fmt.Errorf("list stock items: %w", err)
	}
	views, err := s.viewsOf(ctx, tenant, items)
	if err != nil {
		return nil, err
	}
	cats, err := s.catalogOf(ctx, items)
	if err != nil {
		return nil, err
	}
	out := make([]row, len(items))
	for i, si := range items {
		cat, found := cats[si.Item()]
		reason, bad := reviseReason(si, cat, found)
		out[i] = row{StockItemView: views[i], revise: bad, reason: reason}
	}
	return out, nil
}

// keeps reports whether v passes the filter.
func (f StockFilter) keeps(v StockItemView) bool {
	if f.LowOnly && !v.Low {
		return false
	}
	q := strings.TrimSpace(f.Query)
	return q == "" || strings.Contains(strings.ToLower(v.Name), strings.ToLower(q))
}

// Movements lists a stock item's movements, newest first (order:read). It
// returns inventory.ErrStockItemNotFound for a stock item the store does not
// have and ErrStockDisabled with Estoque off.
func (s *Service) Movements(ctx context.Context, id shared.StockItemID, p shared.PageRequest) (shared.Page[MovementView], error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return shared.Page[MovementView]{}, err
	}
	var out shared.Page[MovementView]
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.stockOn(ctx); err != nil {
			return err
		}
		if _, err := s.d.Repo.StockItem(ctx, by.TenantID(), id); err != nil {
			return fmt.Errorf("read stock item %s: %w", id, err)
		}
		page, err := s.d.Repo.Movements(ctx, by.TenantID(), id, p)
		if err != nil {
			return fmt.Errorf("list movements of %s: %w", id, err)
		}
		out, err = s.movementViews(ctx, by.TenantID(), page)
		return err
	})
	return out, err
}

// movementViews names the authors of a page of movements and gives each the
// store's day.
func (s *Service) movementViews(ctx context.Context, tenant shared.TenantID, page shared.Page[inventory.Movement]) (shared.Page[MovementView], error) {
	loc, err := s.d.Store.Location(ctx)
	if err != nil {
		return shared.Page[MovementView]{}, fmt.Errorf("store time zone: %w", err)
	}
	var authors []shared.UserID
	for _, m := range page.Items {
		if by := m.Record().By; !by.IsZero() {
			authors = append(authors, by)
		}
	}
	names := map[shared.UserID]string{}
	if len(authors) > 0 {
		if names, err = s.d.Repo.StaffNames(ctx, tenant, authors); err != nil {
			return shared.Page[MovementView]{}, fmt.Errorf("read staff names: %w", err)
		}
	}
	out := shared.Page[MovementView]{Items: make([]MovementView, len(page.Items)), NextCursor: page.NextCursor}
	for i, m := range page.Items {
		r := m.Record()
		out.Items[i] = MovementView{
			ID: r.ID, Kind: r.Kind, Quantity: r.Quantity, Reason: r.Reason, Note: r.Note, Ref: r.Ref,
			By: r.By, ByName: names[r.By], At: r.At, Day: shared.DateOf(r.At, loc),
		}
	}
	return out, nil
}

// Today is Hoje's "Estoque baixo" (inventory:adjust): the stock items whose
// available quantity is below their minimum, fewest available first, each
// with the quantity "Repor estoque" would suggest. A stock item to revise is
// left out, since it cannot be restocked. With Estoque off it answers no
// entries.
func (s *Service) Today(ctx context.Context) (TodayView, error) {
	by, err := authz.Require(ctx, identity.PermInventoryAdjust)
	if err != nil {
		return TodayView{}, err
	}
	out := TodayView{LowStock: []LowStockView{}}
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		day, err := s.d.Store.Today(ctx)
		if err != nil {
			return fmt.Errorf("store day: %w", err)
		}
		out.Date = day
		switch err := s.stockOn(ctx); {
		case errors.Is(err, ErrStockDisabled):
			return nil
		case err != nil:
			return err
		}
		rows, err := s.rows(ctx, by.TenantID())
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Low && !r.revise {
				out.LowStock = append(out.LowStock, LowStockView{StockItemView: r.StockItemView, Suggested: suggested(r.Minimum, r.Available)})
			}
		}
		sortViews(out.LowStock, func(v LowStockView) StockItemView { return v.StockItemView })
		slices.SortStableFunc(out.LowStock, func(a, b LowStockView) int { return cmp.Compare(a.Available, b.Available) })
		return nil
	})
	return out, err
}

// suggested is the quantity "Repor estoque" proposes: the minimum less what
// is available, at least 1.
func suggested(minimum *int, available int) int {
	if minimum == nil {
		return 1
	}
	return max(1, *minimum-available)
}
