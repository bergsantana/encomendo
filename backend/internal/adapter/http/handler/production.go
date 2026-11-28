package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ProductionDeps is what the Produção handlers need.
type ProductionDeps struct {
	UseCases appproduction.UseCases
	Log      *slog.Logger
}

// Production serves /api/v1/admin/production/*: the board, the weeks, the
// stages and the jobs. The router puts authn and the suspended-store check
// in front, and the use cases authorize (order:read to look,
// production:write to move, production:assign to give a job to someone,
// settings:write for the stages) and answer 409 production_disabled when the
// store has Produção off. A job is named by its order item, and the version
// a move sends is 0 for an item that has no job yet. Every answer is staff
// data: no client view has a stage or an assignee (ADR 0032). A handler
// decodes, calls one use case, maps and answers.
type Production struct {
	uc  appproduction.UseCases
	log *slog.Logger
}

// NewProduction returns the Produção handlers, or an error when a dependency
// is missing.
func NewProduction(d ProductionDeps) (*Production, error) {
	if d.UseCases == nil || d.Log == nil {
		return nil, errors.New("handler: the Produção handlers need use cases and a logger")
	}
	return &Production{uc: d.UseCases, log: d.Log}, nil
}

// Board is GET /api/v1/admin/production/board: with mine=true only the
// caller's jobs.
func (h *Production) Board(w http.ResponseWriter, r *http.Request) {
	mine, err := boolQuery(r, "mine")
	if err != nil {
		respond.Error(w, r, h.log, err)
		return
	}
	v, err := h.uc.Board(r.Context(), mine)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionBoard(v) })
}

// Weeks is GET /api/v1/admin/production/weeks.
func (h *Production) Weeks(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Weeks(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionWeeks(v) })
}

// jobMove serves the four moves that take only the version read: it reads
// {orderItemId}, decodes, calls move and answers the job.
func (h *Production) jobMove(
	w http.ResponseWriter, r *http.Request, move func(ctx context.Context, in appproduction.JobInput) (appproduction.JobView, error),
) {
	item, ok := idParam[shared.OrderItemID](w, r, h.log, "orderItemId")
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.JobVersionRequest) (appproduction.JobInput, error) { return req.Input(item) })
	if !ok {
		return
	}
	v, err := move(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionJobState(v) })
}

// Start is POST /api/v1/admin/production/jobs/{orderItemId}/start.
func (h *Production) Start(w http.ResponseWriter, r *http.Request) { h.jobMove(w, r, h.uc.Start) }

// Next is POST /api/v1/admin/production/jobs/{orderItemId}/next-stage.
func (h *Production) Next(w http.ResponseWriter, r *http.Request) { h.jobMove(w, r, h.uc.Next) }

// Previous is POST
// /api/v1/admin/production/jobs/{orderItemId}/previous-stage.
func (h *Production) Previous(w http.ResponseWriter, r *http.Request) { h.jobMove(w, r, h.uc.Previous) }

// Take is POST /api/v1/admin/production/jobs/{orderItemId}/take.
func (h *Production) Take(w http.ResponseWriter, r *http.Request) { h.jobMove(w, r, h.uc.Take) }

// Drop is POST /api/v1/admin/production/jobs/{orderItemId}/drop.
func (h *Production) Drop(w http.ResponseWriter, r *http.Request) { h.jobMove(w, r, h.uc.Drop) }

// Finish is POST /api/v1/admin/production/jobs/{orderItemId}/finish: "Tudo
// certo" or "Com defeito" at the last stage.
func (h *Production) Finish(w http.ResponseWriter, r *http.Request) {
	item, ok := idParam[shared.OrderItemID](w, r, h.log, "orderItemId")
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.FinishJobRequest) (appproduction.FinishInput, error) { return req.Input(item) })
	if !ok {
		return
	}
	v, err := h.uc.Finish(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionJobState(v) })
}

// Assign is PUT /api/v1/admin/production/jobs/{orderItemId}/assignee.
func (h *Production) Assign(w http.ResponseWriter, r *http.Request) {
	item, ok := idParam[shared.OrderItemID](w, r, h.log, "orderItemId")
	if !ok {
		return
	}
	in, ok := decode(w, r, h.log, func(req dto.AssignJobRequest) (appproduction.AssignInput, error) { return req.Input(item) })
	if !ok {
		return
	}
	v, err := h.uc.Assign(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionJobState(v) })
}

// Stages is GET /api/v1/admin/production/stages. It answers with Produção
// off too, for Configurações.
func (h *Production) Stages(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Stages(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionStageList(v) })
}

// SetStages is PUT /api/v1/admin/production/stages.
func (h *Production) SetStages(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, h.log, dto.ProductionStagesRequest.Input)
	if !ok {
		return
	}
	v, err := h.uc.SetStages(r.Context(), in)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionStageList(v) })
}

// Today is GET /api/v1/admin/production/today: Hoje's "Produção desta
// semana".
func (h *Production) Today(w http.ResponseWriter, r *http.Request) {
	v, err := h.uc.Today(r.Context())
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionToday(v) })
}

// OrderJobs is GET /api/v1/admin/production/orders/{orderId}/jobs: the
// stages and people in charge of one order's in-house items, which the order
// screen reads beside the order.
func (h *Production) OrderJobs(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam[shared.OrderID](w, r, h.log, "orderId")
	if !ok {
		return
	}
	v, err := h.uc.OrderJobs(r.Context(), id)
	reply(w, r, h.log, http.StatusOK, err, func() any { return dto.NewProductionJobList(v) })
}
