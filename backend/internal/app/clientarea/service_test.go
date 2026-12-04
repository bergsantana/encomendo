package clientarea_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	"github.com/bergsantana/encomendo/backend/internal/app/clientarea/fake"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

type rig struct {
	orders    *fake.Orders
	svc       *clientarea.Service
	ana, bia  shared.ClientAccountID
	anaOrder  shared.OrderID
	biaOrder  shared.OrderID
	anaNewest shared.OrderID
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{orders: fake.NewOrders(), ana: shared.ClientAccountID(testkit.NextID()), bia: shared.ClientAccountID(testkit.NextID())}
	r.svc = clientarea.NewService(r.orders)
	link := func(account shared.ClientAccountID, number, store string) shared.OrderID {
		id := shared.OrderID(testkit.NextID())
		st := apporder.ClientStoreView{Name: store, Slug: "loja", HasLogo: true}
		r.orders.Link(account, apporder.ClientOrderView{ID: id, Number: number, Store: st},
			apporder.ClientOrderSummary{Number: number, Store: st})
		return id
	}
	r.anaOrder = link(r.ana, "P-0001", "Alta RPM")
	r.biaOrder = link(r.bia, "P-0002", "Outra loja")
	r.anaNewest = link(r.ana, "P-0003", "Solar Norte")
	return r
}

func as(t *testing.T, account shared.ClientAccountID) context.Context {
	t.Helper()
	p, err := shared.NewClientPrincipal(account)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestOrders_OnlyOwnNewestFirst(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	got, err := r.svc.Orders(as(t, r.ana), shared.PageRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[0].Number != "P-0003" || got.Items[1].Number != "P-0001" {
		t.Fatalf("orders = %+v", got.Items)
	}
	if st := got.Items[0].Store; st.Name != "Solar Norte" || st.Slug != "loja" || !st.HasLogo {
		t.Errorf("the store did not come with the order: %+v", st)
	}
}

func TestOrders_StaffRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	tenant := shared.TenantID(testkit.NextID())
	staff := authz.WithPrincipal(context.Background(), testkit.Staff(t, tenant, shared.RoleOwner))
	store := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
	for name, ctx := range map[string]context.Context{"staff": staff, "nobody": context.Background(), "store page": store} {
		if _, err := r.svc.Orders(ctx, shared.PageRequest{}); err == nil {
			t.Errorf("%s: Orders was allowed", name)
		}
		if _, err := r.svc.Order(ctx, r.anaOrder); err == nil {
			t.Errorf("%s: Order was allowed", name)
		}
	}
	if _, err := r.svc.Orders(staff, shared.PageRequest{}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("staff err = %v, want ErrForbidden", err)
	}
	if _, err := r.svc.Orders(context.Background(), shared.PageRequest{}); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("anonymous err = %v, want ErrUnauthenticated", err)
	}
	if r.orders.Reads != 0 {
		t.Error("a refused caller reached the read")
	}
}

// A client account that picked up a store's tenant scope would let RLS show
// the whole store, so it fails closed.
func TestOrders_TenantScopeRefused(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := appshared.WithScope(as(t, r.ana), appshared.Scope{TenantID: shared.TenantID(testkit.NextID()), Store: true})
	if _, err := r.svc.Orders(ctx, shared.PageRequest{}); !errors.Is(err, authz.ErrScopeMismatch) {
		t.Errorf("err = %v, want ErrScopeMismatch", err)
	}
}

func TestOrder_Own(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	got, err := r.svc.Order(as(t, r.ana), r.anaOrder)
	if err != nil || got.Number != "P-0001" || got.ID != r.anaOrder {
		t.Errorf("Order = %+v, %v", got, err)
	}
}

func TestOrder_NotOwnNotFound(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	_, other := r.svc.Order(as(t, r.ana), r.biaOrder)
	_, missing := r.svc.Order(as(t, r.ana), shared.OrderID(testkit.NextID()))
	if !errors.Is(other, shared.ErrNotFound) || !errors.Is(missing, shared.ErrNotFound) {
		t.Fatalf("errors = %v, %v; want ErrNotFound for both", other, missing)
	}
	if strings.Contains(other.Error(), "Outra loja") || strings.Contains(other.Error(), "P-0002") {
		t.Errorf("the error says something about the other account's order: %v", other)
	}
}

// forbidden are the words no client-facing field may hold.
var forbidden = []string{
	"cost", "margin", "supplier", "alert", "expected", "safety", "assembly", "createdby", "history", "customer", "staff", "author", "note",
	// Shipping (ADR 0038): a client sees the carrier, the code and the events,
	// never the label's cost, Melhor Envio's ids, a package or the store's
	// document or account.
	"labelcost", "provider", "protocol", "package", "packed", "document", "origin", "account",
}

func offences(path string, typ reflect.Type, seen map[reflect.Type]bool) []string {
	for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array {
		typ = typ.Elem()
	}
	if typ.Kind() == reflect.Map {
		return offences(path, typ.Elem(), seen)
	}
	if typ.Kind() != reflect.Struct || seen[typ] || typ == reflect.TypeOf(time.Time{}) {
		return nil
	}
	seen[typ] = true
	var out []string
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		here := path + "." + f.Name
		// A boolean that the order keeps its client's own CPF or CNPJ, never
		// which: the tracking page's (ADR 0042).
		if f.Name == "OrderDocument" && f.Type.Kind() == reflect.Bool {
			continue
		}
		name := strings.ToLower(f.Name + " " + f.Tag.Get("json"))
		for _, word := range forbidden {
			if strings.Contains(name, word) {
				out = append(out, here+" holds "+word)
			}
		}
		out = append(out, offences(here, f.Type, seen)...)
	}
	return out
}

func TestViews_HaveNoInternalFields(t *testing.T) {
	t.Parallel()
	for name, v := range map[string]any{
		"ClientOrderView":    apporder.ClientOrderView{},
		"ClientOrderSummary": apporder.ClientOrderSummary{},
	} {
		for _, o := range offences(name, reflect.TypeOf(v), map[reflect.Type]bool{}) {
			t.Error(o)
		}
	}
}

// TestOrder_ShipmentsWithoutInternalFields: the shipments reach the client
// as the order side built them, and the view type that carries them has no
// field for a label's cost, a Melhor Envio id, a supplier's code or the
// store's document (the walk above covers ClientOrderView and so
// ClientShipmentView).
func TestOrder_ShipmentsWithoutInternalFields(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	id := shared.OrderID(testkit.NextID())
	view := apporder.ClientOrderView{
		ID: id, Number: "P-0009", Freight: testkit.BRL(t, 2500),
		Shipping: &apporder.StoreShippingChoice{Name: "Correios SEDEX", Days: 2},
		Shipments: []apporder.ClientShipmentView{{
			CarrierName: "Correios", ServiceName: "SEDEX", Code: "AA123456789BR", State: apporder.ShipmentPosted, PostedAt: &at,
			Events: []apporder.ClientEventView{{At: at}},
		}},
	}
	r.orders.Link(r.ana, view, apporder.ClientOrderSummary{Number: "P-0009"})
	got, err := r.svc.Order(as(t, r.ana), id)
	if err != nil || len(got.Shipments) != 1 || got.Shipments[0].Code != "AA123456789BR" || got.Shipping == nil || got.Freight.Cents() != 2500 {
		t.Fatalf("order = %+v, %v", got, err)
	}
	for _, o := range offences("ClientShipmentView", reflect.TypeOf(apporder.ClientShipmentView{}), map[reflect.Type]bool{}) {
		t.Error(o)
	}
	if _, err := r.svc.Order(as(t, r.bia), id); err == nil {
		t.Error("another account read the shipments")
	}
}
