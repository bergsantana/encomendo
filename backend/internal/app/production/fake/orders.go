package fake

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Orders is an in-memory appproduction.Orders. It keeps in-house items as the
// board sees them, dates the queued ones with the same schedule.PlanStarts
// the order context uses, and applies board moves with the rules of
// order.Order.MoveMade, simplified. It checks no permission: that is the
// order context's, tested there.
type Orders struct {
	mu       sync.Mutex
	items    []appproduction.BoardItem
	today    shared.CivilDate
	capacity int
	started  int
	trunc    bool
	moves    []appproduction.ItemMove
	fail     error
}

var _ appproduction.Orders = (*Orders)(nil)

// NewOrders returns a board with no item, whose day is today, with no
// capacity limit.
func NewOrders(today shared.CivilDate) *Orders {
	return &Orders{today: today}
}

// AddItem puts an item on the board, after the ones already there: the
// order of AddItem is the queue's order. A planned item starts when the plan
// says; a started one needs StartedOn.
func (o *Orders) AddItem(it appproduction.BoardItem) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.items = append(o.items, it)
}

// SetCapacity sets the units the store starts per week (0 for no limit) and
// the units already started this week.
func (o *Orders) SetCapacity(limit, started int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.capacity, o.started = limit, started
}

// SetTruncated makes Production say the store has more orders than it read.
func (o *Orders) SetTruncated(on bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.trunc = on
}

// Cancel takes the item off the board, as cancelling its order would.
func (o *Orders) Cancel(item shared.OrderItemID) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.items = slices.DeleteFunc(o.items, func(it appproduction.BoardItem) bool { return it.Item == item })
}

// Fail makes every later call return err; nil heals it.
func (o *Orders) Fail(err error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.fail = err
}

// Status returns the status of an item, and false when it is not on the
// board.
func (o *Orders) Status(item shared.OrderItemID) (order.ItemStatus, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if i := o.index(item); i >= 0 {
		return o.items[i].Status, true
	}
	return "", false
}

// Moves returns the moves applied so far, oldest first. A move undone with
// its transaction is not in the list.
func (o *Orders) Moves() []appproduction.ItemMove {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.moves)
}

func (o *Orders) index(item shared.OrderItemID) int {
	return slices.IndexFunc(o.items, func(it appproduction.BoardItem) bool { return it.Item == item })
}

// Production implements appproduction.Orders. Items come as the order
// context sorts them: by start day, then order number.
func (o *Orders) Production(context.Context) (appproduction.OrderBoard, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return appproduction.OrderBoard{}, o.fail
	}
	items := slices.Clone(o.items)
	plan := schedule.Capacity{Limit: o.capacity, Today: o.today, StartedThisWeek: o.started}
	var queue []schedule.Queued
	for _, it := range items {
		if it.Status == order.ItemPlanned {
			queue = append(queue, schedule.Queued{Key: it.Item.String(), Units: it.Quantity})
		}
	}
	starts := schedule.PlanStarts(plan, queue)
	for i, it := range items {
		switch it.Status {
		case order.ItemPlanned:
			items[i].Start = starts[it.Item.String()]
		default:
			items[i].Start = it.StartedOn
		}
	}
	slices.SortStableFunc(items, func(a, b appproduction.BoardItem) int {
		switch {
		case a.Start.Before(b.Start):
			return -1
		case b.Start.Before(a.Start):
			return 1
		default:
			return int(a.Number) - int(b.Number)
		}
	})
	return appproduction.OrderBoard{
		Items: items, Today: o.today, Week: schedule.Week(o.today),
		Capacity: o.capacity, StartedThisWeek: o.started, Truncated: o.trunc,
	}, nil
}

// MoveMade implements appproduction.Orders: all or none, and undone with the
// transaction.
func (o *Orders) MoveMade(ctx context.Context, moves []appproduction.ItemMove) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	before := o.snapshot()
	sharedfake.OnRollback(ctx, func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		o.items, o.moves, o.started = before.items, before.moves, before.started
	})
	for _, m := range moves {
		if err := o.apply(m); err != nil {
			o.items, o.moves, o.started = before.items, before.moves, before.started
			return err
		}
	}
	return nil
}

type snapshot struct {
	items   []appproduction.BoardItem
	moves   []appproduction.ItemMove
	started int
}

func (o *Orders) snapshot() snapshot {
	return snapshot{items: slices.Clone(o.items), moves: slices.Clone(o.moves), started: o.started}
}

// apply makes one move. The caller holds the lock.
func (o *Orders) apply(m appproduction.ItemMove) error {
	i := o.index(m.Item)
	if i < 0 || o.items[i].Order != m.Order {
		return fmt.Errorf("fake: item %s: %w", m.Item, order.ErrItemNotFound)
	}
	it := &o.items[i]
	switch {
	case it.Status == order.ItemPlanned && m.To == order.ItemInProduction && m.Check == nil:
		it.Status, it.StartedOn = order.ItemInProduction, o.today
		o.started += it.Quantity
	case it.Status == order.ItemInProduction && m.To == order.ItemInProduction && m.Check == nil:
		// A move between stages: only a history entry.
	case it.Status == order.ItemInProduction && m.To == order.ItemPlanned && m.Check == nil:
		it.Status, it.StartedOn = order.ItemPlanned, shared.CivilDate{}
		o.started = max(o.started-it.Quantity, 0)
	case it.Status == order.ItemInProduction && m.To == order.ItemReady && m.Check != nil && *m.Check == order.CheckOK:
		it.Status = order.ItemReady
	case it.Status == order.ItemInProduction && m.To == order.ItemReady && m.Check != nil && *m.Check == order.CheckDefective:
		if strings.TrimSpace(m.Note) == "" {
			return shared.NewValidationError(shared.FieldError{Field: "note", Message: fmt.Sprintf("Conte o que houve com %s.", it.Name)})
		}
		// A defect lands back on in_production and starts again today.
		it.StartedOn = o.today
	default:
		return fmt.Errorf("fake: item %s from %s to %s: %w", m.Item, it.Status, m.To, order.ErrInvalidItemMove)
	}
	o.moves = append(o.moves, m)
	return nil
}
