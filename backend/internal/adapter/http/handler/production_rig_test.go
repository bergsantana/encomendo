package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/schedule"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Fixture ids of the Produção handlers.
var (
	prStageCut  = shared.StageID(ctID(501))
	prStagePack = shared.StageID(ctID(502))
)

var prPaths = strings.NewReplacer("{orderItemId}", orItem.String(), "{orderId}", orOrder.String())

func prStages() appproduction.StageListView {
	return appproduction.StageListView{
		Stages:  []appproduction.StageView{{ID: prStageCut, Name: "Corte"}, {ID: prStagePack, Name: "Embalagem"}},
		Version: 2,
	}
}

func prCard(version int, assignee shared.UserID, name string) appproduction.CardView {
	return appproduction.CardView{
		Order: orOrder, Number: "P-0231", OrderItem: orItem, Name: "Banco de couro", Quantity: 2,
		Options:   []appproduction.OptionView{{Name: "Cor da costura", Label: "Vermelha"}},
		StartedOn: orDate(3), Start: orDate(3), Expected: orDate(9), ArrivalLimit: orDate(12), Alerts: []schedule.Alert{schedule.AlertAtRisk},
		Assignee: assignee, AssigneeName: name, Version: version,
	}
}

func prJob(state production.JobState, stage *appproduction.StageView, assignee shared.UserID, name string) appproduction.JobView {
	return appproduction.JobView{
		Order: orOrder, OrderItem: orItem, State: state, Stage: stage, Assignee: assignee, AssigneeName: name, Version: 4,
	}
}

// productionCases is a fake appproduction.UseCases. Every call counts and
// records its input, authorizes as the real one does and answers the
// fixtures, or err.
type productionCases struct {
	err   error
	calls int
	got   any
	// today is what Today answers.
	today appproduction.TodayView
}

var _ appproduction.UseCases = (*productionCases)(nil)

func (u *productionCases) enter(ctx context.Context, perm identity.Permission, in any) error {
	u.calls++
	u.got = in
	if _, err := authz.Require(ctx, perm); err != nil {
		return err
	}
	return u.err
}

func (u *productionCases) job(ctx context.Context, perm identity.Permission, in any) (appproduction.JobView, error) {
	if err := u.enter(ctx, perm, in); err != nil {
		return appproduction.JobView{}, err
	}
	cut := appproduction.StageView{ID: prStageCut, Name: "Corte"}
	return prJob(production.JobInStage, &cut, orUser, "Ana Souza"), nil
}

func (u *productionCases) Board(ctx context.Context, mine bool) (appproduction.BoardView, error) {
	if err := u.enter(ctx, identity.PermOrderRead, mine); err != nil {
		return appproduction.BoardView{}, err
	}
	st := prStages()
	return appproduction.BoardView{
		Today: orDate(2), Stages: st,
		Queue: []appproduction.CardView{prCard(0, shared.UserID{}, "")},
		Columns: []appproduction.ColumnView{
			{Stage: st.Stages[0], Cards: []appproduction.CardView{prCard(4, orUser, "Ana Souza")}},
			{Stage: st.Stages[1]},
		},
		Done: []appproduction.CardView{prCard(5, shared.UserID{}, "")},
	}, nil
}

func (u *productionCases) Weeks(ctx context.Context) (appproduction.WeeksView, error) {
	if err := u.enter(ctx, identity.PermOrderRead, nil); err != nil {
		return appproduction.WeeksView{}, err
	}
	weeks := make([]appproduction.WeekView, 6)
	for i := range weeks {
		weeks[i] = appproduction.WeekView{Start: orDate(1 + 4*i), Used: i}
	}
	weeks[0].Items = []appproduction.WeekItemView{{Order: orOrder, Number: "P-0231", OrderItem: orItem, Name: "Banco de couro", Quantity: 2, Start: orDate(3)}}
	return appproduction.WeeksView{Today: orDate(2), Limit: 5, Weeks: weeks}, nil
}

func (u *productionCases) Start(ctx context.Context, in appproduction.JobInput) (appproduction.JobView, error) {
	return u.job(ctx, identity.PermProductionWrite, in)
}

func (u *productionCases) Next(ctx context.Context, in appproduction.JobInput) (appproduction.JobView, error) {
	return u.job(ctx, identity.PermProductionWrite, in)
}

func (u *productionCases) Previous(ctx context.Context, in appproduction.JobInput) (appproduction.JobView, error) {
	return u.job(ctx, identity.PermProductionWrite, in)
}

func (u *productionCases) Finish(ctx context.Context, in appproduction.FinishInput) (appproduction.JobView, error) {
	if err := u.enter(ctx, identity.PermProductionWrite, in); err != nil {
		return appproduction.JobView{}, err
	}
	return prJob(production.JobDone, nil, shared.UserID{}, ""), nil
}

func (u *productionCases) Assign(ctx context.Context, in appproduction.AssignInput) (appproduction.JobView, error) {
	if err := u.enter(ctx, identity.PermProductionAssign, in); err != nil {
		return appproduction.JobView{}, err
	}
	return prJob(production.JobQueued, nil, orUser, "Ana Souza"), nil
}

func (u *productionCases) Take(ctx context.Context, in appproduction.JobInput) (appproduction.JobView, error) {
	return u.job(ctx, identity.PermProductionWrite, in)
}

func (u *productionCases) Drop(ctx context.Context, in appproduction.JobInput) (appproduction.JobView, error) {
	return u.job(ctx, identity.PermProductionWrite, in)
}

func (u *productionCases) Stages(ctx context.Context) (appproduction.StageListView, error) {
	if err := u.enter(ctx, identity.PermOrderRead, nil); err != nil {
		return appproduction.StageListView{}, err
	}
	return prStages(), nil
}

func (u *productionCases) SetStages(ctx context.Context, in appproduction.StagesInput) (appproduction.StageListView, error) {
	if err := u.enter(ctx, identity.PermSettingsWrite, in); err != nil {
		return appproduction.StageListView{}, err
	}
	return prStages(), nil
}

func (u *productionCases) Today(ctx context.Context) (appproduction.TodayView, error) {
	if err := u.enter(ctx, identity.PermOrderRead, nil); err != nil {
		return appproduction.TodayView{}, err
	}
	return u.today, nil
}

func (u *productionCases) OrderJobs(ctx context.Context, id shared.OrderID) ([]appproduction.JobView, error) {
	if err := u.enter(ctx, identity.PermOrderRead, id); err != nil {
		return nil, err
	}
	cut := appproduction.StageView{ID: prStageCut, Name: "Corte"}
	return []appproduction.JobView{prJob(production.JobInStage, &cut, orUser, "Ana Souza"), prJob(production.JobQueued, nil, shared.UserID{}, "")}, nil
}

// productionRoutes is every Produção route, as the router mounts it.
func productionRoutes(p *handler.Production) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/production"
	return map[string]http.HandlerFunc{
		"GET " + base + "/board":                              p.Board,
		"GET " + base + "/weeks":                              p.Weeks,
		"POST " + base + "/jobs/{orderItemId}/start":          p.Start,
		"POST " + base + "/jobs/{orderItemId}/next-stage":     p.Next,
		"POST " + base + "/jobs/{orderItemId}/previous-stage": p.Previous,
		"POST " + base + "/jobs/{orderItemId}/finish":         p.Finish,
		"PUT " + base + "/jobs/{orderItemId}/assignee":        p.Assign,
		"POST " + base + "/jobs/{orderItemId}/take":           p.Take,
		"POST " + base + "/jobs/{orderItemId}/drop":           p.Drop,
		"GET " + base + "/stages":                             p.Stages,
		"PUT " + base + "/stages":                             p.SetStages,
		"GET " + base + "/today":                              p.Today,
		"GET " + base + "/orders/{orderId}/jobs":              p.OrderJobs,
	}
}

// prFixture is the Produção handlers over fake use cases.
type prFixture struct {
	uc *productionCases
	h  *handler.Production
}

func newPrFixture(t *testing.T) *prFixture {
	t.Helper()
	f := &prFixture{uc: &productionCases{today: appproduction.TodayView{Enabled: true, Started: 3, Limit: 5}}}
	var err error
	if f.h, err = handler.NewProduction(handler.ProductionDeps{UseCases: f.uc, Log: discardLog()}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *prFixture) callAs(t *testing.T, role shared.Role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return serveWith(t, productionRoutes(f.h), puRequest{caller: staffIn(t, role), method: method, path: path, body: body})
}

func (f *prFixture) call(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.callAs(t, shared.RoleOwner, method, path, body)
}
