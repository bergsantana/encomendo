package production_test

import (
	"context"
	"testing"
	"time"

	appproduction "github.com/bergsantana/encomendo/backend/internal/app/production"
	"github.com/bergsantana/encomendo/backend/internal/app/production/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/production"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// start is the fixed clock: a Tuesday, 15:00 UTC.
var start = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

// world is a production service over fakes, with a store, one principal per
// role and a second Funcionário.
type world struct {
	t       *testing.T
	ids     *sharedfake.IDs
	tenant  shared.TenantID
	today   shared.CivilDate
	orders  *fake.Orders
	repo    *fake.Repository
	members *fake.Members
	store   *fake.Store
	tx      *sharedfake.TxManager
	svc     *appproduction.Service
	number  int

	owner, admin, staff, staff2, viewer shared.Principal
}

func newWorld(t *testing.T) *world {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	tenant := shared.TenantID(ids.NewID())
	today := testkit.DateOf(start)
	w := &world{
		t: t, ids: ids, tenant: tenant, today: today,
		orders: fake.NewOrders(today), repo: fake.NewRepository(), members: fake.NewMembers(),
		store: fake.NewStore(true), tx: sharedfake.NewTxManager(),
		owner: testkit.Staff(t, tenant, shared.RoleOwner), admin: testkit.Staff(t, tenant, shared.RoleAdmin),
		staff: testkit.Staff(t, tenant, shared.RoleStaff), staff2: testkit.Staff(t, tenant, shared.RoleStaff),
		viewer: testkit.Staff(t, tenant, shared.RoleViewer),
	}
	w.members.Add(tenant, w.owner.UserID(), "Dona Rita", shared.RoleOwner)
	w.members.Add(tenant, w.admin.UserID(), "Seu Jorge", shared.RoleAdmin)
	w.members.Add(tenant, w.staff.UserID(), "Ana Souza", shared.RoleStaff)
	w.members.Add(tenant, w.staff2.UserID(), "Bia Lima", shared.RoleStaff)
	w.members.Add(tenant, w.viewer.UserID(), "Caio Dias", shared.RoleViewer)
	svc, err := appproduction.NewService(w.deps())
	if err != nil {
		t.Fatal(err)
	}
	w.svc = svc
	return w
}

func (w *world) deps() appproduction.Deps {
	return appproduction.Deps{Repo: w.repo, Orders: w.orders, Members: w.members, Store: w.store, Tx: w.tx, IDs: w.ids}
}

// ctx returns a context for who, with the scope a request would carry.
func (w *world) ctx(who shared.Principal) context.Context {
	return authz.WithPrincipal(context.Background(), who)
}

// item puts an in-house item of a new order on the board.
func (w *world) item(name string, qty int, status order.ItemStatus) appproduction.BoardItem {
	w.t.Helper()
	w.number++
	it := appproduction.BoardItem{
		Order: shared.OrderID(w.ids.NewID()), Number: order.Number(w.number), Item: shared.OrderItemID(w.ids.NewID()),
		Name: name, Quantity: qty, Status: status, ArrivalLimit: w.today.AddDays(17), Expected: w.today.AddDays(10),
		Options: []order.ChosenOption{{Name: "Cor da costura", Label: "Vermelha"}},
	}
	if status != order.ItemPlanned {
		it.StartedOn = w.today
	}
	w.orders.AddItem(it)
	return it
}

// queued puts a planned item of one unit on the board.
func (w *world) queued(name string) appproduction.BoardItem {
	return w.item(name, 1, order.ItemPlanned)
}

// in returns the job input of an item at version v.
func in(it appproduction.BoardItem, v int) appproduction.JobInput {
	return appproduction.JobInput{OrderItem: it.Item, Version: v}
}

// stages saves a list of stage names as the owner and returns it. The first
// stage keeps the default's id, as the screen sends it.
func (w *world) stages(names ...string) appproduction.StageListView {
	w.t.Helper()
	cur, err := w.svc.Stages(w.ctx(w.owner))
	if err != nil {
		w.t.Fatal(err)
	}
	inputs := make([]appproduction.StageInput, len(names))
	for i, n := range names {
		inputs[i].Name = n
		if i < len(cur.Stages) {
			inputs[i].ID = cur.Stages[i].ID
		}
	}
	v, err := w.svc.SetStages(w.ctx(w.owner), appproduction.StagesInput{Version: cur.Version, Stages: inputs})
	if err != nil {
		w.t.Fatal(err)
	}
	return v
}

// job returns the job of an item as stored.
func (w *world) job(it appproduction.BoardItem) (production.JobRecord, bool) {
	w.t.Helper()
	var rec production.JobRecord
	var found bool
	ctx := w.ctx(w.owner)
	err := w.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		rec, found, err = w.repo.JobByOrderItem(ctx, w.tenant, it.Item)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return rec, found
}

// status returns the status of the item as the order context has it.
func (w *world) status(it appproduction.BoardItem) order.ItemStatus {
	w.t.Helper()
	st, ok := w.orders.Status(it.Item)
	if !ok {
		w.t.Fatalf("item %s is not on the board", it.Item)
	}
	return st
}

// ok fails t when err is not nil.
func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
