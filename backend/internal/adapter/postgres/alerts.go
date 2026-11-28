package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appschedule "github.com/bergsantana/encomendo/backend/internal/app/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errSystemScope refuses a call that only the worker's system scope makes
// (ADR 0032): the marks and the daily check hold "Pode atrasar" state, and
// their policy (system_or_staff, 0019) would also let a staff user in, so
// the Go check keeps them to the job they belong to.
var errSystemScope = errors.New("postgres: the daily check's tables need the system scope")

var _ apporder.AlertStore = (*Orders)(nil)

// inSystemScope returns the transaction of ctx when it runs in the system
// scope of tenant.
func inSystemScope(ctx context.Context, tenant shared.TenantID) (*gorm.DB, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	if s := txScope(ctx); !s.System || s.TenantID != tenant {
		return nil, errSystemScope
	}
	return db, nil
}

// alertMark is one order_alert_marks row.
type alertMark struct {
	TenantID    string    `gorm:"column:tenant_id"`
	OrderItemID string    `gorm:"column:order_item_id"`
	Kind        string    `gorm:"column:kind"`
	Since       time.Time `gorm:"column:since;type:date"`
}

func (alertMark) TableName() string { return "order_alert_marks" }

// AlertMarks implements apporder.AlertStore.
func (*Orders) AlertMarks(ctx context.Context, tenant shared.TenantID) ([]apporder.AlertMark, error) {
	db, err := inSystemScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var rows []alertMark
	if err := db.Where("tenant_id = ?", tenant.String()).Order("order_item_id, kind").Find(&rows).Error; err != nil {
		return nil, wrap("read alert marks", err)
	}
	out := make([]apporder.AlertMark, 0, len(rows))
	for _, r := range rows {
		id, err := shared.ParseOrderItemID(r.OrderItemID)
		if err != nil {
			return nil, fmt.Errorf("stored alert mark: %w", err)
		}
		out = append(out, apporder.AlertMark{Item: id, Kind: schedule.Alert(r.Kind), Since: shared.DateOf(r.Since, nil)})
	}
	return out, nil
}

// PutAlertMarks implements apporder.AlertStore.
func (*Orders) PutAlertMarks(ctx context.Context, tenant shared.TenantID, add, remove []apporder.AlertMark) error {
	db, err := inSystemScope(ctx, tenant)
	if err != nil {
		return err
	}
	for _, m := range remove {
		err := db.Where("tenant_id = ? AND order_item_id = ? AND kind = ?", tenant.String(), m.Item.String(), string(m.Kind)).
			Delete(&alertMark{}).Error
		if err != nil {
			return wrap("remove an alert mark", err)
		}
	}
	if len(add) == 0 {
		return nil
	}
	rows := make([]alertMark, len(add))
	for i, m := range add {
		rows[i] = alertMark{TenantID: tenant.String(), OrderItemID: m.Item.String(), Kind: string(m.Kind), Since: civilTime(m.Since)}
	}
	return wrap("add alert marks", db.Create(&rows).Error)
}

// AddHistory implements apporder.AlertStore: the entries are inserted with
// no update of their orders (history_write needs only the tenant, 0013).
func (r *Orders) AddHistory(ctx context.Context, tenant shared.TenantID, entries []apporder.EntryOf) error {
	db, err := inSystemScope(ctx, tenant)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		return nil
	}
	rows := make([]models.OrderHistory, 0, len(entries))
	for _, e := range entries {
		row, err := models.OrderHistoryFromEntry(tenant, r.ids.NewID(), e.Order, e.Entry)
		if err != nil {
			return err
		}
		rows = append(rows, row)
	}
	return wrap("insert alert history", db.Create(&rows).Error)
}

// DailyChecks implements appschedule.Checks on daily_checks, in the
// worker's system scope.
type DailyChecks struct{}

var _ appschedule.Checks = DailyChecks{}

// NewDailyChecks returns the daily checks repository.
func NewDailyChecks() DailyChecks { return DailyChecks{} }

type dailyCheck struct {
	TenantID  string    `gorm:"column:tenant_id"`
	CheckedOn time.Time `gorm:"column:checked_on;type:date"`
}

func (dailyCheck) TableName() string { return "daily_checks" }

// CheckedOn implements appschedule.Checks.
func (DailyChecks) CheckedOn(ctx context.Context, tenant shared.TenantID) (shared.CivilDate, bool, error) {
	db, err := inSystemScope(ctx, tenant)
	if err != nil {
		return shared.CivilDate{}, false, err
	}
	var rows []dailyCheck
	if err := db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&rows).Error; err != nil {
		return shared.CivilDate{}, false, wrap("read the last check", err)
	}
	if len(rows) == 0 {
		return shared.CivilDate{}, false, nil
	}
	return shared.DateOf(rows[0].CheckedOn, nil), true, nil
}

// MarkChecked implements appschedule.Checks.
func (DailyChecks) MarkChecked(ctx context.Context, tenant shared.TenantID, day shared.CivilDate) error {
	db, err := inSystemScope(ctx, tenant)
	if err != nil {
		return err
	}
	err = db.Exec(`INSERT INTO daily_checks (tenant_id, checked_on) VALUES (?, ?)
		ON CONFLICT (tenant_id) DO UPDATE SET checked_on = excluded.checked_on, updated_at = now()`,
		tenant.String(), civilTime(day)).Error
	return wrap("record the check", err)
}

// civilTime is a civil date as Postgres's date takes it: midnight UTC.
func civilTime(d shared.CivilDate) time.Time {
	t, err := time.Parse(time.DateOnly, d.String())
	if err != nil {
		return time.Time{} // unreachable: CivilDate.String is always a valid date
	}
	return t
}
