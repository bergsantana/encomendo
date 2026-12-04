package inproc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	customerfake "github.com/bergsantana/encomendo/backend/internal/app/customer/fake"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var errBoom = errors.New("boom")

// TestOrderCatalog_StoreLinesMapsLikeOrderLinesAndLeavesSourcingEmpty: the
// store page's lines go through StoreLines, never OrderLines, and map the
// same way; a refusal of the catalog passes through unchanged.
func TestOrderCatalog_StoreLinesMapsLikeOrderLinesAndLeavesSourcingEmpty(t *testing.T) {
	t.Parallel()
	item := shared.ItemID(shared.NewV7(1, [10]byte{1}))
	store := []appcatalog.OrderLine{{
		Price: money(t, 31_500),
		Items: []appcatalog.OrderItem{{
			Item: item, Name: "Roda raiada", SourcingMode: catalog.ModeToOrder, UnitPrice: money(t, 10_000), Quantity: 3, ReadyDays: 7,
			Options: []appcatalog.ChosenOption{{Name: "Cor", Label: "Vermelha", ExtraPrice: money(t, 500), ExtraDays: 2}},
		}},
	}}
	port := inproc.NewOrderCatalog(stubLines{store: store, lines: []appcatalog.OrderLine{{Price: money(t, 1)}}})

	specs, err := port.StoreLines(context.Background(), []apporder.LineRequest{{Item: item, Quantity: 3}})
	if err != nil {
		t.Fatal(err)
	}
	l := specs[0]
	if l.Price.Cents() != 31_500 || len(l.Items) != 1 || l.Items[0].Snapshot.Name != "Roda raiada" || l.Items[0].Snapshot.LeadDays != 7 ||
		l.Items[0].Snapshot.Options[0].ExtraDays != 2 {
		t.Errorf("line = %+v", l)
	}
	if src := l.Items[0].Sourcing; src.Supplier != (shared.SupplierID{}) || src.Cost != nil || src.Backup != nil {
		t.Errorf("a store page line carries sourcing: %+v", src)
	}
	if !l.ID.IsZero() || !l.Items[0].ID.IsZero() {
		t.Error("the port must leave ids to the order service")
	}

	_, err = inproc.NewOrderCatalog(stubLines{err: appcatalog.ErrNotOnStore}).StoreLines(context.Background(), nil)
	if !errors.Is(err, appcatalog.ErrNotOnStore) {
		t.Errorf("err = %v, want the catalog's not-on-store error", err)
	}
}

func TestOrderCatalog_SourcingMapsSuppliersBackupAndCost(t *testing.T) {
	t.Parallel()
	cost, backupCost := money(t, 40_000), money(t, 45_000)
	withBoth, cheap, bare := shared.ItemID(shared.NewV7(1, [10]byte{1})), shared.ItemID(shared.NewV7(1, [10]byte{2})), shared.ItemID(shared.NewV7(1, [10]byte{3}))
	main, backup := shared.SupplierID(shared.NewV7(1, [10]byte{4})), shared.SupplierID(shared.NewV7(1, [10]byte{5}))
	port := inproc.NewOrderCatalog(stubLines{snaps: map[shared.ItemID]appcatalog.SupplierSnapshot{
		withBoth: {
			MainSupplier:   &appcatalog.SupplierFact{ID: main, Name: "Couros", LeadDays: 15, Cost: &cost},
			BackupSupplier: &appcatalog.SupplierFact{ID: backup, Name: "Rio", LeadDays: 6, Cost: &backupCost},
			Cost:           &cost,
		},
		cheap: {Cost: &cost},
		bare:  {},
	}})

	got, err := port.Sourcing(context.Background(), []shared.ItemID{withBoth, cheap, bare})
	if err != nil {
		t.Fatal(err)
	}
	a := got[withBoth]
	if a.Supplier != main || a.SupplierName != "Couros" || a.Cost == nil || a.Cost.Cents() != 40_000 ||
		a.Backup == nil || a.Backup.Supplier != backup || a.Backup.Name != "Rio" || a.Backup.LeadDays != 6 || a.Backup.Cost.Cents() != 45_000 {
		t.Errorf("both suppliers = %+v", a)
	}
	if b := got[cheap]; b.Supplier != (shared.SupplierID{}) || b.Cost == nil || b.Backup != nil {
		t.Errorf("in-house item = %+v", b)
	}
	if c, ok := got[bare]; !ok || c.Cost != nil {
		t.Errorf("item with neither = %+v, %v", c, ok)
	}

	if _, err := inproc.NewOrderCatalog(stubLines{err: errBoom}).Sourcing(context.Background(), nil); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the catalog's error", err)
	}
}

type storeCustomers struct {
	phone, name string
	doc         customer.Document
	id          shared.CustomerID
	differs     bool
	err         error
}

func (s *storeCustomers) ForStoreOrder(_ context.Context, phone, name string, doc customer.Document) (shared.CustomerID, bool, error) {
	s.phone, s.name, s.doc = phone, name, doc
	return s.id, s.differs, s.err
}

// TestOrderCustomers_ForStoreOrderGoesThroughTheStoreFinder: the store page
// has no user, so it never reaches app/customer; without the finder wired it
// is an error and no customer is made.
func TestOrderCustomers_ForStoreOrderGoesThroughTheStoreFinder(t *testing.T) {
	t.Parallel()
	ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)))
	customers := customerfake.NewStore()
	base := inproc.NewOrderCustomers(appcustomer.NewService(customers, sharedfake.NewTxManager(), ids))

	doc := testDocument(t, "cpf", "52998224725")
	if _, _, err := base.ForStoreOrder(context.Background(), "5592981234567", "João", doc); err == nil {
		t.Error("ForStoreOrder without a finder answered")
	}

	want := shared.CustomerID(ids.NewID())
	finder := &storeCustomers{id: want, differs: true}
	port := base.WithStoreCustomers(finder)
	got, differs, err := port.ForStoreOrder(context.Background(), "5592981234567", "João", doc)
	if err != nil || got != want || !differs || finder.phone != "5592981234567" || finder.name != "João" || !finder.doc.Equal(doc) {
		t.Errorf("ForStoreOrder = %v, %v, %v (finder saw %q %q)", got, differs, err, finder.phone, finder.name)
	}

	finder.err = errBoom
	if _, _, err := port.ForStoreOrder(context.Background(), "5592981234567", "João", doc); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the finder's error", err)
	}
	// WithStoreCustomers copies: the port it was called on stays without one.
	if _, _, err := base.ForStoreOrder(context.Background(), "5592981234567", "João", doc); err == nil {
		t.Error("WithStoreCustomers changed the receiver")
	}
}
