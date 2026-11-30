package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	appinventory "github.com/bergsantana/encomendo/backend/internal/app/inventory"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apppurchasing "github.com/bergsantana/encomendo/backend/internal/app/purchasing"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// tid returns a fixed id that differs by n.
func tid(n byte) shared.ID {
	var id shared.ID
	id[0], id[15] = 0xa0, n
	return id
}

type auditUsers struct {
	users []apptenancy.UserSummary
	asked []shared.UserID
}

func (u *auditUsers) UsersByID(_ context.Context, ids []shared.UserID) ([]apptenancy.UserSummary, error) {
	u.asked = ids
	return u.users, nil
}

func TestAuditNames_NamesFormerMembersToo_AndLeavesUnnamedOut(t *testing.T) {
	t.Parallel()
	a, b, c := shared.UserID(tid(1)), shared.UserID(tid(2)), shared.UserID(tid(3))
	users := &auditUsers{users: []apptenancy.UserSummary{{ID: a, Name: "Ana"}, {ID: b, Name: ""}}}
	got, err := inproc.NewAuditNames(users).Members(context.Background(), []shared.UserID{a, b, c})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[a] != "Ana" {
		t.Errorf("names = %v, want only Ana", got)
	}
	if len(users.asked) != 3 {
		t.Errorf("asked for %v, want the three ids the service passed", users.asked)
	}
	if none, err := inproc.NewAuditNames(users).Members(context.Background(), nil); err != nil || len(none) != 0 {
		t.Errorf("no ids = %v, %v", none, err)
	}
}

type defaults struct {
	zone tenancy.TimeZone
	err  error
}

func (d defaults) StoreDefaults(context.Context) (apptenancy.StoreDefaultsView, error) {
	return apptenancy.StoreDefaultsView{TimeZone: d.zone}, d.err
}

func TestAuditStoreZone_ReadsTheStoresZone(t *testing.T) {
	t.Parallel()
	loc, err := inproc.NewAuditStoreZone(defaults{zone: "America/Sao_Paulo"}).Location(context.Background())
	if err != nil || loc.String() != "America/Sao_Paulo" {
		t.Errorf("Location = %v, %v", loc, err)
	}
	boom := errors.New("boom")
	if _, err := inproc.NewAuditStoreZone(defaults{err: boom}).Location(context.Background()); !errors.Is(err, boom) {
		t.Errorf("a read error: %v, want it passed through", err)
	}
	if _, err := inproc.NewAuditStoreZone(defaults{zone: "Nowhere/Land"}).Location(context.Background()); err == nil {
		t.Error("an unknown zone must fail")
	}
}

// labelWorld answers every read use case from maps; an id in forbidden is
// one the reader's permission refuses, and one in no map is gone.
type labelWorld struct {
	orders    map[shared.OrderID]string
	items     map[shared.ItemID]string
	suppliers map[shared.SupplierID]string
	customers map[shared.CustomerID]string
	forbidden map[shared.ID]bool
	stock     appinventory.StockView
	stockErr  error
	calls     int
}

func (w *labelWorld) Get(_ context.Context, id shared.OrderID) (apporder.View, error) {
	w.calls++
	if w.forbidden[shared.ID(id)] {
		return apporder.View{}, shared.ErrForbidden
	}
	n, ok := w.orders[id]
	if !ok {
		return apporder.View{}, shared.ErrNotFound
	}
	return apporder.View{Number: n}, nil
}

func (w *labelWorld) GetItem(_ context.Context, id shared.ItemID) (appcatalog.ItemView, error) {
	n, ok := w.items[id]
	if !ok {
		return appcatalog.ItemView{}, shared.ErrNotFound
	}
	return appcatalog.ItemView{Name: n}, nil
}

func (w *labelWorld) GetKit(context.Context, shared.KitID) (appcatalog.KitView, error) {
	return appcatalog.KitView{}, shared.ErrNotFound
}

func (w *labelWorld) Names(_ context.Context, ids []shared.SupplierID) (map[shared.SupplierID]string, error) {
	out := map[shared.SupplierID]string{}
	for _, id := range ids {
		if n, ok := w.suppliers[id]; ok {
			out[id] = n
		}
	}
	return out, nil
}

type customersOf struct{ w *labelWorld }

func (c customersOf) Get(_ context.Context, id shared.CustomerID) (appcustomer.View, error) {
	if c.w.forbidden[shared.ID(id)] {
		return appcustomer.View{}, shared.ErrForbidden
	}
	n, ok := c.w.customers[id]
	if !ok {
		return appcustomer.View{}, shared.ErrNotFound
	}
	return appcustomer.View{Name: n}, nil
}

type purchasingOf struct{ boom error }

func (p purchasingOf) SupplierOrder(_ context.Context, _ shared.SupplierOrderID) (apppurchasing.SupplierOrderView, error) {
	if p.boom != nil {
		return apppurchasing.SupplierOrderView{}, p.boom
	}
	v := apppurchasing.SupplierOrderView{}
	v.Number = 12
	return v, nil
}

type stockOf struct{ w *labelWorld }

func (s stockOf) Stock(context.Context, appinventory.StockFilter) (appinventory.StockView, error) {
	return s.w.stock, s.w.stockErr
}

func newLabels(t *testing.T, w *labelWorld, p purchasingOf) *inproc.AuditLabels {
	t.Helper()
	l, err := inproc.NewAuditLabels(inproc.AuditLabelSources{
		Orders: w, Catalog: w, Suppliers: w, Customers: customersOf{w}, Purchasing: p, Stock: stockOf{w},
	})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func subject(kind audit.SubjectKind, id shared.ID) audit.Subject {
	return audit.Subject{Kind: kind, ID: id.String()}
}

func TestAuditLabels_ReadsEachContextAndLeavesOutWhatTheReaderCannotRead(t *testing.T) {
	t.Parallel()
	order, hidden, gone := tid(10), tid(11), tid(12)
	item, supplier, cust, so := tid(13), tid(14), tid(15), tid(16)
	stockID := tid(17)
	w := &labelWorld{
		orders:    map[shared.OrderID]string{shared.OrderID(order): "P-0231", shared.OrderID(hidden): "P-0232"},
		items:     map[shared.ItemID]string{shared.ItemID(item): "Banco de couro"},
		suppliers: map[shared.SupplierID]string{shared.SupplierID(supplier): "Couros Sul"},
		customers: map[shared.CustomerID]string{shared.CustomerID(cust): "Marta"},
		forbidden: map[shared.ID]bool{hidden: true},
		stock: appinventory.StockView{Items: []appinventory.StockItemView{
			{ID: shared.StockItemID(stockID), Name: "Capacete", Choices: []appinventory.ChoiceView{{Label: "Preto"}, {Label: "G"}}},
		}},
	}
	want := map[audit.Subject]string{
		subject(audit.SubjectOrder, order):       "P-0231",
		subject(audit.SubjectItem, item):         "Banco de couro",
		subject(audit.SubjectSupplier, supplier): "Couros Sul",
		subject(audit.SubjectCustomer, cust):     "Marta",
		subject(audit.SubjectSupplierOrder, so):  "C-0012",
		subject(audit.SubjectStockItem, stockID): "Capacete (Preto, G)",
	}
	ask := []audit.Subject{
		subject(audit.SubjectOrder, hidden), subject(audit.SubjectOrder, gone), subject(audit.SubjectKit, gone),
		{Kind: audit.SubjectOrder, ID: "not-an-id"}, subject(audit.SubjectProductionJob, gone),
		subject(audit.SubjectStockItem, gone),
	}
	for s := range want {
		ask = append(ask, s)
	}
	got, err := newLabels(t, w, purchasingOf{}).Labels(context.Background(), ask)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Errorf("labels = %v, want exactly %v", got, want)
	}
	for s, label := range want {
		if got[s] != label {
			t.Errorf("label of %s = %q, want %q", s.Kind, got[s], label)
		}
	}
}

func TestAuditLabels_AFailingReadLeavesTheLabelOutAndNeverFailsThePage(t *testing.T) {
	t.Parallel()
	boom := errors.New("database down")
	so := subject(audit.SubjectSupplierOrder, tid(1))
	order := subject(audit.SubjectOrder, tid(3))
	w := &labelWorld{orders: map[shared.OrderID]string{shared.OrderID(tid(3)): "P-0001"}}
	labels := newLabels(t, w, purchasingOf{boom: boom})
	got, err := labels.Labels(context.Background(), []audit.Subject{so, order})
	if err != nil {
		t.Fatalf("a failing read: %v, want no error", err)
	}
	if len(got) != 1 || got[order] != "P-0001" {
		t.Errorf("labels = %v, want only the order's", got)
	}
	if labels.Failed() != 1 {
		t.Errorf("Failed = %d, want the one failed read counted", labels.Failed())
	}
	stock := subject(audit.SubjectStockItem, tid(2))
	broken := newLabels(t, &labelWorld{stockErr: boom}, purchasingOf{})
	if got, err := broken.Labels(context.Background(), []audit.Subject{stock}); err != nil || len(got) != 0 || broken.Failed() != 1 {
		t.Errorf("a failing stock read: %v, %v, failed %d; want no labels, no error, one failure", got, err, broken.Failed())
	}
}

func TestAuditLabels_OffContextsAreNotFailures_AndAnEndedContextFails(t *testing.T) {
	t.Parallel()
	stock := subject(audit.SubjectStockItem, tid(2))
	labels := newLabels(t, &labelWorld{stockErr: appinventory.ErrStockDisabled}, purchasingOf{})
	got, err := labels.Labels(context.Background(), []audit.Subject{stock})
	if err != nil || len(got) != 0 || labels.Failed() != 0 {
		t.Errorf("Estoque off: %v, %v, failed %d; want no labels, no error, no failure", got, err, labels.Failed())
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	so := subject(audit.SubjectSupplierOrder, tid(1))
	if _, err := newLabels(t, &labelWorld{}, purchasingOf{boom: errors.New("x")}).Labels(ended, []audit.Subject{so}); !errors.Is(err, context.Canceled) {
		t.Errorf("a canceled context: %v, want context.Canceled", err)
	}
}

func TestNewAuditLabels_NamesTheMissingSource(t *testing.T) {
	t.Parallel()
	if _, err := inproc.NewAuditLabels(inproc.AuditLabelSources{}); err == nil {
		t.Error("an empty source set must fail")
	}
}
