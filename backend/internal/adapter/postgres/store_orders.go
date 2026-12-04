package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The store page's writes and one-fact questions (ADR 0033). A store page
// scope reads no order table: it inserts without RETURNING, and asks the
// SECURITY DEFINER store functions of 0021 everything else. Each method
// checks the transaction's scope first, so a wrong caller fails here with
// a plain error rather than as a policy violation deep in the SQL.

var (
	errStoreScope = errors.New("postgres: this call needs a store page scope (a tenant and the store page mark)")
	errStoreParts = errors.New("postgres: a store page order is stored without sourcing, progress or payments")
)

// hasStore reports whether the transaction serves the store page.
func hasStore(ctx context.Context) bool {
	s := txScope(ctx)
	return s.Store && !s.TenantID.IsZero()
}

// InsertFromStore implements apporder.Repository: the order with origin,
// placed contact and no author, then its lines, its items and its pending
// history, all as plain inserts with no RETURNING. It writes no sourcing,
// progress, payment or message, and refuses an order that has any. The
// policies of 0021 and 0022 decide the rest: a store order at its first
// awaiting_deposit status, on the store's workflow and deposit percent, with
// the number this transaction took; lines, items and the created entry only
// for the order this transaction inserted. A refused row is a plain error
// (42501: the caller built an order the store page may not place), and a
// number or id already used is shared.ErrConflict.
func (r *Orders) InsertFromStore(ctx context.Context, o *order.Order) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	if !hasStore(ctx) || txScope(ctx).TenantID != o.TenantID() {
		return errStoreScope
	}
	rows, err := models.OrderRowsFromRecord(o.Record())
	if err != nil {
		return fmt.Errorf("encode order %s: %w", o.ID(), err)
	}
	if len(rows.Sourcing) > 0 || len(rows.Progress) > 0 || len(rows.Payments) > 0 {
		return fmt.Errorf("insert store page order %s: %w", o.ID(), errStoreParts)
	}
	if err := r.sealOrderDocument(&rows.Order, o); err != nil {
		return err
	}
	if err := db.Create(&rows.Order).Error; err != nil {
		return wrap("insert store page order", err)
	}
	if err := db.Create(&rows.Lines).Error; err != nil {
		return wrap("insert store page order lines", err)
	}
	if err := db.Create(&rows.Items).Error; err != nil {
		return wrap("insert store page order items", err)
	}
	return r.appendHistory(db, o)
}

// StoreStartedUnits implements apporder.Repository through
// store_started_units, which reads the scope's store only. A window longer
// than 7 days, or starting more than 8 days before the database's
// current_date, is the function's 22023: a plain error, a bug of the
// caller.
func (*Orders) StoreStartedUnits(ctx context.Context, from, to shared.CivilDate) (int, error) {
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	if !hasStore(ctx) {
		return 0, errStoreScope
	}
	var n int
	err = db.Raw(`SELECT store_started_units(CAST(? AS date), CAST(? AS date))`, from.String(), to.String()).Scan(&n).Error
	return n, wrap("read the started units for the store page", err)
}

// Claim implements apporder.Repository through store_claim_order. On
// ClaimClaimed it finds the order through store_order_by_token (the store
// scope reads no order table) and writes the client_linked entry with no
// author, which 0021 allows only for an order this transaction linked.
func (r *Orders) Claim(ctx context.Context, token shared.Secret, account shared.ClientAccountID, at time.Time) (apporder.ClaimOutcome, error) {
	db, err := conn(ctx)
	if err != nil {
		return "", err
	}
	if !hasStore(ctx) {
		return "", errStoreScope
	}
	var outcome string
	err = db.Raw(`SELECT store_claim_order(?, CAST(? AS uuid))`, token.Reveal(), account.String()).Scan(&outcome).Error
	if err != nil {
		return "", wrap("claim the order", err)
	}
	switch out := apporder.ClaimOutcome(outcome); out {
	case apporder.ClaimAlreadyYours, apporder.ClaimOtherAccount, apporder.ClaimNotFound:
		return out, nil
	case apporder.ClaimClaimed:
		return out, r.linkedEntry(ctx, token, at)
	default:
		return "", fmt.Errorf("claim the order: store_claim_order answered %q", outcome)
	}
}

// linkedEntry writes the client_linked entry of the order just claimed.
func (r *Orders) linkedEntry(ctx context.Context, token shared.Secret, at time.Time) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	id, ok, err := orderByToken(ctx, token)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("claim the order: the claimed order is gone")
	}
	row, err := models.OrderHistoryFromEntry(txScope(ctx).TenantID, r.ids.NewID(), id,
		order.HistoryEntry{Kind: order.HistoryClientLinked, At: at})
	if err != nil {
		return err
	}
	return wrap("insert the client_linked entry", db.Create(&row).Error)
}

// orderByToken asks store_order_by_token for the store's order with token.
// A malformed token, an unknown one and another store's are all no order.
func orderByToken(ctx context.Context, token shared.Secret) (shared.OrderID, bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.OrderID{}, false, err
	}
	var row struct {
		ID *string `gorm:"column:id"`
	}
	if err := db.Raw(`SELECT store_order_by_token(?)::text AS id`, token.Reveal()).Scan(&row).Error; err != nil {
		return shared.OrderID{}, false, wrap("find the order of a tracking token", err)
	}
	if row.ID == nil {
		return shared.OrderID{}, false, nil
	}
	id, err := shared.ParseOrderID(*row.ID)
	if err != nil {
		return shared.OrderID{}, false, fmt.Errorf("store_order_by_token answered a bad id: %s", err.Error())
	}
	return id, true, nil
}

// UnlinkClient implements apporder.Repository through staff_unlink_client,
// in a staff scope: the only way, with the claim, that
// orders.client_account_id changes (0021's trigger).
func (*Orders) UnlinkClient(ctx context.Context, id shared.OrderID, account shared.ClientAccountID) (bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	if !hasStaff(ctx) {
		return false, errStaffScope
	}
	var done bool
	err = db.Raw(`SELECT staff_unlink_client(CAST(? AS uuid), CAST(? AS uuid))`, id.String(), account.String()).Scan(&done).Error
	return done, wrap("unlink the client account", err)
}
