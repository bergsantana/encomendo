package models

import (
	"gorm.io/gorm"

	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ProductionStageList maps production_stage_lists (0018): the version of a
// store's stage list. A store that never saved one has no row.
type ProductionStageList struct {
	TenantID string `gorm:"column:tenant_id;primaryKey"`
	Version  int    `gorm:"column:version"`
}

// TableName returns production_stage_lists.
func (ProductionStageList) TableName() string { return "production_stage_lists" }

// ProductionStage maps production_stages (0018): one stage of a store's
// list, at its position (1 to 10).
type ProductionStage struct {
	TenantID string `gorm:"column:tenant_id"`
	ID       string `gorm:"column:id;primaryKey"`
	Position int    `gorm:"column:position"`
	Name     string `gorm:"column:name"`
}

// TableName returns production_stages.
func (ProductionStage) TableName() string { return "production_stages" }

// ProductionStagesFromDomain returns the rows of a list, positions from 1.
func ProductionStagesFromDomain(tenant shared.TenantID, l production.StageList) []ProductionStage {
	stages := l.Stages()
	rows := make([]ProductionStage, len(stages))
	for i, s := range stages {
		rows[i] = ProductionStage{TenantID: tenant.String(), ID: s.ID.String(), Position: i + 1, Name: s.Name}
	}
	return rows
}

// ToStage rebuilds the stage.
func (m ProductionStage) ToStage() (production.Stage, error) {
	id, err := parseID[shared.StageID](m.ID)
	if err != nil {
		return production.Stage{}, err
	}
	return production.Stage{ID: id, Name: m.Name}, nil
}

// ProductionJob maps production_jobs (0018). created_at and updated_at are
// left to their defaults.
type ProductionJob struct {
	TenantID    string  `gorm:"column:tenant_id"`
	ID          string  `gorm:"column:id;primaryKey"`
	OrderID     string  `gorm:"column:order_id"`
	OrderItemID string  `gorm:"column:order_item_id"`
	State       string  `gorm:"column:state"`
	StageID     *string `gorm:"column:stage_id"`
	Assignee    *string `gorm:"column:assignee"`
	Version     int     `gorm:"column:version"`
}

// TableName returns production_jobs.
func (ProductionJob) TableName() string { return "production_jobs" }

// ProductionJobFromDomain returns the row of a new job, written as version 1.
func ProductionJobFromDomain(j *production.Job) ProductionJob {
	rec := j.Record()
	return ProductionJob{
		TenantID: rec.Tenant.String(), ID: rec.ID.String(), OrderID: rec.Order.String(),
		OrderItemID: rec.OrderItem.String(), State: string(rec.State), StageID: optID(rec.Stage),
		Assignee: optID(rec.Assignee), Version: 1,
	}
}

// ProductionJobUpdate returns the columns of production_jobs an update may
// change, the ones 0018 grants. version is the new one.
func ProductionJobUpdate(j *production.Job, version int) map[string]any {
	return map[string]any{
		"state": string(j.State()), "stage_id": nilable(optID(j.Stage())), "assignee": nilable(optID(j.Assignee())),
		"version": version, "updated_at": gorm.Expr("now()"),
	}
}

// ToRecord rebuilds the job's record.
func (m ProductionJob) ToRecord() (production.JobRecord, error) {
	rec := production.JobRecord{State: production.JobState(m.State), Version: m.Version}
	var err error
	if rec.Tenant, err = parseID[shared.TenantID](m.TenantID); err != nil {
		return rec, err
	}
	if rec.ID, err = parseID[shared.ProductionJobID](m.ID); err != nil {
		return rec, err
	}
	if rec.Order, err = parseID[shared.OrderID](m.OrderID); err != nil {
		return rec, err
	}
	if rec.OrderItem, err = parseID[shared.OrderItemID](m.OrderItemID); err != nil {
		return rec, err
	}
	if rec.Stage, err = parseOptID[shared.StageID](m.StageID); err != nil {
		return rec, err
	}
	rec.Assignee, err = parseOptID[shared.UserID](m.Assignee)
	return rec, err
}
