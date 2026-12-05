package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errUnlinkScope refuses a delete of a payment account outside a staff
// scope before any SQL, as the restrictive policy of 0041 would. It matches
// no sentinel: it is a bug.
var errUnlinkScope = errors.New("postgres: only a staff scope deletes a payment account")

// LockShared implements appcharge.Accounts with the store's transaction-
// scoped advisory lock, shared (payment_account_lock_key, 0041).
func (*PaymentAccounts) LockShared(ctx context.Context, tenant shared.TenantID) error {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return err
	}
	return wrap("lock the payment account", db.Exec("SELECT pg_advisory_xact_lock_shared(payment_account_lock_key(CAST(? AS uuid)))", tenant.String()).Error)
}

// LockExclusive implements appcharge.Accounts, as LockShared but exclusive.
func (*PaymentAccounts) LockExclusive(ctx context.Context, tenant shared.TenantID) error {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return err
	}
	return wrap("lock the payment account", db.Exec("SELECT pg_advisory_xact_lock(payment_account_lock_key(CAST(? AS uuid)))", tenant.String()).Error)
}

// busyCharges is one row per Cobrança of the store with what it keeps open
// (ADR 0047, section 1): open, its pending, "A devolver" and contested
// attempts, and whether a refund asked since the second argument has not
// finished (asked more than its attempts show refunded). Its two arguments
// come first in a query that starts with it: the refund horizon, then the
// tenant.
const busyCharges = `WITH busy AS (
	SELECT c.order_id, c.state = 'open' AS open,
		count(a.id) FILTER (WHERE a.state = 'pending') AS pending,
		count(a.id) FILTER (WHERE a.state = 'to_refund') AS to_refund,
		count(a.id) FILTER (WHERE a.state = 'contested') AS contested,
		(EXISTS (SELECT 1 FROM charge_log l WHERE l.tenant_id = c.tenant_id AND l.charge_id = c.id
				AND l.kind = 'refund_requested' AND l.at >= ?)
			AND (SELECT coalesce(sum(l.amount_cents), 0) FROM charge_log l WHERE l.tenant_id = c.tenant_id
				AND l.charge_id = c.id AND l.kind = 'refund_requested')
				> coalesce(sum(a.refunded_cents), 0)) AS refunding
	FROM charges c
	LEFT JOIN charge_attempts a ON a.tenant_id = c.tenant_id AND a.charge_id = c.id
	WHERE c.tenant_id = ?
	GROUP BY c.tenant_id, c.id, c.order_id, c.state
) `

// storeBalance is the condition on an order o of the store's: a store page
// order, not cancelled nor handed over and not awaiting its checkout
// payment (counted as that instead), whose saldo only the account can
// collect (ADR 0048 choice J). What it still owes is order_amount_open's
// expression (0029), repeated here because that function runs only as
// encomendo_store_fn: the total less the payments not voided, each less
// what was refunded of it. Keep the two alike.
const storeBalance = `o.origin = 'store' AND o.cancelled_at IS NULL AND o.handed_over_at IS NULL
	AND o.checkout_state IS DISTINCT FROM 'awaiting'
	AND o.subtotal_cents + o.freight_cents - o.discount_cents
		- coalesce((SELECT sum(p.amount_cents - p.refunded_cents) FROM payments p
			WHERE p.tenant_id = o.tenant_id AND p.order_id = o.id AND p.voided_at IS NULL), 0) > 0`

// inUseRow is one read of the counts; its fields mirror charge.OpenItems,
// which it converts to.
type inUseRow struct {
	Charges, Payments, ToRefund, Contested, Refunds, Checkouts, StoreBalances, WebhookEvents int
}

// InUse implements appcharge.Accounts, in two reads of the transaction.
func (*PaymentAccounts) InUse(ctx context.Context, tenant shared.TenantID, refundsSince time.Time, limit int) (appcharge.InUse, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return appcharge.InUse{}, err
	}
	t := tenant.String()
	var row inUseRow
	err = db.Raw(busyCharges+`SELECT
		(SELECT count(*) FROM busy WHERE open) AS charges,
		(SELECT coalesce(sum(pending), 0) FROM busy) AS payments,
		(SELECT coalesce(sum(to_refund), 0) FROM busy) AS to_refund,
		(SELECT coalesce(sum(contested), 0) FROM busy) AS contested,
		(SELECT count(*) FROM busy WHERE refunding) AS refunds,
		(SELECT count(*) FROM orders o WHERE o.tenant_id = ? AND o.checkout_state = 'awaiting' AND o.cancelled_at IS NULL) AS checkouts,
		(SELECT count(*) FROM orders o WHERE o.tenant_id = ? AND `+storeBalance+`) AS store_balances,
		(SELECT count(*) FROM charge_events e WHERE e.tenant_id = ? AND e.processed_at IS NULL AND e.failed_at IS NULL) AS webhook_events`,
		refundsSince.UTC(), t, t, t, t).Scan(&row).Error
	if err != nil {
		return appcharge.InUse{}, wrap("count what keeps the payment account in use", err)
	}
	orders, err := inUseOrders(ctx, tenant, refundsSince, limit)
	if err != nil {
		return appcharge.InUse{}, err
	}
	return appcharge.InUse{Items: charge.OpenItems(row), Orders: orders}, nil
}

// inUseOrders names the orders behind the open items, newest number first.
func inUseOrders(ctx context.Context, tenant shared.TenantID, refundsSince time.Time, limit int) ([]appcharge.OrderRef, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID     string
		Number int
	}
	err = db.Raw(busyCharges+`SELECT o.id, o.number FROM orders o
		WHERE o.tenant_id = ? AND ((o.checkout_state = 'awaiting' AND o.cancelled_at IS NULL)
			OR (`+storeBalance+`)
			OR o.id IN (SELECT b.order_id FROM busy b
				WHERE b.open OR b.pending > 0 OR b.to_refund > 0 OR b.contested > 0 OR b.refunding))
		ORDER BY o.number DESC LIMIT ?`, refundsSince.UTC(), tenant.String(), tenant.String(), limit).Scan(&rows).Error
	if err != nil {
		return nil, wrap("list the orders that keep the payment account in use", err)
	}
	out := make([]appcharge.OrderRef, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseOrderID(r.ID)
		if err != nil {
			return nil, fmt.Errorf("stored order id: %w", err)
		}
		out = append(out, appcharge.OrderRef{ID: id, Number: order.Number(r.Number)})
	}
	return out, nil
}

// Delete implements appcharge.Accounts. The audit trigger of 0029 records
// the delete without the key, the token hash or the reference.
func (*PaymentAccounts) Delete(ctx context.Context, a *charge.Account) error {
	db, err := chargeScope(ctx, a.TenantID())
	if err != nil {
		return err
	}
	if txScope(ctx).UserID.IsZero() {
		return errUnlinkScope
	}
	res := db.Exec("DELETE FROM payment_accounts WHERE tenant_id = ? AND id = ? AND version = ?",
		a.TenantID().String(), a.ID().String(), a.Version())
	ok, err := affected(res, "delete the payment account")
	if err != nil || ok {
		return err
	}
	var n int64
	if err := db.Table("payment_accounts").Where("tenant_id = ? AND id = ?", a.TenantID().String(), a.ID().String()).Count(&n).Error; err != nil {
		return wrap("check the payment account", err)
	}
	if n == 0 {
		return appcharge.ErrAccountNotFound
	}
	return shared.ErrVersionConflict
}
