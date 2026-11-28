package order

import (
	"context"
	"fmt"
	"slices"

	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// prepare gives orders their read-time inputs before a read or a write
// (ADR 0032): the capacity plan's start day for queued in-house items, and
// what the stock could hold now for undecided stock items. Neither is
// stored, so a cancel, a capacity change or a restock never leaves a stale
// date behind; a release dates and promises with them.
func (s *Service) prepare(ctx context.Context, orders []*order.Order, r readCtx) error {
	if err := s.applyPlan(ctx, orders, r); err != nil {
		return err
	}
	return s.applyStock(ctx, orders, r)
}

// applyPlan runs the store's capacity plan over its queue and gives each of
// orders' queued in-house items its start day. The queue is the stored one,
// with orders' own items as they are in memory: an item that left the
// queue is dropped, one already in it keeps its place with its quantity
// now. An order with items not in the stored queue (a draft, a quote, a
// release in this write) is planned alone behind it, so it gets the same
// dates in a list as on its own screen (review of PR D). Without Produção
// or a capacity, nothing changes: an item counts its production days from
// the release, as before milestone 6.
func (s *Service) applyPlan(ctx context.Context, orders []*order.Order, r readCtx) error {
	return applyPlanWith(ctx, s.d.Repo, orders, r)
}

// queueReader is what the capacity plan reads: the Repository's queue and
// the week's started units.
type queueReader interface {
	InHouseQueue(ctx context.Context, tenant shared.TenantID, beforeDeposit bool) ([]QueuedItem, error)
	StartedUnits(ctx context.Context, tenant shared.TenantID, from, to shared.CivilDate) (int, error)
}

// applyPlanWith is applyPlan over any queue reader, for the order service
// and the alert checker alike.
func applyPlanWith(ctx context.Context, repo queueReader, orders []*order.Order, r readCtx) error {
	if !r.facts.ProductionEnabled || r.facts.WeeklyCapacity <= 0 || !hasQueued(orders) {
		return nil
	}
	tenant := r.by.TenantID()
	stored, err := repo.InHouseQueue(ctx, tenant, r.facts.PurchaseBeforeDeposit)
	if err != nil {
		return fmt.Errorf("production queue: %w", err)
	}
	week := schedule.Week(r.today)
	started, err := repo.StartedUnits(ctx, tenant, week, week.AddDays(7))
	if err != nil {
		return fmt.Errorf("units started this week: %w", err)
	}
	c := schedule.Capacity{Limit: r.facts.WeeklyCapacity, Today: r.today, StartedThisWeek: started}
	queue, placed := keepQueued(stored, orders)
	base := plan(c, queue)
	for _, o := range orders {
		starts := base
		if extra := unplaced(o, placed); len(extra) > 0 {
			starts = plan(c, append(slices.Clone(queue), extra...))
		}
		o.ApplyProductionStarts(starts, r.today)
	}
	return nil
}

// plan runs the capacity plan over queue, by item.
func plan(c schedule.Capacity, queue []QueuedItem) map[shared.OrderItemID]shared.CivilDate {
	keys := make([]schedule.Queued, len(queue))
	for i, q := range queue {
		keys[i] = schedule.Queued{Key: q.Item.String(), Units: q.Units}
	}
	starts := schedule.PlanStarts(c, keys)
	out := make(map[shared.OrderItemID]shared.CivilDate, len(queue))
	for _, q := range queue {
		out[q.Item] = starts[q.Item.String()]
	}
	return out
}

// keepQueued returns the stored queue with orders' items as they are now:
// an entry of one of orders keeps its place while its item is still
// queued, with its quantity now, and goes when it is not. placed names the
// items kept.
func keepQueued(stored []QueuedItem, orders []*order.Order) ([]QueuedItem, map[shared.OrderItemID]bool) {
	mine := map[shared.OrderID]bool{}
	now := map[shared.OrderItemID]int{}
	for _, o := range orders {
		mine[o.ID()] = true
		for _, it := range queuedItems(o) {
			now[it.ID()] = it.Snapshot().Quantity
		}
	}
	out := make([]QueuedItem, 0, len(stored))
	placed := map[shared.OrderItemID]bool{}
	for _, q := range stored {
		if !mine[q.Order] {
			out = append(out, q)
			continue
		}
		if units, ok := now[q.Item]; ok {
			out = append(out, QueuedItem{Order: q.Order, Item: q.Item, Units: units})
			placed[q.Item] = true
		}
	}
	return out, placed
}

// unplaced returns o's queued items the stored queue does not hold, in
// order: they wait at its end.
func unplaced(o *order.Order, placed map[shared.OrderItemID]bool) []QueuedItem {
	var out []QueuedItem
	for _, it := range queuedItems(o) {
		if !placed[it.ID()] {
			out = append(out, QueuedItem{Order: o.ID(), Item: it.ID(), Units: it.Snapshot().Quantity})
		}
	}
	return out
}

// queuedItems returns o's in-house items still planned with no start: what
// waits in "Na fila" once the order's purchases may start. A closed order
// has none.
func queuedItems(o *order.Order) []order.Item {
	if o.Closed() {
		return nil
	}
	var out []order.Item
	for _, it := range o.Items() {
		_, started := it.StartedOn()
		if it.Snapshot().SourcingMode == catalog.ModeInHouse && it.Status() == order.ItemPlanned && !started {
			out = append(out, it)
		}
	}
	return out
}

func hasQueued(orders []*order.Order) bool {
	for _, o := range orders {
		if len(queuedItems(o)) > 0 {
			return true
		}
	}
	return false
}

// applyStock asks the stock, without holding anything, whether it could
// hold each undecided stock item of orders, and tells the orders. Without
// a reserver or with Estoque off, nothing changes: the item is bought.
func (s *Service) applyStock(ctx context.Context, orders []*order.Order, r readCtx) error {
	if s.d.Stock == nil {
		return nil
	}
	_, err := s.applyStockWith(ctx, orders, r, s.d.Stock.Available)
	return err
}

// stockAsk is one of the StockReserver's yes-or-no questions: Available
// for staff, AvailableForStore for the store page.
type stockAsk func(ctx context.Context, reqs []StockRequest) ([]bool, error)

// applyStockWith is applyStock through ask, and answers what ask said of
// each undecided stock item: nothing with Estoque off.
func (s *Service) applyStockWith(ctx context.Context, orders []*order.Order, r readCtx, ask stockAsk) (map[shared.OrderItemID]bool, error) {
	available := map[shared.OrderItemID]bool{}
	if !r.facts.StockEnabled {
		return available, nil
	}
	for _, o := range orders {
		items := o.StockUndecided()
		if len(items) == 0 {
			continue
		}
		reqs := make([]StockRequest, len(items))
		for i, it := range items {
			reqs[i] = stockRequest(it)
		}
		ok, err := ask(ctx, reqs)
		if err != nil {
			return nil, fmt.Errorf("stock available for order %s: %w", o.ID(), err)
		}
		if len(ok) != len(reqs) {
			return nil, fmt.Errorf("stock available for order %s: %d answers for %d items", o.ID(), len(ok), len(reqs))
		}
		mine := make(map[shared.OrderItemID]bool, len(items))
		for i, it := range items {
			mine[it.ID()], available[it.ID()] = ok[i], ok[i]
		}
		o.ApplyStockAvailability(mine, r.today)
	}
	return available, nil
}
