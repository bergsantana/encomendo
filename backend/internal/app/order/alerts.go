package order

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// alertCheckCap bounds how many open orders one daily check reads. Hoje
// reads 500; the check reads them all, up to this bound, which no store is
// near.
const alertCheckCap = 100_000

// AlertMark is an alert the history already noted and that is still on.
type AlertMark struct {
	Item  shared.OrderItemID
	Kind  schedule.Alert
	Since shared.CivilDate
}

// EntryOf is one history entry of an order, written on its own.
type EntryOf struct {
	Order shared.OrderID
	Entry order.HistoryEntry
}

// AlertStore is what the daily check reads and writes (adapter/postgres's
// order repository). The marks and the entries are written in the
// worker's system scope; the repository refuses them in any other.
type AlertStore interface {
	queueReader
	// Active returns up to limit open orders, as Repository.Active does.
	Active(ctx context.Context, tenant shared.TenantID, limit int) ([]ActiveOrder, error)
	// AlertMarks returns the store's marks.
	AlertMarks(ctx context.Context, tenant shared.TenantID) ([]AlertMark, error)
	// PutAlertMarks adds the marks of add and removes those of remove.
	PutAlertMarks(ctx context.Context, tenant shared.TenantID, add, remove []AlertMark) error
	// AddHistory writes history entries without updating their orders, so
	// a check never makes a staff write meet a version conflict.
	AddHistory(ctx context.Context, tenant shared.TenantID, entries []EntryOf) error
}

// AlertDeps are the AlertChecker's ports; every one is required.
type AlertDeps struct {
	Repo      AlertStore
	Workflows Workflows
	Store     Store
	Tx        appshared.TxManager
	Clock     appshared.Clock
}

// AlertChecker is the daily Pode atrasar / Atrasada check of one store
// (cmd/worker, ADR 0032). It is apart from Service because the worker runs
// it with no staff caller: the only principal it accepts is the system
// one.
type AlertChecker struct{ d AlertDeps }

// NewAlertChecker returns the checker over d, or an error naming the first
// missing port.
func NewAlertChecker(d AlertDeps) (*AlertChecker, error) {
	switch {
	case d.Repo == nil:
		return nil, errors.New("alert checker: Repo is required")
	case d.Workflows == nil:
		return nil, errors.New("alert checker: Workflows is required")
	case d.Store == nil:
		return nil, errors.New("alert checker: Store is required")
	case d.Tx == nil:
		return nil, errors.New("alert checker: Tx is required")
	case d.Clock == nil:
		return nil, errors.New("alert checker: Clock is required")
	}
	return &AlertChecker{d: d}, nil
}

// MarkResult says what one check noted and cleared.
type MarkResult struct{ Marked, Cleared int }

// MarkAlerts compares the store's alerts today, with the in-house forecast
// of the capacity plan as staff see it, with the marks the history already
// has, in one transaction:
//   - an alert that is new gets a mark and an "alert" history entry with no
//     user ("O sistema marcou {item} como Pode atrasar" / "… Atrasada");
//   - one that stays gets nothing more;
//   - a mark whose alert cleared goes, so the alert is noted again if it
//     comes back.
//
// With Estoque on, an item whose stock is not decided yet (a stock item of
// an order not yet released) is passed over: staff see its date from the
// shelf (applyStock), which the worker cannot ask, as it has no staff
// caller for the stock's reads. Its date settles when the order is
// released, and the next check marks it then.
//
// It changes no order's version. Only the system principal may call it
// (authz.RequireSystem).
func (a *AlertChecker) MarkAlerts(ctx context.Context) (MarkResult, error) {
	by, err := authz.RequireSystem(ctx)
	if err != nil {
		return MarkResult{}, err
	}
	var out MarkResult
	err = a.d.Tx.WithinTx(ctx, func(ctx context.Context) error {
		r, orders, err := a.load(ctx, by)
		if err != nil {
			return err
		}
		marks, err := a.d.Repo.AlertMarks(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("alert marks: %w", err)
		}
		add, remove, entries := diffAlerts(orders, marks, alertDay{today: r.today, now: r.now, stockOn: r.facts.StockEnabled})
		if err := a.d.Repo.PutAlertMarks(ctx, by.TenantID(), add, remove); err != nil {
			return fmt.Errorf("put alert marks: %w", err)
		}
		if err := a.d.Repo.AddHistory(ctx, by.TenantID(), entries); err != nil {
			return fmt.Errorf("alert history: %w", err)
		}
		out = MarkResult{Marked: len(add), Cleared: len(remove)}
		return nil
	})
	return out, err
}

// load reads the store's facts and its open orders, dated as staff see
// them.
func (a *AlertChecker) load(ctx context.Context, by shared.Principal) (readCtx, []*order.Order, error) {
	facts, err := a.d.Store.Facts(ctx)
	if err != nil {
		return readCtx{}, nil, fmt.Errorf("store facts: %w", err)
	}
	now := a.d.Clock.Now()
	r := readCtx{by: by, facts: facts, now: now, today: shared.DateOf(now, facts.Location)}
	rows, err := a.d.Repo.Active(ctx, by.TenantID(), alertCheckCap)
	if err != nil {
		return readCtx{}, nil, fmt.Errorf("open orders: %w", err)
	}
	recs := make([]order.Record, len(rows))
	for i, row := range rows {
		recs[i] = row.Record
	}
	orders, err := restoreWith(ctx, a.d.Workflows, recs)
	if err != nil {
		return readCtx{}, nil, err
	}
	if err := applyPlanWith(ctx, a.d.Repo, orders, r); err != nil {
		return readCtx{}, nil, err
	}
	return r, orders, nil
}

// alertDay is when a check runs, and whether the store has Estoque on.
type alertDay struct {
	today   shared.CivilDate
	now     time.Time
	stockOn bool
}

// undecided returns the items of o the check passes over: with Estoque
// on, those whose stock is not decided yet.
func (d alertDay) undecided(o *order.Order) map[shared.OrderItemID]bool {
	if !d.stockOn {
		return nil
	}
	out := map[shared.OrderItemID]bool{}
	for _, it := range o.StockUndecided() {
		out[it.ID()] = true
	}
	return out
}

// diffAlerts returns the marks to add and remove for the alerts of orders
// on day d, and the history entries of the added ones, in a fixed order.
func diffAlerts(orders []*order.Order, marks []AlertMark, d alertDay) (add, remove []AlertMark, entries []EntryOf) {
	type key struct {
		item shared.OrderItemID
		kind schedule.Alert
	}
	had := make(map[key]bool, len(marks))
	for _, m := range marks {
		had[key{m.Item, m.Kind}] = true
	}
	on := map[key]bool{}
	for _, o := range orders {
		alerts, skip := o.Alerts(d.today), d.undecided(o)
		for _, it := range o.Items() {
			if skip[it.ID()] {
				continue
			}
			for _, kind := range alerts[it.ID()] {
				k := key{it.ID(), kind}
				on[k] = true
				if had[k] {
					continue
				}
				add = append(add, AlertMark{Item: it.ID(), Kind: kind, Since: d.today})
				entries = append(entries, EntryOf{Order: o.ID(), Entry: order.HistoryEntry{
					Kind: order.HistoryAlert, At: d.now, Item: it.ID(), Alert: kind,
				}})
			}
		}
	}
	for _, m := range marks {
		if !on[key{m.Item, m.Kind}] {
			remove = append(remove, m)
		}
	}
	slices.SortFunc(remove, func(x, y AlertMark) int { return strings.Compare(x.Item.String(), y.Item.String()) })
	return add, remove, entries
}
