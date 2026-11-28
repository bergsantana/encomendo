package order

import (
	"context"
	"fmt"
	"slices"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ForProduction is what the production context calls through
// adapter/inproc (ADR 0032), as ForPurchasing is purchasing's. Production
// depends on orders and orders never know production: the board reads the
// in-house items here and moves them here, in production's transaction.
type ForProduction interface {
	Production(ctx context.Context) (ProductionView, error)
	MoveMade(ctx context.Context, moves []MadeMoveInput) error
}

// ProductionView is the board as orders know it: every in-house item
// planned, in production or ready of an open order whose purchases may
// start, queued items first released first made, with what the capacity
// plan needs. Truncated is true past the 500 active orders Hoje reads too.
type ProductionView struct {
	Items           []MadeItemView
	Today, Week     shared.CivilDate // Week is the Monday of today's week
	Capacity        int              // 0 for no limit
	StartedThisWeek int
	Truncated       bool
}

// MadeItemView is one in-house item on the board.
type MadeItemView struct {
	Order        shared.OrderID
	Number       order.Number
	Item         shared.OrderItemID
	Name         string
	Quantity     int
	Options      []order.ChosenOption
	Status       order.ItemStatus // planned, in_production or ready
	StartedOn    shared.CivilDate // zero while queued
	Start        shared.CivilDate // the plan's start day while queued; StartedOn after
	Expected     shared.CivilDate
	ArrivalLimit shared.CivilDate
	Alerts       []schedule.Alert
}

// MadeMoveInput is one board move on an order's in-house item.
type MadeMoveInput struct {
	Order shared.OrderID
	Move  order.MadeMove
}

// Production returns the board (order:read). The capacity plan dates the
// queued items, as on the order screen (ADR 0032).
func (s *Service) Production(ctx context.Context) (ProductionView, error) {
	var out ProductionView
	err := s.read(ctx, identity.PermOrderRead, func(ctx context.Context, r readCtx) error {
		rows, truncated, err := s.active(ctx, r)
		if err != nil {
			return err
		}
		recs := make([]order.Record, len(rows))
		for i, row := range rows {
			recs[i] = row.Record
		}
		orders, err := s.restoreAll(ctx, recs)
		if err != nil {
			return err
		}
		if err := s.prepare(ctx, orders, r); err != nil {
			return err
		}
		week := schedule.Week(r.today)
		started, err := s.d.Repo.StartedUnits(ctx, r.by.TenantID(), week, week.AddDays(7))
		if err != nil {
			return fmt.Errorf("units started this week: %w", err)
		}
		out = ProductionView{
			Items: madeItems(orders, r), Today: r.today, Week: week, Capacity: r.facts.WeeklyCapacity,
			StartedThisWeek: started, Truncated: truncated,
		}
		return nil
	})
	return out, err
}

// madeItems lists the board's items of orders whose purchases may start,
// queued ones first, in the plan's order: by start day, then order number,
// then position (the plan is first released first made, so this keeps its
// order).
func madeItems(orders []*order.Order, r readCtx) []MadeItemView {
	var out []MadeItemView
	for _, o := range orders {
		if !o.Purchasable(r.facts.PurchaseBeforeDeposit) {
			continue
		}
		alerts := o.Alerts(r.today)
		for _, it := range o.Items() {
			if v, ok := madeItem(o, it, alerts, r.today); ok {
				out = append(out, v)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b MadeItemView) int {
		switch {
		case a.Start.Before(b.Start):
			return -1
		case b.Start.Before(a.Start):
			return 1
		default:
			return int(a.Number) - int(b.Number)
		}
	})
	return out
}

func madeItem(o *order.Order, it order.Item, alerts map[shared.OrderItemID][]schedule.Alert, today shared.CivilDate) (MadeItemView, bool) {
	snap := it.Snapshot()
	st := it.Status()
	if snap.SourcingMode != catalog.ModeInHouse || (st != order.ItemPlanned && st != order.ItemInProduction && st != order.ItemReady) {
		return MadeItemView{}, false
	}
	v := MadeItemView{
		Order: o.ID(), Number: o.Number(), Item: it.ID(), Name: snap.Name, Quantity: snap.Quantity,
		Options: snap.Options, Status: st, Expected: it.Expected(), ArrivalLimit: o.ArrivalLimit(), Alerts: alerts[it.ID()],
	}
	switch d, started := it.StartedOn(); {
	case started:
		v.StartedOn, v.Start = d, d
	default:
		// The plan's day; with no capacity a queued item may start today.
		v.Start = today
		if p, ok := it.PlannedStart(); ok && p.After(today) {
			v.Start = p
		}
	}
	return v, true
}

// MoveMade applies board moves (production:write), each order loaded once
// and saved at the version it was loaded at: production holds no order
// version, so a concurrent write to the same order is
// shared.ErrVersionConflict for the whole call. It joins the caller's
// transaction and publishes order.item_moved per move. It returns the
// domain's refusals unchanged (order.ErrInvalidItemMove,
// order.ErrOrderClosed, order.ErrItemNotFound, a ValidationError on
// "note").
func (s *Service) MoveMade(ctx context.Context, moves []MadeMoveInput) error {
	by, err := authz.Require(ctx, identity.PermProductionWrite)
	if err != nil {
		return err
	}
	orders := make([]shared.OrderID, len(moves))
	for i, m := range moves {
		orders[i] = m.Order
	}
	return s.eachOrder(ctx, by, orders, func(o *order.Order, w writeCtx) ([]appshared.Event, error) {
		var events []appshared.Event
		for _, m := range moves {
			if m.Order != o.ID() {
				continue
			}
			if err := o.MoveMade(m.Move, w.today, w.now, w.by); err != nil {
				return nil, fmt.Errorf("board move of item %s of order %s: %w", m.Move.Item, o.ID(), err)
			}
			events = append(events, order.ItemMoved{Order: o.ID(), Item: m.Move.Item, To: statusOf(o, m.Move.Item)})
		}
		return events, nil
	})
}
