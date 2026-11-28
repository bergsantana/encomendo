package fake

import (
	"context"
	"errors"
	"slices"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var _ apporder.AlertStore = (*Orders)(nil)

// errSystemScope is what the Postgres repository answers a marks or a
// history write outside the worker's system scope.
var errSystemScope = errors.New("fake: needs the system scope")

func (r *Orders) enterSystem(ctx context.Context, tenant shared.TenantID) error {
	if !appshared.ScopeFrom(ctx).System {
		return errSystemScope
	}
	return r.enter(ctx, tenant)
}

// AlertMarks implements apporder.AlertStore.
func (r *Orders) AlertMarks(ctx context.Context, tenant shared.TenantID) ([]apporder.AlertMark, error) {
	if err := r.enterSystem(ctx, tenant); err != nil {
		return nil, err
	}
	defer r.mu.Unlock()
	return slices.Clone(r.marks[tenant]), nil
}

// PutAlertMarks implements apporder.AlertStore.
func (r *Orders) PutAlertMarks(ctx context.Context, tenant shared.TenantID, add, remove []apporder.AlertMark) error {
	if err := r.enterSystem(ctx, tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	sharedfake.KeepOnRollback(ctx, &r.mu, r.marks, tenant)
	var kept []apporder.AlertMark
	for _, m := range r.marks[tenant] {
		if !slices.ContainsFunc(remove, func(x apporder.AlertMark) bool { return x.Item == m.Item && x.Kind == m.Kind }) {
			kept = append(kept, m)
		}
	}
	r.marks[tenant] = append(kept, add...)
	return nil
}

// AddHistory implements apporder.AlertStore: the entries join their orders'
// history; the orders and their versions stay as they are.
func (r *Orders) AddHistory(ctx context.Context, tenant shared.TenantID, entries []apporder.EntryOf) error {
	if err := r.enterSystem(ctx, tenant); err != nil {
		return err
	}
	defer r.mu.Unlock()
	for _, e := range entries {
		k := orderKey{tenant, e.Order}
		if _, ok := r.rows[k]; !ok {
			return apporder.ErrNotFound
		}
		sharedfake.KeepOnRollback(ctx, &r.mu, r.history, k)
		r.history[k] = append(slices.Clone(r.history[k]), e.Entry)
	}
	return nil
}
