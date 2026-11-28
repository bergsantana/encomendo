package fake

import (
	"cmp"
	"context"
	"errors"
	"slices"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// InHouseQueue implements apporder.Repository, as the Postgres query
// reads it: planned in-house items with no start day, of open orders
// released or, with beforeDeposit, past their draft.
func (r *Orders) InHouseQueue(ctx context.Context, tenant shared.TenantID, beforeDeposit bool) ([]apporder.QueuedItem, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	type entry struct {
		since  shared.CivilDate
		number order.Number
		pos    int
		item   apporder.QueuedItem
	}
	var out []entry
	for _, rec := range r.scopeRows(tenant) {
		ok, err := r.purchasable(ctx, rec, beforeDeposit)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		since := rec.ReleaseDate
		if since.IsZero() {
			since = shared.DateOf(rec.CreatedAt, nil)
		}
		for _, q := range queuedOf(rec) {
			out = append(out, entry{since, rec.Number, q.pos, q.item})
		}
	}
	slices.SortStableFunc(out, func(a, b entry) int {
		switch {
		case a.since.Before(b.since):
			return -1
		case b.since.Before(a.since):
			return 1
		}
		return cmp.Or(cmp.Compare(a.number, b.number), cmp.Compare(a.pos, b.pos))
	})
	items := make([]apporder.QueuedItem, len(out))
	for i, e := range out {
		items[i] = e.item
	}
	return items, nil
}

// purchasable is order.Order.Purchasable on a stored record. The caller
// holds the lock.
func (r *Orders) purchasable(ctx context.Context, rec order.Record, beforeDeposit bool) (bool, error) {
	if closed(rec) {
		return false, nil
	}
	if !rec.ReleaseDate.IsZero() {
		return true, nil
	}
	if !beforeDeposit {
		return false, nil
	}
	if r.workflows == nil {
		return false, errors.New("fake: InHouseQueue before the deposit needs Link")
	}
	wf, err := r.workflows.Get(ctx, rec.WorkflowID, rec.WorkflowVersion)
	if err != nil {
		return false, err
	}
	st, ok := wf.Status(rec.StatusKey)
	return ok && st.Phase != workflow.PhaseDraft, nil
}

// StartedUnits implements apporder.Repository: the units of in-house items
// that started in [from, to), whatever their order's state now.
func (r *Orders) StartedUnits(ctx context.Context, tenant shared.TenantID, from, to shared.CivilDate) (int, error) {
	if err := r.enter(ctx, tenant); err != nil {
		return 0, err
	}
	defer r.mu.Unlock()
	units := 0
	for _, rec := range r.scopeRows(tenant) {
		for _, l := range rec.Lines {
			for _, it := range l.Items {
				d := it.StartedOn
				if !d.IsZero() && !d.Before(from) && d.Before(to) {
					units += it.Snapshot.Quantity
				}
			}
		}
	}
	return units, nil
}

type queuedEntry struct {
	pos  int
	item apporder.QueuedItem
}

// queuedOf returns rec's planned in-house items with no start day, with
// their position in the order.
func queuedOf(rec order.Record) []queuedEntry {
	var out []queuedEntry
	pos := 0
	for _, l := range rec.Lines {
		for _, it := range l.Items {
			pos++
			if it.Snapshot.SourcingMode == catalog.ModeInHouse && it.Status == order.ItemPlanned && it.StartedOn.IsZero() {
				out = append(out, queuedEntry{pos, apporder.QueuedItem{Order: rec.ID, Item: it.ID, Units: it.Snapshot.Quantity}})
			}
		}
	}
	return out
}
