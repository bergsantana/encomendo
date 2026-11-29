package inproc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/app/clientarea"
	clientareafake "github.com/bergsantana/encomendo/backend/internal/app/clientarea/fake"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	storefrontfake "github.com/bergsantana/encomendo/backend/internal/app/storefront/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func storePage(tenant shared.TenantID) context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
}

// The driving ports of the other contexts that the store page wraps are
// satisfied by the fakes of its own ports: same methods, same answers.
func TestStorefrontPages_ReadsThePortalInTheCallersScope(t *testing.T) {
	t.Parallel()
	tenant, logo := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.PhotoID(shared.NewV7(1, [10]byte{2}))
	fake := storefrontfake.NewPages()
	fake.Facts = apportal.PageFacts{Published: true, Name: "Alta RPM"}
	fake.Key = portal.PixKey{Kind: portal.PixPhone, Value: "5592981234567", Receiver: "Alta RPM"}
	fake.Photos[logo] = "t/logo"
	port := inproc.NewStorefrontPages(fake)

	if p, err := port.Page(storePage(tenant)); err != nil || !p.Published || p.Name != "Alta RPM" {
		t.Errorf("Page = %+v, %v", p, err)
	}
	if k, err := port.Pix(storePage(tenant)); err != nil || k.Value != "5592981234567" {
		t.Errorf("Pix = %+v, %v", k, err)
	}
	if key, err := port.Photo(storePage(tenant), logo); err != nil || key != "t/logo" {
		t.Errorf("Photo = %q, %v", key, err)
	}
	// The scope goes through untouched, so the portal's own refusal shows.
	if _, err := port.Page(context.Background()); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("Page without a tenant: err = %v, want ErrTenantRequired", err)
	}
	fake.PixErr = errBoom
	if _, err := port.Pix(storePage(tenant)); !errors.Is(err, errBoom) {
		t.Errorf("Pix: err = %v, want the portal's error", err)
	}
}

func TestStorefrontCatalog_ReadsThePublishedCatalog(t *testing.T) {
	t.Parallel()
	tenant, photo := shared.TenantID(shared.NewV7(1, [10]byte{1})), shared.PhotoID(shared.NewV7(1, [10]byte{2}))
	kit := shared.KitID(shared.NewV7(1, [10]byte{3}))
	fake := storefrontfake.NewCatalog()
	fake.Content = appcatalog.StoreCatalog{Kits: []appcatalog.StoreKit{{ID: kit, Name: "Kit Scrambler"}}}
	fake.Photos[photo] = "t/item/photo"
	port := inproc.NewStorefrontCatalog(fake)

	if c, err := port.PublicCatalog(storePage(tenant)); err != nil || len(c.Kits) != 1 {
		t.Errorf("PublicCatalog = %+v, %v", c, err)
	}
	if k, err := port.PublicKit(storePage(tenant), kit); err != nil || k.Name != "Kit Scrambler" {
		t.Errorf("PublicKit = %+v, %v", k, err)
	}
	if _, err := port.PublicKit(storePage(tenant), shared.KitID(shared.NewV7(1, [10]byte{9}))); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("PublicKit of an unknown kit: err = %v, want not found", err)
	}
	if key, err := port.StorePhoto(storePage(tenant), photo); err != nil || key != "t/item/photo" {
		t.Errorf("StorePhoto = %q, %v", key, err)
	}
	if _, err := port.PublicCatalog(context.Background()); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("PublicCatalog without a tenant: err = %v, want ErrTenantRequired", err)
	}
}

func TestStorefrontOrders_CallsTheStoreSideOfOrders(t *testing.T) {
	t.Parallel()
	tenant := shared.TenantID(shared.NewV7(1, [10]byte{1}))
	fake := &storefrontfake.Orders{
		PlacedView: apporder.StorePlacedView{ContactEmail: "cliente@ex.com"},
		Claimed:    apporder.ClaimResult{Outcome: apporder.ClaimOutcome("claimed")},
	}
	port := inproc.NewStorefrontOrders(fake)
	ctx, token := storePage(tenant), shared.Secret{1}

	if _, err := port.Quote(ctx, apporder.StoreQuoteInput{}); err != nil {
		t.Errorf("Quote: %v", err)
	}
	placed, err := port.Place(ctx, apporder.StorePlaceInput{})
	if err != nil || placed.ContactEmail != "cliente@ex.com" {
		t.Errorf("Place = %+v, %v", placed, err)
	}
	if _, err := port.Track(ctx, token); err != nil {
		t.Errorf("Track: %v", err)
	}
	if res, err := port.Claim(ctx, token); err != nil || res.Outcome != fake.Claimed.Outcome {
		t.Errorf("Claim = %+v, %v", res, err)
	}
	if fake.Quotes != 1 || fake.Places != 1 || fake.Tracks != 1 || fake.Claims != 1 {
		t.Errorf("calls = %d/%d/%d/%d, want one each", fake.Quotes, fake.Places, fake.Tracks, fake.Claims)
	}
	// Orders' own authorization answers for a scope that is no store page.
	if _, err := port.Place(context.Background(), apporder.StorePlaceInput{}); !errors.Is(err, authz.ErrNotStore) {
		t.Errorf("Place outside a store page: err = %v, want ErrNotStore", err)
	}
	if fake.Places != 1 {
		t.Error("a refused call reached the fake")
	}
}

func TestClientAreaOrders_ReadsOnlyTheAccountsOrders(t *testing.T) {
	t.Parallel()
	mine, theirs := shared.ClientAccountID(shared.NewV7(1, [10]byte{1})), shared.ClientAccountID(shared.NewV7(1, [10]byte{2}))
	order := shared.OrderID(shared.NewV7(1, [10]byte{3}))
	fake := clientareafake.NewOrders()
	fake.Link(mine, apporder.ClientOrderView{ID: order}, apporder.ClientOrderSummary{})
	port := inproc.NewClientAreaOrders(fake)
	var _ clientarea.Orders = port

	account := func(id shared.ClientAccountID) context.Context {
		p, err := shared.NewClientPrincipal(id)
		if err != nil {
			t.Fatal(err)
		}
		return authz.WithPrincipal(context.Background(), p)
	}
	page, err := port.MyOrders(account(mine), shared.PageRequest{})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != order {
		t.Errorf("MyOrders = %+v, %v", page, err)
	}
	if v, err := port.MyOrder(account(mine), order); err != nil || v.ID != order {
		t.Errorf("MyOrder = %+v, %v", v, err)
	}
	if _, err := port.MyOrder(account(theirs), order); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("another account's order: err = %v, want not found", err)
	}
	if _, err := port.MyOrders(context.Background(), shared.PageRequest{}); err == nil {
		t.Error("MyOrders without a client account answered")
	}
}
