package postgres

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ChargeRepo implements appcharge.Charges on charges and charge_attempts
// (0029), in a staff or system scope of the store. The store page reads its
// own order's charges through StoreCharges instead: a store page scope has
// no policy on these tables.
type ChargeRepo struct{}

var _ appcharge.Charges = (*ChargeRepo)(nil)

// NewCharges returns the charges repository.
func NewCharges() *ChargeRepo { return &ChargeRepo{} }

// load reads the charges q selects, with their attempts oldest first.
func loadCharges(db *gorm.DB, q *gorm.DB) ([]*charge.Charge, error) {
	var rows []models.Charge
	if err := q.Select(models.ChargeColumns).Find(&rows).Error; err != nil {
		return nil, wrap("read the charges", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	var atts []models.ChargeAttempt
	err := db.Table("charge_attempts").Select(models.ChargeAttemptColumns).Where("tenant_id = ? AND charge_id IN ?", rows[0].TenantID, ids).
		Order("created_at, id").Find(&atts).Error
	if err != nil {
		return nil, wrap("read the attempts", err)
	}
	by := map[string][]models.ChargeAttempt{}
	for _, a := range atts {
		by[a.ChargeID] = append(by[a.ChargeID], a)
	}
	out := make([]*charge.Charge, len(rows))
	for i, r := range rows {
		rec, err := r.ToRecord(by[r.ID])
		if err != nil {
			return nil, fmt.Errorf("stored charge %s is invalid: %s", r.ID, err.Error())
		}
		if out[i], err = charge.Restore(rec); err != nil {
			return nil, fmt.Errorf("stored charge %s is invalid: %s", r.ID, err.Error())
		}
	}
	return out, nil
}

// newest orders charges newest first, ties by id, as the port says.
func newest(q *gorm.DB) *gorm.DB { return q.Order("created_at DESC, id DESC") }

func (*ChargeRepo) list(ctx context.Context, tenant shared.TenantID, where string, args ...any) ([]*charge.Charge, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := newest(db.Table("charges").Where("tenant_id = ? AND "+where, append([]any{tenant.String()}, args...)...))
	return loadCharges(db, q)
}

// ByID implements appcharge.Charges.
func (r *ChargeRepo) ByID(ctx context.Context, tenant shared.TenantID, id shared.ChargeID) (*charge.Charge, error) {
	got, err := r.list(ctx, tenant, "id = ?", id.String())
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, appcharge.ErrChargeNotFound
	}
	return got[0], nil
}

// ByOrder implements appcharge.Charges.
func (r *ChargeRepo) ByOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*charge.Charge, error) {
	return r.list(ctx, tenant, "order_id = ?", order.String())
}

// OpenByOrder implements appcharge.Charges.
func (r *ChargeRepo) OpenByOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]*charge.Charge, error) {
	return r.list(ctx, tenant, "order_id = ? AND state = 'open'", order.String())
}

// byAttempt finds the charge that holds the attempt a column of
// charge_attempts names, and locks its row.
func (*ChargeRepo) byAttempt(ctx context.Context, tenant shared.TenantID, column, value string) (*charge.Charge, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var ids []string
	err = db.Table("charge_attempts").Where("tenant_id = ? AND "+column+" = ?", tenant.String(), value).Limit(1).Pluck("charge_id", &ids).Error
	if err != nil {
		return nil, wrap("find the attempt", err)
	}
	if len(ids) == 0 {
		return nil, appcharge.ErrChargeNotFound
	}
	q := db.Table("charges").Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).Where("tenant_id = ? AND id = ?", tenant.String(), ids[0])
	got, err := loadCharges(db, q)
	if err != nil {
		return nil, err
	}
	if len(got) == 0 {
		return nil, appcharge.ErrChargeNotFound
	}
	return got[0], nil
}

// ByProviderPayment implements appcharge.Charges and locks the charge.
func (r *ChargeRepo) ByProviderPayment(ctx context.Context, tenant shared.TenantID, id string) (*charge.Charge, error) {
	return r.byAttempt(ctx, tenant, "provider_payment_id", id)
}

// ByProviderInstallment implements appcharge.Charges and locks the charge.
func (r *ChargeRepo) ByProviderInstallment(ctx context.Context, tenant shared.TenantID, id string) (*charge.Charge, error) {
	return r.byAttempt(ctx, tenant, "provider_installment_id", id)
}

// Attention implements appcharge.Charges.
func (r *ChargeRepo) Attention(ctx context.Context, tenant shared.TenantID) ([]*charge.Charge, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := db.Table("charges").Where("tenant_id = ? AND state IN ('to_refund', 'contested')", tenant.String()).Order("created_at, id")
	return loadCharges(db, q)
}

// Stale implements appcharge.Charges.
func (r *ChargeRepo) Stale(ctx context.Context, tenant shared.TenantID, olderThan time.Time, limit int) ([]*charge.Charge, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := db.Table("charges").Where(`tenant_id = ? AND EXISTS (SELECT 1 FROM charge_attempts a WHERE a.tenant_id = charges.tenant_id
		AND a.charge_id = charges.id AND a.state = 'pending' AND a.created_at < ?)`, tenant.String(), olderThan.UTC()).Order("created_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	return loadCharges(db, q)
}

// Expiring implements appcharge.Charges.
func (r *ChargeRepo) Expiring(ctx context.Context, tenant shared.TenantID, now time.Time, limit int) ([]*charge.Charge, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := db.Table("charges").Where("tenant_id = ? AND state = 'open' AND expires_at <= ?", tenant.String(), now.UTC()).
		Order("expires_at, id")
	if limit > 0 {
		q = q.Limit(limit)
	}
	return loadCharges(db, q)
}

// holdingStates are the attempt states whose money Asaas accepted and could
// still give back or lose (appcharge.Charges.Holding).
var holdingStates = []string{
	string(charge.AttemptConfirmed), string(charge.AttemptReceived), string(charge.AttemptPartiallyRefunded),
	string(charge.AttemptContested), string(charge.AttemptToRefund),
}

// Holding implements appcharge.Charges.
func (r *ChargeRepo) Holding(ctx context.Context, tenant shared.TenantID, since time.Time, limit int) ([]*charge.Charge, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	q := newest(db.Table("charges").Where(`tenant_id = ? AND EXISTS (SELECT 1 FROM charge_attempts a WHERE a.tenant_id = charges.tenant_id
		AND a.charge_id = charges.id AND a.state IN ? AND a.created_at >= ?)`, tenant.String(), holdingStates, since.UTC()))
	if limit > 0 {
		q = q.Limit(limit)
	}
	return loadCharges(db, q)
}

// Note implements appcharge.Charges: charge_log is append-only.
func (*ChargeRepo) Note(ctx context.Context, n appcharge.Note) error {
	tenant := txScope(ctx).TenantID
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return err
	}
	row := models.ChargeLogFromNote(tenant, n)
	return wrap("insert the charge note", db.Create(&row).Error)
}

// Notes implements appcharge.Charges.
func (*ChargeRepo) Notes(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]appcharge.Note, error) {
	db, err := chargeScope(ctx, tenant)
	if err != nil {
		return nil, err
	}
	var rows []models.ChargeLog
	err = db.Table("charge_log").Select(models.ChargeLogColumns).
		Where("tenant_id = ? AND charge_id IN (SELECT id FROM charges WHERE tenant_id = ? AND order_id = ?)", tenant.String(), tenant.String(), order.String()).
		Order("at, id").Find(&rows).Error
	if err != nil {
		return nil, wrap("read the charge notes", err)
	}
	out := make([]appcharge.Note, len(rows))
	for i, r := range rows {
		if out[i], err = r.ToNote(); err != nil {
			return nil, fmt.Errorf("stored charge note %s is invalid: %s", r.ID, err.Error())
		}
	}
	return out, nil
}

// Create implements appcharge.Charges. A charge id or a provider payment id
// already used is shared.ErrConflict.
func (*ChargeRepo) Create(ctx context.Context, c *charge.Charge) error {
	db, err := chargeScope(ctx, c.TenantID())
	if err != nil {
		return err
	}
	row, atts := models.ChargeFromRecord(c.Record())
	if err := db.Create(&row).Error; err != nil {
		return wrap("insert the charge", err)
	}
	if len(atts) == 0 {
		return nil
	}
	return wrap("insert the attempts", db.Create(&atts).Error)
}

// Save implements appcharge.Charges, with the optimistic lock on version. An
// attempt not stored yet is inserted; one stored is updated in the columns
// 0029 grants.
func (*ChargeRepo) Save(ctx context.Context, c *charge.Charge) error {
	db, err := chargeScope(ctx, c.TenantID())
	if err != nil {
		return err
	}
	rec := c.Record()
	res := db.Table("charges").Where("tenant_id = ? AND id = ? AND version = ?", rec.Tenant.String(), rec.ID.String(), rec.Version).
		Updates(models.ChargeUpdate(rec, rec.Version+1))
	ok, err := affected(res, "update the charge")
	if err != nil {
		return err
	}
	if !ok {
		var n int64
		if err := db.Table("charges").Where("tenant_id = ? AND id = ?", rec.Tenant.String(), rec.ID.String()).Count(&n).Error; err != nil {
			return wrap("check the charge", err)
		}
		if n == 0 {
			return appcharge.ErrChargeNotFound
		}
		return shared.ErrVersionConflict
	}
	_, atts := models.ChargeFromRecord(rec)
	if len(atts) == 0 {
		return nil
	}
	upsert := clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoUpdates: clause.AssignmentColumns(models.AttemptUpsertColumns)}
	return wrap("save the attempts", db.Clauses(upsert).Create(&atts).Error)
}
