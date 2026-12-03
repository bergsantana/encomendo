package postgres

import (
	"context"
	"fmt"
	"slices"
	"time"
	"unicode/utf8"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ChargeInbox implements appcharge.Inbox on charge_events (0029), the
// webhook inbox, in a staff or system scope. Only asaas_webhook_event writes
// an event; the worker reads the pending ones and closes them, and closing
// drops the body in the same update, as the table's check demands.
type ChargeInbox struct{}

var _ appcharge.Inbox = (*ChargeInbox)(nil)

// NewChargeInbox returns the webhook inbox repository.
func NewChargeInbox() *ChargeInbox { return &ChargeInbox{} }

// maxLastError is the longest last_error the table keeps.
const maxLastError = 500

// openEvent is the condition of an event the worker still has to process:
// neither processed nor given up on.
const openEvent = "processed_at IS NULL AND failed_at IS NULL"

// Pending implements appcharge.Inbox.
func (*ChargeInbox) Pending(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]appcharge.InboxEvent, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := db.Table("charge_events").Select(models.ChargeEventColumns).
		Where("tenant_id = ? AND "+openEvent+" AND (next_attempt_at IS NULL OR next_attempt_at <= ?)", tenant.String(), now.UTC()).
		Order("received_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	var rows []models.ChargeEvent
	if err := q.Find(&rows).Error; err != nil {
		return nil, wrap("read the pending events", err)
	}
	out := make([]appcharge.InboxEvent, len(rows))
	for i, r := range rows {
		if out[i], err = r.ToDomain(); err != nil {
			return nil, fmt.Errorf("stored charge event %s is invalid: %s", r.ID, err.Error())
		}
	}
	return out, nil
}

// update writes cols of the event, when it is the store's and still open:
// a closed event is not found.
func (*ChargeInbox) update(ctx context.Context, tenant shared.TenantID, id shared.ID, doing string, cols map[string]any) error {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return err
	}
	cols["updated_at"] = gorm.Expr("now()")
	res := db.Table("charge_events").Where("tenant_id = ? AND id = ? AND "+openEvent, tenant.String(), id.String()).Updates(cols)
	ok, err := affected(res, doing)
	if err != nil {
		return err
	}
	if !ok {
		return notFound(doing)
	}
	return nil
}

// Processed implements appcharge.Inbox.
func (c *ChargeInbox) Processed(ctx context.Context, tenant shared.TenantID, id shared.ID, at time.Time) error {
	return c.update(ctx, tenant, id, "close the event", map[string]any{
		"processed_at": at.UTC(), "body": nil, "attempts": gorm.Expr("attempts + 1"), "last_error": nil, "next_attempt_at": nil,
	})
}

// Failed implements appcharge.Inbox.
func (c *ChargeInbox) Failed(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, next time.Time) error {
	return c.update(ctx, tenant, id, "count the failed try", map[string]any{
		"attempts": gorm.Expr("attempts + 1"), "last_error": lastError(reason), "next_attempt_at": next.UTC(),
	})
}

// Postpone implements appcharge.Inbox.
func (c *ChargeInbox) Postpone(ctx context.Context, tenant shared.TenantID, id shared.ID, next time.Time) error {
	return c.update(ctx, tenant, id, "postpone the event", map[string]any{"next_attempt_at": next.UTC()})
}

// GaveUp implements appcharge.Inbox.
func (c *ChargeInbox) GaveUp(ctx context.Context, tenant shared.TenantID, id shared.ID, reason string, at time.Time) error {
	return c.update(ctx, tenant, id, "give up the event", map[string]any{
		"attempts": gorm.Expr("attempts + 1"), "last_error": lastError(reason), "failed_at": at.UTC(), "body": nil,
		"next_attempt_at": nil,
	})
}

// lastError is reason cut to what the table keeps.
func lastError(reason string) string {
	if utf8.RuneCountInString(reason) > maxLastError {
		return string([]rune(reason)[:maxLastError])
	}
	return reason
}

// ChargeReports implements appcharge.Reports over charge_attempts, in a
// staff scope of the store.
type ChargeReports struct{}

var _ appcharge.Reports = (*ChargeReports)(nil)

// NewChargeReports returns the owner's fee report repository.
func NewChargeReports() *ChargeReports { return &ChargeReports{} }

// reportStates are the attempt states whose money the provider accepted.
var reportStates = []string{
	string(charge.AttemptConfirmed), string(charge.AttemptReceived), string(charge.AttemptPartiallyRefunded),
	string(charge.AttemptRefunded), string(charge.AttemptContested), string(charge.AttemptToRefund),
}

// MonthFees implements appcharge.Reports. A payment is counted in the month
// its attempt was made, in the store's zone; the months are cut here, so any
// zone works, a fixed offset included.
func (*ChargeReports) MonthFees(ctx context.Context, tenant shared.TenantID, since time.Time, zone *time.Location) ([]appcharge.MonthFee, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		CreatedAt        time.Time `gorm:"column:created_at"`
		AmountCents      int64     `gorm:"column:amount_cents"`
		CardCostCents    int64     `gorm:"column:card_cost_cents"`
		FeeCents         int64     `gorm:"column:fee_cents"`
		FeeRefundedCents int64     `gorm:"column:fee_refunded_cents"`
	}
	err = db.Table("charge_attempts").Select("created_at, amount_cents, card_cost_cents, fee_cents, fee_refunded_cents").
		Where("tenant_id = ? AND state IN ? AND created_at >= ?", tenant.String(), reportStates, since.UTC()).Find(&rows).Error
	if err != nil {
		return nil, wrap("read the fee report", err)
	}
	type sums struct{ n, received, fee, back int64 }
	months := map[time.Time]*sums{}
	for _, r := range rows {
		at := r.CreatedAt.In(zone)
		first := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, zone)
		s := months[first]
		if s == nil {
			s = &sums{}
			months[first] = s
		}
		s.n++
		s.received += r.AmountCents + r.CardCostCents - r.FeeCents
		s.fee += r.FeeCents
		s.back += r.FeeRefundedCents
	}
	keys := make([]time.Time, 0, len(months))
	for k := range months {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b time.Time) int { return b.Compare(a) })
	out := make([]appcharge.MonthFee, 0, len(keys))
	for _, k := range keys {
		s := months[k]
		day, err := shared.NewCivilDate(k.Year(), k.Month(), 1)
		if err != nil {
			return nil, err
		}
		out = append(out, appcharge.MonthFee{Month: day, Payments: int(s.n), Received: brl(s.received), Fee: brl(s.fee), FeeReturned: brl(s.back)})
	}
	return out, nil
}

// brl builds an amount in the charge context's one currency.
func brl(cents int64) shared.Money {
	m, err := shared.NewMoney(cents, appcharge.Currency)
	if err != nil {
		return shared.Money{}
	}
	return m
}
