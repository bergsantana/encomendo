package inproc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// forOrders records what the reserver asks of app/inventory.
type forOrders struct {
	appinventory.ForOrders
	asked []appinventory.StockRequest
	err   error
}

func (f *forOrders) Available(_ context.Context, reqs []appinventory.StockRequest) ([]bool, error) {
	f.asked = reqs
	return make([]bool, len(reqs)), f.err
}

func (f *forOrders) Hold(_ context.Context, _ shared.OrderID, holds []appinventory.StockRequest) ([]bool, error) {
	f.asked = holds
	return []bool{true}, f.err
}

func (f *forOrders) Consume(context.Context, shared.OrderID, []shared.OrderItemID, string) error {
	return f.err
}

func (f *forOrders) WriteOff(context.Context, shared.OrderID, shared.OrderItemID, string, string) (bool, error) {
	return true, f.err
}

func TestStockReserver_TranslatesRequestsAndPassesErrorsThrough(t *testing.T) {
	t.Parallel()
	inv := &forOrders{}
	port := inproc.NewStockReserver(inv)
	item, catalogItem, choice := shared.OrderItemID{1}, shared.ItemID{2}, shared.ChoiceID{3}
	req := apporder.StockRequest{Item: item, CatalogItem: catalogItem, Choices: []shared.ChoiceID{choice}, Quantity: 2}

	if _, err := port.Available(t.Context(), []apporder.StockRequest{req}); err != nil {
		t.Fatal(err)
	}
	want := appinventory.StockRequest{Item: item, CatalogItem: catalogItem, Choices: []shared.ChoiceID{choice}, Quantity: 2}
	if len(inv.asked) != 1 || inv.asked[0].Item != want.Item || inv.asked[0].CatalogItem != want.CatalogItem ||
		inv.asked[0].Quantity != 2 || len(inv.asked[0].Choices) != 1 || inv.asked[0].Choices[0] != choice {
		t.Errorf("Available asked %+v, want %+v", inv.asked, want)
	}
	if held, err := port.Hold(t.Context(), shared.OrderID{9}, []apporder.StockRequest{req}); err != nil || !held[0] {
		t.Errorf("Hold = %v, %v", held, err)
	}
	if _, err := port.Hold(t.Context(), shared.OrderID{9}, nil); err != nil || inv.asked != nil {
		t.Errorf("Hold with nothing asked %+v, %v; want nil", inv.asked, err)
	}
	if err := port.Consume(t.Context(), shared.OrderID{9}, []shared.OrderItemID{item}, "P-0001"); err != nil {
		t.Errorf("Consume: %v", err)
	}
	if held, err := port.WriteOff(t.Context(), shared.OrderID{9}, item, "torto", "P-0001"); err != nil || !held {
		t.Errorf("WriteOff = %v, %v", held, err)
	}

	boom := errors.New("boom")
	inv.err = boom
	if _, err := port.Available(t.Context(), nil); !errors.Is(err, boom) {
		t.Errorf("Available: err = %v, want the use case's", err)
	}
	if err := port.Consume(t.Context(), shared.OrderID{9}, nil, ""); !errors.Is(err, boom) {
		t.Errorf("Consume: err = %v, want the use case's", err)
	}
}

// forProduction is app/order's ForProduction with a fixed board.
type forProduction struct {
	view  apporder.ProductionView
	moves []apporder.MadeMoveInput
	err   error
}

func (f *forProduction) Production(context.Context) (apporder.ProductionView, error) {
	return f.view, f.err
}

func (f *forProduction) MoveMade(_ context.Context, moves []apporder.MadeMoveInput) error {
	f.moves = moves
	return f.err
}

func TestProductionOrders_TranslatesTheBoardAndTheMoves(t *testing.T) {
	t.Parallel()
	ok := order.CheckOK
	src := &forProduction{view: apporder.ProductionView{
		Items: []apporder.MadeItemView{{
			Order: shared.OrderID{1}, Number: 231, Item: shared.OrderItemID{2}, Name: "Banco", Quantity: 2,
			Status: order.ItemPlanned, Start: civil(t, "2026-12-03"),
		}},
		Today: civil(t, "2026-12-01"), Week: civil(t, "2026-11-30"), Capacity: 5, StartedThisWeek: 2, Truncated: true,
	}}
	port := inproc.NewProductionOrders(src)

	board, err := port.Production(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(board.Items) != 1 || board.Items[0].Number != 231 || board.Items[0].Name != "Banco" || board.Items[0].Quantity != 2 ||
		board.Items[0].Start != civil(t, "2026-12-03") || board.Capacity != 5 || board.StartedThisWeek != 2 || !board.Truncated ||
		board.Week != civil(t, "2026-11-30") {
		t.Errorf("board = %+v", board)
	}

	err = port.MoveMade(t.Context(), []appproduction.ItemMove{{
		Order: shared.OrderID{1}, Item: shared.OrderItemID{2}, To: order.ItemReady, Check: &ok, Note: "n", Stage: "Corte",
	}})
	if err != nil || len(src.moves) != 1 {
		t.Fatalf("MoveMade: %v, %d moves", err, len(src.moves))
	}
	m := src.moves[0]
	if m.Order != (shared.OrderID{1}) || m.Move.Item != (shared.OrderItemID{2}) || m.Move.To != order.ItemReady ||
		m.Move.Check != &ok || m.Move.Note != "n" || m.Move.Stage != "Corte" {
		t.Errorf("move = %+v", m)
	}

	src.err = shared.ErrForbidden
	if _, err := port.Production(t.Context()); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Production: err = %v, want ErrForbidden", err)
	}
	if err := port.MoveMade(t.Context(), nil); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("MoveMade: err = %v, want ErrForbidden", err)
	}
}

type stockFacts struct {
	facts []appcatalog.StockFact
	err   error
}

func (s stockFacts) StockFacts(context.Context, []shared.ItemID) ([]appcatalog.StockFact, error) {
	return s.facts, s.err
}

func TestInventoryCatalog_MapsOptionsFlagsAndTheMainSupplier(t *testing.T) {
	t.Parallel()
	item, option, choice, supplier := shared.ItemID{1}, shared.OptionID{2}, shared.ChoiceID{3}, shared.SupplierID{4}
	port := inproc.NewInventoryCatalog(stockFacts{facts: []appcatalog.StockFact{{
		ID: item, Name: "Capacete", SourcingMode: catalog.ModeStock, Archived: true,
		Options: []appcatalog.OptionView{{
			ID: option, Name: "Tamanho", SplitsStock: true, Choices: []appcatalog.ChoiceView{{ID: choice, Label: "M"}},
		}},
		MainSupplier: supplier, MainSupplierName: "Couros Paulista",
	}}})

	got, err := port.Items(t.Context(), []shared.ItemID{item})
	if err != nil {
		t.Fatal(err)
	}
	c, ok := got[item]
	if !ok || c.Name != "Capacete" || c.Mode != catalog.ModeStock || !c.Archived || c.Supplier != supplier || c.SupplierName != "Couros Paulista" {
		t.Fatalf("item = %+v", c)
	}
	if len(c.Options) != 1 || c.Options[0].ID != option || !c.Options[0].SplitsStock || c.Options[0].Name != "Tamanho" ||
		len(c.Options[0].Choices) != 1 || c.Options[0].Choices[0].ID != choice || c.Options[0].Choices[0].Label != "M" {
		t.Errorf("options = %+v", c.Options)
	}

	failing := inproc.NewInventoryCatalog(stockFacts{err: shared.ErrForbidden})
	if _, err := failing.Items(t.Context(), nil); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("err = %v, want the catalog's refusal", err)
	}
}

type team struct {
	members []apptenancy.TeamMember
	err     error
}

func (f team) Team(_ context.Context, _ shared.TenantID, ids []shared.UserID) ([]apptenancy.TeamMember, error) {
	var out []apptenancy.TeamMember
	for _, m := range f.members {
		for _, id := range ids {
			if m.User == id {
				out = append(out, m)
			}
		}
	}
	return out, f.err
}

func TestProductionMembers_NamesAndRoles(t *testing.T) {
	t.Parallel()
	staff, viewer, gone := shared.UserID{1}, shared.UserID{2}, shared.UserID{3}
	port := inproc.NewProductionMembers(team{members: []apptenancy.TeamMember{
		{User: staff, Name: "Ana", Role: shared.RoleStaff}, {User: viewer, Name: "Vera", Role: shared.RoleViewer},
	}})
	tenant := shared.TenantID{9}

	names, err := port.Names(t.Context(), tenant, []shared.UserID{staff, gone})
	if err != nil || len(names) != 1 || names[staff] != "Ana" {
		t.Errorf("Names = %v, %v; want only Ana", names, err)
	}
	for _, c := range []struct {
		name   string
		user   shared.UserID
		role   shared.Role
		member bool
	}{{"staff", staff, shared.RoleStaff, true}, {"viewer", viewer, shared.RoleViewer, true}, {"former member", gone, "", false}} {
		if role, member, err := port.Role(t.Context(), tenant, c.user); err != nil || role != c.role || member != c.member {
			t.Errorf("Role(%s) = %q, %v, %v; want %q, %v", c.name, role, member, err, c.role, c.member)
		}
	}

	failing := inproc.NewProductionMembers(team{err: shared.ErrForbidden})
	if _, err := failing.Names(t.Context(), tenant, nil); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Names: err = %v", err)
	}
	if _, _, err := failing.Role(t.Context(), tenant, staff); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Role: err = %v", err)
	}
}

func TestInventoryStore_SettingAndTheStoresDay(t *testing.T) {
	t.Parallel()
	// 02:00 UTC on Dec 2 is still Dec 1 in Manaus (UTC−4).
	clock := sharedfake.NewClock(time.Date(2026, 12, 2, 2, 0, 0, 0, time.UTC))
	port := inproc.NewInventoryStore(fixedDefaults{v: apptenancy.StoreDefaultsView{StockEnabled: true, TimeZone: tenancy.TimeZone("America/Manaus")}}, clock)

	if on, err := port.StockEnabled(t.Context()); err != nil || !on {
		t.Errorf("StockEnabled = %v, %v", on, err)
	}
	if today, err := port.Today(t.Context()); err != nil || today.String() != "2026-12-01" {
		t.Errorf("Today = %s, %v; want 2026-12-01", today, err)
	}
	if loc, err := port.Location(t.Context()); err != nil || loc.String() != "America/Manaus" {
		t.Errorf("Location = %v, %v", loc, err)
	}

	bad := inproc.NewInventoryStore(fixedDefaults{v: apptenancy.StoreDefaultsView{TimeZone: tenancy.TimeZone("Mars/Olympus")}}, clock)
	if _, err := bad.Location(t.Context()); err == nil {
		t.Error("Location accepted an unknown time zone")
	}
	if _, err := bad.Today(t.Context()); err == nil {
		t.Error("Today accepted an unknown time zone")
	}
	failing := inproc.NewInventoryStore(fixedDefaults{err: shared.ErrNotFound}, clock)
	if _, err := failing.StockEnabled(t.Context()); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("StockEnabled: err = %v", err)
	}
	if _, err := failing.Location(t.Context()); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("Location: err = %v", err)
	}
}

func TestProductionStore_Setting(t *testing.T) {
	t.Parallel()
	on := inproc.NewProductionStore(fixedDefaults{v: apptenancy.StoreDefaultsView{ProductionEnabled: true}})
	if got, err := on.ProductionEnabled(t.Context()); err != nil || !got {
		t.Errorf("ProductionEnabled = %v, %v", got, err)
	}
	off := inproc.NewProductionStore(fixedDefaults{})
	if got, err := off.ProductionEnabled(t.Context()); err != nil || got {
		t.Errorf("ProductionEnabled = %v, %v", got, err)
	}
	failing := inproc.NewProductionStore(fixedDefaults{err: shared.ErrNotFound})
	if _, err := failing.ProductionEnabled(t.Context()); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func civil(t *testing.T, s string) shared.CivilDate {
	t.Helper()
	d, err := shared.ParseCivilDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
