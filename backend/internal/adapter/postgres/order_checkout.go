package postgres

import (
	"context"
	"fmt"
	"time"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ExpiredCheckouts implements apporder.Repository: the store's open orders
// still awaiting their payment at checkout whose deadline is not after now,
// earliest first (ADR 0046). It reads orders_checkout_awaiting_idx (0040).
func (*Orders) ExpiredCheckouts(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]shared.OrderID, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	q := db.Table("orders").Select("id").
		Where("tenant_id = ? AND checkout_state = 'awaiting' AND cancelled_at IS NULL AND handed_over_at IS NULL", tenant.String()).
		Where("checkout_expires_at <= ?", now.UTC()).Order("checkout_expires_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var ids []string
	if err := q.Scan(&ids).Error; err != nil {
		return nil, wrap("read the unpaid checkouts past their deadline", err)
	}
	out := make([]shared.OrderID, 0, len(ids))
	for _, s := range ids {
		id, err := shared.ParseOrderID(s)
		if err != nil {
			return nil, fmt.Errorf("stored order id is invalid: %s", err.Error()) // a bug, never bad input
		}
		out = append(out, id)
	}
	return out, nil
}

// Drop implements apporder.Measurements: the order's conversions not yet
// sent are dropped at at, with their user agent and IP; its source stays
// (ADR 0046 section 8). A store page scope drops nothing.
func (*Measurements) Drop(ctx context.Context, id shared.OrderID, at time.Time) error {
	db, tenant, store, err := measureScope(ctx)
	if err != nil {
		return err
	}
	if store {
		return errMeasureScope
	}
	return dropConversions(db, tenant, id, at)
}

// OnlineAccounts answers whether the store of the transaction's scope has
// an approved Asaas account, through store_takes_online (0029), which reads
// the account's state alone: the order context's and the tenancy context's
// OnlineAccount (ADR 0046). It answers in a staff, store page or system
// scope; a scope with no store is false.
type OnlineAccounts struct{}

var (
	_ apporder.OnlineAccount   = (*OnlineAccounts)(nil)
	_ apptenancy.OnlineAccount = (*OnlineAccounts)(nil)
)

// NewOnlineAccounts returns the reader.
func NewOnlineAccounts() *OnlineAccounts { return &OnlineAccounts{} }

// TakesOnline implements both ports.
func (*OnlineAccounts) TakesOnline(ctx context.Context) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	tenant := txScope(ctx).TenantID
	if tenant.IsZero() {
		return false, nil
	}
	var ok bool
	if err := db.Raw(`SELECT store_takes_online(CAST(? AS uuid))`, tenant.String()).Scan(&ok).Error; err != nil {
		return false, wrap("read whether the store takes online payments", err)
	}
	return ok, nil
}
