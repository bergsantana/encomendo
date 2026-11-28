package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// jobPerItemKey is the unique key of 0018 that keeps one job per order
// item.
const jobPerItemKey = "production_jobs_tenant_id_order_item_id_key"

// Production implements appproduction.Repository on production_stage_lists,
// production_stages and production_jobs (0018). The tables are staff only
// under RLS, and the repository refuses a scope without a staff user, or of
// another store, before any SQL.
type Production struct{}

var _ appproduction.Repository = (*Production)(nil)

// NewProduction returns the production repository. It makes no ids: jobs
// and stages arrive with the ids their use case gave them.
func NewProduction() *Production { return &Production{} }

// Stages implements appproduction.Repository. A store with no list row has
// production.DefaultStages.
func (*Production) Stages(ctx context.Context, tenant shared.TenantID) (production.StageList, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return production.StageList{}, err
	}
	var heads []models.ProductionStageList
	err = db.Where("tenant_id = ?", tenant.String()).Limit(1).Find(&heads).Error
	if err != nil {
		return production.StageList{}, wrap("read stage list", err)
	}
	if len(heads) == 0 {
		return production.DefaultStages(), nil
	}
	var rows []models.ProductionStage
	if err := db.Where("tenant_id = ?", tenant.String()).Order("position").Find(&rows).Error; err != nil {
		return production.StageList{}, wrap("read stages", err)
	}
	rec := production.StageListRecord{Version: heads[0].Version}
	for _, r := range rows {
		s, err := r.ToStage()
		if err != nil {
			return production.StageList{}, err
		}
		rec.Stages = append(rec.Stages, s)
	}
	l, err := production.RestoreStageList(rec)
	if err != nil {
		return production.StageList{}, fmt.Errorf("stored stage list of store %s is invalid: %s", tenant, err.Error())
	}
	return l, nil
}

// SaveStages implements appproduction.Repository. The version moves first,
// by a compare-and-set on the list row (an insert for the first save, whose
// unique key makes two first saves race safely), which also locks the list
// for the rest of the transaction. The stage rows are then replaced
// (positions are unique only at commit), and the jobs of the default stage
// follow defaultTo.
func (*Production) SaveStages(ctx context.Context, tenant shared.TenantID, l production.StageList, defaultTo shared.StageID) error {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return err
	}
	if err := moveListVersion(db, tenant, l.Version()); err != nil {
		return err
	}
	if err := db.Where("tenant_id = ?", tenant.String()).Delete(&models.ProductionStage{}).Error; err != nil {
		return wrap("remove the old stages", err)
	}
	if err := db.Create(models.ProductionStagesFromDomain(tenant, l)).Error; err != nil {
		return wrap("insert stages", err)
	}
	if defaultTo.IsZero() {
		return nil
	}
	err = db.Table("production_jobs").
		Where("tenant_id = ? AND state = 'in_stage' AND stage_id = ?", tenant.String(), production.DefaultStageID().String()).
		Updates(map[string]any{"stage_id": defaultTo.String(), "updated_at": gorm.Expr("now()")}).Error
	return wrap("move the jobs of the default stage", err)
}

// moveListVersion makes version the stored one, which must be the one
// before it, or none for version 1. It returns shared.ErrVersionConflict
// for any other save.
func moveListVersion(db *gorm.DB, tenant shared.TenantID, version int) error {
	stale := fmt.Errorf("save stage list: version %d is not the next of the stored one: %w", version, shared.ErrVersionConflict)
	switch {
	case version < 1:
		return stale
	case version == 1:
		err := db.Create(&models.ProductionStageList{TenantID: tenant.String(), Version: 1}).Error
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: %w", stale, err)
		}
		return wrap("insert stage list", err)
	}
	res := db.Model(&models.ProductionStageList{}).Where("tenant_id = ? AND version = ?", tenant.String(), version-1).
		Updates(map[string]any{"version": version, "updated_at": gorm.Expr("now()")})
	ok, err := affected(res, "update stage list")
	if err != nil {
		return err
	}
	if !ok {
		return stale
	}
	return nil
}

// jobs reads the jobs q selects, ordered by id.
func jobs(q *gorm.DB, doing string) ([]production.JobRecord, error) {
	var rows []models.ProductionJob
	if err := q.Order("id").Find(&rows).Error; err != nil {
		return nil, wrap(doing, err)
	}
	out := make([]production.JobRecord, len(rows))
	for i, r := range rows {
		rec, err := r.ToRecord()
		if err != nil {
			return nil, fmt.Errorf("stored production job %s is invalid: %s", r.ID, err.Error())
		}
		out[i] = rec
	}
	return out, nil
}

// JobByOrderItem implements appproduction.Repository.
func (*Production) JobByOrderItem(ctx context.Context, tenant shared.TenantID, item shared.OrderItemID) (production.JobRecord, bool, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return production.JobRecord{}, false, err
	}
	got, err := jobs(db.Where("tenant_id = ? AND order_item_id = ?", tenant.String(), item.String()), "read job of an order item")
	if err != nil || len(got) == 0 {
		return production.JobRecord{}, false, err
	}
	return got[0], true, nil
}

// JobsOfItems implements appproduction.Repository.
func (*Production) JobsOfItems(ctx context.Context, tenant shared.TenantID, items []shared.OrderItemID) ([]production.JobRecord, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	keys := make([]string, len(items))
	for i, it := range items {
		keys[i] = it.String()
	}
	return jobs(db.Where("tenant_id = ? AND order_item_id IN ?", tenant.String(), keys), "read jobs of order items")
}

// JobsOfOrder implements appproduction.Repository.
func (*Production) JobsOfOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]production.JobRecord, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return jobs(db.Where("tenant_id = ? AND order_id = ?", tenant.String(), order.String()), "read jobs of an order")
}

// JobsInStages implements appproduction.Repository.
func (*Production) JobsInStages(ctx context.Context, tenant shared.TenantID) ([]production.JobRecord, error) {
	db, err := beginIn(ctx, tenant)
	if err != nil {
		return nil, err
	}
	return jobs(db.Where("tenant_id = ? AND state = 'in_stage'", tenant.String()), "read jobs in stages")
}

// InsertJob implements appproduction.Repository. The row is written as
// version 1. A second job for an order item, which two first writes racing
// make, is shared.ErrVersionConflict: the loser's use case reads the winner's
// job and tries again.
func (*Production) InsertJob(ctx context.Context, j *production.Job) error {
	db, err := beginIn(ctx, j.Tenant())
	if err != nil {
		return err
	}
	row := models.ProductionJobFromDomain(j)
	err = db.Create(&row).Error
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == jobPerItemKey {
		return fmt.Errorf("insert job: order item %s already has a job: %w: %w", j.OrderItem(), shared.ErrVersionConflict, err)
	}
	return wrap("insert job", err)
}

// UpdateJob implements appproduction.Repository.
func (*Production) UpdateJob(ctx context.Context, j *production.Job) error {
	db, err := beginIn(ctx, j.Tenant())
	if err != nil {
		return err
	}
	res := db.Model(&models.ProductionJob{}).
		Where("tenant_id = ? AND id = ? AND version = ?", j.Tenant().String(), j.ID().String(), j.Version()).
		Updates(models.ProductionJobUpdate(j, j.Version()+1))
	ok, err := affected(res, "update job")
	if err != nil || ok {
		return err
	}
	return missingOrStale(db, "production_jobs", j.Tenant(), j.ID().String(), appproduction.ErrJobNotFound)
}
