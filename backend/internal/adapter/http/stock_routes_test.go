package http

import (
	"context"
	"fmt"
	"strings"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// inventoryAdminPaths are the seven milestone 6 operations of the tag
// `inventory`, with an id in every path parameter.
var inventoryAdminPaths = []struct{ method, path string }{
	{"GET", "/api/v1/admin/inventory/stock"},
	{"GET", "/api/v1/admin/inventory/stock/" + sampleID + "/movements"},
	{"POST", "/api/v1/admin/inventory/entries"},
	{"POST", "/api/v1/admin/inventory/stock/" + sampleID + "/adjustments"},
	{"PUT", "/api/v1/admin/inventory/stock/" + sampleID + "/minimum"},
	{"POST", "/api/v1/admin/inventory/counts"},
	{"GET", "/api/v1/admin/inventory/today"},
}

// productionAdminPaths are the thirteen operations of the tag `production`.
var productionAdminPaths = []struct{ method, path string }{
	{"GET", "/api/v1/admin/production/board"},
	{"GET", "/api/v1/admin/production/weeks"},
	{"POST", "/api/v1/admin/production/jobs/" + sampleID + "/start"},
	{"POST", "/api/v1/admin/production/jobs/" + sampleID + "/next-stage"},
	{"POST", "/api/v1/admin/production/jobs/" + sampleID + "/previous-stage"},
	{"POST", "/api/v1/admin/production/jobs/" + sampleID + "/finish"},
	{"PUT", "/api/v1/admin/production/jobs/" + sampleID + "/assignee"},
	{"POST", "/api/v1/admin/production/jobs/" + sampleID + "/take"},
	{"POST", "/api/v1/admin/production/jobs/" + sampleID + "/drop"},
	{"GET", "/api/v1/admin/production/stages"},
	{"PUT", "/api/v1/admin/production/stages"},
	{"GET", "/api/v1/admin/production/today"},
	{"GET", "/api/v1/admin/production/orders/" + sampleID + "/jobs"},
}

// newStockBody returns a body that passes the handler's checks for the
// route, so a request reaches its use case; "" for a route with no body.
func newStockBody(method, path string) string {
	switch {
	case strings.HasSuffix(path, "/inventory/entries"):
		return fmt.Sprintf(`{"catalogItemId":%q,"choiceIds":[],"quantity":1}`, sampleID)
	case strings.HasSuffix(path, "/adjustments"):
		return `{"onHand":1,"reason":"loss","version":1}`
	case strings.HasSuffix(path, "/minimum"):
		return `{"minQuantity":1,"version":1}`
	case strings.HasSuffix(path, "/counts"):
		return fmt.Sprintf(`{"lines":[{"stockItemId":%q,"counted":1,"version":1}]}`, sampleID)
	case strings.HasSuffix(path, "/start"), strings.HasSuffix(path, "/next-stage"), strings.HasSuffix(path, "/previous-stage"),
		strings.HasSuffix(path, "/take"), strings.HasSuffix(path, "/drop"):
		return `{"version":0}`
	case strings.HasSuffix(path, "/finish"):
		return `{"check":"ok","version":0}`
	case strings.HasSuffix(path, "/assignee"):
		return `{"userId":null,"version":0}`
	case method == "PUT" && strings.HasSuffix(path, "/production/stages"):
		return `{"stages":[{"name":"Corte"}],"version":0}`
	case strings.HasSuffix(path, "/stock-defect"):
		return `{"note":"Veio torto","version":1}`
	}
	return ""
}

// inventoryReached is an appinventory.UseCases that counts each call into n
// and refuses it with ErrForbidden, as every admin route may.
type inventoryReached struct{ n *int }

var _ appinventory.UseCases = inventoryReached{}

func (u inventoryReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u inventoryReached) Stock(context.Context, appinventory.StockFilter) (appinventory.StockView, error) {
	return appinventory.StockView{}, u.hit()
}

func (u inventoryReached) Movements(context.Context, shared.StockItemID, shared.PageRequest) (shared.Page[appinventory.MovementView], error) {
	return shared.Page[appinventory.MovementView]{}, u.hit()
}

func (u inventoryReached) Entry(context.Context, appinventory.EntryInput) (appinventory.StockItemView, error) {
	return appinventory.StockItemView{}, u.hit()
}

func (u inventoryReached) Adjust(context.Context, appinventory.AdjustInput) (appinventory.StockItemView, error) {
	return appinventory.StockItemView{}, u.hit()
}

func (u inventoryReached) Count(context.Context, appinventory.CountInput) (appinventory.CountView, error) {
	return appinventory.CountView{}, u.hit()
}

func (u inventoryReached) SetMinimum(context.Context, appinventory.MinimumInput) (appinventory.StockItemView, error) {
	return appinventory.StockItemView{}, u.hit()
}

func (u inventoryReached) Today(context.Context) (appinventory.TodayView, error) {
	return appinventory.TodayView{}, u.hit()
}

// productionReached is an appproduction.UseCases that counts each call into
// n and refuses it with ErrForbidden.
type productionReached struct{ n *int }

var _ appproduction.UseCases = productionReached{}

func (u productionReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u productionReached) Board(context.Context, bool) (appproduction.BoardView, error) {
	return appproduction.BoardView{}, u.hit()
}

func (u productionReached) Weeks(context.Context) (appproduction.WeeksView, error) {
	return appproduction.WeeksView{}, u.hit()
}

func (u productionReached) Start(context.Context, appproduction.JobInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Next(context.Context, appproduction.JobInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Previous(context.Context, appproduction.JobInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Finish(context.Context, appproduction.FinishInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Assign(context.Context, appproduction.AssignInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Take(context.Context, appproduction.JobInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Drop(context.Context, appproduction.JobInput) (appproduction.JobView, error) {
	return appproduction.JobView{}, u.hit()
}

func (u productionReached) Stages(context.Context) (appproduction.StageListView, error) {
	return appproduction.StageListView{}, u.hit()
}

func (u productionReached) SetStages(context.Context, appproduction.StagesInput) (appproduction.StageListView, error) {
	return appproduction.StageListView{}, u.hit()
}

func (u productionReached) Today(context.Context) (appproduction.TodayView, error) {
	return appproduction.TodayView{}, u.hit()
}

func (u productionReached) OrderJobs(context.Context, shared.OrderID) ([]appproduction.JobView, error) {
	return nil, u.hit()
}
