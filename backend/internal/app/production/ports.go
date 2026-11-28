package production

import (
	"context"

	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// UseCases is the driving port of Produção, which the HTTP adapter calls
// (docs/plans/m6-code-design.md section 3.3). Every method checks its
// permission first and returns an error matching shared.ErrForbidden
// without it. With Produção off every method but Stages, Today and
// OrderJobs returns ErrProductionDisabled.
type UseCases interface {
	// Board is the board: Na fila, each stage, Pronto (order:read). With
	// mine, only the jobs the caller is in charge of.
	Board(ctx context.Context, mine bool) (BoardView, error)
	// Weeks is the plan of the next 6 weeks (order:read).
	Weeks(ctx context.Context) (WeeksView, error)
	// Start is "Iniciar": Na fila to the first stage (production:write).
	Start(ctx context.Context, in JobInput) (JobView, error)
	// Next is "Mover para {próxima etapa}" (production:write).
	Next(ctx context.Context, in JobInput) (JobView, error)
	// Previous is "Voltar para {etapa anterior}"; from the first stage it
	// goes back to Na fila (production:write).
	Previous(ctx context.Context, in JobInput) (JobView, error)
	// Finish is "Tudo certo" or "Com defeito" at the last stage
	// (production:write).
	Finish(ctx context.Context, in FinishInput) (JobView, error)
	// Assign makes someone in charge of a job, or nobody (production:assign).
	Assign(ctx context.Context, in AssignInput) (JobView, error)
	// Take is "Pegar": the caller takes a job nobody has (production:write).
	Take(ctx context.Context, in JobInput) (JobView, error)
	// Drop is "Largar": the caller leaves their own job (production:write).
	Drop(ctx context.Context, in JobInput) (JobView, error)
	// Stages is the store's list of stages (order:read). It answers with
	// Produção off too, for Configurações.
	Stages(ctx context.Context) (StageListView, error)
	// SetStages replaces the list (settings:write).
	SetStages(ctx context.Context, in StagesInput) (StageListView, error)
	// Today is Hoje's "Produção desta semana" (order:read). With Produção off
	// it answers a view with Enabled false.
	Today(ctx context.Context) (TodayView, error)
	// OrderJobs is the jobs of one order's items, for the order screen
	// (order:read). With Produção off it answers none.
	OrderJobs(ctx context.Context, id shared.OrderID) ([]JobView, error)
}

// Orders is production's view of the order context
// (adapter/inproc/production_orders.go over app/order's ForProduction; ADR
// 0032). Every method checks the caller's permission on the order side and
// joins the caller's transaction, and returns the order domain's refusals
// unchanged (order.ErrOrderClosed, order.ErrItemNotFound,
// order.ErrInvalidItemMove, a *shared.ValidationError on "note",
// shared.ErrForbidden, shared.ErrVersionConflict).
type Orders interface {
	// Production returns the in-house items of the open orders whose
	// purchases may start, queued items first released first made, with the
	// facts the capacity plan needs.
	Production(ctx context.Context) (OrderBoard, error)
	// MoveMade applies board moves to in-house items in one go: all or none.
	MoveMade(ctx context.Context, moves []ItemMove) error
}

// OrderBoard is the board as the order context gives it.
type OrderBoard struct {
	Items []BoardItem
	// Today is the store's day; Week is the Monday of today's week.
	Today, Week shared.CivilDate
	// Capacity is the units the store starts per week; 0 for no limit.
	Capacity int
	// StartedThisWeek is the units already started in today's week.
	StartedThisWeek int
	// Truncated is true when the store has more active orders than one read
	// covers.
	Truncated bool
}

// BoardItem is one in-house item on the board. Status is planned
// (Na fila), in_production (in a stage) or ready (Pronto).
type BoardItem struct {
	Order    shared.OrderID
	Number   order.Number
	Item     shared.OrderItemID
	Name     string
	Quantity int
	Options  []order.ChosenOption
	Status   order.ItemStatus
	// StartedOn is zero while queued. Start is the plan's start day while
	// queued and StartedOn after.
	StartedOn, Start shared.CivilDate
	Expected         shared.CivilDate
	ArrivalLimit     shared.CivilDate
	Alerts           []schedule.Alert
}

// ItemMove is one move of an in-house item, as order.MadeMove describes it:
// to in_production (a start, a move between stages, a defect landing back on
// the first stage), back to planned, or to ready with a check.
type ItemMove struct {
	Order shared.OrderID
	Item  shared.OrderItemID
	To    order.ItemStatus
	Check *order.Check
	// Note is a defect's note; the order context refuses a defect without it.
	Note string
	// Stage is the name of the stage the item is in after the move, for the
	// order's history; empty back in Na fila and at Pronto.
	Stage string
}

// Repository stores the store's stage list and its jobs
// (adapter/postgres/production_repo.go; the fake in fake/ holds to the same
// contract, test/contract/productionports). Every method runs inside
// TxManager.WithinTx (else appshared.ErrNoTransaction), in the scope of
// tenant: a tenant other than the scope's is refused, as RLS would. Every
// production table is staff only, so a scope without a staff user sees
// nothing and writes nothing. Lists of jobs come ordered by job id.
type Repository interface {
	// Stages returns the store's stage list. A store that never saved one
	// has production.DefaultStages, at version 0.
	Stages(ctx context.Context, tenant shared.TenantID) (production.StageList, error)
	// SaveStages replaces the stage list with l, which must be the next
	// version of the stored one (version 1 when none is stored), else it
	// returns shared.ErrVersionConflict. In the same transaction, when
	// defaultTo is not zero, every job in production.DefaultStageID moves
	// to defaultTo: the first save gives the default stage a new id
	// (docs/plans/m6-code-design.md 1.5).
	SaveStages(ctx context.Context, tenant shared.TenantID, l production.StageList, defaultTo shared.StageID) error
	// JobByOrderItem returns the job of an order item, and false when it
	// has none.
	JobByOrderItem(ctx context.Context, tenant shared.TenantID, item shared.OrderItemID) (production.JobRecord, bool, error)
	// JobsOfItems returns the jobs of the order items in items; an item with
	// no job adds none.
	JobsOfItems(ctx context.Context, tenant shared.TenantID, items []shared.OrderItemID) ([]production.JobRecord, error)
	// JobsOfOrder returns the jobs of the items of an order.
	JobsOfOrder(ctx context.Context, tenant shared.TenantID, order shared.OrderID) ([]production.JobRecord, error)
	// JobsInStages returns every job whose state is in_stage.
	JobsInStages(ctx context.Context, tenant shared.TenantID) ([]production.JobRecord, error)
	// InsertJob stores a new job, written as version 1. It returns
	// shared.ErrVersionConflict, storing nothing, when the order item
	// already has a job (two first writes racing), and another
	// shared.ErrConflict when the id is taken.
	InsertJob(ctx context.Context, j *production.Job) error
	// UpdateJob stores what changes on a job: its state, stage and assignee.
	// The stored version must be j.Version(), else it returns
	// shared.ErrVersionConflict; the next version is stored. It returns
	// ErrJobNotFound for an unknown id.
	UpdateJob(ctx context.Context, j *production.Job) error
}

// Members is production's view of the store's team (inproc over
// app/tenancy).
type Members interface {
	// Names returns the names of the users in ids who are members of
	// tenant; any other id, a user of another store included, is left out.
	Names(ctx context.Context, tenant shared.TenantID, ids []shared.UserID) (map[shared.UserID]string, error)
	// CanProduce reports whether user is a member of tenant whose role
	// holds production:write: a viewer, a former member and a user of
	// another store are not.
	CanProduce(ctx context.Context, tenant shared.TenantID, user shared.UserID) (bool, error)
}

// Store gives the store's settings production needs (inproc over tenancy).
type Store interface {
	// ProductionEnabled reports whether the store turned Produção on.
	ProductionEnabled(ctx context.Context) (bool, error)
}
