package handler_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/inventory"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Fixture ids of the Estoque handlers.
var (
	stStockItem = shared.StockItemID(ctID(401))
	stMovement  = shared.MovementID(ctID(402))
	stOption    = shared.OptionID(ctID(403))
	stChoice    = shared.ChoiceID(ctID(404))
	stStock2    = shared.StockItemID(ctID(405))
)

var stPaths = strings.NewReplacer("{stockItemId}", stStockItem.String())

func stItemView(onHand, reserved int, minimum *int) appinventory.StockItemView {
	return appinventory.StockItemView{
		ID: stStockItem, Item: ctItem, Name: "Capacete",
		Choices: []appinventory.ChoiceView{{Option: stOption, Choice: stChoice, Name: "Tamanho", Label: "M"}},
		OnHand:  onHand, Reserved: reserved, Available: onHand - reserved, Minimum: minimum, Low: minimum != nil && onHand-reserved < *minimum, Version: 3,
	}
}

// inventoryCases is a fake appinventory.UseCases. Every call counts and
// records its input, authorizes as the real one does (so a role without the
// permission gets the use case's 403), and answers the fixtures or err. The
// two keyed calls answer ErrIdempotencyKeyRequired without a key, as the
// real ones.
type inventoryCases struct {
	err   error
	calls int
	got   any
}

var _ appinventory.UseCases = (*inventoryCases)(nil)

func (u *inventoryCases) enter(ctx context.Context, perm identity.Permission, in any) error {
	u.calls++
	u.got = in
	if _, err := authz.Require(ctx, perm); err != nil {
		return err
	}
	return u.err
}

func (u *inventoryCases) Stock(ctx context.Context, f appinventory.StockFilter) (appinventory.StockView, error) {
	if err := u.enter(ctx, identity.PermOrderRead, f); err != nil {
		return appinventory.StockView{}, err
	}
	two := 2
	return appinventory.StockView{
		Items:  []appinventory.StockItemView{stItemView(5, 1, &two)},
		Revise: []appinventory.ReviseView{{StockItemView: stItemView(1, 0, nil), Reason: appinventory.ReviseArchived}},
	}, nil
}

func (u *inventoryCases) Movements(ctx context.Context, id shared.StockItemID, p shared.PageRequest) (shared.Page[appinventory.MovementView], error) {
	if err := u.enter(ctx, identity.PermOrderRead, []any{id, p}); err != nil {
		return shared.Page[appinventory.MovementView]{}, err
	}
	return shared.Page[appinventory.MovementView]{Items: []appinventory.MovementView{
		{ID: stMovement, Kind: inventory.MoveAdjustment, Quantity: -2, Reason: inventory.ReasonLoss, Note: "Caiu", By: orUser, ByName: "Ana Souza", At: ctWhen},
		{ID: shared.MovementID(ctID(406)), Kind: inventory.MoveConsumption, Quantity: -1, Ref: "P-0231", At: ctWhen},
	}, NextCursor: "next"}, nil
}

func (u *inventoryCases) Entry(ctx context.Context, in appinventory.EntryInput) (appinventory.StockItemView, error) {
	if err := u.enter(ctx, identity.PermInventoryAdjust, in); err != nil {
		return appinventory.StockItemView{}, err
	}
	if in.Idempotency.IsZero() {
		return appinventory.StockItemView{}, appinventory.ErrIdempotencyKeyRequired
	}
	return stItemView(5, 0, nil), nil
}

func (u *inventoryCases) Adjust(ctx context.Context, in appinventory.AdjustInput) (appinventory.StockItemView, error) {
	if err := u.enter(ctx, identity.PermInventoryAdjust, in); err != nil {
		return appinventory.StockItemView{}, err
	}
	return stItemView(in.NewOnHand, 1, nil), nil
}

func (u *inventoryCases) Count(ctx context.Context, in appinventory.CountInput) (appinventory.CountView, error) {
	if err := u.enter(ctx, identity.PermInventoryAdjust, in); err != nil {
		return appinventory.CountView{}, err
	}
	if in.Idempotency.IsZero() {
		return appinventory.CountView{}, appinventory.ErrIdempotencyKeyRequired
	}
	return appinventory.CountView{Items: []appinventory.StockItemView{stItemView(4, 1, nil)}}, nil
}

func (u *inventoryCases) SetMinimum(ctx context.Context, in appinventory.MinimumInput) (appinventory.StockItemView, error) {
	if err := u.enter(ctx, identity.PermInventoryAdjust, in); err != nil {
		return appinventory.StockItemView{}, err
	}
	return stItemView(5, 1, in.Minimum), nil
}

func (u *inventoryCases) Today(ctx context.Context) (appinventory.TodayView, error) {
	if err := u.enter(ctx, identity.PermInventoryAdjust, nil); err != nil {
		return appinventory.TodayView{}, err
	}
	three := 3
	return appinventory.TodayView{Date: orDate(2), LowStock: []appinventory.LowStockView{{StockItemView: stItemView(2, 0, &three), Suggested: 1}}}, nil
}

// inventoryRoutes is every Estoque route, as the router mounts it.
func inventoryRoutes(i *handler.Inventory) map[string]http.HandlerFunc {
	const base = "/api/v1/admin/inventory"
	return map[string]http.HandlerFunc{
		"GET " + base + "/stock":                            i.ListStock,
		"GET " + base + "/stock/{stockItemId}/movements":    i.ListStockMovements,
		"POST " + base + "/entries":                         i.RecordStockEntry,
		"POST " + base + "/stock/{stockItemId}/adjustments": i.AdjustStock,
		"PUT " + base + "/stock/{stockItemId}/minimum":      i.SetStockMinimum,
		"POST " + base + "/counts":                          i.RecordStockCount,
		"GET " + base + "/today":                            i.Today,
	}
}

// inFixture is the Estoque handlers over fake use cases.
type inFixture struct {
	uc *inventoryCases
	h  *handler.Inventory
}

func newInFixture(t *testing.T) *inFixture {
	t.Helper()
	f := &inFixture{uc: &inventoryCases{}}
	var err error
	if f.h, err = handler.NewInventory(handler.InventoryDeps{UseCases: f.uc, Log: discardLog()}); err != nil {
		t.Fatal(err)
	}
	return f
}

// inKeyFor gives the two creating calls the Idempotency-Key they require.
func inKeyFor(method, path string) map[string]string {
	if method == "POST" && (strings.HasSuffix(path, "/entries") || strings.HasSuffix(path, "/counts")) {
		return map[string]string{"Idempotency-Key": "key-1"}
	}
	return nil
}

func (f *inFixture) callAs(t *testing.T, role shared.Role, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return serveWith(t, inventoryRoutes(f.h), puRequest{caller: staffIn(t, role), method: method, path: path, body: body, headers: inKeyFor(method, path)})
}

func (f *inFixture) call(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return f.callAs(t, shared.RoleOwner, method, path, body)
}
