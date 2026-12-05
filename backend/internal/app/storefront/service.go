package storefront

import (
	"context"
	"errors"
	"fmt"
	"slices"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Deps are the ports a Service needs. Every one is required but Payments
// and Measuring.
type Deps struct {
	Pages         Pages
	Catalog       Catalog
	Orders        Orders
	Store         Store
	Confirmations Confirmations
	Links         Links
	Limiter       RecipientLimiter
	// Payments says whether the store takes online payments, which hides
	// its manual PIX key (ADR 0039). Nil, with ASAAS_ENABLED off, never
	// hides it; it is the one dependency that may be nil.
	Payments OnlinePayments
	// Measuring answers whether the store measures its Meta ads (app/ads,
	// ADR 0043, phase 4); nil with META_ENABLED off, when no page measures
	// nor links to the privacy notice.
	Measuring AdMeasuring
	// News answers whether Finalizar asks for the aceite de novidades
	// (app/campaigns, ADR 0043, phase 5); nil with META_ENABLED off.
	News NewsAsking
	// BaseDomain is the domain the stores live under ("encomendo.com.br"),
	// for the address in the head tags.
	BaseDomain string
}

// Service implements UseCases.
type Service struct {
	d Deps
}

var _ UseCases = (*Service)(nil)

// NewService returns the store page's use cases over d.
func NewService(d Deps) *Service { return &Service{d: d} }

// Page implements UseCases: the page's settings and "Falar com a loja".
func (s *Service) Page(ctx context.Context) (PageView, error) {
	facts, err := s.facts(ctx)
	if err != nil {
		return PageView{}, err
	}
	v := PageView{PageFacts: facts, WhatsAppURL: s.link(facts.WhatsAppPhone, StoreText)}
	if !facts.Published {
		return v, nil
	}
	v.TakesOrders = s.takesOrders(ctx)
	if s.d.News != nil {
		if v.AsksWhatsappNews, err = s.d.News.Asks(ctx); err != nil {
			return PageView{}, fmt.Errorf("read whether the store asks for news: %w", err)
		}
	}
	if s.d.Measuring == nil {
		return v, nil
	}
	v.PrivacyNotice = true
	if v.MeasuresAds, err = s.d.Measuring.Measures(ctx); err != nil {
		return PageView{}, fmt.Errorf("read whether the store measures its ads: %w", err)
	}
	return v, nil
}

// facts reads the page's settings. An unpublished page carries only its
// name, words, colour, photos, WhatsApp number, style, theme and a header
// without links: the sections, filter, information, hero, strip, price
// display and footer are dropped here too, whatever the port returned
// (ADR 0037: the footer holds the store's email, phone and address).
func (s *Service) facts(ctx context.Context) (apportal.PageFacts, error) {
	// Every store page use case starts here or calls RequireStore itself: a
	// staff or platform scope never reads the store page, even though its data
	// is public (security review of 7.9).
	if _, err := authz.RequireStore(ctx); err != nil {
		return apportal.PageFacts{}, err
	}
	facts, err := s.d.Pages.Page(ctx)
	if err != nil {
		return apportal.PageFacts{}, fmt.Errorf("read store page: %w", err)
	}
	if !facts.Published {
		facts.Sections, facts.Filter, facts.Info, facts.Hero = nil, nil, nil, nil
		facts.Strip, facts.CatalogDisplay, facts.Footer, facts.FooterImage = nil, nil, nil, nil
		if facts.Header != nil {
			// A copy: the port's value may be the cached page's.
			header := *facts.Header
			header.Links = nil
			facts.Header = &header
		}
	}
	return facts, nil
}

// published returns the page's facts, or ErrNotPublished when the page is
// not published. Every use case that opens the catalog or takes an order
// goes through it first (security review of 7.8, H1).
func (s *Service) published(ctx context.Context) (apportal.PageFacts, error) {
	facts, err := s.facts(ctx)
	if err != nil {
		return apportal.PageFacts{}, err
	}
	if !facts.Published {
		return apportal.PageFacts{}, ErrNotPublished
	}
	return facts, nil
}

// Catalog implements UseCases. A fits id that is the zero id filters
// nothing; one that no item or kit serves leaves both lists empty. Products
// on request carry their "Consultar produto" link (WithInquiries), and
// those with a price their card line when the store's account is approved
// (WithCardOffers).
func (s *Service) Catalog(ctx context.Context, fits shared.AttributeValueID) (appcatalog.StoreCatalog, error) {
	facts, err := s.published(ctx)
	if err != nil {
		return appcatalog.StoreCatalog{}, err
	}
	c, err := s.d.Catalog.PublicCatalog(ctx)
	if err != nil {
		return appcatalog.StoreCatalog{}, fmt.Errorf("read store catalog: %w", err)
	}
	c = WithInquiries(c, s.inquiryLink(facts.WhatsAppPhone))
	c = WithCardOffers(c, s.cardPlan(ctx))
	if fits.IsZero() {
		return c, nil
	}
	// New slices: the catalog may hand out its cached copy.
	c.Items = slices.DeleteFunc(slices.Clone(c.Items), func(it appcatalog.StoreItem) bool {
		return !slices.Contains(it.AttributeValueIDs, fits)
	})
	c.Kits = slices.DeleteFunc(slices.Clone(c.Kits), func(k appcatalog.StoreKit) bool {
		return !slices.Contains(k.AttributeValueIDs, fits)
	})
	return c, nil
}

// Kit implements UseCases, with the kit's "Consultar produto" link when it
// is on request (WithKitInquiry) and its card line (WithKitCard).
func (s *Service) Kit(ctx context.Context, id shared.KitID) (appcatalog.StoreKit, error) {
	facts, err := s.published(ctx)
	if err != nil {
		return appcatalog.StoreKit{}, err
	}
	k, err := s.d.Catalog.PublicKit(ctx, id)
	if err != nil {
		return appcatalog.StoreKit{}, fmt.Errorf("read store kit %s: %w", id, err)
	}
	k = WithKitInquiry(k, s.inquiryLink(facts.WhatsAppPhone))
	return WithKitCard(k, s.cardPlan(ctx)), nil
}

// Photo implements UseCases. The logo and the cover show whether the page is
// published or not; a catalog photo only while it is, because the cached
// catalog still holds the items of an unpublished page.
func (s *Service) Photo(ctx context.Context, id shared.PhotoID) (string, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		return "", err
	}
	key, err := s.d.Pages.Photo(ctx, id)
	if err == nil {
		return key, nil
	}
	if !errors.Is(err, shared.ErrNotFound) {
		return "", fmt.Errorf("read branding photo %s: %w", id, err)
	}
	if _, err := s.published(ctx); err != nil {
		return "", err
	}
	key, err = s.d.Catalog.StorePhoto(ctx, id)
	if err != nil {
		return "", fmt.Errorf("read catalog photo %s: %w", id, err)
	}
	return key, nil
}

// Head implements UseCases: the store's name, its description and its cover
// (or logo) while it is published, Encomendo's own tags for any store that is
// unknown or unpublished. The address comes from the slug the store resolved
// to, never from the request's Host.
func (s *Service) Head(ctx context.Context) (HeadView, error) {
	if _, err := authz.RequireStore(ctx); err != nil {
		// No store page scope (an unknown host): Encomendo's own tags.
		return defaultHead(), nil //nolint:nilerr // the head fragment never fails; nginx includes it in every page (ADR 0033, Meta tags)
	}
	facts, err := s.d.Pages.Page(ctx)
	if isNoStore(err) {
		return defaultHead(), nil
	}
	if err != nil {
		return HeadView{}, fmt.Errorf("read store page: %w", err)
	}
	if !facts.Published {
		return defaultHead(), nil
	}
	store, err := s.d.Store.StoreDefaults(ctx)
	if isNoStore(err) {
		return defaultHead(), nil
	}
	if err != nil {
		return HeadView{}, fmt.Errorf("read store: %w", err)
	}
	v := HeadView{
		Title: facts.Name, Description: "Faça seu pedido na " + facts.Name + ".",
		Image: facts.Cover, URL: "https://" + store.Slug + "." + s.d.BaseDomain,
	}
	if v.Image == nil {
		v.Image = facts.Logo
	}
	if facts.Info != nil && facts.Info.Description != "" {
		v.Description = facts.Info.Description
	}
	return v, nil
}

func defaultHead() HeadView {
	return HeadView{Title: defaultHeadTitle, Description: defaultHeadDescription, Default: true}
}
