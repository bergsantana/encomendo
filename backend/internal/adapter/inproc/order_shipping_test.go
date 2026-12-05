package inproc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// *appcatalog.Service is what main passes as the order's catalog.
var _ inproc.CatalogOrderLines = (*appcatalog.Service)(nil)

// shippingForOrders is an appshipping.ForOrders that records what it was asked and
// answers canned results.
type shippingForOrders struct {
	quoted  appshipping.QuoteRequest
	typed   appshipping.TypedInput
	option  shipping.Option
	optErr  error
	client  []appshipping.ClientShipment
	records []shipping.ShipmentRecord
	label   shipping.LabelRequest
	tracked shared.OrderID
}

func (f *shippingForOrders) Quote(_ context.Context, req appshipping.QuoteRequest) (shipping.QuoteResult, error) {
	f.quoted = req
	return shipping.QuoteResult{Provider: shipping.ProviderOK, HasTable: true}, nil
}

func (f *shippingForOrders) Option(_ context.Context, req appshipping.QuoteRequest, _ shipping.OptionID) (shipping.Option, error) {
	f.quoted = req
	return f.option, f.optErr
}

func (f *shippingForOrders) RecordTyped(_ context.Context, in appshipping.TypedInput) (shipping.ShipmentRecord, error) {
	f.typed = in
	return shipping.ShipmentRecord{Order: in.Order, Ref: in.Ref}, nil
}

func (f *shippingForOrders) BuyLabel(_ context.Context, req shipping.LabelRequest) ([]shipping.ShipmentRecord, error) {
	f.label = req
	return f.records, nil
}

func (f *shippingForOrders) Shipment(_ context.Context, order shared.OrderID, id shared.ShipmentID) (shipping.ShipmentRecord, error) {
	return shipping.ShipmentRecord{Order: order, ID: id}, nil
}

func (f *shippingForOrders) ClientShipments(context.Context, shared.OrderID) ([]appshipping.ClientShipment, error) {
	return f.client, nil
}

func (f *shippingForOrders) Tracking(_ context.Context, order shared.OrderID) (shipping.OrderTracking, error) {
	f.tracked = order
	return shipping.OrderTracking{HasCode: true, Delivered: true}, nil
}

func TestOrderShipping_Translates(t *testing.T) {
	t.Parallel()
	f := &shippingForOrders{}
	port := inproc.NewOrderShipping(f)
	ctx := context.Background()
	cart := shipping.Cart{Value: money(t, 10_000)}

	res, err := port.Quote(ctx, apporder.ShippingRequest{Cart: cart, PostalCode: "69057000", Store: true})
	if err != nil || res.Provider != shipping.ProviderOK || !res.HasTable {
		t.Fatalf("Quote = %+v, %v", res, err)
	}
	if f.quoted.PostalCode != "69057000" || !f.quoted.Store || f.quoted.Cart.Value != cart.Value {
		t.Errorf("shipping got %+v", f.quoted)
	}

	order := shared.OrderID(shared.NewV7(1, [10]byte{1}))
	ref, err := shipping.NewTrackingRef("correios", "", "AA123456789BR")
	if err != nil {
		t.Fatal(err)
	}
	rec, err := port.RecordTyped(ctx, order, ref)
	if err != nil || f.typed.Order != order || f.typed.Ref != ref || rec.Order != order {
		t.Errorf("RecordTyped = %+v %v; shipping got %+v", rec, err, f.typed)
	}
	id := shared.ShipmentID(shared.NewV7(1, [10]byte{2}))
	if got, err := port.Shipment(ctx, order, id); err != nil || got.ID != id {
		t.Errorf("Shipment = %+v, %v", got, err)
	}
	req := shipping.LabelRequest{Order: order, OrderNumber: "P-0001"}
	f.records = []shipping.ShipmentRecord{{ID: id}}
	if got, err := port.BuyLabel(ctx, req); err != nil || len(got) != 1 || f.label.OrderNumber != "P-0001" {
		t.Errorf("BuyLabel = %+v, %v; shipping got %+v", got, err, f.label)
	}
}

// An option a fresh quote no longer has is the order's own error, and still
// the shipping context's too.
func TestOrderShipping_OptionGoneIsTheOrdersError(t *testing.T) {
	t.Parallel()
	f := &shippingForOrders{optErr: appshipping.ErrOptionGone}
	_, err := inproc.NewOrderShipping(f).Option(context.Background(), apporder.ShippingRequest{}, "me-1")
	if !errors.Is(err, apporder.ErrShippingOptionGone) || !errors.Is(err, appshipping.ErrOptionGone) || !errors.Is(err, shared.ErrConflict) {
		t.Errorf("err = %v, want both errors", err)
	}
	other := errors.New("boom")
	f.optErr = other
	if _, err := inproc.NewOrderShipping(f).Option(context.Background(), apporder.ShippingRequest{}, "me-1"); !errors.Is(err, other) || errors.Is(err, apporder.ErrShippingOptionGone) {
		t.Errorf("other error = %v, want it unchanged", err)
	}
}

// The client read model is copied field by field: it has no field for a cost
// or a provider id, so none can come through.
func TestOrderShipping_ClientShipmentsKeepOnlyWhatAClientSees(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	f := &shippingForOrders{client: []appshipping.ClientShipment{{
		Carrier: shipping.CarrierCorreios, CarrierName: "Correios", Code: "AA123456789BR", ServiceName: "SEDEX",
		State: shipping.StatePosted, PostedAt: at, Events: []appshipping.ClientEvent{{Kind: shipping.EventPosted, At: at}},
	}}}
	got, err := inproc.NewOrderShipping(f).ClientShipments(context.Background(), shared.OrderID{})
	if err != nil || len(got) != 1 {
		t.Fatalf("ClientShipments = %+v, %v", got, err)
	}
	g := got[0]
	if g.Carrier != shipping.CarrierCorreios || g.Code != "AA123456789BR" || g.ServiceName != "SEDEX" || g.State != shipping.StatePosted ||
		!g.PostedAt.Equal(at) || len(g.Events) != 1 || g.Events[0].Kind != shipping.EventPosted {
		t.Errorf("shipment = %+v", g)
	}
}

func TestOrderShipping_TrackingAsksTheShippingContext(t *testing.T) {
	t.Parallel()
	f := &shippingForOrders{}
	order := shared.OrderID(shared.NewV7(2, [10]byte{2}))
	got, err := inproc.NewOrderShipping(f).Tracking(context.Background(), order)
	if err != nil || got != (shipping.OrderTracking{HasCode: true, Delivered: true}) || f.tracked != order {
		t.Errorf("Tracking = %+v, %v, asked for %s", got, err, f.tracked)
	}
}

func TestOrderCatalog_PackagesAreStaffsOrStores(t *testing.T) {
	t.Parallel()
	item, kit := shared.ItemID(shared.NewV7(1, [10]byte{1})), shared.KitID(shared.NewV7(1, [10]byte{2}))
	pkg, err := shipping.RestorePackage(500, 10, 20, 30)
	if err != nil {
		t.Fatal(err)
	}
	staff := appcatalog.Packages{Items: map[shared.ItemID]shipping.Package{item: pkg}}
	store := appcatalog.Packages{Kits: map[shared.KitID]shipping.Package{kit: pkg}}
	port := inproc.NewOrderCatalog(stubLines{pkgs: staff, spkgs: store})
	got, err := port.Packages(context.Background(), []shared.ItemID{item}, nil)
	if err != nil || got.Items[item] != pkg || len(got.Kits) != 0 {
		t.Errorf("Packages = %+v, %v, want the staff read", got, err)
	}
	got, err = port.StorePackages(context.Background(), nil, []shared.KitID{kit})
	if err != nil || got.Kits[kit] != pkg || len(got.Items) != 0 {
		t.Errorf("StorePackages = %+v, %v, want the store read", got, err)
	}
	if _, err := inproc.NewOrderCatalog(stubLines{err: errBoom}).Packages(context.Background(), nil, nil); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the catalog's", err)
	}
	if _, err := inproc.NewOrderCatalog(stubLines{err: errBoom}).StorePackages(context.Background(), nil, nil); !errors.Is(err, errBoom) {
		t.Errorf("store err = %v, want the catalog's", err)
	}
}

type accessTenants struct {
	tenant *tenancy.Tenant
	err    error
}

func (a accessTenants) TenantByID(context.Context, shared.TenantID) (*tenancy.Tenant, error) {
	return a.tenant, a.err
}

type accessMembers struct {
	m   *tenancy.Membership
	err error
}

func (a accessMembers) MembershipOf(context.Context, shared.TenantID, shared.UserID) (*tenancy.Membership, error) {
	return a.m, a.err
}

type accessUsers struct {
	found []apptenancy.UserSummary
	err   error
}

func (a accessUsers) UsersByID(context.Context, []shared.UserID) ([]apptenancy.UserSummary, error) {
	return a.found, a.err
}

func accessFixtures(t *testing.T, status tenancy.Status, role shared.Role) (accessTenants, accessMembers, accessUsers, shared.TenantID, shared.UserID) {
	t.Helper()
	tenant, user := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.UserID(shared.NewV7(1, [10]byte{2}))
	tn, err := tenancy.RestoreTenant(tenancy.TenantRecord{ID: tenant, Slug: "alta-rpm", Name: "Alta RPM", Status: status, FeeBasisPoints: 100, Version: 1, CreatedAt: time.Unix(1, 0).UTC()})
	if err != nil {
		t.Fatal(err)
	}
	m, err := tenancy.RestoreMembership(tenancy.MembershipRecord{Tenant: tenant, User: user, Role: role, Version: 1, JoinedAt: time.Unix(1, 0).UTC()})
	if err != nil {
		t.Fatal(err)
	}
	return accessTenants{tenant: tn}, accessMembers{m: m}, accessUsers{found: []apptenancy.UserSummary{{ID: user, Name: "Ana"}}}, tenant, user
}

// The callback has no session, so access is read afresh: an owner of an
// active store may connect; a suspended store, a removed member, a gone user
// and a role without shipping:connect may not (security review M3).
func TestShippingAccess_ReadsTheCallbacksStanding(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		status    tenancy.Status
		role      shared.Role
		tweak     func(*accessTenants, *accessMembers, *accessUsers)
		connect   bool
		wantStore bool
	}{
		"owner of an active store": {status: tenancy.StatusActive, role: shared.RoleOwner, connect: true, wantStore: true},
		"admin may not connect":    {status: tenancy.StatusActive, role: shared.RoleAdmin, wantStore: true},
		"suspended store":          {status: tenancy.StatusSuspended, role: shared.RoleOwner},
		"removed member": {status: tenancy.StatusActive, role: shared.RoleOwner, wantStore: true,
			tweak: func(_ *accessTenants, m *accessMembers, _ *accessUsers) { *m = accessMembers{err: shared.ErrNotFound} }},
		"gone user": {status: tenancy.StatusActive, role: shared.RoleOwner, wantStore: true,
			tweak: func(_ *accessTenants, _ *accessMembers, u *accessUsers) { *u = accessUsers{} }},
		"unknown store": {status: tenancy.StatusActive, role: shared.RoleOwner,
			tweak: func(tn *accessTenants, _ *accessMembers, _ *accessUsers) {
				*tn = accessTenants{err: shared.ErrNotFound}
			}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tn, m, u, tenant, user := accessFixtures(t, tt.status, tt.role)
			if tt.tweak != nil {
				tt.tweak(&tn, &m, &u)
			}
			got, err := inproc.NewShippingAccess(tn, m, u).AccessIn(context.Background(), tenant, user)
			if err != nil {
				t.Fatal(err)
			}
			if got.StoreActive != tt.wantStore {
				t.Errorf("StoreActive = %v", got.StoreActive)
			}
			if allowed := got.Allows(identity.PermShippingConnect); allowed != tt.connect {
				t.Errorf("Allows(shipping:connect) = %v, want %v (access %+v)", allowed, tt.connect, got)
			}
		})
	}
}

func TestShippingAccess_AnyOtherFailureFailsClosed(t *testing.T) {
	t.Parallel()
	tn, m, u, tenant, user := accessFixtures(t, tenancy.StatusActive, shared.RoleOwner)
	for name, src := range map[string]*inproc.ShippingAccess{
		"store":      inproc.NewShippingAccess(accessTenants{err: errBoom}, m, u),
		"membership": inproc.NewShippingAccess(tn, accessMembers{err: errBoom}, u),
		"user":       inproc.NewShippingAccess(tn, m, accessUsers{err: errBoom}),
	} {
		if got, err := src.AccessIn(context.Background(), tenant, user); !errors.Is(err, errBoom) || got.Allows(identity.PermShippingConnect) {
			t.Errorf("%s: access %+v, err %v, want the error and no access", name, got, err)
		}
	}
}
