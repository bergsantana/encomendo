package production

import (
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// JobState is where a job is on the board.
type JobState string

// The states of a job. "Na fila" and "Pronto" are the two ends of the board;
// every stage in between is InStage with the job's stage set.
const (
	// JobQueued is "Na fila": a job row written by an assignment, before the
	// work started.
	JobQueued JobState = "queued"
	// JobInStage means the job is in one of the store's stages.
	JobInStage JobState = "in_stage"
	// JobDone is "Pronto": the last stage finished with "Tudo certo".
	JobDone JobState = "done"
)

// Valid reports whether s is one of the three states.
func (s JobState) Valid() bool {
	return s == JobQueued || s == JobInStage || s == JobDone
}

// Job is the board's record of one in-house order item. The order item keeps
// the status (planned, in_production, ready); the job keeps the stage and the
// assignee. A job is written on its first write: an order item with no job is
// queued, or in the first stage when it is in_production. Fields are
// unexported; state changes only through the methods.
type Job struct {
	tenant    shared.TenantID
	id        shared.ProductionJobID
	order     shared.OrderID
	orderItem shared.OrderItemID
	state     JobState
	stage     shared.StageID
	assignee  shared.UserID
	version   int
}

// JobSpec is what a new job needs.
type JobSpec struct {
	Tenant    shared.TenantID
	ID        shared.ProductionJobID
	Order     shared.OrderID
	OrderItem shared.OrderItemID
}

// NewJob returns a queued job with no assignee, at version 0: it has not
// been stored, and the repository writes it as version 1 on the job's first
// write. A missing id is a bug in the caller, not bad input: it returns a
// plain error that matches no sentinel, so it never becomes a 400.
func NewJob(spec JobSpec) (*Job, error) {
	if spec.Tenant.IsZero() || spec.ID.IsZero() || spec.Order.IsZero() || spec.OrderItem.IsZero() {
		return nil, fmt.Errorf("new job: %w", errMissing)
	}
	return &Job{
		tenant: spec.Tenant, id: spec.ID, order: spec.Order, orderItem: spec.OrderItem,
		state: JobQueued,
	}, nil
}

// ID returns the job's id.
func (j *Job) ID() shared.ProductionJobID { return j.id }

// Tenant returns the store the job belongs to.
func (j *Job) Tenant() shared.TenantID { return j.tenant }

// Order returns the order of the job's item.
func (j *Job) Order() shared.OrderID { return j.order }

// OrderItem returns the in-house order item the job follows.
func (j *Job) OrderItem() shared.OrderItemID { return j.orderItem }

// State returns where the job is on the board.
func (j *Job) State() JobState { return j.state }

// Stage returns the job's stage id, unset unless the state is InStage.
func (j *Job) Stage() shared.StageID { return j.stage }

// Assignee returns the member in charge, unset when nobody is.
func (j *Job) Assignee() shared.UserID { return j.assignee }

// Version returns the version for optimistic locking; a job not yet stored
// is 0.
func (j *Job) Version() int { return j.version }

// Start moves a queued job to the first stage of l and returns that stage.
// It returns ErrInvalidMove when the job is not queued.
func (j *Job) Start(l StageList) (Stage, error) {
	if j.state != JobQueued {
		return Stage{}, fmt.Errorf("start a %s job: %w", j.state, ErrInvalidMove)
	}
	first := l.First()
	j.state, j.stage = JobInStage, first.ID
	return first, nil
}

// Next moves the job to the stage after its own and returns it. A stage the
// owner removed counts as the first. It returns ErrInvalidMove when the job
// is not in a stage, and ErrLastStage at the last one, where the job
// finishes instead.
func (j *Job) Next(l StageList) (Stage, error) {
	if j.state != JobInStage {
		return Stage{}, fmt.Errorf("move a %s job to the next stage: %w", j.state, ErrInvalidMove)
	}
	cur, _ := l.Find(j.stage)
	next, ok := l.Next(cur.ID)
	if !ok {
		return Stage{}, ErrLastStage
	}
	j.stage = next.ID
	return next, nil
}

// Previous moves the job to the stage before its own and returns it. From
// the first stage the job goes back to "Na fila": it returns false and no
// stage, and the order item returns to planned. It returns ErrInvalidMove
// when the job is not in a stage.
func (j *Job) Previous(l StageList) (Stage, bool, error) {
	if j.state != JobInStage {
		return Stage{}, false, fmt.Errorf("move a %s job to the previous stage: %w", j.state, ErrInvalidMove)
	}
	cur, _ := l.Find(j.stage)
	prev, ok := l.Previous(cur.ID)
	if !ok {
		j.state, j.stage = JobQueued, shared.StageID{}
		return Stage{}, false, nil
	}
	j.stage = prev.ID
	return prev, true, nil
}

// Finish checks the job at the last stage. With ok ("Tudo certo") the job
// is done and Finish returns the stage it finished in. Without ok ("Com
// defeito") the job goes back to the first stage and Finish returns it; the
// defect note belongs to the order, which checks that it has one. It returns
// ErrInvalidMove when the job is not in a stage, and ErrNotLastStage before
// the last one.
func (j *Job) Finish(l StageList, ok bool) (Stage, error) {
	if j.state != JobInStage {
		return Stage{}, fmt.Errorf("finish a %s job: %w", j.state, ErrInvalidMove)
	}
	cur, _ := l.Find(j.stage)
	if _, more := l.Next(cur.ID); more {
		return Stage{}, ErrNotLastStage
	}
	if ok {
		j.state, j.stage = JobDone, shared.StageID{}
		return cur, nil
	}
	first := l.First()
	j.stage = first.ID
	return first, nil
}

// JobRecord is every field of a job, as repositories store it.
type JobRecord struct {
	Tenant    shared.TenantID
	ID        shared.ProductionJobID
	Order     shared.OrderID
	OrderItem shared.OrderItemID
	State     JobState
	Stage     shared.StageID
	Assignee  shared.UserID
	Version   int
}

// Record returns every field of the job, for the repository to store.
func (j *Job) Record() JobRecord {
	return JobRecord{
		Tenant: j.tenant, ID: j.id, Order: j.order, OrderItem: j.orderItem,
		State: j.state, Stage: j.stage, Assignee: j.assignee, Version: j.version,
	}
}

// Restore rebuilds a stored job. It returns ErrInvalidRecord for a row no
// rule could have written: a missing id, an unknown state, a stage set
// unless the job is in a stage, or a version below 1.
func Restore(r JobRecord) (*Job, error) {
	if r.Tenant.IsZero() || r.ID.IsZero() || r.Order.IsZero() || r.OrderItem.IsZero() ||
		!r.State.Valid() || (r.State == JobInStage) == r.Stage.IsZero() || r.Version < 1 {
		return nil, fmt.Errorf("job %v: %w", r.ID, ErrInvalidRecord)
	}
	return &Job{
		tenant: r.Tenant, id: r.ID, order: r.Order, orderItem: r.OrderItem,
		state: r.State, stage: r.Stage, assignee: r.Assignee, version: r.Version,
	}, nil
}
