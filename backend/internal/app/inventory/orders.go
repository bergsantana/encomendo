package inventory

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// levelMap is the levels of the stock items one call works on, kept up to
// date as the call holds, releases and consumes.
type levelMap map[shared.StockItemID]inventory.Level

// resolve returns the stock item each request asks for, in order: the one of
// its catalog item and exactly its choices, and the zero id when nothing was
// ever stocked for them. A request never matches a stock item of other
// choices (ADR 0032).
func (s *Service) resolve(ctx context.Context, tenant shared.TenantID, reqs []StockRequest) ([]shared.StockItemID, error) {
	type key struct {
		item shared.ItemID
		key  inventory.ChoiceKey
	}
	seen := map[key]shared.StockItemID{}
	out := make([]shared.StockItemID, len(reqs))
	for i, r := range reqs {
		k := key{r.CatalogItem, inventory.KeyOf(r.Choices)}
		id, ok := seen[k]
		if !ok {
			si, err := s.d.Repo.StockItemOf(ctx, tenant, k.item, k.key)
			switch {
			case errors.Is(err, inventory.ErrStockItemNotFound):
			case err != nil:
				return nil, fmt.Errorf("read stock item of %s: %w", r.CatalogItem, err)
			default:
				id = si.ID()
			}
			seen[k] = id
		}
		out[i] = id
	}
	return out, nil
}

// Available reports, per request in order, whether its whole quantity is
// available now (order:read). Requests of one stock item count together,
// each taking its quantity from what is left, and what a request's own
// order item already holds counts as free for it, so a quote of an order
// that holds stock still reads "pronto hoje". It holds nothing and takes no
// lock.
//
// It is order:read because every role's order reads ask it (an order, the
// list, Hoje, the board), a Visualizador's included, and stock levels are
// already order:read (Stock). It still needs a staff user, so a store page
// scope is refused (review of milestone 6).
func (s *Service) Available(ctx context.Context, reqs []StockRequest) ([]bool, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return nil, err
	}
	tenant := by.TenantID()
	sids, err := s.resolve(ctx, tenant, reqs)
	if err != nil {
		return nil, err
	}
	left, err := s.freeUnits(ctx, tenant, reqs, sids)
	if err != nil {
		return nil, err
	}
	out := make([]bool, len(reqs))
	for i, r := range reqs {
		if sids[i].IsZero() || r.Quantity < 1 || left[sids[i]] < r.Quantity {
			continue
		}
		left[sids[i]] -= r.Quantity
		out[i] = true
	}
	return out, nil
}

// freeUnits returns what each stock item of sids has free for reqs: its
// available quantity plus the units its requests' own order items hold.
func (s *Service) freeUnits(ctx context.Context, tenant shared.TenantID, reqs []StockRequest, sids []shared.StockItemID) (map[shared.StockItemID]int, error) {
	levels, err := s.d.Repo.Levels(ctx, tenant, sortedIDs(nonZero(sids)))
	if err != nil {
		return nil, fmt.Errorf("read stock levels: %w", err)
	}
	items := make([]shared.OrderItemID, len(reqs))
	for i, r := range reqs {
		items[i] = r.Item
	}
	own, err := s.d.Repo.ActiveReservationsOfItems(ctx, tenant, items)
	if err != nil {
		return nil, fmt.Errorf("read reservations of the items: %w", err)
	}
	left := make(map[shared.StockItemID]int, len(levels))
	for id, l := range levels {
		left[id] = l.Available()
	}
	credited := map[shared.OrderItemID]bool{}
	for i, r := range reqs {
		for _, res := range own {
			if res.OrderItem() == r.Item && res.StockItem() == sids[i] && !credited[r.Item] {
				credited[r.Item] = true
				left[sids[i]] += res.Quantity()
			}
		}
	}
	return left, nil
}

// nonZero returns the ids that are set, in order.
func nonZero(ids []shared.StockItemID) []shared.StockItemID {
	out := make([]shared.StockItemID, 0, len(ids))
	for _, id := range ids {
		if !id.IsZero() {
			out = append(out, id)
		}
	}
	return out
}

// Hold makes the order's active reservations exactly holds (order:write):
//   - a reservation of an order item that is not in holds is released;
//   - one with the same stock item and quantity is kept, whatever else
//     changed;
//   - any other is released and made again, whole or not at all.
//
// It answers per hold, in order, whether it is held; a request whose stock
// item does not exist, or has fewer units available than asked, is not. It
// locks the stock items it touches, so two orders never hold the same unit.
// It returns an error matching shared.ErrInvalid for an order item named
// twice.
func (s *Service) Hold(ctx context.Context, order shared.OrderID, holds []StockRequest) ([]bool, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return nil, err
	}
	if err := distinctItems(holds); err != nil {
		return nil, err
	}
	tenant := by.TenantID()
	sids, err := s.resolve(ctx, tenant, holds)
	if err != nil {
		return nil, err
	}
	existing, err := s.d.Repo.ActiveReservationsOfOrder(ctx, tenant, order)
	if err != nil {
		return nil, fmt.Errorf("read reservations of order %s: %w", order, err)
	}
	levels, err := s.lock(ctx, tenant, sids, existing)
	if err != nil {
		return nil, err
	}
	kept, err := s.releaseStale(ctx, existing, holds, sids, levels)
	if err != nil {
		return nil, err
	}
	out := make([]bool, len(holds))
	for i, h := range holds {
		if kept[h.Item] {
			out[i] = true
			continue
		}
		if out[i], err = s.reserve(ctx, by, order, h, sids[i], levels); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// distinctItems refuses holds that name an order item twice: an order item
// holds at most one reservation.
func distinctItems(holds []StockRequest) error {
	seen := make(map[shared.OrderItemID]bool, len(holds))
	for _, h := range holds {
		if seen[h.Item] {
			return fmt.Errorf("hold: order item %s asked twice: %w", h.Item, shared.ErrInvalid)
		}
		seen[h.Item] = true
	}
	return nil
}

// lock locks the stock items of sids and of the reservations, in id order,
// and returns their levels.
func (s *Service) lock(ctx context.Context, tenant shared.TenantID, sids []shared.StockItemID, held []*inventory.Reservation) (levelMap, error) {
	ids := nonZero(sids)
	for _, r := range held {
		ids = append(ids, r.StockItem())
	}
	levels, err := s.d.Repo.LockLevels(ctx, tenant, sortedIDs(ids))
	if err != nil {
		return nil, fmt.Errorf("lock stock items: %w", err)
	}
	return levels, nil
}

// releaseStale releases the order's reservations that holds no longer
// asks for as they are, and returns the order items whose reservation stays.
func (s *Service) releaseStale(ctx context.Context, existing []*inventory.Reservation, holds []StockRequest, sids []shared.StockItemID, levels levelMap) (map[shared.OrderItemID]bool, error) {
	kept := map[shared.OrderItemID]bool{}
	now := s.d.Clock.Now()
	for _, r := range existing {
		i := slices.IndexFunc(holds, func(h StockRequest) bool { return h.Item == r.OrderItem() })
		if i >= 0 && sids[i] == r.StockItem() && holds[i].Quantity == r.Quantity() {
			kept[r.OrderItem()] = true
			continue
		}
		if err := r.Release(now); err != nil {
			return nil, fmt.Errorf("release reservation %s: %w", r.ID(), err)
		}
		if err := s.d.Repo.UpdateReservation(ctx, r); err != nil {
			return nil, fmt.Errorf("save reservation %s: %w", r.ID(), err)
		}
		l := levels[r.StockItem()]
		l.Reserved -= r.Quantity()
		levels[r.StockItem()] = l
	}
	return kept, nil
}

// reserve holds h on stock item sid when the whole quantity is available,
// and reports whether it did.
func (s *Service) reserve(ctx context.Context, by shared.Principal, order shared.OrderID, h StockRequest, sid shared.StockItemID, levels levelMap) (bool, error) {
	level := levels[sid]
	if sid.IsZero() || !inventory.Hold(level, h.Quantity) {
		return false, nil
	}
	r, err := inventory.NewReservation(inventory.ReservationSpec{
		Tenant: by.TenantID(), ID: shared.ReservationID(s.d.IDs.NewID()), StockItem: sid, Order: order,
		OrderItem: h.Item, Quantity: h.Quantity, Level: level, Now: s.d.Clock.Now(),
	})
	if err != nil {
		return false, fmt.Errorf("reserve for order item %s: %w", h.Item, err)
	}
	if err := s.d.Repo.InsertReservation(ctx, r); err != nil {
		return false, fmt.Errorf("save reservation %s: %w", r.ID(), err)
	}
	level.Reserved += h.Quantity
	levels[sid] = level
	return true, nil
}

// Consume turns the active reservations of items of order into consumption
// movements, with ref the order number (order:write), and closes them. An
// item with no active reservation of the order is skipped, so installing
// twice takes nothing out twice.
func (s *Service) Consume(ctx context.Context, order shared.OrderID, items []shared.OrderItemID, ref string) error {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return err
	}
	tenant := by.TenantID()
	held, err := s.reservationsOf(ctx, tenant, order, items)
	if err != nil || len(held) == 0 {
		return err
	}
	levels, err := s.lock(ctx, tenant, nil, held)
	if err != nil {
		return err
	}
	moves := make([]inventory.Movement, len(held))
	for i, r := range held {
		l := levels[r.StockItem()]
		if moves[i], err = r.Consume(l.OnHand, s.spec(by, r.StockItem(), "", ref)); err != nil {
			return fmt.Errorf("consume reservation %s: %w", r.ID(), err)
		}
		if err := s.d.Repo.UpdateReservation(ctx, r); err != nil {
			return fmt.Errorf("save reservation %s: %w", r.ID(), err)
		}
		l.OnHand -= r.Quantity()
		l.Reserved -= r.Quantity()
		levels[r.StockItem()] = l
	}
	if err := s.d.Repo.InsertMovements(ctx, tenant, moves); err != nil {
		return fmt.Errorf("save consumption of order %s: %w", order, err)
	}
	return nil
}

// reservationsOf returns the active reservations of items that belong to
// order, in the order of items, each once.
func (s *Service) reservationsOf(ctx context.Context, tenant shared.TenantID, order shared.OrderID, items []shared.OrderItemID) ([]*inventory.Reservation, error) {
	found, err := s.d.Repo.ActiveReservationsOfItems(ctx, tenant, items)
	if err != nil {
		return nil, fmt.Errorf("read reservations of the items: %w", err)
	}
	var out []*inventory.Reservation
	for _, id := range items {
		for _, r := range found {
			if r.OrderItem() == id && r.Record().Order == order && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	return out, nil
}

// WriteOff writes one unit of the item's reservation off as defective
// (order:write), with the note and ref, and reports whether the reservation
// still holds its whole quantity. It does while what is on hand still
// covers every reservation, because another unit takes the defective one's
// place; when it does not the reservation is released and the item goes to
// be bought whole (ADR 0032). An item with no active reservation of the
// order answers false and changes nothing.
func (s *Service) WriteOff(ctx context.Context, order shared.OrderID, item shared.OrderItemID, note, ref string) (bool, error) {
	by, err := authz.Require(ctx, identity.PermOrderWrite)
	if err != nil {
		return false, err
	}
	tenant := by.TenantID()
	held, err := s.reservationsOf(ctx, tenant, order, []shared.OrderItemID{item})
	if err != nil || len(held) == 0 {
		return false, err
	}
	levels, err := s.lock(ctx, tenant, nil, held)
	if err != nil {
		return false, err
	}
	// Read again under the lock: a consumption that closed the reservation
	// while this call waited would otherwise be written off as well (review
	// of PR E).
	if held, err = s.reservationsOf(ctx, tenant, order, []shared.OrderItemID{item}); err != nil || len(held) == 0 {
		return false, err
	}
	r := held[0]
	m, still, err := r.WriteOff(levels[r.StockItem()], s.spec(by, r.StockItem(), note, ref))
	if err != nil {
		return false, fmt.Errorf("write off a unit of reservation %s: %w", r.ID(), err)
	}
	if err := s.d.Repo.InsertMovements(ctx, tenant, []inventory.Movement{m}); err != nil {
		return false, fmt.Errorf("save write-off of order item %s: %w", item, err)
	}
	if !still {
		if err := s.d.Repo.UpdateReservation(ctx, r); err != nil {
			return false, fmt.Errorf("save reservation %s: %w", r.ID(), err)
		}
	}
	return still, nil
}
