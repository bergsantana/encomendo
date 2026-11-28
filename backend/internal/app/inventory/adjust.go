package inventory

import (
	"context"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Adjust sets what is on hand of one stock item to in.NewOnHand, with a
// reason (inventory:adjust), by writing one adjustment of the difference.
// There is no Idempotency-Key: the quantity is absolute and the version is
// checked, so a retry is a version conflict, never a second adjustment. A
// stock item to revise is adjusted the same way, to zero for one that no
// longer exists (ADR 0032).
//
// It returns ErrStockDisabled, inventory.ErrStockItemNotFound,
// shared.ErrVersionConflict for a stale version, and the domain's
// validation errors: no reason, the same quantity as now, or below what
// orders have reserved ("A quantidade não pode ficar abaixo do reservado
// ({n}).").
func (s *Service) Adjust(ctx context.Context, in AdjustInput) (StockItemView, error) {
	by, err := authz.Require(ctx, identity.PermInventoryAdjust)
	if err != nil {
		return StockItemView{}, err
	}
	var out StockItemView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.stockOn(ctx); err != nil {
			return err
		}
		levels, err := s.d.Repo.LockLevels(ctx, by.TenantID(), []shared.StockItemID{in.ID})
		if err != nil {
			return fmt.Errorf("lock stock item %s: %w", in.ID, err)
		}
		level, ok := levels[in.ID]
		if !ok {
			return fmt.Errorf("stock item %s: %w", in.ID, inventory.ErrStockItemNotFound)
		}
		si, err := s.d.Repo.StockItem(ctx, by.TenantID(), in.ID)
		if err != nil {
			return fmt.Errorf("read stock item %s: %w", in.ID, err)
		}
		if err := si.CheckVersion(in.Version); err != nil {
			return err
		}
		m, err := inventory.NewAdjustment(inventory.AdjustmentSpec{
			MovementSpec: s.spec(by, in.ID, in.Note, ""), Level: level, NewOnHand: in.NewOnHand, Reason: in.Reason,
		})
		if err != nil {
			return err
		}
		if err := s.d.Repo.InsertMovements(ctx, by.TenantID(), []inventory.Movement{m}); err != nil {
			return fmt.Errorf("save adjustment of %s: %w", in.ID, err)
		}
		out, err = s.viewOf(ctx, by.TenantID(), in.ID)
		return err
	})
	return out, err
}

// SetMinimum sets the "Estoque mínimo" of one stock item, nil for no
// warning (inventory:adjust), at the version the caller read. It returns
// ErrStockDisabled, inventory.ErrStockItemNotFound,
// shared.ErrVersionConflict for a stale version, and a validation error on
// "minQuantity" for a minimum outside 0 to 1.000.000.
func (s *Service) SetMinimum(ctx context.Context, in MinimumInput) (StockItemView, error) {
	by, err := authz.Require(ctx, identity.PermInventoryAdjust)
	if err != nil {
		return StockItemView{}, err
	}
	var out StockItemView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.stockOn(ctx); err != nil {
			return err
		}
		si, err := s.d.Repo.StockItem(ctx, by.TenantID(), in.ID)
		if err != nil {
			return fmt.Errorf("read stock item %s: %w", in.ID, err)
		}
		if err := si.CheckVersion(in.Version); err != nil {
			return err
		}
		if err := si.SetMinimum(in.Minimum); err != nil {
			return err
		}
		if err := s.d.Repo.UpdateStockItem(ctx, si); err != nil {
			return fmt.Errorf("save stock item %s: %w", in.ID, err)
		}
		out, err = s.viewOf(ctx, by.TenantID(), in.ID)
		return err
	})
	return out, err
}
