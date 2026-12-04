package handler_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler/dto"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	apportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// portalCases is a fake apportal.UseCases. Every call counts and records
// its input, and answers the fixtures, or err.
type portalCases struct {
	mu    sync.Mutex
	err   error
	calls int
	got   any
}

var _ apportal.UseCases = (*portalCases)(nil)

func (u *portalCases) record(in any) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.calls++
	u.got = in
}

func ptView() apportal.StorefrontView {
	at := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	pix := portal.PixKey{Kind: portal.PixEmail, Value: "loja@altarpm.com.br", Receiver: "Alta RPM"}
	return apportal.StorefrontView{
		Template: apportal.TemplateRef{Key: "motos", Name: "Motos"}, Colour: portal.Azul,
		Logo:     &apportal.SignedPhoto{URL: "https://files.example/logo?sig=1", ExpiresAt: at.Add(time.Hour)},
		Sections: portal.Sections{Kits: true, Build: true, Tracking: true}, Filter: spField,
		Info: portal.Info{Description: "Peças.", Extra: []portal.InfoField{{Title: "Garantia", Text: "90 dias"}}},
		Pix:  &pix, Published: true, PublishedAt: &at, Slug: "altarpm", Version: 4,
		Presentation: portal.MotosSport, Hero: portal.Hero{Title: "Alta RPM", CTA: portal.CTAFit, Focal: &portal.FocalPoint{X: 20, Y: 40}},
	}
}

func ptWorkflow() *apportal.WorkflowRefView {
	return &apportal.WorkflowRefView{
		ID: orWorkflow, Version: 1, Name: "Encomenda com montagem",
		Statuses: []apportal.StatusView{{Key: "aguardando", Label: "Aguardando sinal", ClientLabel: "Aguardando o sinal", Phase: workflow.PhaseAwaitingDeposit}},
	}
}

func (u *portalCases) Storefront(context.Context) (apportal.StorefrontView, error) {
	u.record(nil)
	return ptView(), u.err
}

func (u *portalCases) Templates(context.Context) ([]apportal.TemplateView, error) {
	u.record(nil)
	return []apportal.TemplateView{
		{Key: "generico", Name: "Genérico", Words: portal.GenericWords()},
		{
			Key: "motos", Name: "Motos", Words: portal.Words{Item: "peça", Items: "Peças", Assembly: "Montagem", Fits: "Moto", FitsQuestion: "Qual a sua moto?"},
			Categories: []string{"Bancos"}, Field: &portal.TemplateField{Name: "Moto", Values: []string{"CG 160"}}, SuggestedWorkflow: ptWorkflow(),
			Presentations: []apportal.PresentationView{{Key: portal.MotosCruiser1, Name: "Custom"}, {Key: portal.MotosSport, Name: "Esportiva"}},
		},
	}, u.err
}

func (u *portalCases) UseTemplate(_ context.Context, in apportal.UseTemplateInput) (apportal.TemplateApplied, error) {
	u.record(in)
	return apportal.TemplateApplied{Storefront: ptView(), SuggestedWorkflow: ptWorkflow(), PresentationReset: true}, u.err
}

func (u *portalCases) SaveLook(_ context.Context, in apportal.LookInput) (apportal.StorefrontView, error) {
	u.record(in)
	return ptView(), u.err
}

func (u *portalCases) SaveSections(_ context.Context, in apportal.SectionsInput) (apportal.StorefrontView, error) {
	u.record(in)
	return ptView(), u.err
}

func (u *portalCases) SaveInfo(_ context.Context, in apportal.InfoInput) (apportal.StorefrontView, error) {
	u.record(in)
	return ptView(), u.err
}

func (u *portalCases) SavePix(_ context.Context, in apportal.PixInput) (apportal.StorefrontView, error) {
	u.record(in)
	return ptView(), u.err
}

func (u *portalCases) RequestPhotoUpload(_ context.Context, slot portal.PhotoSlot, in apportal.UploadRequest) (apportal.UploadTicket, error) {
	u.record([]any{slot, in})
	return apportal.UploadTicket{
		Key: "uploads/t/x/1", URL: "https://files.example/up", Method: "PUT", Headers: map[string]string{"Content-Type": in.ContentType},
		ExpiresAt: time.Date(2026, 11, 28, 12, 15, 0, 0, time.UTC),
	}, u.err
}

func (u *portalCases) SetPhoto(_ context.Context, in apportal.PhotoInput) (apportal.StorefrontView, error) {
	u.record(in)
	return ptView(), u.err
}

func (u *portalCases) Publish(_ context.Context, v int) (apportal.StorefrontView, error) {
	u.record(v)
	return ptView(), u.err
}

func (u *portalCases) Unpublish(_ context.Context, v int) (apportal.StorefrontView, error) {
	u.record(v)
	return ptView(), u.err
}

func (u *portalCases) StoreWords(context.Context) (portal.Words, error) {
	u.record(nil)
	return portal.GenericWords(), u.err
}

// ptReads is the store page's reads, as the preview calls them.
type ptReads struct{}

func (ptReads) Page(context.Context) (apportal.PageFacts, error) {
	logo := spPhoto
	return apportal.PageFacts{
		Published: true, Name: "Alta RPM", Words: portal.GenericWords(), Colour: portal.Azul, Logo: &logo, WhatsAppPhone: "5592999990000",
		PresentationKey: portal.MotosSport, Hero: &apportal.PageHero{CTA: portal.CTAKits},
	}, nil
}

func (ptReads) Pix(context.Context) (portal.PixKey, error) { return portal.PixKey{}, nil }

func (ptReads) Photo(context.Context, shared.PhotoID) (string, error) { return "", nil }

func (ptReads) PublicCatalog(context.Context) (appcatalog.StoreCatalog, error) {
	c, err := (&storeCases{}).Catalog(context.Background(), shared.AttributeValueID{})
	// One product on request, as the catalog sends it: no price, no link yet.
	c.Items = append(c.Items, appcatalog.StoreItem{ID: shared.ItemID(ctID(312)), Name: "Escape sob medida", PriceOnRequest: true, ReadyDays: 10})
	return c, err
}

// PreviewPhotoURLs signs every photo it is asked for, as the use case does
// for a published one.
func (ptReads) PreviewPhotoURLs(_ context.Context, ids []shared.PhotoID) (map[shared.PhotoID]string, error) {
	out := make(map[shared.PhotoID]string, len(ids))
	for _, id := range ids {
		out[id] = "https://signed.test/photos/" + id.String() + "?sig=abc"
	}
	return out, nil
}

type ptLinks struct{}

func (ptLinks) Link(phone, text string) (string, error) {
	return "https://wa.me/" + phone + "?text=x", nil
}

func ptCall(t *testing.T, uc apportal.UseCases, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return ptCallOnline(t, uc, nil, method, path, body)
}

// ptOnline is an OnlineStatus with a fixed answer.
type ptOnline struct {
	approved bool
	err      error
}

func (o ptOnline) Status(context.Context) (appcharge.StatusView, error) {
	return appcharge.StatusView{Approved: o.approved}, o.err
}

// ptCallOnline is ptCall for a store whose payment status is online (nil
// while ASAAS_ENABLED is off).
func ptCallOnline(t *testing.T, uc apportal.UseCases, online handler.OnlineStatus, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	return ptCallDeps(t, handler.PortalDeps{UseCases: uc, Online: online}, method, path, body)
}

// ptCallDeps is ptCall over d, with the rig's reads, links, limiter,
// origins and logger filled in.
func ptCallDeps(t *testing.T, d handler.PortalDeps, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	d.Pages, d.Catalog, d.Links, d.Limiter = ptReads{}, ptReads{}, ptLinks{}, &spLimiter{}
	d.Origins, d.Log = dto.StoreOrigins{Template: "https://{slug}.encomendo.com.br"}, slog.New(slog.DiscardHandler)
	h, err := handler.NewPortal(d)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/admin/portal":                h.Get,
		"GET /api/v1/admin/portal/templates":      h.Templates,
		"PUT /api/v1/admin/portal/template":       h.UseTemplate,
		"PUT /api/v1/admin/portal/look":           h.SaveLook,
		"PUT /api/v1/admin/portal/sections":       h.SaveSections,
		"PUT /api/v1/admin/portal/info":           h.SaveInfo,
		"PUT /api/v1/admin/portal/pix":            h.SavePix,
		"POST /api/v1/admin/portal/photo-uploads": h.RequestPhotoUpload,
		"PUT /api/v1/admin/portal/photos/{slot}":  h.SetPhoto,
		"POST /api/v1/admin/portal/publish":       h.Publish,
		"POST /api/v1/admin/portal/unpublish":     h.Unpublish,
		"GET /api/v1/admin/portal/preview":        h.Preview,
		"GET /api/v1/admin/store-words":           h.Words,
	} {
		mux.HandleFunc(pattern, fn)
	}
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	r = r.WithContext(authz.WithPrincipal(r.Context(), staffIn(t, shared.RoleOwner)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, r)
	checkContract(t, r, rec)
	return rec
}

func TestPortal_Operations(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name, method, path, body string
		want                     string
		got                      func(any) bool
	}{
		{"get", "GET", "/api/v1/admin/portal", "", `"address":"https://altarpm.encomendo.com.br"`, nil},
		{"get carries the style and the hero", "GET", "/api/v1/admin/portal", "", `"presentationKey":"motos_sport","hero":{"title":"Alta RPM","cta":"fit","focalPoint":{"x":20,"y":40}}`, nil},
		{"templates", "GET", "/api/v1/admin/portal/templates", "", `"suggestedWorkflow"`, nil},
		{"templates carry their styles", "GET", "/api/v1/admin/portal/templates", "", `"presentations":[{"key":"motos_cruiser_1","name":"Custom"},{"key":"motos_sport","name":"Esportiva"}]`, nil},
		{"use template says the style was reset", "PUT", "/api/v1/admin/portal/template", `{"key":"motos","version":4}`, `"presentationReset":true`, nil},
		{"use template", "PUT", "/api/v1/admin/portal/template", `{"key":"motos","version":4}`, `"suggestedWorkflow"`,
			func(in any) bool { v, _ := in.(apportal.UseTemplateInput); return v.Key == "motos" && v.Version == 4 }},
		{"look", "PUT", "/api/v1/admin/portal/look", `{"colour":"vinho","version":4}`, `"colour":"azul"`,
			func(in any) bool { v, _ := in.(apportal.LookInput); return v.Colour == portal.Vinho }},
		{"look keeps the style and the hero when absent", "PUT", "/api/v1/admin/portal/look", `{"colour":"vinho","version":4}`, `"presentationKey"`,
			func(in any) bool { v, _ := in.(apportal.LookInput); return v.Presentation == nil && v.Hero == nil }},
		{"look sets a style and a hero", "PUT", "/api/v1/admin/portal/look",
			`{"colour":"vinho","presentationKey":"motos_cruiser_2","hero":{"title":"Clássicas","text":"Peças raras.","cta":"build","focalPoint":{"x":10,"y":90}},"version":4}`, `"hero"`,
			func(in any) bool {
				v, _ := in.(apportal.LookInput)
				return v.Presentation != nil && *v.Presentation == portal.MotosCruiser2 && v.Hero != nil && v.Hero.Title == "Clássicas" &&
					v.Hero.CTA == portal.CTABuild && v.Hero.Focal != nil && *v.Hero.Focal == (portal.FocalPoint{X: 10, Y: 90})
			}},
		{"look clears the style and the hero with null", "PUT", "/api/v1/admin/portal/look", `{"colour":"vinho","presentationKey":null,"hero":null,"version":4}`, `"colour"`,
			func(in any) bool {
				v, _ := in.(apportal.LookInput)
				return v.Presentation != nil && *v.Presentation == "" && v.Hero != nil && *v.Hero == (portal.Hero{})
			}},
		{"look clears the style with an empty key", "PUT", "/api/v1/admin/portal/look", `{"colour":"vinho","presentationKey":"","version":4}`, `"colour"`,
			func(in any) bool {
				v, _ := in.(apportal.LookInput)
				return v.Presentation != nil && *v.Presentation == "" && v.Hero == nil
			}},
		{"sections", "PUT", "/api/v1/admin/portal/sections", `{"sections":{"kits":true,"build":false,"tracking":true},"filterAttributeId":null,"version":4}`, `"filterAttributeId"`,
			func(in any) bool { v, _ := in.(apportal.SectionsInput); return !v.Sections.Build && v.Filter.IsZero() }},
		{"sections with a filter", "PUT", "/api/v1/admin/portal/sections", `{"sections":{"kits":true,"build":true,"tracking":true},"filterAttributeId":"` + spField.String() + `","version":4}`, `"sections"`,
			func(in any) bool { v, _ := in.(apportal.SectionsInput); return v.Filter == spField }},
		{"info", "PUT", "/api/v1/admin/portal/info", `{"info":{"description":"Peças.","extra":[{"title":"Garantia","text":"90 dias"}]},"version":4}`, `"extra"`,
			func(in any) bool {
				v, _ := in.(apportal.InfoInput)
				return len(v.Info.Extra) == 1 && v.Info.Description == "Peças."
			}},
		{"pix", "PUT", "/api/v1/admin/portal/pix", `{"pix":{"kind":"email","key":"a@b.co","receiver":"Alta"},"version":4}`, `"pix":{`,
			func(in any) bool { v, _ := in.(apportal.PixInput); return v.Pix != nil && v.Pix.Key == "a@b.co" }},
		{"remove the pix", "PUT", "/api/v1/admin/portal/pix", `{"pix":null,"version":4}`, `"version":4`,
			func(in any) bool { v, _ := in.(apportal.PixInput); return v.Pix == nil }},
		{"upload", "POST", "/api/v1/admin/portal/photo-uploads", `{"slot":"cover","contentType":"image/png"}`, `"uploadUrl"`,
			func(in any) bool { v, _ := in.([]any); return len(v) == 2 && v[0] == portal.SlotCover }},
		{"confirm a photo", "PUT", "/api/v1/admin/portal/photos/logo", `{"key":"uploads/t/x/1","version":4}`, `"logo"`,
			func(in any) bool {
				v, _ := in.(apportal.PhotoInput)
				return v.Slot == portal.SlotLogo && v.Key != nil && *v.Key == "uploads/t/x/1"
			}},
		{"remove a photo", "PUT", "/api/v1/admin/portal/photos/cover", `{"key":null,"version":4}`, `"version":4`,
			func(in any) bool { v, _ := in.(apportal.PhotoInput); return v.Slot == portal.SlotCover && v.Key == nil }},
		{"publish", "POST", "/api/v1/admin/portal/publish", `{"version":4}`, `"published":true`, func(in any) bool { return in == 4 }},
		{"unpublish", "POST", "/api/v1/admin/portal/unpublish", `{"version":4}`, `"published"`, func(in any) bool { return in == 4 }},
		{"preview", "GET", "/api/v1/admin/portal/preview", "", `"catalog":{`, nil},
		{"words", "GET", "/api/v1/admin/store-words", "", `"items":"Itens"`, nil},
	} {
		uc := &portalCases{}
		rec := ptCall(t, uc, c.method, c.path, c.body)
		if rec.Code != 200 && rec.Code != 201 || !strings.Contains(rec.Body.String(), c.want) || (c.got != nil && !c.got(uc.got)) {
			t.Errorf("%s: %d %s (input %#v)", c.name, rec.Code, rec.Body.String(), uc.got)
		}
	}
}

func TestPortal_Refusals(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, method, path, body string
		err                      error
		want                     int
		code                     string
	}{
		{"viewer", "GET", "/api/v1/admin/portal", "", shared.ErrForbidden, 403, "forbidden"},
		{"nothing to publish", "POST", "/api/v1/admin/portal/publish", `{"version":4}`, portal.ErrNothingPublished, 409, "nothing_published"},
		{"stale version", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","version":1}`, shared.ErrVersionConflict, 409, "version_conflict"},
		{"no version", "POST", "/api/v1/admin/portal/publish", `{}`, nil, 400, "invalid"},
		{"bad colour", "PUT", "/api/v1/admin/portal/look", `{"colour":"rosa","version":4}`, nil, 400, "invalid"},
		{"a style that is not a key", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","presentationKey":"Motos Sport","version":4}`, nil, 400, "invalid"},
		{"a style of the wrong type", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","presentationKey":7,"version":4}`, nil, 400, "invalid"},
		{"a hero of the wrong type", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","hero":"capa","version":4}`, nil, 400, "invalid"},
		{"a hero with an unknown field", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","hero":{"title":"a","image":"x"},"version":4}`, nil, 400, "invalid"},
		{"a focal point with only x", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","hero":{"focalPoint":{"x":5}},"version":4}`, nil, 400, "invalid"},
		{"a style of another Modelo", "PUT", "/api/v1/admin/portal/look", `{"colour":"azul","presentationKey":"motos_sport","version":4}`,
			shared.NewValidationError(shared.FieldError{Field: "presentationKey", Message: "Escolha um estilo do modelo em uso."}), 400, "invalid"},
		{"no pix key", "PUT", "/api/v1/admin/portal/pix", `{"version":4}`, nil, 400, "invalid"},
		{"bad sections", "PUT", "/api/v1/admin/portal/sections", `{"sections":{"kits":true},"filterAttributeId":null,"version":4}`, nil, 400, "invalid"},
		{"no such template", "PUT", "/api/v1/admin/portal/template", `{"key":"nope","version":4}`, portal.ErrTemplateNotFound, 404, "not_found"},
		{"bad template key", "PUT", "/api/v1/admin/portal/template", `{"key":"Bad Key","version":4}`, nil, 400, "invalid"},
		{"no such slot", "PUT", "/api/v1/admin/portal/photos/banner", `{"key":null,"version":4}`, nil, 404, "not_found"},
		{"a key not uploaded", "PUT", "/api/v1/admin/portal/photos/logo", `{"key":"x","version":4}`, portal.ErrInvalidPhotoKey, 400, "photo_not_uploaded"},
		{"a bad slot to upload", "POST", "/api/v1/admin/portal/photo-uploads", `{"slot":"banner","contentType":"image/png"}`, nil, 400, "invalid"},
	} {
		uc := &portalCases{err: c.err}
		rec := ptCall(t, uc, c.method, c.path, c.body)
		var p map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %s, want %d %s", c.name, rec.Code, rec.Body.String(), c.want, c.code)
		}
		if c.err == nil && uc.calls != 0 {
			t.Errorf("%s: a refused body reached the use case", c.name)
		}
	}
}

// The preview shows "Consultar produto" as the store page does: a product on
// request gets the store's WhatsApp link, and a priced one none (ADR 0037).
func TestPortal_PreviewCarriesTheInquiryLink(t *testing.T) {
	t.Parallel()
	rec := ptCall(t, &portalCases{}, "GET", "/api/v1/admin/portal/preview", "")
	var body struct {
		Catalog struct {
			Items []struct {
				Name       string `json:"name"`
				InquiryURL string `json:"inquiryUrl"`
			} `json:"items"`
		} `json:"catalog"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	for _, it := range body.Catalog.Items {
		onRequest := it.Name == "Escape sob medida"
		if onRequest != (it.InquiryURL != "") {
			t.Errorf("%s: inquiryUrl %q", it.Name, it.InquiryURL)
		}
	}
}

// The preview's item and kit photos are signed read URLs: the store page's
// /api/v1/store/photos path only works on a store host, and the builder runs
// on the admin host. The page's own endpoints keep the path.
func TestPortal_PreviewPhotosAreSignedURLs(t *testing.T) {
	t.Parallel()
	rec := ptCall(t, &portalCases{}, "GET", "/api/v1/admin/portal/preview", "")
	var body struct {
		Catalog json.RawMessage `json:"catalog"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	signed := `"url":"https://signed.test/photos/` + spPhoto.String() + `?sig=abc"`
	// One item and one kit of the catalog fixture carry the photo.
	if got := strings.Count(string(body.Catalog), signed); got != 2 {
		t.Errorf("%d signed photo URLs in the catalog, want 2: %s", got, body.Catalog)
	}
	if strings.Contains(string(body.Catalog), "/api/v1/store/photos/") {
		t.Errorf("the catalog still has a store page photo path: %s", body.Catalog)
	}
}

// The preview needs the builder's permission first: a caller refused the
// page's settings gets nothing of the page's reads.
func TestPortal_PreviewNeedsThePortalPermission(t *testing.T) {
	t.Parallel()
	rec := ptCall(t, &portalCases{err: shared.ErrForbidden}, "GET", "/api/v1/admin/portal/preview", "")
	if rec.Code != 403 || strings.Contains(rec.Body.String(), "Alta RPM") {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

// A refused style or hero names the fields to fix: the ones the domain
// found in the use case, and the ones the handler found in the shape.
func TestPortal_LookRefusalsNameTheirFields(t *testing.T) {
	t.Parallel()
	domain := shared.NewValidationError(
		shared.FieldError{Field: "hero.title", Message: "Use um título de até 60 caracteres."},
		shared.FieldError{Field: "hero.cta", Message: "Escolha um destino da lista."},
		shared.FieldError{Field: "hero.focalPoint", Message: "Escolha um ponto da foto de capa."},
	)
	for _, c := range []struct {
		name, body string
		err        error
		fields     []string
	}{
		{"a style of another Modelo", `{"colour":"azul","presentationKey":"motos_sport","version":4}`,
			shared.NewValidationError(shared.FieldError{Field: "presentationKey", Message: "Escolha um estilo do modelo em uso."}), []string{"presentationKey"}},
		{"a hero that breaks several limits", `{"colour":"azul","hero":{"title":"x","cta":"home","focalPoint":{"x":900,"y":1}},"version":4}`, domain,
			[]string{"hero.title", "hero.cta", "hero.focalPoint"}},
		{"a style that is not a key", `{"colour":"azul","presentationKey":"Motos Sport","version":4}`, nil, []string{"presentationKey"}},
		{"a hero of the wrong shape", `{"colour":"azul","hero":{"title":3},"version":4}`, nil, []string{"hero"}},
		{"a focal point with only y", `{"colour":"azul","hero":{"focalPoint":{"y":5}},"version":4}`, nil, []string{"hero.focalPoint"}},
		{"everything wrong at once", `{"colour":"rosa","presentationKey":"A","hero":[],"version":4}`, nil, []string{"colour", "presentationKey", "hero"}},
	} {
		uc := &portalCases{err: c.err}
		rec := ptCall(t, uc, "PUT", "/api/v1/admin/portal/look", c.body)
		var p struct {
			Code   string `json:"code"`
			Errors []struct {
				Field string `json:"field"`
			} `json:"errors"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != 400 || p.Code != "invalid" {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body.String())
			continue
		}
		got := map[string]bool{}
		for _, e := range p.Errors {
			got[e.Field] = true
		}
		for _, f := range c.fields {
			if !got[f] {
				t.Errorf("%s: no error on %q in %s", c.name, f, rec.Body.String())
			}
		}
	}
}

// The editor reads whether the store's Asaas account is approved on every
// answer that carries the settings; a status it cannot read, and a server
// with payments off, read false.
func TestPortal_OnlinePaymentApprovedOnEverySettingsAnswer(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		online handler.OnlineStatus
		want   bool
	}{
		"approved":     {ptOnline{approved: true}, true},
		"not approved": {ptOnline{}, false},
		"unreadable":   {ptOnline{approved: true, err: shared.ErrUnavailable}, false},
		"payments off": {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, path := range []string{"GET /api/v1/admin/portal", "POST /api/v1/admin/portal/publish"} {
				method, route, _ := strings.Cut(path, " ")
				rec := ptCallOnline(t, &portalCases{}, tc.online, method, route, `{"version":1}`)
				if rec.Code != 200 || body(t, rec)["onlinePaymentApproved"] != tc.want {
					t.Errorf("%s: %d %s, want onlinePaymentApproved %v", path, rec.Code, rec.Body.String(), tc.want)
				}
			}
		})
	}
}

// The preview shows the foot's "Privacidade" link with META_ENABLED on,
// published or not, and never the measuring notice (ADR 0043, phase 4).
func TestPortal_PreviewPrivacyNoticeOnlyWithMeta(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{false, true} {
		rec := ptCallDeps(t, handler.PortalDeps{UseCases: &portalCases{}, PrivacyNotice: on}, "GET", "/api/v1/admin/portal/preview", "")
		var body struct {
			Page map[string]any `json:"page"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		if got, ok := body.Page["privacyNotice"]; ok != on || (on && got != true) {
			t.Errorf("META_ENABLED %v: privacyNotice = %v (present %v)", on, got, ok)
		}
		if _, ok := body.Page["measuresAds"]; ok {
			t.Errorf("META_ENABLED %v: the preview carries measuresAds", on)
		}
	}
}
