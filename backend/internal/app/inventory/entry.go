package inventory

import (
	"context"
	"errors"
	"fmt"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Entry adds units to the stock item of a catalog item and the choices
// that split its stock (inventory:adjust), creating the stock item the
// first time, once: the same item and choices, in any order, are one stock
// item. The Idempotency-Key is checked after the permission; a replay
// answers the stock item as it is now and adds nothing.
//
// It returns ErrIdempotencyKeyRequired, appshared.ErrIdempotencyKeyReused,
// ErrStockDisabled, inventory.ErrNotStockItem for an item that is not of
// origin Estoque or is archived, inventory.ErrChoicesMismatch ("Escolha
// {opção}.") for choices that do not fit, and the quantity's and note's
// validation errors.
func (s *Service) Entry(ctx context.Context, in EntryInput) (StockItemView, error) {
	by, err := authz.Require(ctx, identity.PermInventoryAdjust)
	if err != nil {
		return StockItemView{}, err
	}
	if in.Idempotency.IsZero() {
		return StockItemView{}, ErrIdempotencyKeyRequired
	}
	var out StockItemView
	err = s.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.stockOn(ctx); err != nil {
			return err
		}
		replayed, ok, err := s.replayEntry(ctx, by, in.Idempotency)
		if err != nil || ok {
			out = replayed
			return err
		}
		out, err = s.entry(ctx, by, in)
		return err
	})
	return out, err
}

// entry is the write of Entry, inside its transaction.
func (s *Service) entry(ctx context.Context, by shared.Principal, in EntryInput) (StockItemView, error) {
	cat, err := s.catalogItem(ctx, in.Item)
	if err != nil {
		return StockItemView{}, err
	}
	si, err := s.stockItemFor(ctx, by.TenantID(), cat, in.Choices)
	if err != nil {
		return StockItemView{}, err
	}
	m, err := inventory.NewEntry(s.spec(by, si.ID(), in.Note, ""), in.Quantity)
	if err != nil {
		return StockItemView{}, err
	}
	if err := s.d.Repo.InsertMovements(ctx, by.TenantID(), []inventory.Movement{m}); err != nil {
		return StockItemView{}, fmt.Errorf("save entry of %s: %w", si.ID(), err)
	}
	if err := s.d.Idempotency.Remember(ctx, in.Idempotency, si.ID().String(), idempotencyTTL); err != nil {
		return StockItemView{}, fmt.Errorf("remember idempotency key: %w", err)
	}
	return s.viewOf(ctx, by.TenantID(), si.ID())
}

// replayEntry answers a key already used: the stock item it entered, as it
// is now. A key that made anything else was reused for another request.
func (s *Service) replayEntry(ctx context.Context, by shared.Principal, k appshared.IdempotencyKey) (StockItemView, bool, error) {
	resource, ok, err := s.d.Idempotency.Recall(ctx, k)
	if err != nil || !ok {
		return StockItemView{}, false, err
	}
	id, err := shared.ParseStockItemID(resource)
	if err != nil {
		return StockItemView{}, false, appshared.ErrIdempotencyKeyReused
	}
	v, err := s.viewOf(ctx, by.TenantID(), id)
	if errors.Is(err, inventory.ErrStockItemNotFound) {
		return StockItemView{}, false, appshared.ErrIdempotencyKeyReused
	}
	return v, err == nil, err
}

// catalogItem reads one catalog item, or an error matching
// shared.ErrNotFound.
func (s *Service) catalogItem(ctx context.Context, id shared.ItemID) (CatalogItem, error) {
	cats, err := s.d.Catalog.Items(ctx, []shared.ItemID{id})
	if err != nil {
		return CatalogItem{}, fmt.Errorf("read catalog item %s: %w", id, err)
	}
	cat, ok := cats[id]
	if !ok {
		return CatalogItem{}, fmt.Errorf("catalog item %s: %w", id, shared.ErrNotFound)
	}
	return cat, nil
}

// stockItemFor returns the stock item of cat with the choices that split its
// stock among chosen, creating it, with no minimum, when the item has none.
// Two entries of one item and choices, in any order, share one stock item.
func (s *Service) stockItemFor(ctx context.Context, tenant shared.TenantID, cat CatalogItem, chosen []shared.ChoiceID) (*inventory.StockItem, error) {
	split, key, err := cat.stockKeyOf(chosen)
	if err != nil {
		return nil, err
	}
	si, err := s.d.Repo.StockItemOf(ctx, tenant, cat.ID, key)
	if err == nil {
		return si, nil
	}
	if !errors.Is(err, inventory.ErrStockItemNotFound) {
		return nil, fmt.Errorf("read stock item of %s: %w", cat.ID, err)
	}
	si, err = inventory.NewStockItem(inventory.StockItemSpec{
		Tenant: tenant, ID: shared.StockItemID(s.d.IDs.NewID()), Item: cat.ID, Choices: split,
	})
	if err != nil {
		return nil, fmt.Errorf("new stock item of %s: %w", cat.ID, err)
	}
	if err := s.d.Repo.InsertStockItem(ctx, si); err != nil {
		return nil, fmt.Errorf("save stock item %s: %w", si.ID(), err)
	}
	return si, nil
}

// spec is what every movement of the caller carries: a new id, the time and
// the author.
func (s *Service) spec(by shared.Principal, item shared.StockItemID, note, ref string) inventory.MovementSpec {
	return inventory.MovementSpec{
		Tenant: by.TenantID(), ID: shared.MovementID(s.d.IDs.NewID()), StockItem: item,
		Note: note, Ref: ref, By: by.UserID(), At: s.d.Clock.Now(),
	}
}
