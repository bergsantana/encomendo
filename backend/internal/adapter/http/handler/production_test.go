package handler_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	owner  = []shared.Role{shared.RoleOwner}
	admins = []shared.Role{shared.RoleOwner, shared.RoleAdmin}
	makers = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff}
	anyone = []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer}
)

// prOp is one Produção operation of the contract with a body that passes,
// the status it answers and the roles that may call it.
type prOp struct {
	pattern string
	body    string
	allowed []shared.Role
}

func (o prOp) method() string { m, _, _ := strings.Cut(o.pattern, " "); return m }

func (o prOp) path() string { _, p, _ := strings.Cut(o.pattern, " "); return prPaths.Replace(p) }

func prOps() []prOp {
	const base = "/api/v1/admin/production"
	stages := fmt.Sprintf(`{"stages":[{"id":%q,"name":"Corte"},{"name":"Montagem"}],"version":2}`, prStageCut.String())
	return []prOp{
		{"GET " + base + "/board?mine=true", "", anyone},
		{"GET " + base + "/weeks", "", anyone},
		{"POST " + base + "/jobs/{orderItemId}/start", `{"version":0}`, makers},
		{"POST " + base + "/jobs/{orderItemId}/next-stage", `{"version":4}`, makers},
		{"POST " + base + "/jobs/{orderItemId}/previous-stage", `{"version":4}`, makers},
		{"POST " + base + "/jobs/{orderItemId}/finish", `{"check":"defective","note":"Rachou","version":4}`, makers},
		{"PUT " + base + "/jobs/{orderItemId}/assignee", fmt.Sprintf(`{"userId":%q,"version":4}`, orUser.String()), admins},
		{"POST " + base + "/jobs/{orderItemId}/take", `{"version":4}`, makers},
		{"POST " + base + "/jobs/{orderItemId}/drop", `{"version":4}`, makers},
		{"GET " + base + "/stages", "", anyone},
		{"PUT " + base + "/stages", stages, owner},
		{"GET " + base + "/today", "", anyone},
		{"GET " + base + "/orders/{orderId}/jobs", "", anyone},
	}
}

func TestProduction_ServesEveryOperation(t *testing.T) {
	t.Parallel()

	ops := prOps()
	if len(ops) != 13 {
		t.Fatalf("%d operations listed, the tag production has 13", len(ops))
	}
	for _, op := range ops {
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newPrFixture(t)
			rec := f.call(t, op.method(), op.path(), op.body)
			if rec.Code != 200 {
				t.Fatalf("answer %d %s, want 200", rec.Code, rec.Body.String())
			}
			if f.uc.calls != 1 {
				t.Errorf("%d use-case calls, want 1", f.uc.calls)
			}
		})
	}
}

// Every role reads the board; a viewer cannot move a job, only the owner and
// the admin give one to someone, and only the owner saves the stages. The
// use case decides, so the refusal is its 403.
func TestProduction_PermissionsByRole(t *testing.T) {
	t.Parallel()

	for _, op := range prOps() {
		for _, role := range anyone {
			t.Run(op.pattern+" as "+string(role), func(t *testing.T) {
				t.Parallel()

				f := newPrFixture(t)
				rec := f.callAs(t, role, op.method(), op.path(), op.body)
				want := 200
				if !slices.Contains(op.allowed, role) {
					want = 403
				}
				if rec.Code != want {
					t.Errorf("answer %d %s, want %d", rec.Code, rec.Body.String(), want)
				}
				if want == 403 && code(t, rec) != respond.CodeForbidden {
					t.Errorf("code = %s, want forbidden", code(t, rec))
				}
			})
		}
	}
}

func TestProduction_MalformedPathIDIsNotFound(t *testing.T) {
	t.Parallel()

	for _, op := range prOps() {
		if !strings.Contains(op.pattern, "{") {
			continue
		}
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newPrFixture(t)
			path := strings.NewReplacer("{orderItemId}", "nope", "{orderId}", "nope").Replace(strings.SplitN(op.pattern, " ", 2)[1])
			rec := f.call(t, op.method(), path, op.body)
			if rec.Code != 404 || code(t, rec) != respond.CodeNotFound || f.uc.calls != 0 {
				t.Errorf("answer %d %s after %d use-case calls, want 404 not_found and none", rec.Code, rec.Body.String(), f.uc.calls)
			}
		})
	}
}

func TestProduction_RefusesUnknownFields(t *testing.T) {
	t.Parallel()

	for _, op := range prOps() {
		if op.body == "" {
			continue
		}
		t.Run(op.pattern, func(t *testing.T) {
			t.Parallel()

			f := newPrFixture(t)
			body := strings.TrimSuffix(op.body, "}") + `,"surprise":1}`
			rec := f.call(t, op.method(), op.path(), body)
			if rec.Code != 400 || code(t, rec) != respond.CodeInvalid || f.uc.calls != 0 {
				t.Errorf("answer %d %s after %d use-case calls, want 400 invalid and none", rec.Code, rec.Body.String(), f.uc.calls)
			}
		})
	}
}

// Each use case's refusals reach the client with the contract's code.
func TestProduction_ProblemCodes(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		op         string // the operation, by its method and path after the base
		err        error
		wantStatus int
		wantCode   string
	}{
		{"board: Produção off", "GET board", appproduction.ErrProductionDisabled, 409, respond.CodeProductionDisabled},
		{"weeks: Produção off", "GET weeks", appproduction.ErrProductionDisabled, 409, respond.CodeProductionDisabled},
		{"start: not on the board", "POST jobs/{orderItemId}/start", appproduction.ErrNotOnBoard, 404, respond.CodeNotFound},
		{"start: already started", "POST jobs/{orderItemId}/start", production.ErrInvalidMove, 409, respond.CodeInvalidItemMove},
		{"start: someone moved the job", "POST jobs/{orderItemId}/start", shared.ErrVersionConflict, 409, respond.CodeVersionConflict},
		{"start: the order was cancelled", "POST jobs/{orderItemId}/start", order.ErrOrderClosed, 409, respond.CodeOrderClosed},
		{"next: at the last stage", "POST jobs/{orderItemId}/next-stage", production.ErrLastStage, 409, respond.CodeLastStage},
		{"finish: before the last stage", "POST jobs/{orderItemId}/finish", production.ErrNotLastStage, 409, respond.CodeNotLastStage},
		{"finish: a defect without a note", "POST jobs/{orderItemId}/finish",
			shared.NewValidationError(shared.FieldError{Field: "note", Message: "Conte o que houve."}), 400, respond.CodeInvalid},
		{"assign: someone who cannot produce", "PUT jobs/{orderItemId}/assignee", production.ErrAssigneeCannotProduce, 400, respond.CodeInvalid},
		{"take: someone took it first", "POST jobs/{orderItemId}/take", production.ErrAlreadyAssigned, 409, respond.CodeAlreadyAssigned},
		{"drop: it is someone else's, though a 403 by sentinel", "POST jobs/{orderItemId}/drop", production.ErrNotAssignee, 409, respond.CodeNotAssignee},
		{"drop: nobody has it", "POST jobs/{orderItemId}/drop", production.ErrNotAssigned, 409, respond.CodeConflict},
		{"stages: one still holds a job", "PUT stages", &production.StageInUseError{Stage: prStageCut, Name: "Corte"}, 409, respond.CodeStageInUse},
		{"stages: someone saved first", "PUT stages", shared.ErrVersionConflict, 409, respond.CodeVersionConflict},
		{"stages: no name", "PUT stages", shared.NewValidationError(shared.FieldError{Field: "stages[1].name", Message: "Informe o nome da etapa."}), 400, respond.CodeInvalid},
		{"order jobs: unknown order", "GET orders/{orderId}/jobs", shared.ErrNotFound, 404, respond.CodeNotFound},
	}
	ops := map[string]prOp{}
	for _, op := range prOps() {
		_, p, _ := strings.Cut(op.pattern, " ")
		p, _, _ = strings.Cut(strings.TrimPrefix(p, "/api/v1/admin/production/"), "?")
		ops[op.method()+" "+p] = op
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			op, ok := ops[tt.op]
			if !ok {
				t.Fatalf("no operation %q", tt.op)
			}
			f := newPrFixture(t)
			f.uc.err = tt.err
			rec := f.call(t, op.method(), op.path(), op.body)
			if rec.Code != tt.wantStatus || code(t, rec) != tt.wantCode {
				t.Errorf("answer %d %s, want %d %s", rec.Code, rec.Body.String(), tt.wantStatus, tt.wantCode)
			}
		})
	}
}

// A stage list that drops a stage with jobs is 409 stage_in_use naming the
// stage, so the screen can say "A etapa Corte tem trabalhos".
func TestProduction_StageInUseNamesTheStage(t *testing.T) {
	t.Parallel()

	f := newPrFixture(t)
	f.uc.err = fmt.Errorf("save: %w", &production.StageInUseError{Stage: prStageCut, Name: "Corte"})
	op := prOps()[10]
	rec := f.call(t, op.method(), op.path(), op.body)
	var p respond.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 409 || p.Code != respond.CodeStageInUse || len(p.References) != 1 ||
		p.References[0].ID != prStageCut.String() || p.References[0].Name != "Corte" {
		t.Errorf("answer %d %+v, want 409 stage_in_use with the stage Corte", rec.Code, p)
	}
}

func TestProduction_RefusesBadBodies(t *testing.T) {
	t.Parallel()

	const base = "/api/v1/admin/production"
	job := base + "/jobs/" + orItem.String()
	tests := []struct {
		name, method, path, body string
		wantField                string
	}{
		{"start without a version", "POST", job + "/start", `{}`, "version"},
		{"start with a negative version", "POST", job + "/start", `{"version":-1}`, "version"},
		{"finish without a check", "POST", job + "/finish", `{"version":0}`, "check"},
		{"finish without a version", "POST", job + "/finish", `{"check":"ok"}`, "version"},
		{"assign without the key", "PUT", job + "/assignee", `{"version":0}`, "userId"},
		{"assign with a bad id", "PUT", job + "/assignee", `{"userId":"x","version":0}`, "userId"},
		{"stages without a list", "PUT", base + "/stages", `{"version":0}`, "stages"},
		{"stage without a name", "PUT", base + "/stages", `{"stages":[{"id":null}],"version":0}`, "stages[0].name"},
		{"stage with a bad id", "PUT", base + "/stages", `{"stages":[{"id":"x","name":"Corte"}],"version":0}`, "stages[0].id"},
		{"stages without a version", "PUT", base + "/stages", `{"stages":[{"name":"Corte"}]}`, "version"},
		{"more than ten stages", "PUT", base + "/stages", `{"stages":[` + strings.Repeat(`{"name":"A"},`, 10) + `{"name":"B"}],"version":0}`, "stages"},
		{"mine is not a flag", "GET", base + "/board?mine=maybe", "", "mine"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newPrFixture(t)
			rec := f.call(t, tt.method, tt.path, tt.body)
			if rec.Code != 400 || code(t, rec) != respond.CodeInvalid || f.uc.calls != 0 {
				t.Fatalf("answer %d %s after %d use-case calls, want 400 invalid and none", rec.Code, rec.Body.String(), f.uc.calls)
			}
			var p respond.Problem
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			if len(p.Errors) == 0 || p.Errors[0].Field != tt.wantField {
				t.Errorf("errors = %+v, want the field %q first", p.Errors, tt.wantField)
			}
		})
	}
}

// A job's version is 0 while the item has no job row: the one version of the
// contract that may be 0, and it reaches the use case as 0.
func TestProduction_VersionZeroIsForAnItemWithNoJob(t *testing.T) {
	t.Parallel()

	f := newPrFixture(t)
	if rec := f.call(t, "POST", "/api/v1/admin/production/jobs/"+orItem.String()+"/start", `{"version":0}`); rec.Code != 200 {
		t.Fatalf("answer %d %s", rec.Code, rec.Body.String())
	}
	if in := f.uc.got.(appproduction.JobInput); in.OrderItem != orItem || in.Version != 0 {
		t.Errorf("input = %+v, want the item at version 0", in)
	}
}

func TestProduction_PassesTheInputsOn(t *testing.T) {
	t.Parallel()

	t.Run("board mine", func(t *testing.T) {
		t.Parallel()
		f := newPrFixture(t)
		f.call(t, "GET", "/api/v1/admin/production/board?mine=true", "")
		if mine := f.uc.got.(bool); !mine {
			t.Error("mine=true did not reach the use case")
		}
		f.call(t, "GET", "/api/v1/admin/production/board", "")
		if mine := f.uc.got.(bool); mine {
			t.Error("a board with no flag was filtered")
		}
	})
	t.Run("finish", func(t *testing.T) {
		t.Parallel()
		f := newPrFixture(t)
		op := prOps()[5]
		f.call(t, op.method(), op.path(), op.body)
		in := f.uc.got.(appproduction.FinishInput)
		if in.OrderItem != orItem || in.Check != order.CheckDefective || in.Note != "Rachou" || in.Version != 4 {
			t.Errorf("input = %+v", in)
		}
	})
	t.Run("assign, someone and nobody", func(t *testing.T) {
		t.Parallel()
		f := newPrFixture(t)
		op := prOps()[6]
		f.call(t, op.method(), op.path(), op.body)
		if in := f.uc.got.(appproduction.AssignInput); in.Assignee == nil || *in.Assignee != orUser || in.Version != 4 {
			t.Errorf("input = %+v", in)
		}
		f.call(t, op.method(), op.path(), `{"userId":null,"version":4}`)
		if in := f.uc.got.(appproduction.AssignInput); in.Assignee != nil {
			t.Errorf("null assigned %v", *in.Assignee)
		}
	})
	t.Run("stages", func(t *testing.T) {
		t.Parallel()
		f := newPrFixture(t)
		op := prOps()[10]
		f.call(t, op.method(), op.path(), op.body)
		in := f.uc.got.(appproduction.StagesInput)
		if in.Version != 2 || len(in.Stages) != 2 || in.Stages[0].ID != prStageCut || in.Stages[0].Name != "Corte" || !in.Stages[1].ID.IsZero() || in.Stages[1].Name != "Montagem" {
			t.Errorf("input = %+v", in)
		}
	})
}

// The board flattens its columns, each card carrying its stage; a card with
// nobody in charge writes a null assignee.
func TestProduction_BoardShape(t *testing.T) {
	t.Parallel()

	f := newPrFixture(t)
	rec := f.call(t, "GET", "/api/v1/admin/production/board", "")
	var b struct {
		Stages  []map[string]any `json:"stages"`
		Queued  []map[string]any `json:"queued"`
		InStage []map[string]any `json:"inStage"`
		Done    []map[string]any `json:"done"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if len(b.Stages) != 2 || len(b.Queued) != 1 || len(b.InStage) != 1 || len(b.Done) != 1 {
		t.Fatalf("board = %+v", b)
	}
	if b.Queued[0]["state"] != "queued" || b.Queued[0]["assignee"] != nil || b.Queued[0]["version"] != float64(0) {
		t.Errorf("queued card = %+v", b.Queued[0])
	}
	in := b.InStage[0]
	if in["state"] != "in_stage" || in["stage"].(map[string]any)["name"] != "Corte" || in["assignee"].(map[string]any)["name"] != "Ana Souza" {
		t.Errorf("card in a stage = %+v", in)
	}
	if b.Done[0]["state"] != "done" {
		t.Errorf("done card = %+v", b.Done[0])
	}
}

func TestProduction_WeeksAndTodayWriteNullForNoLimit(t *testing.T) {
	t.Parallel()

	f := newPrFixture(t)
	rec := f.call(t, "GET", "/api/v1/admin/production/weeks", "")
	var w struct {
		Capacity int `json:"capacity"`
		Weeks    []struct {
			Start, End string
			Used       int
			Jobs       []map[string]any
		} `json:"weeks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &w); err != nil {
		t.Fatal(err)
	}
	if w.Capacity != 5 || len(w.Weeks) != 6 || w.Weeks[0].End != orDate(7).String() || len(w.Weeks[0].Jobs) != 1 || w.Weeks[0].Jobs[0]["units"] != float64(2) {
		t.Errorf("weeks = %+v", w)
	}

	f.uc.today = appproduction.TodayView{Enabled: true, Started: 1}
	rec = f.call(t, "GET", "/api/v1/admin/production/today", "")
	if strings.Contains(rec.Body.String(), "capacity") || !strings.Contains(rec.Body.String(), `"startedThisWeek":1`) {
		t.Errorf("today with no limit = %s", rec.Body.String())
	}
	f.uc.today = appproduction.TodayView{}
	rec = f.call(t, "GET", "/api/v1/admin/production/today", "")
	if strings.TrimSpace(rec.Body.String()) != `{"enabled":false}` {
		t.Errorf("today with Produção off = %s, want only enabled", rec.Body.String())
	}
}

func TestProduction_JobStateAnswers(t *testing.T) {
	t.Parallel()

	f := newPrFixture(t)
	rec := f.call(t, "GET", prPaths.Replace("/api/v1/admin/production/orders/{orderId}/jobs"), "")
	var l struct {
		Jobs []map[string]any `json:"jobs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	if len(l.Jobs) != 2 || l.Jobs[0]["stage"] == nil || l.Jobs[1]["stage"] != nil || l.Jobs[1]["assignee"] != nil {
		t.Errorf("jobs = %+v", l.Jobs)
	}
}
