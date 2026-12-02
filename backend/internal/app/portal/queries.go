package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// pageTTL is how long the store page's settings stay cached. Every portal
// write drops them at once; the TTL only bounds what a missed invalidation
// (a cache down during the write) or a rename of the store can leave behind.
const pageTTL = 5 * time.Minute

// clientPhotoTTL is how long the signed logo URL of Minhas encomendas works.
const clientPhotoTTL = time.Hour

// tenantOf returns the store of the scope: any scope that has one, as the
// catalog's PublicCatalog does. It returns authz.ErrTenantRequired without a
// tenant and appshared.ErrInvalidScope for a scope that mixes a client
// account with a tenant, before the cache is read.
func tenantOf(ctx context.Context) (shared.TenantID, error) {
	scope := appshared.ScopeFrom(ctx)
	if err := scope.Validate(); err != nil {
		return shared.TenantID{}, err
	}
	if scope.TenantID.IsZero() {
		return shared.TenantID{}, authz.ErrTenantRequired
	}
	return scope.TenantID, nil
}

// Page returns the store page's settings. A cache that fails is a miss, and
// the settings are read from the repositories. The filter's name and values
// are read from the catalog on every call, not cached with the page, so a
// new value shows as soon as the catalog's own cache is dropped; a filter
// whose field was deleted is left out, and so is every link whose target
// the page no longer offers (withAvailableTargets). An unpublished page
// carries only what "Loja em preparação" shows, with its style, theme and
// header but no hero, strip, price display or footer.
func (s *Service) Page(ctx context.Context) (PageFacts, error) {
	facts, err := s.cachedPage(ctx)
	if err != nil {
		return PageFacts{}, err
	}
	if facts, err = s.withFilterField(ctx, facts); err != nil {
		return PageFacts{}, err
	}
	return withAvailableTargets(facts), nil
}

// cachedPage is the page's settings through the cache, without the filter's
// field.
func (s *Service) cachedPage(ctx context.Context) (PageFacts, error) {
	tenant, err := tenantOf(ctx)
	if err != nil {
		return PageFacts{}, err
	}
	key, err := portalKey(tenant, "page")
	if err != nil {
		return PageFacts{}, err
	}
	var facts PageFacts
	// A cache error is a miss: the adapter logs it and the page is read
	// from Postgres (backend/CLAUDE.md, Redis).
	if hit, err := s.cache.Get(ctx, key, &facts); err != nil || !hit {
		if facts, err = s.readPage(ctx, tenant); err != nil {
			return PageFacts{}, err
		}
		// A failed Set only costs the next request a read.
		_ = s.cache.Set(ctx, key, facts, pageTTL)
	}
	return facts, nil
}

// readPage loads the settings, the template's words and the store's name in
// one transaction.
func (s *Service) readPage(ctx context.Context, tenant shared.TenantID) (PageFacts, error) {
	var facts PageFacts
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		sf, err := s.repo.Get(ctx, tenant)
		if err != nil {
			return fmt.Errorf("load storefront: %w", err)
		}
		t, err := s.template(ctx, sf.Template())
		if err != nil {
			return err
		}
		store, err := s.tenancy.StoreFacts(ctx)
		if err != nil {
			return fmt.Errorf("read store: %w", err)
		}
		facts = pageFacts(sf, t, store)
		return nil
	})
	return facts, err
}

// pageFacts builds the page's facts. The PIX key is not among them, and a
// page not yet published shows no sections, filter or information.
func pageFacts(sf *portal.Storefront, t portal.Template, store StoreFacts) PageFacts {
	f := PageFacts{
		Published: sf.Published(), Name: store.Name, Words: t.Words, Colour: sf.Colour(),
		Logo: photoID(sf, portal.SlotLogo), Cover: photoID(sf, portal.SlotCover), WhatsAppPhone: store.WhatsAppPhone,
	}
	// A key the registry no longer has, or that no longer fits the niche,
	// reads as Padrão (ADR 0036, reading is lenient).
	key, styled := sf.Presentation()
	f.PresentationKey = key
	// The theme and the header show on "Loja em preparação" too, so the
	// store looks like itself; the header's links wait for the page
	// (ADR 0037, API).
	if th := sf.Theme(); !th.IsZero() {
		f.Theme = &th
	}
	f.Header = pageHeader(sf.Header(), f.Published)
	if f.Published {
		publishedFacts(&f, sf, t, store, styled)
	}
	return f
}

// publishedFacts adds to f what only a published page shows.
func publishedFacts(f *PageFacts, sf *portal.Storefront, t portal.Template, store StoreFacts, styled bool) {
	sections, info := sf.Sections(), sf.Info()
	f.Sections, f.Info = &sections, &info
	if id, ok := sf.Filter(); ok {
		f.Filter = &PageFilter{AttributeID: id, Question: t.Words.FitsQuestion}
	}
	if styled {
		f.Hero = pageHero(sf.Hero())
	}
	f.Strip = pageStrip(sf.Strip())
	if d := sf.CatalogDisplay(); !d.IsZero() {
		f.CatalogDisplay = &d
	}
	photo := photoID(sf, portal.SlotFooter)
	f.Footer = pageFooter(sf.Footer(), info, store.WhatsAppPhone != "", photo != nil)
	if f.Footer != nil && f.Footer.Image != nil {
		f.FooterImage = photo
	}
}

// pageHero is the stored hero as the page facts carry it.
func pageHero(h portal.Hero) *PageHero {
	out := &PageHero{Title: h.Title, Text: h.Text, CTA: h.CTA, Label: h.Label, Shade: h.Shade, Panel: h.Panel}
	out.Focal = focalView(h.Focal)
	return out
}

func focalView(f *portal.FocalPoint) *FocalPointView {
	if f == nil {
		return nil
	}
	return &FocalPointView{X: f.X, Y: f.Y}
}

// photoID returns the id of the photo in slot, nil for none. A stored key
// was checked when the storefront was restored, so it always parses.
func photoID(sf *portal.Storefront, slot portal.PhotoSlot) *shared.PhotoID {
	key, ok := sf.PhotoKey(slot)
	if !ok {
		return nil
	}
	id, err := portal.ParsePortalPhotoKey(key, sf.Tenant(), slot)
	if err != nil {
		return nil
	}
	return &id
}

// withFilterField fills the filter's name and values from the catalog.
func (s *Service) withFilterField(ctx context.Context, facts PageFacts) (PageFacts, error) {
	if facts.Filter == nil {
		return facts, nil
	}
	field, err := s.catalog.Field(ctx, facts.Filter.AttributeID)
	if errors.Is(err, shared.ErrNotFound) {
		facts.Filter = nil // the field was deleted since the page was saved
		return facts, nil
	}
	if err != nil {
		return PageFacts{}, fmt.Errorf("read filter field: %w", err)
	}
	filled := *facts.Filter
	filled.Name, filled.Values = field.Name, slices.Clone(field.Values)
	facts.Filter = &filled
	return facts, nil
}

// Pix returns the store's PIX key, the zero key when it has none. It reads
// the repository every time: a key the owner removed must stop showing at
// once, and no cache holds one.
func (s *Service) Pix(ctx context.Context) (portal.PixKey, error) {
	tenant, err := tenantOf(ctx)
	if err != nil {
		return portal.PixKey{}, err
	}
	var key portal.PixKey
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		sf, err := s.repo.Get(ctx, tenant)
		if err != nil {
			return fmt.Errorf("load storefront: %w", err)
		}
		key = sf.Pix()
		return nil
	})
	return key, err
}

// Photo returns the storage key of the store's logo, cover or shown footer
// photo with this id, from the cached page, so a request costs no query.
// Anything else, an unknown id or another store's, is
// catalog.ErrPhotoNotFound: the same answer for every photo that is not the
// store's branding (ADR 0033).
func (s *Service) Photo(ctx context.Context, id shared.PhotoID) (string, error) {
	facts, err := s.cachedPage(ctx)
	if err != nil {
		return "", err
	}
	// cachedPage accepted the scope, so it has a tenant.
	tenant := appshared.ScopeFrom(ctx).TenantID
	photos := map[portal.PhotoSlot]*shared.PhotoID{
		portal.SlotLogo: facts.Logo, portal.SlotCover: facts.Cover, portal.SlotFooter: facts.FooterImage,
	}
	for slot, photo := range photos {
		if photo != nil && *photo == id {
			return portal.PortalPhotoKey(tenant, slot, id), nil
		}
	}
	return "", fmt.Errorf("store photo %s: %w", id, catalog.ErrPhotoNotFound)
}

// Stores returns the name, slug and logo of each store in ids that the
// client account has an order with, for Minhas encomendas. It needs a
// client account (authz.RequireClient) and returns the stores in the order
// of ids, each once; a store the account has no order with is left out, as
// the database's client policy shows it nothing (ADR 0033).
func (s *Service) Stores(ctx context.Context, ids []shared.TenantID) ([]ClientStore, error) {
	if _, err := authz.RequireClient(ctx); err != nil {
		return nil, err
	}
	ids = distinctTenants(ids)
	if len(ids) == 0 {
		return []ClientStore{}, nil
	}
	var stores []StoreIdentity
	var logos map[shared.TenantID]string
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		if stores, err = s.tenancy.Stores(ctx, ids); err != nil {
			return fmt.Errorf("read stores: %w", err)
		}
		if logos, err = s.repo.Logos(ctx, ids); err != nil {
			return fmt.Errorf("read logos: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.clientStores(ctx, ids, stores, logos)
}

func (s *Service) clientStores(ctx context.Context, ids []shared.TenantID, stores []StoreIdentity, logos map[shared.TenantID]string) ([]ClientStore, error) {
	out := make([]ClientStore, 0, len(stores))
	for _, id := range ids {
		i := slices.IndexFunc(stores, func(st StoreIdentity) bool { return st.Tenant == id })
		if i < 0 {
			continue
		}
		cs := ClientStore{Tenant: id, Slug: stores[i].Slug, Name: stores[i].Name}
		// The key comes from a client view; only this store's own logo is
		// signed, as app/order's client views check it too.
		if key, ok := logos[id]; ok && validLogo(key, id) {
			url, expires, err := s.photos.SignGet(ctx, key, clientPhotoTTL)
			if err != nil {
				return nil, fmt.Errorf("sign logo: %w", err)
			}
			cs.Logo = &SignedPhoto{URL: url, ExpiresAt: expires}
		}
		out = append(out, cs)
	}
	return out, nil
}

// distinctTenants drops the zero id and repeats, keeping the first order.
func distinctTenants(ids []shared.TenantID) []shared.TenantID {
	seen := make(map[shared.TenantID]bool, len(ids))
	out := make([]shared.TenantID, 0, len(ids))
	for _, id := range ids {
		if !id.IsZero() && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// validLogo reports whether key is tenant's own logo key.
func validLogo(key string, tenant shared.TenantID) bool {
	_, err := portal.ParsePortalPhotoKey(key, tenant, portal.SlotLogo)
	return err == nil
}
