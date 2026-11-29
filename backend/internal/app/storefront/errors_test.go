package storefront_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestOrderErrors_AreReturnedNotSwallowed(t *testing.T) {
	t.Parallel()
	boom := errors.New("orders down")
	r := newRig(t)
	r.orders.Err = boom
	if _, err := r.svc.Quote(r.page(), apporder.StoreQuoteInput{}); !errors.Is(err, boom) {
		t.Errorf("Quote err = %v", err)
	}
	if _, err := r.svc.Track(r.page(), shared.Secret{}); !errors.Is(err, boom) {
		t.Errorf("Track err = %v", err)
	}
	if _, err := r.svc.Claim(r.page(), shared.Secret{}); !errors.Is(err, boom) {
		t.Errorf("Claim err = %v", err)
	}
	r.orders.PlaceErr = boom
	if _, err := r.svc.Place(r.page(), placeIn("maria@example.com")); !errors.Is(err, boom) {
		t.Errorf("Place err = %v", err)
	}
}

// The email lists the lines Place itself priced: a cart that could no
// longer be quoted once the order exists (its stock sold out) still gets
// its item list, and Place never quotes it again.
func TestPlace_EmailListsThePlacedLines(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.Err = errors.New("the stock sold out")
	got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil || got.Number != "P-0231" {
		t.Fatalf("Place = %+v, %v", got, err)
	}
	sent := r.mail.Sent()
	if len(sent) != 1 || !strings.Contains(sent[0].Body, "https://altarpm.encomendo.com.br/p/abc") {
		t.Fatalf("sent = %+v", sent)
	}
	if !strings.Contains(sent[0].Body, "2× Banco (Cor: Preto)") || r.orders.Quotes != 0 {
		t.Errorf("email body %q after %d quotes; want the placed lines and no quote", sent[0].Body, r.orders.Quotes)
	}
}

// A retry of an order that exists gets its replay answer even when the
// cart cannot be quoted any more, and costs no quote.
func TestPlace_ReplayNeedsNoQuote(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.Err = errors.New("the item was archived")
	r.orders.PlacedView.Replayed, r.orders.PlacedView.TrackingURL, r.orders.PlacedView.ContactEmail = true, "", ""
	got, err := r.svc.Place(r.page(), placeIn("maria@example.com"))
	if err != nil || !got.Replayed {
		t.Fatalf("Place = %+v, %v", got, err)
	}
	if r.orders.Quotes != 0 {
		t.Error("a replay quoted the cart")
	}
}

// A PIX key that cannot be read loses no order: Place reads it first.
func TestPlace_PixFailureLosesNoOrder(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.pages.PixErr = errors.New("db down")
	if _, err := r.svc.Place(r.page(), placeIn("")); err == nil {
		t.Fatal("Place succeeded without the PIX key")
	}
	if r.orders.Places != 0 {
		t.Error("an order was placed before the PIX key was read")
	}
}

func TestTrack_PixFailureIsReturned(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.orders.Tracked = deposit(t, 6000)
	r.pages.PixErr = errors.New("db down")
	if _, err := r.svc.Track(r.page(), shared.Secret{}); err == nil {
		t.Error("Track hid a failure to read the PIX key")
	}
}

// The order is placed already: a store number the link builder refuses
// leaves the answer without a link, never without the order.
func TestPlace_BadStoreNumberNoLink(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.pages.Facts.WhatsAppPhone = "not-a-number"
	got, err := r.svc.Place(r.page(), placeIn(""))
	if err != nil || got.WhatsAppURL != "" || got.Number != "P-0231" {
		t.Errorf("Place = %+v, %v", got, err)
	}
}

type failingStore struct{}

func (failingStore) StoreDefaults(context.Context) (apptenancy.StoreDefaultsView, error) {
	return apptenancy.StoreDefaultsView{}, errors.New("db down")
}

func TestHead_StoreFailureIsReturned(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: r.tenant, Store: true})
	broken := storefront.NewService(storefront.Deps{Pages: r.pages, Store: failingStore{}, BaseDomain: "encomendo.com.br"})
	if _, err := broken.Head(ctx); err == nil {
		t.Error("Head hid a failure to read the store")
	}
}

func TestKitAndPhoto_NoTenant(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	if _, err := r.svc.Kit(context.Background(), shared.KitID{}); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("Kit err = %v", err)
	}
	if _, err := r.svc.Photo(context.Background(), shared.PhotoID{}); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("Photo err = %v", err)
	}
}

func TestBuildConfirmation_PixKinds(t *testing.T) {
	t.Parallel()
	for kind, want := range map[portal.PixKind]string{
		portal.PixCPF: "(CPF)", portal.PixCNPJ: "(CNPJ)", portal.PixEmail: "(e-mail)",
		portal.PixPhone: "(telefone)", portal.PixRandom: "(chave aleatória)", portal.PixKind("x"): "(x)",
	} {
		_, body := storefront.BuildConfirmation(storefront.ConfirmationFacts{
			Number: "P-1", Total: testkit.BRL(t, 100), Deposit: testkit.BRL(t, 30),
			Pix: &storefront.PixView{Kind: kind, Key: "k"},
		})
		if !strings.Contains(body, "Chave PIX "+want+": k") {
			t.Errorf("kind %q: body = %s", kind, body)
		}
	}
}

func TestBuildConfirmation_Money(t *testing.T) {
	t.Parallel()
	for cents, want := range map[int64]string{5: "R$ 0,05", 100: "R$ 1,00", 99999: "R$ 999,99", 100000: "R$ 1.000,00", 123456789: "R$ 1.234.567,89"} {
		_, body := storefront.BuildConfirmation(storefront.ConfirmationFacts{Number: "P-1", Total: testkit.BRL(t, cents)})
		if !strings.Contains(body, "Total "+want+"\n") {
			t.Errorf("%d cents: body = %s", cents, body)
		}
	}
}
