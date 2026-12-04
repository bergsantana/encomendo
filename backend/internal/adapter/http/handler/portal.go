package handler

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/app/storefront"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// WhatsAppLinks builds wa.me links (adapter/notify.WhatsAppLinks): the one
// builder every link of the API goes through. Nothing is sent.
type WhatsAppLinks interface {
	Link(phone, text string) (string, error)
}

// PublicCatalog is what the builder's preview reads of the catalog:
// published data, the same the store page shows (appcatalog.StoreQueries),
// and a signed read URL for each of its photos, since the store page's photo
// path only works on a store host (appcatalog.Service.PreviewPhotoURLs).
type PublicCatalog interface {
	PublicCatalog(ctx context.Context) (appcatalog.StoreCatalog, error)
	PreviewPhotoURLs(ctx context.Context, ids []shared.PhotoID) (map[shared.PhotoID]string, error)
}

// OnlineStatus says whether the store takes online payments
// (app/charge's Status). It is nil while ASAAS_ENABLED is off, and the
// builder then reads false.
type OnlineStatus interface {
	Status(ctx context.Context) (appcharge.StatusView, error)
}

// PortalDeps is what the portal handlers need.
type PortalDeps struct {
	UseCases apportal.UseCases
	// Pages and Catalog feed the preview with what the store page itself
	// reads, so it shows the same published data in a staff scope.
	Pages   apportal.ForStorefront
	Catalog PublicCatalog
	Links   WhatsAppLinks
	Limiter ratelimit.Limiter
	Origins dto.StoreOrigins
	Log     *slog.Logger
	// Online, when set, tells the editor whether the store's Asaas account
	// is approved ("Com a conta do Asaas aprovada, a página da loja mostra o
	// Pix do Asaas e não esta chave").
	Online OnlineStatus
	// PrivacyNotice is META_ENABLED: the preview then shows the
	// "Privacidade" link at the foot, published or not, but never the
	// measuring notice (ADR 0043, phase 4).
	PrivacyNotice bool
}

// Portal serves the page builder, /api/v1/admin/portal, and the niche
// words, /api/v1/admin/store-words. The router puts authn and the
// suspended-store check in front; the use cases authorize (portal:write,
// owner and admin; the words, every staff role).
type Portal struct {
	uc      apportal.UseCases
	pages   apportal.ForStorefront
	catalog PublicCatalog
	links   WhatsAppLinks
	limiter ratelimit.Limiter
	origins dto.StoreOrigins
	log     *slog.Logger
	online  OnlineStatus
	privacy bool
}

// NewPortal returns the portal handlers, or an error when a dependency is
// missing.
func NewPortal(d PortalDeps) (*Portal, error) {
	if d.UseCases == nil || d.Pages == nil || d.Catalog == nil || d.Links == nil || d.Limiter == nil || d.Log == nil || d.Origins.Template == "" {
		return nil, errors.New("handler: the portal handlers need use cases, the store page reads, a link builder, a limiter, the store origins and a logger")
	}
	return &Portal{
		uc: d.UseCases, pages: d.Pages, catalog: d.Catalog, links: d.Links, limiter: d.Limiter, origins: d.Origins, log: d.Log, online: d.Online,
		privacy: d.PrivacyNotice,
	}, nil
}

// storefront answers a builder call with the settings, or the error.
func (p *Portal) storefront(w http.ResponseWriter, r *http.Request, v apportal.StorefrontView, err error) {
	reply(w, r, p.log, http.StatusOK, err, func() any {
		out := p.origins.NewStorefront(v)
		out.OnlinePaymentApproved = p.approved(r)
		return out
	})
}

// approved reports whether the store takes online payments. A status that
// cannot be read is false: the editor then keeps the PIX key's own text.
func (p *Portal) approved(r *http.Request) bool {
	if p.online == nil {
		return false
	}
	st, err := p.online.Status(r.Context())
	return err == nil && st.Approved
}

// Get is GET /api/v1/admin/portal.
func (p *Portal) Get(w http.ResponseWriter, r *http.Request) {
	v, err := p.uc.Storefront(r.Context())
	p.storefront(w, r, v, err)
}

// Templates is GET /api/v1/admin/portal/templates.
func (p *Portal) Templates(w http.ResponseWriter, r *http.Request) {
	v, err := p.uc.Templates(r.Context())
	reply(w, r, p.log, http.StatusOK, err, func() any { return dto.NewTemplateList(v) })
}

// UseTemplate is PUT /api/v1/admin/portal/template ("Usar este modelo").
func (p *Portal) UseTemplate(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, p.log, dto.UseTemplateRequest.Input)
	if !ok {
		return
	}
	v, err := p.uc.UseTemplate(r.Context(), in)
	reply(w, r, p.log, http.StatusOK, err, func() any {
		out := p.origins.NewTemplateApplied(v)
		out.Storefront.OnlinePaymentApproved = p.approved(r)
		return out
	})
}

// SaveLook is PUT /api/v1/admin/portal/look ("Cor da loja").
func (p *Portal) SaveLook(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, p.log, dto.PortalLookRequest.Input)
	if !ok {
		return
	}
	v, err := p.uc.SaveLook(r.Context(), in)
	p.storefront(w, r, v, err)
}

// SaveSections is PUT /api/v1/admin/portal/sections.
func (p *Portal) SaveSections(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, p.log, dto.PortalSectionsRequest.Input)
	if !ok {
		return
	}
	v, err := p.uc.SaveSections(r.Context(), in)
	p.storefront(w, r, v, err)
}

// SaveInfo is PUT /api/v1/admin/portal/info.
func (p *Portal) SaveInfo(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, p.log, dto.PortalInfoRequest.Input)
	if !ok {
		return
	}
	v, err := p.uc.SaveInfo(r.Context(), in)
	p.storefront(w, r, v, err)
}

// SavePix is PUT /api/v1/admin/portal/pix: a null pix removes the key.
func (p *Portal) SavePix(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, p.log, dto.PortalPixRequest.Input)
	if !ok {
		return
	}
	v, err := p.uc.SavePix(r.Context(), in)
	p.storefront(w, r, v, err)
}

// RequestPhotoUpload is POST /api/v1/admin/portal/photo-uploads: 201 with
// the signed upload of the logo, the cover or the footer photo. It counts
// against the same per-user and per-store limits as the catalog's, for a
// caller who may write the page (every URL is reusable for its whole life
// and storage is billed, ADR 0021).
func (p *Portal) RequestPhotoUpload(w http.ResponseWriter, r *http.Request) {
	in, ok := decode(w, r, p.log, dto.PortalPhotoUploadRequest.Input)
	if !ok {
		return
	}
	if !p.allowUpload(w, r) {
		return
	}
	v, err := p.uc.RequestPhotoUpload(r.Context(), in.Slot, in.Request)
	reply(w, r, p.log, http.StatusCreated, err, func() any { return dto.NewPortalUpload(v) })
}

func (p *Portal) allowUpload(w http.ResponseWriter, r *http.Request) bool {
	who, err := authz.Require(r.Context(), identity.PermPortalWrite)
	if err != nil {
		return true // the use case refuses the call; a refused caller spends no budget
	}
	for _, c := range []struct {
		rule  ratelimit.Rule
		value string
	}{
		{ratelimit.PhotoUploadByUser, who.UserID().String()},
		{ratelimit.PhotoUploadByStore, who.TenantID().String()},
	} {
		if ok, wait := p.limiter.Allow(r.Context(), c.rule.Key(c.value), c.rule.Limit, c.rule.Window); !ok {
			respond.RateLimited(w, r, wait)
			return false
		}
	}
	return true
}

// SetPhoto is PUT /api/v1/admin/portal/photos/{slot}: confirms an uploaded
// logo, cover or footer photo, or removes it (key null). A slot that is none
// of them names no photo.
func (p *Portal) SetPhoto(w http.ResponseWriter, r *http.Request) {
	slot, err := portal.ParsePhotoSlot(r.PathValue("slot"))
	if err != nil {
		respond.Error(w, r, p.log, shared.ErrNotFound)
		return
	}
	in, ok := decode(w, r, p.log, func(req dto.PortalPhotoRequest) (apportal.PhotoInput, error) { return req.Input(slot) })
	if !ok {
		return
	}
	v, err := p.uc.SetPhoto(r.Context(), in)
	p.storefront(w, r, v, err)
}

// Publish is POST /api/v1/admin/portal/publish: 409 nothing_published when
// no item or kit is on the page.
func (p *Portal) Publish(w http.ResponseWriter, r *http.Request) {
	version, ok := decode(w, r, p.log, func(req dto.VersionRequest) (int, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := p.uc.Publish(r.Context(), version)
	p.storefront(w, r, v, err)
}

// Unpublish is POST /api/v1/admin/portal/unpublish ("Tirar do ar").
func (p *Portal) Unpublish(w http.ResponseWriter, r *http.Request) {
	version, ok := decode(w, r, p.log, func(req dto.VersionRequest) (int, error) { return req.Input() })
	if !ok {
		return
	}
	v, err := p.uc.Unpublish(r.Context(), version)
	p.storefront(w, r, v, err)
}

// Preview is GET /api/v1/admin/portal/preview: the store page's own page and
// catalog, as a staff scope reads them (published data only, published page
// or not). The sections, filter and information of an unpublished page are
// not in it, as on the store page; the builder merges its unsaved form over
// it. Item and kit photos are signed read URLs, not the store page's photo
// paths, which only work on a store host. It needs portal:write, which the page reads in a staff scope do not
// check, so the permission is deliberately asked of the builder's own read
// first (it is no use case of its own: it only composes two public reads).
func (p *Portal) Preview(w http.ResponseWriter, r *http.Request) {
	if _, err := p.uc.Storefront(r.Context()); err != nil {
		respond.Error(w, r, p.log, err)
		return
	}
	facts, err := p.pages.Page(r.Context())
	if err != nil {
		respond.Error(w, r, p.log, err)
		return
	}
	cat, err := p.catalog.PublicCatalog(r.Context())
	if err != nil {
		respond.Error(w, r, p.log, err)
		return
	}
	urls, err := p.catalog.PreviewPhotoURLs(r.Context(), dto.PreviewPhotoIDs(cat))
	reply(w, r, p.log, http.StatusOK, err, func() any {
		// "Consultar produto" as the store page builds it, so the preview
		// shows the same state for a product on request (ADR 0037).
		cat = storefront.WithInquiries(cat, func(text string) string {
			// A malformed or missing number leaves the link out, as on the page.
			u, _ := p.links.Link(facts.WhatsAppPhone, text)
			return u
		})
		// The foot's "Privacidade" link shows as on the store page; the
		// measuring notice never does, so MeasuresAds stays unset.
		page := storefront.PageView{PageFacts: facts, PrivacyNotice: p.privacy}
		if facts.WhatsAppPhone != "" {
			// A malformed stored number leaves the button out.
			page.WhatsAppURL, _ = p.links.Link(facts.WhatsAppPhone, storefront.StoreText)
		}
		return dto.StorePreview{Page: dto.NewStorePage(page), Catalog: dto.NewPreviewCatalog(cat, urls)}
	})
}

// Words is GET /api/v1/admin/store-words: the niche words of the template,
// for every staff screen.
func (p *Portal) Words(w http.ResponseWriter, r *http.Request) {
	v, err := p.uc.StoreWords(r.Context())
	reply(w, r, p.log, http.StatusOK, err, func() any { return dto.NewStoreWords(v) })
}
