package storefront

import (
	"fmt"
	"slices"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
)

// InquiryText is the text of "Consultar produto" on a product on request
// ("Preço sob consulta", ADR 0037; docs/product/design-document.md). Line
// breaks in the name become spaces.
func InquiryText(name string) string {
	return fmt.Sprintf("Olá! Quero consultar o preço de %s.", oneLine(name))
}

// WithInquiries returns c with the "Consultar produto" link of every item and
// kit on request, link(InquiryText(name)); link returns "" when the store has
// no WhatsApp number, and the product then has no link. Products with a price
// never get one. The slices are new, because c may be the catalog's cached
// copy.
//
// The link is added here, after the catalog's cache and never inside it: the
// cached catalog is dropped by catalog writes only, and the store's number
// is a portal setting that changes without them (ADR 0037).
func WithInquiries(c appcatalog.StoreCatalog, link func(text string) string) appcatalog.StoreCatalog {
	c.Items = slices.Clone(c.Items)
	for i, it := range c.Items {
		if it.PriceOnRequest {
			c.Items[i].InquiryURL = link(InquiryText(it.Name))
		}
	}
	c.Kits = slices.Clone(c.Kits)
	for i, k := range c.Kits {
		c.Kits[i] = WithKitInquiry(k, link)
	}
	return c
}

// WithKitInquiry is WithInquiries for one kit.
func WithKitInquiry(k appcatalog.StoreKit, link func(text string) string) appcatalog.StoreKit {
	if k.PriceOnRequest {
		k.InquiryURL = link(InquiryText(k.Name))
	}
	return k
}

// inquiryLink is the link builder of WithInquiries for the store's number.
func (s *Service) inquiryLink(phone string) func(text string) string {
	return func(text string) string { return s.link(phone, text) }
}
