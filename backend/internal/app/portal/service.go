package portal

import (
	"context"
	"errors"
	"fmt"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// adminPhotoTTL is how long the signed URL of a logo or cover in the builder
// works; the screen reads it again after StorefrontView's ExpiresAt.
const adminPhotoTTL = time.Hour

// Deps are the Service's ports. Every one is required.
type Deps struct {
	Repo      Repository
	Catalog   Catalog
	Tenancy   Tenancy
	Workflows Workflows
	Photos    PhotoStore
	Cache     appshared.Cache
	Tx        appshared.TxManager
	Clock     appshared.Clock
	IDs       appshared.IDGenerator
	Events    appshared.EventPublisher
}

// Service implements UseCases, ForStorefront and ForClients.
type Service struct {
	repo      Repository
	catalog   Catalog
	tenancy   Tenancy
	workflows Workflows
	photos    PhotoStore
	cache     appshared.Cache
	tx        appshared.TxManager
	clock     appshared.Clock
	ids       appshared.IDGenerator
	events    appshared.EventPublisher
}

var (
	_ UseCases      = (*Service)(nil)
	_ ForStorefront = (*Service)(nil)
	_ ForClients    = (*Service)(nil)
)

// NewService returns a Service over d.
func NewService(d Deps) *Service {
	return &Service{
		repo: d.Repo, catalog: d.Catalog, tenancy: d.Tenancy, workflows: d.Workflows, photos: d.Photos,
		cache: d.Cache, tx: d.Tx, clock: d.Clock, ids: d.IDs, events: d.Events,
	}
}

// writer authorizes a portal builder call: portal:write, owner and admin.
func writer(ctx context.Context) (shared.Principal, error) {
	return authz.Require(ctx, identity.PermPortalWrite)
}

// portalKey is a key under t:{tenant}:portal, the prefix every portal write
// drops.
func portalKey(tenant shared.TenantID, parts ...string) (appshared.Key, error) {
	return appshared.TenantKey(tenant, append([]string{"portal"}, parts...)...)
}

// invalidate drops the store's cached portal reads after a write commits.
func (s *Service) invalidate(ctx context.Context, tenant shared.TenantID) {
	key, err := portalKey(tenant)
	if err != nil {
		return // the tenant comes from a verified principal; a bad key is unreachable
	}
	// A cache that is down must not fail a write that committed; the entry
	// expires in 5 minutes anyway (backend/CLAUDE.md, Redis), and the
	// adapter logs the failure.
	_ = s.cache.DeleteByPrefix(ctx, key)
}

// change runs one builder write: authorize, load the settings, check the
// version, let apply change them, save, and build the view, all in one
// transaction, then drop the cached page.
func (s *Service) change(ctx context.Context, version int, apply func(context.Context, *portal.Storefront) error) (StorefrontView, error) {
	by, err := writer(ctx)
	if err != nil {
		return StorefrontView{}, err
	}
	return s.mutate(ctx, by.TenantID(), version, apply, nil)
}

// mutate is change after authorization. after, when set, runs in the same
// transaction once the settings are saved: the photo promotion, which must
// fail the save and not the other way round.
func (s *Service) mutate(
	ctx context.Context, tenant shared.TenantID, version int,
	apply func(context.Context, *portal.Storefront) error, after func(context.Context) error,
) (StorefrontView, error) {
	var out StorefrontView
	err := s.tx.WithinTx(ctx, func(ctx context.Context) error {
		sf, err := s.repo.Get(ctx, tenant)
		if err != nil {
			return fmt.Errorf("load storefront: %w", err)
		}
		if err := sf.CheckVersion(version); err != nil {
			return err
		}
		if err := apply(ctx, sf); err != nil {
			return err
		}
		next, err := s.repo.Save(ctx, sf) // optimistic lock on version
		if err != nil {
			return fmt.Errorf("save storefront: %w", err)
		}
		if after != nil {
			if err := after(ctx); err != nil {
				return err
			}
		}
		out, err = s.view(ctx, sf, next)
		return err
	})
	if err != nil {
		return StorefrontView{}, err
	}
	s.invalidate(ctx, tenant)
	return out, nil
}

// view builds the builder's view of sf, saved at version. It runs inside a
// transaction: it reads the template's name.
func (s *Service) view(ctx context.Context, sf *portal.Storefront, version int) (StorefrontView, error) {
	t, err := s.template(ctx, sf.Template())
	if err != nil {
		return StorefrontView{}, err
	}
	facts, err := s.tenancy.StoreFacts(ctx)
	if err != nil {
		return StorefrontView{}, fmt.Errorf("read store: %w", err)
	}
	v := StorefrontView{
		Template: TemplateRef{Key: t.Key, Name: t.Name}, Colour: sf.Colour(), Sections: sf.Sections(),
		Info: sf.Info(), Slug: facts.Slug, Version: version,
	}
	v.Filter, _ = sf.Filter()
	v.Presentation, _ = sf.Presentation()
	v.Hero = sf.Hero()
	v.Theme, v.Header, v.Strip = sf.Theme(), sf.Header(), sf.Strip()
	v.CatalogDisplay, v.Footer = sf.CatalogDisplay(), sf.Footer()
	if p := sf.Pix(); !p.Zero() {
		v.Pix = &p
	}
	if at, ok := sf.PublishedAt(); ok {
		v.Published, v.PublishedAt = true, &at
	}
	if v.Logo, err = s.signed(ctx, sf, portal.SlotLogo); err != nil {
		return StorefrontView{}, err
	}
	if v.Cover, err = s.signed(ctx, sf, portal.SlotCover); err != nil {
		return StorefrontView{}, err
	}
	if v.FooterImage, err = s.signed(ctx, sf, portal.SlotFooter); err != nil {
		return StorefrontView{}, err
	}
	return v, nil
}

// signed signs a read URL for the photo in slot, nil when there is none.
func (s *Service) signed(ctx context.Context, sf *portal.Storefront, slot portal.PhotoSlot) (*SignedPhoto, error) {
	key, ok := sf.PhotoKey(slot)
	if !ok {
		return nil, nil
	}
	url, expires, err := s.photos.SignGet(ctx, key, adminPhotoTTL)
	if err != nil {
		return nil, fmt.Errorf("sign %s photo: %w", slot, err)
	}
	return &SignedPhoto{URL: url, ExpiresAt: expires}, nil
}

// template reads a template. Genérico, which every store starts on, falls
// back to its built-in words when its row is missing, so a store never loses
// its page to an unseeded database; any other missing key is the error.
func (s *Service) template(ctx context.Context, key portal.TemplateKey) (portal.Template, error) {
	t, err := s.repo.Template(ctx, key)
	if errors.Is(err, portal.ErrTemplateNotFound) && key == portal.GenericKey {
		return portal.Template{Key: portal.GenericKey, Name: "Genérico", Words: portal.GenericWords()}, nil
	}
	if err != nil {
		return portal.Template{}, fmt.Errorf("read template %s: %w", key, err)
	}
	return t, nil
}

// Storefront returns the settings, the defaults of a store that never saved
// its page, with the version to send back on the next write.
func (s *Service) Storefront(ctx context.Context) (StorefrontView, error) {
	by, err := writer(ctx)
	if err != nil {
		return StorefrontView{}, err
	}
	var out StorefrontView
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		sf, err := s.repo.Get(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("load storefront: %w", err)
		}
		out, err = s.view(ctx, sf, sf.Version())
		return err
	})
	return out, err
}

// SaveLook sets the brand colour and, when the input carries them, the page
// style, the hero, the theme, the header, the strip and the footer: nil
// keeps the stored value, a pointer to the zero value clears it. It returns
// one ValidationError that lists every invalid field ("colour",
// "presentationKey", "hero.title", "theme.colours.text", "header.links[0].label",
// "strip.items[1].url", "footer.phone" …), and shared.ErrVersionConflict.
// Nothing is saved unless every part is valid.
//
// Product rule: the look is a visual change only (ADR 0036, ADR 0037). It
// is one versioned write that never goes through UseTemplate, so it touches
// no catalog data, niche or workflow, and it publishes no event: the audit
// trigger records the change.
func (s *Service) SaveLook(ctx context.Context, in LookInput) (StorefrontView, error) {
	return s.change(ctx, in.Version, func(_ context.Context, sf *portal.Storefront) error {
		return applyLook(sf, in)
	})
}

// applyLook sets every part of in that is present on sf and merges their
// ValidationErrors.
func applyLook(sf *portal.Storefront, in LookInput) error {
	errs := []error{sf.SetLook(in.Colour)}
	if in.Presentation != nil {
		errs = append(errs, sf.SetPresentation(*in.Presentation))
	}
	if in.Hero != nil {
		errs = append(errs, sf.SetHero(*in.Hero))
	}
	if in.Theme != nil {
		errs = append(errs, sf.SetTheme(*in.Theme))
	}
	if in.Header != nil {
		errs = append(errs, sf.SetHeader(*in.Header))
	}
	if in.Strip != nil {
		errs = append(errs, sf.SetStrip(*in.Strip))
	}
	if in.Footer != nil {
		errs = append(errs, sf.SetFooter(*in.Footer))
	}
	return shared.MergeValidation(errs...)
}

// SaveSections sets which blocks the page shows, its filter and, when the
// input carries it, the price display ("Catálogo" saves them in one write,
// ADR 0037). Kits prontos or Monte o seu must stay on (a ValidationError on
// "sections"), the filter, when set, must be one of the store's item fields
// (a ValidationError on "filterAttributeId"), and the display's priority
// must be known ("catalogDisplay.priority"). Nothing is saved unless all
// are valid.
func (s *Service) SaveSections(ctx context.Context, in SectionsInput) (StorefrontView, error) {
	return s.change(ctx, in.Version, func(ctx context.Context, sf *portal.Storefront) error {
		filterErr, err := s.checkFilter(ctx, in.Filter)
		if err != nil {
			return err
		}
		errs := []error{in.Sections.Validate(), filterErr}
		if in.CatalogDisplay != nil {
			errs = append(errs, sf.SetCatalogDisplay(*in.CatalogDisplay))
		}
		if err := shared.MergeValidation(errs...); err != nil {
			return err
		}
		return sf.SetSections(in.Sections, in.Filter)
	})
}

// checkFilter returns a ValidationError on "filterAttributeId" when filter
// is set and is not one of the store's item fields, and an error of its own
// when the catalog cannot answer.
func (s *Service) checkFilter(ctx context.Context, filter shared.AttributeID) (invalid, failed error) {
	if filter.IsZero() {
		return nil, nil
	}
	_, err := s.catalog.Field(ctx, filter)
	switch {
	case errors.Is(err, shared.ErrNotFound):
		return shared.NewValidationError(shared.FieldError{Field: fieldFilter, Message: msgFilterField}), nil
	case err != nil:
		return nil, fmt.Errorf("read filter field: %w", err)
	}
	return nil, nil
}

// SaveInfo replaces the information block; the ValidationError of
// portal.NormalizeInfo names the field, such as "info.extra[1].title".
func (s *Service) SaveInfo(ctx context.Context, in InfoInput) (StorefrontView, error) {
	return s.change(ctx, in.Version, func(_ context.Context, sf *portal.Storefront) error {
		return sf.SetInfo(in.Info)
	})
}

// PixChanged is the audit event of a PIX key saved or removed. It carries
// who and whether, never the key itself: the outbox is no place for it
// (docs/api/openapi.yaml, saveStorefrontPix: audited).
type PixChanged struct {
	By      shared.UserID `json:"by"`
	Removed bool          `json:"removed"`
}

// EventName is the stable name consumers select on.
func (PixChanged) EventName() string { return "portal.pix_changed" }

// SavePix sets the PIX key, normalized, or removes it when in.Pix is nil.
// The change is published as a PixChanged event in the same transaction. It
// returns the ValidationError of portal.ParsePixKey ("pix.key", "pix.kind").
func (s *Service) SavePix(ctx context.Context, in PixInput) (StorefrontView, error) {
	by, err := writer(ctx)
	if err != nil {
		return StorefrontView{}, err
	}
	var key portal.PixKey
	if in.Pix != nil {
		if key, err = portal.ParsePixKey(in.Pix.Kind, in.Pix.Key, in.Pix.Receiver); err != nil {
			return StorefrontView{}, err
		}
	}
	apply := func(ctx context.Context, sf *portal.Storefront) error {
		if err := sf.SetPix(key); err != nil {
			return err
		}
		return s.events.Publish(ctx, PixChanged{By: by.UserID(), Removed: key.Zero()})
	}
	return s.mutate(ctx, by.TenantID(), in.Version, apply, nil)
}

// Publish opens the page to the public. It returns
// portal.ErrNothingPublished (409 nothing_published) while the catalog has
// no published item or kit that is not archived.
func (s *Service) Publish(ctx context.Context, version int) (StorefrontView, error) {
	return s.change(ctx, version, func(ctx context.Context, sf *portal.Storefront) error {
		has, err := s.catalog.HasPublished(ctx)
		if err != nil {
			return fmt.Errorf("check the catalog: %w", err)
		}
		return sf.Publish(s.clock.Now(), has)
	})
}

// Unpublish takes the page offline: "Loja em preparação". Tracking links
// keep working (ADR 0033).
func (s *Service) Unpublish(ctx context.Context, version int) (StorefrontView, error) {
	return s.change(ctx, version, func(_ context.Context, sf *portal.Storefront) error {
		sf.Unpublish()
		return nil
	})
}

// StoreWords returns the niche words of the store's template. It needs
// order:read, which every staff role has: the apps use the words in every
// screen. A store with no template row gets Genérico's.
func (s *Service) StoreWords(ctx context.Context) (portal.Words, error) {
	by, err := authz.Require(ctx, identity.PermOrderRead)
	if err != nil {
		return portal.Words{}, err
	}
	var words portal.Words
	err = s.tx.WithinTx(ctx, func(ctx context.Context) error {
		sf, err := s.repo.Get(ctx, by.TenantID())
		if err != nil {
			return fmt.Errorf("load storefront: %w", err)
		}
		t, err := s.template(ctx, sf.Template())
		if err != nil {
			return err
		}
		words = t.Words
		return nil
	})
	return words, err
}

// pt-BR messages, from docs/product/design-document.md (Página da loja).
const (
	fieldFilter    = "filterAttributeId"
	msgFilterField = "Escolha um campo do catálogo."
)
