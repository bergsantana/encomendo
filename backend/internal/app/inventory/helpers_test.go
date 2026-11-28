package inventory_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	"github.com/bergsantana/encomendo/backend/internal/app/inventory/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// start is the fixed clock: 15:00 UTC, noon in the store's zone (UTC-3).
var start = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

// storeZone is the store's time zone, UTC-3 the year round.
var storeZone = time.FixedZone("BRT", -3*3600)

// world is an inventory service over fakes, with a store, a small catalog
// and one principal per role.
type world struct {
	t       *testing.T
	clock   *sharedfake.Clock
	ids     *sharedfake.IDs
	tenant  shared.TenantID
	repo    *fake.Repository
	catalog *fake.Catalog
	store   *fake.Store
	idem    *sharedfake.Idempotency
	tx      *sharedfake.TxManager
	svc     *appinventory.Service
	keys    int

	owner, admin, staff, viewer shared.Principal

	// capacete has Tamanho (splits the stock) and Gravação (does not);
	// luva has no options; camiseta has two splitting options.
	capacete, luva, camiseta appinventory.CatalogItem
	supplier                 shared.SupplierID
	// choices by name: Tamanho P M G, Gravação Sim, Cor Azul, Verde.
	p, m, g, sim, azul, verde shared.ChoiceID
	// the option ids of capacete's Tamanho and camiseta's two.
	tamanho shared.OptionID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	tenant := shared.TenantID(ids.NewID())
	w := &world{
		t: t, clock: clock, ids: ids, tenant: tenant, repo: fake.NewRepository(), catalog: fake.NewCatalog(),
		store: fake.NewStore(storeZone, clock), idem: sharedfake.NewIdempotency(clock), tx: sharedfake.NewTxManager(),
		owner: testkit.Staff(t, tenant, shared.RoleOwner), admin: testkit.Staff(t, tenant, shared.RoleAdmin),
		staff: testkit.Staff(t, tenant, shared.RoleStaff), viewer: testkit.Staff(t, tenant, shared.RoleViewer),
		supplier: shared.SupplierID(ids.NewID()),
	}
	w.repo.NameUser(tenant, w.owner.UserID(), "Dona Rita")
	w.repo.NameUser(tenant, w.admin.UserID(), "Seu Jorge")
	w.seedCatalog()
	svc, err := appinventory.NewService(w.deps())
	if err != nil {
		t.Fatal(err)
	}
	w.svc = svc
	return w
}

func (w *world) id() shared.ID { return w.ids.NewID() }

func (w *world) seedCatalog() {
	choice := func(label string) (shared.ChoiceID, appinventory.CatalogChoice) {
		id := shared.ChoiceID(w.id())
		return id, appinventory.CatalogChoice{ID: id, Label: label}
	}
	var cp, cm, cg, csim, cazul, cverde appinventory.CatalogChoice
	w.p, cp = choice("P")
	w.m, cm = choice("M")
	w.g, cg = choice("G")
	w.sim, csim = choice("Sim")
	w.azul, cazul = choice("Azul")
	w.verde, cverde = choice("Verde")
	w.tamanho = shared.OptionID(w.id())
	w.capacete = appinventory.CatalogItem{
		ID: shared.ItemID(w.id()), Name: "Capacete", Mode: catalog.ModeStock, Supplier: w.supplier, SupplierName: "Capacetes Sul",
		Options: []appinventory.CatalogOption{
			{ID: w.tamanho, Name: "Tamanho", SplitsStock: true, Choices: []appinventory.CatalogChoice{cp, cm, cg}},
			{ID: shared.OptionID(w.id()), Name: "Gravação", Choices: []appinventory.CatalogChoice{csim}},
		},
	}
	w.luva = appinventory.CatalogItem{ID: shared.ItemID(w.id()), Name: "Luva", Mode: catalog.ModeStock}
	w.camiseta = appinventory.CatalogItem{
		ID: shared.ItemID(w.id()), Name: "Camiseta", Mode: catalog.ModeStock,
		Options: []appinventory.CatalogOption{
			{ID: shared.OptionID(w.id()), Name: "Tamanho", SplitsStock: true, Choices: []appinventory.CatalogChoice{cm, cg}},
			{ID: shared.OptionID(w.id()), Name: "Cor", SplitsStock: true, Choices: []appinventory.CatalogChoice{cazul, cverde}},
		},
	}
	for _, it := range []appinventory.CatalogItem{w.capacete, w.luva, w.camiseta} {
		w.catalog.Put(it)
	}
}

func (w *world) deps() appinventory.Deps {
	return appinventory.Deps{
		Repo: w.repo, Catalog: w.catalog, Store: w.store, Idempotency: w.idem, Tx: w.tx, Clock: w.clock, IDs: w.ids,
	}
}

// ctx returns a context for who, with the scope a request would carry.
func (w *world) ctx(who shared.Principal) context.Context {
	return authz.WithPrincipal(context.Background(), who)
}

// key returns a new Idempotency-Key.
func (w *world) key() appshared.IdempotencyKey {
	w.keys++
	return appshared.IdempotencyKey{Key: "k" + strconv.Itoa(w.keys), RequestHash: [32]byte{byte(w.keys)}}
}

// entry enters qty units as the owner and returns the stock item.
func (w *world) entry(item appinventory.CatalogItem, qty int, choices ...shared.ChoiceID) appinventory.StockItemView {
	w.t.Helper()
	v, err := w.svc.Entry(w.ctx(w.owner), appinventory.EntryInput{Item: item.ID, Choices: choices, Quantity: qty, Idempotency: w.key()})
	if err != nil {
		w.t.Fatalf("entry: %v", err)
	}
	return v
}

// view reads one stock item through the stock list, from either list.
func (w *world) view(id shared.StockItemID) appinventory.StockItemView {
	w.t.Helper()
	v, err := w.svc.Stock(w.ctx(w.owner), appinventory.StockFilter{})
	if err != nil {
		w.t.Fatal(err)
	}
	for _, it := range v.Items {
		if it.ID == id {
			return it
		}
	}
	for _, it := range v.Revise {
		if it.ID == id {
			return it.StockItemView
		}
	}
	w.t.Fatalf("stock item %s is in neither list", id)
	return appinventory.StockItemView{}
}

// within runs fn in a transaction of who, as app/order's call would.
func within[T any](w *world, who shared.Principal, fn func(ctx context.Context) (T, error)) (T, error) {
	w.t.Helper()
	var out T
	err := w.tx.WithinTx(w.ctx(who), func(ctx context.Context) error {
		var err error
		out, err = fn(ctx)
		return err
	})
	return out, err
}

// req is a request for qty units of item with choices for an order item.
func req(item shared.OrderItemID, cat appinventory.CatalogItem, qty int, choices ...shared.ChoiceID) appinventory.StockRequest {
	return appinventory.StockRequest{Item: item, CatalogItem: cat.ID, Choices: choices, Quantity: qty}
}

func (w *world) orderItems(n int) (shared.OrderID, []shared.OrderItemID) {
	items := make([]shared.OrderItemID, n)
	for i := range items {
		items[i] = shared.OrderItemID(w.id())
	}
	return shared.OrderID(w.id()), items
}

// hold asks the reserver for holds as the owner would through an order write.
func (w *world) hold(order shared.OrderID, holds ...appinventory.StockRequest) []bool {
	w.t.Helper()
	got, err := within(w, w.owner, func(ctx context.Context) ([]bool, error) { return w.svc.Hold(ctx, order, holds) })
	if err != nil {
		w.t.Fatalf("hold: %v", err)
	}
	return got
}

// available asks the reserver whether reqs are available.
func (w *world) available(reqs ...appinventory.StockRequest) []bool {
	w.t.Helper()
	got, err := within(w, w.owner, func(ctx context.Context) ([]bool, error) { return w.svc.Available(ctx, reqs) })
	if err != nil {
		w.t.Fatalf("available: %v", err)
	}
	return got
}

func equalBools(got, want []bool) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

// movements lists every movement of a stock item, newest first.
func (w *world) movements(id shared.StockItemID) []appinventory.MovementView {
	w.t.Helper()
	var out []appinventory.MovementView
	p := shared.PageRequest{}
	for {
		page, err := w.svc.Movements(w.ctx(w.owner), id, p)
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, page.Items...)
		if !page.HasMore() {
			return out
		}
		if p, err = shared.NewPageRequest(page.NextCursor, 0); err != nil {
			w.t.Fatal(err)
		}
	}
}

// isValidation reports whether err is a validation error on field.
func isValidation(err error, field string) bool {
	var v *shared.ValidationError
	if !errors.As(err, &v) {
		return false
	}
	for _, f := range v.Fields {
		if f.Field == field {
			return true
		}
	}
	return false
}

// principalOfAnotherStore returns a staff member of a store that is not w's.
func (w *world) principalOfAnotherStore(role shared.Role) shared.Principal {
	w.t.Helper()
	return testkit.Staff(w.t, shared.TenantID(w.id()), role)
}
