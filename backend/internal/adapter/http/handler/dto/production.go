package dto

import (
	"fmt"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// weekLastDay is how many days after its Monday a week of the plan ends: its Sunday.
const weekLastDay = 6

// maxStages is the contract's bound on the stages of a store.
const maxStages = 10

// ProductionStage is the ProductionStage schema.
type ProductionStage struct {
	ID   shared.StageID `json:"id"`
	Name string         `json:"name"`
}

func newProductionStage(s appproduction.StageView) ProductionStage {
	return ProductionStage{ID: s.ID, Name: s.Name}
}

// ProductionStageList is the ProductionStageList schema.
type ProductionStageList struct {
	Stages  []ProductionStage `json:"stages"`
	Version int               `json:"version"`
}

// NewProductionStageList maps the store's stages.
func NewProductionStageList(v appproduction.StageListView) ProductionStageList {
	out := ProductionStageList{Stages: make([]ProductionStage, 0, len(v.Stages)), Version: v.Version}
	for _, s := range v.Stages {
		out.Stages = append(out.Stages, newProductionStage(s))
	}
	return out
}

// ProductionJob is the ProductionJob schema: one card of the board. Staff
// data: no client view has it.
type ProductionJob struct {
	OrderItemID  shared.OrderItemID  `json:"orderItemId"`
	OrderID      shared.OrderID      `json:"orderId"`
	OrderNumber  string              `json:"orderNumber"`
	Name         string              `json:"name"`
	Quantity     int                 `json:"quantity"`
	Choices      []PurchaseChoice    `json:"choices"`
	State        production.JobState `json:"state"`
	Stage        *ProductionStage    `json:"stage,omitempty"`
	Assignee     *Actor              `json:"assignee"`
	ArrivalLimit shared.CivilDate    `json:"arrivalLimit"`
	ExpectedDate shared.CivilDate    `json:"expectedDate"`
	StartDate    *shared.CivilDate   `json:"startDate,omitempty"`
	Alerts       []schedule.Alert    `json:"alerts"`
	Version      int                 `json:"version"`
}

func newProductionJob(c appproduction.CardView, state production.JobState, stage *ProductionStage) ProductionJob {
	out := ProductionJob{
		OrderItemID: c.OrderItem, OrderID: c.Order, OrderNumber: c.Number, Name: c.Name, Quantity: c.Quantity,
		Choices: make([]PurchaseChoice, 0, len(c.Options)), State: state, Stage: stage, Assignee: assigneeOf(c.Assignee, c.AssigneeName),
		ArrivalLimit: c.ArrivalLimit, ExpectedDate: c.Expected, Alerts: append([]schedule.Alert{}, c.Alerts...), Version: c.Version,
	}
	for _, o := range c.Options {
		out.Choices = append(out.Choices, PurchaseChoice{Name: o.Name, Label: o.Label})
	}
	if !c.Start.IsZero() {
		start := c.Start
		out.StartDate = &start
	}
	return out
}

// assigneeOf is the card's person in charge, nil when nobody is.
func assigneeOf(id shared.UserID, name string) *Actor {
	if id.IsZero() {
		return nil
	}
	return &Actor{ID: id, Name: name}
}

// ProductionBoard is the ProductionBoard schema.
type ProductionBoard struct {
	Stages    []ProductionStage `json:"stages"`
	Queued    []ProductionJob   `json:"queued"`
	InStage   []ProductionJob   `json:"inStage"`
	Done      []ProductionJob   `json:"done"`
	Truncated bool              `json:"truncated"`
}

// NewProductionBoard maps the board: the columns are flattened in stage
// order, each card carrying its stage.
func NewProductionBoard(v appproduction.BoardView) ProductionBoard {
	out := ProductionBoard{
		Stages: NewProductionStageList(v.Stages).Stages, Truncated: v.Truncated,
		Queued: make([]ProductionJob, 0, len(v.Queue)), InStage: []ProductionJob{}, Done: make([]ProductionJob, 0, len(v.Done)),
	}
	for _, c := range v.Queue {
		out.Queued = append(out.Queued, newProductionJob(c, production.JobQueued, nil))
	}
	for _, col := range v.Columns {
		stage := newProductionStage(col.Stage)
		for _, c := range col.Cards {
			out.InStage = append(out.InStage, newProductionJob(c, production.JobInStage, &stage))
		}
	}
	for _, c := range v.Done {
		out.Done = append(out.Done, newProductionJob(c, production.JobDone, nil))
	}
	return out
}

// ProductionJobState is the ProductionJobState schema: where a job is and
// who has it, which is all a move and the order screen need back.
type ProductionJobState struct {
	OrderItemID shared.OrderItemID  `json:"orderItemId"`
	OrderID     shared.OrderID      `json:"orderId"`
	State       production.JobState `json:"state"`
	Stage       *ProductionStage    `json:"stage,omitempty"`
	Assignee    *Actor              `json:"assignee"`
	Version     int                 `json:"version"`
}

// NewProductionJobState maps a job.
func NewProductionJobState(v appproduction.JobView) ProductionJobState {
	out := ProductionJobState{
		OrderItemID: v.OrderItem, OrderID: v.Order, State: v.State, Assignee: assigneeOf(v.Assignee, v.AssigneeName), Version: v.Version,
	}
	if v.Stage != nil {
		s := newProductionStage(*v.Stage)
		out.Stage = &s
	}
	return out
}

// ProductionJobList is the ProductionJobList schema.
type ProductionJobList struct {
	Jobs []ProductionJobState `json:"jobs"`
}

// NewProductionJobList maps the jobs of an order's items.
func NewProductionJobList(jobs []appproduction.JobView) ProductionJobList {
	out := ProductionJobList{Jobs: make([]ProductionJobState, 0, len(jobs))}
	for _, j := range jobs {
		out.Jobs = append(out.Jobs, NewProductionJobState(j))
	}
	return out
}

// ProductionWeekJob is one item of a week of the plan.
type ProductionWeekJob struct {
	OrderItemID shared.OrderItemID `json:"orderItemId"`
	OrderNumber string             `json:"orderNumber"`
	Name        string             `json:"name"`
	Units       int                `json:"units"`
}

// ProductionWeek is the ProductionWeek schema.
type ProductionWeek struct {
	Start shared.CivilDate    `json:"start"`
	End   shared.CivilDate    `json:"end"`
	Used  int                 `json:"used"`
	Jobs  []ProductionWeekJob `json:"jobs"`
}

// ProductionWeeks is the ProductionWeeks schema. A null capacity is no
// limit.
type ProductionWeeks struct {
	Capacity *int             `json:"capacity"`
	Weeks    []ProductionWeek `json:"weeks"`
}

// NewProductionWeeks maps the plan of the next weeks.
func NewProductionWeeks(v appproduction.WeeksView) ProductionWeeks {
	out := ProductionWeeks{Capacity: capacityOf(v.Limit), Weeks: make([]ProductionWeek, 0, len(v.Weeks))}
	for _, w := range v.Weeks {
		week := ProductionWeek{Start: w.Start, End: w.Start.AddDays(weekLastDay), Used: w.Used, Jobs: make([]ProductionWeekJob, 0, len(w.Items))}
		for _, it := range w.Items {
			week.Jobs = append(week.Jobs, ProductionWeekJob{OrderItemID: it.OrderItem, OrderNumber: it.Number, Name: it.Name, Units: it.Quantity})
		}
		out.Weeks = append(out.Weeks, week)
	}
	return out
}

// capacityOf is the weekly capacity as the contract writes it: null for no
// limit.
func capacityOf(limit int) *int {
	if limit == 0 {
		return nil
	}
	return &limit
}

// ProductionToday is the ProductionToday schema: with Produção off only
// enabled is written.
type ProductionToday struct {
	Enabled         bool `json:"enabled"`
	StartedThisWeek *int `json:"startedThisWeek,omitempty"`
	Capacity        *int `json:"capacity,omitempty"`
}

// NewProductionToday maps Hoje's "Produção desta semana". A store with no
// limit has no capacity key.
func NewProductionToday(v appproduction.TodayView) ProductionToday {
	if !v.Enabled {
		return ProductionToday{}
	}
	started := v.Started
	return ProductionToday{Enabled: true, StartedThisWeek: &started, Capacity: capacityOf(v.Limit)}
}

// needJobVersion returns the version of the job the caller read, 0 for an
// item that has no job yet: the one version field of the contract whose
// minimum is 0.
func needJobVersion(f *fields, v *int) int {
	n := need(f, v, "version")
	if v != nil && n < 0 {
		f.add("version", "Informe a versão que você leu.")
	}
	return n
}

// JobVersionRequest is the body of start, next-stage, previous-stage, take
// and drop.
type JobVersionRequest struct {
	Version *int `json:"version"`
}

// Input returns the use case's input for the order item, or a
// ValidationError.
func (r JobVersionRequest) Input(item shared.OrderItemID) (appproduction.JobInput, error) {
	var f fields
	in := appproduction.JobInput{OrderItem: item, Version: needJobVersion(&f, r.Version)}
	return in, f.err()
}

// FinishJobRequest is POST /production/jobs/{orderItemId}/finish.
type FinishJobRequest struct {
	Check   *string `json:"check"`
	Note    string  `json:"note"`
	Version *int    `json:"version"`
}

// Input returns the use case's input for the order item, or a
// ValidationError. Whether a defect has its note is the order context's.
func (r FinishJobRequest) Input(item shared.OrderItemID) (appproduction.FinishInput, error) {
	var f fields
	in := appproduction.FinishInput{
		JobInput: appproduction.JobInput{OrderItem: item, Version: needJobVersion(&f, r.Version)},
		Check:    order.Check(need(&f, r.Check, "check")), Note: r.Note,
	}
	return in, f.err()
}

// AssignJobRequest is PUT /production/jobs/{orderItemId}/assignee: userId is
// required, and null unassigns.
type AssignJobRequest struct {
	UserID  Optional[string] `json:"userId"`
	Version *int             `json:"version"`
}

// Input returns the use case's input for the order item, or a
// ValidationError.
func (r AssignJobRequest) Input(item shared.OrderItemID) (appproduction.AssignInput, error) {
	var f fields
	needKey(&f, r.UserID, "userId")
	in := appproduction.AssignInput{JobInput: appproduction.JobInput{OrderItem: item, Version: needJobVersion(&f, r.Version)}}
	if raw, ok := nullable(r.UserID); ok {
		user := parseID[shared.UserID](&f, raw, "userId")
		in.Assignee = &user
	}
	return in, f.err()
}

// StageRequest is one stage of the list the owner saves: a new one has no
// id.
type StageRequest struct {
	ID   *string `json:"id"`
	Name *string `json:"name"`
}

// ProductionStagesRequest is PUT /production/stages.
type ProductionStagesRequest struct {
	Stages  []StageRequest `json:"stages"`
	Version *int           `json:"version"`
}

// Input returns the use case's input, or a ValidationError naming each
// stage that is incomplete. The number and the names of the stages are the
// domain's.
func (r ProductionStagesRequest) Input() (appproduction.StagesInput, error) {
	var f fields
	stages := needList(&f, r.Stages, "stages")
	if len(stages) > maxStages {
		f.add("stages", "Use de 1 a 10 etapas.")
	}
	in := appproduction.StagesInput{Version: needJobVersion(&f, r.Version)}
	for i, s := range stages {
		st := appproduction.StageInput{Name: need(&f, s.Name, fmt.Sprintf("stages[%d].name", i))}
		if s.ID != nil {
			st.ID = parseID[shared.StageID](&f, *s.ID, fmt.Sprintf("stages[%d].id", i))
		}
		in.Stages = append(in.Stages, st)
	}
	return in, f.err()
}
