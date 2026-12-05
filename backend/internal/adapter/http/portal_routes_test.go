package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// portalAdminPaths are the 13 milestone 7 admin operations: the page
// builder, the niche words and unlinking a client, with an id in every path
// parameter. "PUT /api/v1/admin/portal/pix" is gone with the PIX key (ADR
// 0048): TestRouter_PortalPixRouteIsGone.
var portalAdminPaths = []struct{ method, path string }{
	{"GET", "/api/v1/admin/portal"},
	{"GET", "/api/v1/admin/portal/templates"},
	{"PUT", "/api/v1/admin/portal/template"},
	{"PUT", "/api/v1/admin/portal/look"},
	{"PUT", "/api/v1/admin/portal/sections"},
	{"PUT", "/api/v1/admin/portal/info"},
	{"POST", "/api/v1/admin/portal/photo-uploads"},
	{"PUT", "/api/v1/admin/portal/photos/logo"},
	{"POST", "/api/v1/admin/portal/publish"},
	{"POST", "/api/v1/admin/portal/unpublish"},
	{"GET", "/api/v1/admin/portal/preview"},
	{"GET", "/api/v1/admin/store-words"},
	{"POST", "/api/v1/admin/orders/" + sampleID + "/unlink-client"},
}

// newPortalBody returns a body that passes the handler's checks for the
// route, so a request reaches its use case; "" for a route with no body.
func newPortalBody(method, path string) string {
	switch {
	case strings.HasSuffix(path, "/unlink-client"), strings.HasSuffix(path, "/publish"), strings.HasSuffix(path, "/unpublish"):
		return `{"version":1}`
	case method == "PUT" && strings.HasSuffix(path, "/portal/template"):
		return `{"key":"motos","version":1}`
	case method == "PUT" && strings.HasSuffix(path, "/portal/look"):
		return `{"colour":"azul","version":1}`
	case method == "PUT" && strings.HasSuffix(path, "/portal/sections"):
		return `{"sections":{"kits":true,"build":true,"tracking":true},"filterAttributeId":null,"version":1}`
	case method == "PUT" && strings.HasSuffix(path, "/portal/info"):
		return `{"info":{"extra":[]},"version":1}`
	case strings.HasSuffix(path, "/portal/photo-uploads"):
		return `{"slot":"logo","contentType":"image/png"}`
	case strings.HasSuffix(path, "/photos/logo"):
		return `{"key":null,"version":1}`
	}
	return ""
}

// portalReached is an apportal.UseCases that counts each call into n and
// refuses it with ErrForbidden, as every admin route may. The preview's
// reads count too.
type portalReached struct{ n *int }

var _ apportal.UseCases = portalReached{}

func (u portalReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u portalReached) Storefront(context.Context) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) Templates(context.Context) ([]apportal.TemplateView, error) {
	return nil, u.hit()
}

func (u portalReached) UseTemplate(context.Context, apportal.UseTemplateInput) (apportal.TemplateApplied, error) {
	return apportal.TemplateApplied{}, u.hit()
}

func (u portalReached) SaveLook(context.Context, apportal.LookInput) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) SaveSections(context.Context, apportal.SectionsInput) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) SaveInfo(context.Context, apportal.InfoInput) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) RequestPhotoUpload(context.Context, portal.PhotoSlot, apportal.UploadRequest) (apportal.UploadTicket, error) {
	return apportal.UploadTicket{}, u.hit()
}

func (u portalReached) SetPhoto(context.Context, apportal.PhotoInput) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) Publish(context.Context, int) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) Unpublish(context.Context, int) (apportal.StorefrontView, error) {
	return apportal.StorefrontView{}, u.hit()
}

func (u portalReached) StoreWords(context.Context) (portal.Words, error) {
	return portal.Words{}, u.hit()
}

// noPortalReads answers the store page's reads, which the preview calls only
// after the builder's own read allowed it.
type noPortalReads struct{}

func (noPortalReads) Page(context.Context) (apportal.PageFacts, error) {
	return apportal.PageFacts{}, nil
}

func (noPortalReads) Photo(context.Context, shared.PhotoID) (string, error) { return "", nil }

func (noPortalReads) PublicCatalog(context.Context) (appcatalog.StoreCatalog, error) {
	return appcatalog.StoreCatalog{}, nil
}

func (noPortalReads) PreviewPhotoURLs(context.Context, []shared.PhotoID) (map[shared.PhotoID]string, error) {
	return map[shared.PhotoID]string{}, nil
}

type noLinks struct{}

func (noLinks) Link(string, string) (string, error) { return "", nil }

func portalHandler(t *testing.T, n *int) *handler.Portal {
	t.Helper()
	p, err := handler.NewPortal(handler.PortalDeps{
		UseCases: portalReached{n: n}, Pages: noPortalReads{}, Catalog: noPortalReads{}, Links: noLinks{},
		Limiter: &countingLimiter{}, Origins: dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"},
		Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The PIX key is removed (ADR 0048 choice L): its route answers 404 to
// staff and reaches no use case.
func TestRouter_PortalPixRouteIsGone(t *testing.T) {
	t.Parallel()
	uc := &tenancyReached{}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("PUT", "/api/v1/admin/portal/pix", strings.NewReader(`{"pix":null,"version":1}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer staff")
	adminRouter(t, uc).ServeHTTP(rec, r)
	if rec.Code != http.StatusNotFound || uc.calls != 0 {
		t.Errorf("PUT /api/v1/admin/portal/pix = %d with %d use-case calls, want 404 and none", rec.Code, uc.calls)
	}
}
