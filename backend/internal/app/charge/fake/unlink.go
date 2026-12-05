package fake

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// SetAwaitingCheckout marks a known order as awaiting, or no longer
// awaiting, its "Pagar ao fazer o pedido" payment (ADR 0046), with its
// number, for InUse. Postgres reads both from orders.
func (l *Ledger) SetAwaitingCheckout(tenant shared.TenantID, id shared.OrderID, number order.Number, awaiting bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.checkouts == nil {
		l.checkouts = map[shared.OrderID]checkoutRow{}
	}
	l.checkouts[id] = checkoutRow{tenant: tenant, number: number, awaiting: awaiting}
}

// HasAccount reports whether the store still has an account.
func (l *Ledger) HasAccount(tenant shared.TenantID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.accounts[tenant] != nil
}

type checkoutRow struct {
	tenant   shared.TenantID
	number   order.Number
	awaiting bool
}

// errNotStaff is the restrictive policy of 0041: only a staff scope deletes
// an account.
var errNotStaff = errors.New("fake charge ledger: only a staff scope may delete a payment account")

// LockShared implements appcharge.Accounts. One process needs no lock: the
// ledger's mutex already orders every write.
func (a accounts) LockShared(ctx context.Context, tenant shared.TenantID) error {
	if err := a.l.begin(ctx); err != nil {
		return err
	}
	return staffScope(ctx, tenant)
}

// LockExclusive implements appcharge.Accounts, as LockShared.
func (a accounts) LockExclusive(ctx context.Context, tenant shared.TenantID) error {
	return a.LockShared(ctx, tenant)
}

// InUse implements appcharge.Accounts. An order the ledger was not told the
// number of (SetAwaitingCheckout) is named with number 1.
func (a accounts) InUse(ctx context.Context, tenant shared.TenantID, refundsSince time.Time, limit int) (appcharge.InUse, error) {
	if err := a.l.begin(ctx); err != nil {
		return appcharge.InUse{}, err
	}
	if err := staffScope(ctx, tenant); err != nil {
		return appcharge.InUse{}, err
	}
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	var out appcharge.InUse
	orders := map[shared.OrderID]bool{}
	for _, r := range a.l.charges {
		if r.Tenant != tenant {
			continue
		}
		if a.l.countCharge(r, refundsSince, &out.Items) {
			orders[r.Order] = true
		}
	}
	for id, c := range a.l.checkouts {
		if c.tenant == tenant && c.awaiting {
			out.Items.Checkouts++
			orders[id] = true
		}
	}
	for _, e := range a.l.events {
		if e.tenant == tenant && e.processed.IsZero() && e.failed.IsZero() {
			out.Items.WebhookEvents++
		}
	}
	out.Orders = a.l.refsOf(orders, limit)
	return out, nil
}

// countCharge adds what r keeps open to items and reports whether it keeps
// anything open. Call it with mu held.
func (l *Ledger) countCharge(r charge.Record, refundsSince time.Time, items *charge.OpenItems) bool {
	before := *items
	if r.State == charge.StateOpen {
		items.Charges++
	}
	var refunded int64
	for _, at := range r.Attempts {
		switch at.State {
		case charge.AttemptPending:
			items.Payments++
		case charge.AttemptToRefund:
			items.ToRefund++
		case charge.AttemptContested:
			items.Contested++
		}
		refunded += at.Refunded.Cents()
	}
	if l.refunding(r, refundsSince, refunded) {
		items.Refunds++
	}
	return *items != before
}

// refunding reports whether a refund asked of r at or after since is not
// finished: what was asked passes what its attempts show refunded.
func (l *Ledger) refunding(r charge.Record, since time.Time, refunded int64) bool {
	var asked int64
	recent := false
	for _, n := range l.notes {
		if n.tenant == r.Tenant && n.Charge == r.ID && n.Kind == appcharge.NoteRefundRequested {
			asked += n.Amount.Cents()
			recent = recent || !n.At.Before(since)
		}
	}
	return recent && asked > refunded
}

// refsOf names the orders, newest number first, at most limit.
func (l *Ledger) refsOf(orders map[shared.OrderID]bool, limit int) []appcharge.OrderRef {
	var out []appcharge.OrderRef
	for id := range orders {
		n := order.Number(1)
		if c, ok := l.checkouts[id]; ok {
			n = c.number
		}
		out = append(out, appcharge.OrderRef{ID: id, Number: n})
	}
	slices.SortFunc(out, func(x, y appcharge.OrderRef) int {
		return cmp.Or(cmp.Compare(y.Number, x.Number), cmp.Compare(y.ID.String(), x.ID.String()))
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Delete implements appcharge.Accounts.
func (a accounts) Delete(ctx context.Context, acc *charge.Account) error {
	if err := a.l.begin(ctx); err != nil {
		return err
	}
	if err := staffScope(ctx, acc.TenantID()); err != nil {
		return err
	}
	if s := appshared.ScopeFrom(ctx); s.UserID.IsZero() || s.System {
		return errNotStaff
	}
	a.l.mu.Lock()
	defer a.l.mu.Unlock()
	tenant := acc.TenantID()
	row := a.l.accounts[tenant]
	if row == nil || row.rec.ID != acc.ID() {
		return appcharge.ErrAccountNotFound
	}
	if row.rec.Version != acc.Version() {
		return shared.ErrVersionConflict
	}
	delete(a.l.accounts, tenant)
	delete(a.l.refs, row.secrets.Ref)
	sharedfake.OnRollback(ctx, func() {
		a.l.mu.Lock()
		defer a.l.mu.Unlock()
		a.l.accounts[tenant] = row
		a.l.refs[row.secrets.Ref] = tenant
	})
	return nil
}

// approved reports whether the store has an approved account, as the store
// functions check under the lock since 0041. Call it with mu held.
func (l *Ledger) approved(tenant shared.TenantID) bool {
	row := l.accounts[tenant]
	return row != nil && row.rec.State == charge.AccountApproved
}
