package storefront_test

import (
	"net/url"
	"testing"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// inquiryText reads the text a wa.me link carries.
func inquiryText(t *testing.T, link string) string {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if u.Host != "wa.me" || u.Path != "/"+storePhone {
		t.Errorf("link %q does not go to the store's WhatsApp", link)
	}
	return u.Query().Get("text")
}

func onRequestCatalog(kit shared.KitID) appcatalog.StoreCatalog {
	return appcatalog.StoreCatalog{
		Items: []appcatalog.StoreItem{
			{Name: "Banco sob\nmedida", PriceOnRequest: true},
			{Name: "Roda raiada"},
		},
		Kits: []appcatalog.StoreKit{
			{ID: kit, Name: "Kit sob medida", PriceOnRequest: true},
			{Name: "Kit Scrambler"},
		},
	}
}

func TestCatalog_InquiryLinksOnRequestOnly(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	kit := shared.KitID(testkit.NextID())
	r.catalog.Content = onRequestCatalog(kit)

	got, err := r.svc.Catalog(r.page(), shared.AttributeValueID{})
	if err != nil {
		t.Fatal(err)
	}
	if text := inquiryText(t, got.Items[0].InquiryURL); text != "Olá! Quero consultar o preço de Banco sob medida." {
		t.Errorf("item text = %q", text)
	}
	if text := inquiryText(t, got.Kits[0].InquiryURL); text != "Olá! Quero consultar o preço de Kit sob medida." {
		t.Errorf("kit text = %q", text)
	}
	if got.Items[1].InquiryURL != "" || got.Kits[1].InquiryURL != "" {
		t.Errorf("a product with a price got a link: %+v %+v", got.Items[1], got.Kits[1])
	}
	// The catalog's own copy, which may be the cached one, never holds a link.
	if r.catalog.Content.Items[0].InquiryURL != "" || r.catalog.Content.Kits[0].InquiryURL != "" {
		t.Error("the link was written into the catalog's copy")
	}

	one, err := r.svc.Kit(r.page(), kit)
	if err != nil || inquiryText(t, one.InquiryURL) != "Olá! Quero consultar o preço de Kit sob medida." {
		t.Errorf("Kit = %+v, %v", one, err)
	}
}

func TestCatalog_NoWhatsAppNoInquiryLink(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	kit := shared.KitID(testkit.NextID())
	r.catalog.Content = onRequestCatalog(kit)
	r.pages.Facts.WhatsAppPhone = ""

	got, err := r.svc.Catalog(r.page(), shared.AttributeValueID{})
	if err != nil {
		t.Fatal(err)
	}
	if got.Items[0].InquiryURL != "" || got.Kits[0].InquiryURL != "" {
		t.Errorf("links without a number: %q %q", got.Items[0].InquiryURL, got.Kits[0].InquiryURL)
	}
	one, err := r.svc.Kit(r.page(), kit)
	if err != nil || one.InquiryURL != "" {
		t.Errorf("Kit = %+v, %v", one, err)
	}
}

func TestCatalog_InquiryLinkFollowsANewNumber(t *testing.T) {
	t.Parallel()
	r := newRig(t)
	r.catalog.Content = onRequestCatalog(shared.KitID(testkit.NextID()))
	if _, err := r.svc.Catalog(r.page(), shared.AttributeValueID{}); err != nil {
		t.Fatal(err)
	}
	// The owner changes the number; the catalog (and its cache) does not
	// change, and the next read links to the new number.
	r.pages.Facts.WhatsAppPhone = "5511988887777"
	got, err := r.svc.Catalog(r.page(), shared.AttributeValueID{})
	if err != nil {
		t.Fatal(err)
	}
	if u, err := url.Parse(got.Items[0].InquiryURL); err != nil || u.Path != "/5511988887777" {
		t.Errorf("link = %q, want the new number", got.Items[0].InquiryURL)
	}
}

func TestInquiryText(t *testing.T) {
	t.Parallel()
	if got := storefront.InquiryText("Banco\r\nde couro"); got != "Olá! Quero consultar o preço de Banco de couro." {
		t.Errorf("InquiryText = %q", got)
	}
}
