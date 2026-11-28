package order

import (
	"context"
	"fmt"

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
// queue is dropped, one that joined (a new order, a quote, a release in
// this write) waits at its end. Without Produção or a capacity, nothing
// changes: an item counts its production days from the release, as before
// milestone 6.
func (s *Service) applyPlan(ctx context.Context, orders []*order.Order, r readCtx) error {
	if !r.facts.ProductionEnabled || r.facts.WeeklyCapacity <= 0 || !hasQueued(orders) {
		return nil
	}
	tenant := r.by.TenantID()
	stored, err := s.d.Repo.InHouseQueue(ctx, tenant, r.facts.PurchaseBeforeDeposit)
	if err != nil {
		return fmt.Errorf("production queue: %w", err)
	}
	week := schedule.Week(r.today)
	started, err := s.d.Repo.StartedUnits(ctx, tenant, week, week.AddDays(7))
	if err != nil {
		return fmt.Errorf("units started this week: %w", err)
	}
	queue := mergeQueue(stored, orders)
	keys := make([]schedule.Queued, len(queue))
	for i, q := range queue {
		keys[i] = schedule.Queued{Key: q.Item.String(), Units: q.Units}
	}
	starts := schedule.PlanStarts(schedule.Capacity{Limit: r.facts.WeeklyCapacity, Today: r.today, StartedThisWeek: started}, keys)
	byItem := make(map[shared.OrderItemID]shared.CivilDate, len(queue))
	for _, q := range queue {
		byItem[q.Item] = starts[q.Item.String()]
	}
	for _, o := range orders {
		o.ApplyProductionStarts(byItem, r.today)
	}
	return nil
}

// mergeQueue returns the stored queue with orders' items as they are now:
// stored entries of those orders keep their place while their item is still
// queued, with its quantity now; their other queued items go last, in
// order. An order not yet released has no place in the stored queue, so
// its items are planned as if released now.
func mergeQueue(stored []QueuedItem, orders []*order.Order) []QueuedItem {
	mine := map[shared.OrderID]bool{}
	now := map[shared.OrderItemID]int{}
	for _, o := range orders {
		mine[o.ID()] = true
		for _, it := range queuedItems(o) {
			now[it.ID()] = it.Snapshot().Quantity
		}
	}
	out := make([]QueuedItem, 0, len(stored)+len(now))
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
	for _, o := range orders {
		for _, it := range queuedItems(o) {
			if !placed[it.ID()] {
				out = append(out, QueuedItem{Order: o.ID(), Item: it.ID(), Units: it.Snapshot().Quantity})
			}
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
	if s.d.Stock == nil || !r.facts.StockEnabled {
		return nil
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
		ok, err := s.d.Stock.Available(ctx, reqs)
		if err != nil {
			return fmt.Errorf("stock available for order %s: %w", o.ID(), err)
		}
		available := make(map[shared.OrderItemID]bool, len(items))
		for i, it := range items {
			available[it.ID()] = ok[i]
		}
		o.ApplyStockAvailability(available, r.today)
	}
	return nil
}
