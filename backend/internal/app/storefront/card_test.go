package storefront_test

import (
	"errors"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// "Parcelamento no cartão" (ADR 0037, ADR 0039): the card line of a product
// comes from the store's settings, only while the account is approved.

func cardRig(t *testing.T, pay *fake.Payments) *rig {
	t.Helper()
	r := newRig(t)
	r.svc = storefront.NewService(storefront.Deps{
		Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
		Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
		Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, Payments: pay, BaseDomain: "encomendo.com.br",
	})
	r.catalog.Content = appcatalog.StoreCatalog{
		Items: []appcatalog.StoreItem{
			{Name: "Banco", Price: testkit.BRL(t, 120_000)},
			{Name: "Chaveiro", Price: testkit.BRL(t, 999)},
			{Name: "Sob consulta", PriceOnRequest: true},
		},
		Kits: []appcatalog.StoreKit{{Name: "Kit", Price: testkit.BRL(t, 100_000)}},
	}
	return r
}

func TestCatalog_CardLineWhenTheStorePaysTheInterest(t *testing.T) {
	t.Parallel()
	r := cardRig(t, &fake.Payments{Online: true})
	got, err := r.svc.Catalog(r.page(), [16]byte{})
	if err != nil {
		t.Fatal(err)
	}
	banco := got.Items[0].Card
	if banco == nil || banco.Count != 12 || !banco.NoInterest || banco.Installment.Cents() != 10_000 {
		t.Errorf("banco card = %+v, want 12x of R$ 100,00 without interest", banco)
	}
	if got.Items[1].Card != nil {
		t.Errorf("a R$ 9,99 item has a card line: %+v", got.Items[1].Card)
	}
	if got.Items[2].Card != nil {
		t.Errorf("a product on request has a card line: %+v", got.Items[2].Card)
	}
	if kit := got.Kits[0].Card; kit == nil || kit.Installment.Cents() != 8_333 {
		t.Errorf("kit card = %+v, want 12x of R$ 83,33", kit)
	}
	// The cached copy is untouched.
	for _, it := range r.catalog.Content.Items {
		if it.Card != nil {
			t.Errorf("the catalog's own copy got a card line: %+v", it)
		}
	}
	if k, err := r.svc.Kit(r.page(), got.Kits[0].ID); err != nil || k.Card == nil {
		t.Errorf("Kit = %+v, %v; want the card line too", k.Card, err)
	}
}

func TestCatalog_CardLineWhenTheClientPaysTheInterest(t *testing.T) {
	t.Parallel()
	r := cardRig(t, &fake.Payments{Online: true, ClientPays: true})
	got, err := r.svc.Catalog(r.page(), [16]byte{})
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Items[0].Card; c == nil || c.Count != 12 || c.NoInterest || !c.Installment.IsZero() {
		t.Errorf("card = %+v, want up to 12x with no value", c)
	}
}

// The store pays the installments but the client pays anticipation: the
// line is no longer "sem juros" (ADR 0048 section 5).
func TestCatalog_CardLineWhenTheClientPaysAnticipation(t *testing.T) {
	t.Parallel()
	r := cardRig(t, &fake.Payments{Online: true, ClientPaysAnticipation: true})
	got, err := r.svc.Catalog(r.page(), [16]byte{})
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Items[0].Card; c == nil || c.Count != 12 || c.NoInterest || !c.Installment.IsZero() {
		t.Errorf("card = %+v, want up to 12x with no value", c)
	}
}

func TestCatalog_NoCardLineUnlessApproved(t *testing.T) {
	t.Parallel()
	for name, pay := range map[string]*fake.Payments{
		"not approved":      {},
		"the read failed":   {Online: true, Err: errors.New("db down")},
		"no payments wired": nil,
	} {
		r := cardRig(t, pay)
		if pay == nil {
			r.svc = storefront.NewService(storefront.Deps{
				Pages: r.pages, Catalog: r.catalog, Orders: r.orders,
				Store:         &fake.Store{Defaults: apptenancy.StoreDefaultsView{Slug: "altarpm", StoreName: "Alta RPM"}},
				Confirmations: r.mail, Links: fake.Links{}, Limiter: r.limiter, BaseDomain: "encomendo.com.br",
			})
		}
		got, err := r.svc.Catalog(r.page(), [16]byte{})
		if err != nil {
			t.Fatalf("%s: the catalog failed: %v", name, err)
		}
		for _, it := range got.Items {
			if it.Card != nil {
				t.Errorf("%s: %s has a card line %+v", name, it.Name, it.Card)
			}
		}
		if got.Kits[0].Card != nil {
			t.Errorf("%s: the kit has a card line", name)
		}
	}
}
