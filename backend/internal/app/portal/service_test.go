package portal_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appportal "github.com/bergsantana/encomendo/backend/internal/app/portal"
	"github.com/bergsantana/encomendo/backend/internal/app/portal/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

var (
	start   = time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	errBoom = errors.New("postgres is down")
)

type harness struct {
	svc       *appportal.Service
	repo      *fake.Repo
	catalog   *fake.Catalog
	tenancy   *fake.Tenancy
	workflows *fake.Workflows
	storage   *fake.Storage
	events    *sharedfake.Events
	cache     *sharedfake.Cache
	tx        *sharedfake.TxManager
	clock     *sharedfake.Clock
	ids       *sharedfake.IDs
	// store1 is the store under test; store2 is another one.
	store1, store2 shared.TenantID
	// current is the status list new orders of both stores take; other is
	// the one a template suggests.
	current, other workflow.Workflow
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	h := &harness{
		repo: fake.NewRepo(), catalog: fake.NewCatalog(ids), tenancy: fake.NewTenancy(), workflows: fake.NewWorkflows(),
		storage: fake.NewStorage(clock), events: sharedfake.NewEvents(), cache: sharedfake.NewCache(clock),
		tx: sharedfake.NewTxManager(), clock: clock, ids: ids,
		store1: shared.TenantID(ids.NewID()), store2: shared.TenantID(ids.NewID()),
	}
	h.current = h.preset(t, "encomenda_com_montagem", "Encomenda com montagem")
	h.other = h.preset(t, "producao_propria", "Produção própria")
	h.workflows.Add(h.current)
	h.workflows.Add(h.other)
	for i, tenant := range []shared.TenantID{h.store1, h.store2} {
		h.tenancy.AddStore(tenant, appportal.StoreFacts{
			Slug: []string{"bancos-do-ze", "outra-loja"}[i], Name: []string{"Bancos do Zé", "Outra loja"}[i], WhatsAppPhone: "5511999990000",
			Workflow: tenancy.WorkflowRef{ID: h.current.ID(), Version: h.current.Version(), Name: h.current.Name()},
		})
	}
	h.repo.AddTemplate(portal.Template{Key: portal.GenericKey, Name: "Genérico", Words: portal.GenericWords()})
	h.repo.AddTemplate(h.motos())
	h.svc = appportal.NewService(appportal.Deps{
		Repo: h.repo, Catalog: h.catalog, Tenancy: h.tenancy, Workflows: h.workflows, Photos: h.storage,
		Cache: h.cache, Tx: h.tx, Clock: clock, IDs: ids, Events: h.events,
	})
	return h
}

// preset builds a minimal valid status workflow.
func (h *harness) preset(t *testing.T, key, name string) workflow.Workflow {
	t.Helper()
	w, err := workflow.New(shared.WorkflowID(h.ids.NewID()), 1, key, name, []workflow.Status{
		{Key: "rascunho", Label: "Rascunho", ClientLabel: "Recebido", Phase: workflow.PhaseDraft},
		{Key: "aguardando_sinal", Label: "Aguardando sinal", ClientLabel: "Aguardando sinal", Phase: workflow.PhaseAwaitingDeposit},
		{Key: "pronto", Label: "Pronto", ClientLabel: "Pronto", Phase: workflow.PhaseReady},
		{Key: "entregue", Label: "Entregue", ClientLabel: "Entregue", Phase: workflow.PhaseHandedOver},
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// motos is a template with words, categories, a "Serve em" field and a
// suggested status list other than the store's.
func (h *harness) motos() portal.Template {
	return portal.Template{
		Key: "motos", Name: "Motos",
		Words:      portal.Words{Item: "peça", Items: "Peças", Assembly: "Montagem", Fits: "Moto", FitsQuestion: "Qual a sua moto?"},
		Categories: []string{"Bancos", "Capas"},
		Field:      &portal.TemplateField{Name: "Moto", Values: []string{"CB 500X", "XRE 300"}},

		SuggestedWorkflow: "producao_propria",
	}
}

// as returns the context of a staff user of tenant with role, as the authn
// middleware builds it.
func (h *harness) as(t *testing.T, tenant shared.TenantID, role shared.Role) context.Context {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(shared.UserID(h.ids.NewID()), tenant, role)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func (h *harness) owner(t *testing.T) context.Context  { return h.as(t, h.store1, shared.RoleOwner) }
func (h *harness) admin(t *testing.T) context.Context  { return h.as(t, h.store1, shared.RoleAdmin) }
func (h *harness) staff(t *testing.T) context.Context  { return h.as(t, h.store1, shared.RoleStaff) }
func (h *harness) viewer(t *testing.T) context.Context { return h.as(t, h.store1, shared.RoleViewer) }

// storePage is the store page's context: the store from the subdomain, no
// principal.
func (h *harness) storePage(tenant shared.TenantID) context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
}

// client is the context of a client account in Minhas encomendas.
func (h *harness) client(t *testing.T, account shared.ClientAccountID) context.Context {
	t.Helper()
	p, err := shared.NewClientPrincipal(account)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func pageKey(t *testing.T, tenant shared.TenantID) appshared.Key {
	t.Helper()
	k, err := appshared.TenantKey(tenant, "portal", "page")
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// cached reports whether the store page's settings of tenant are cached.
func (h *harness) cached(t *testing.T, tenant shared.TenantID) bool {
	t.Helper()
	var f appportal.PageFacts
	hit, err := h.cache.Get(context.Background(), pageKey(t, tenant), &f)
	if err != nil {
		t.Fatal(err)
	}
	return hit
}

// fieldsOf returns the fields of a ValidationError, checking each has a
// pt-BR message.
func fieldsOf(t *testing.T, err error) []string {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error = %v, want a ValidationError", err)
	}
	var out []string
	for _, f := range ve.Fields {
		if f.Message == "" {
			t.Errorf("field %q has no pt-BR message", f.Field)
		}
		out = append(out, f.Field)
	}
	return out
}

// publishedStore makes the catalog of store1 hold a published item and
// publishes the page.
func (h *harness) publishedStore(t *testing.T) appportal.StorefrontView {
	t.Helper()
	h.catalog.SetPublished(h.store1, true)
	v, err := h.svc.Publish(h.owner(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestStorefront_NewStoreHasTheDefaults(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	v, err := h.svc.Storefront(h.admin(t))

	if err != nil {
		t.Fatal(err)
	}
	if v.Template.Key != portal.GenericKey || v.Template.Name != "Genérico" || v.Colour != portal.Grafite || v.Published || v.PublishedAt != nil ||
		v.Version != 1 || !v.Sections.Kits || !v.Sections.Build || !v.Sections.Tracking || v.Slug != "bancos-do-ze" ||
		v.Pix != nil || v.Logo != nil || !v.Filter.IsZero() {
		t.Errorf("view = %+v, want Genérico, grafite, every section on, unpublished, version 1", v)
	}
	if _, ok := h.repo.Stored(h.store1); ok {
		t.Error("a read stored a row")
	}
}

func TestStorefront_GenericFallsBackWithoutItsRow(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.repo = fake.NewRepo() // an unseeded database: no templates at all
	h.svc = appportal.NewService(appportal.Deps{
		Repo: h.repo, Catalog: h.catalog, Tenancy: h.tenancy, Workflows: h.workflows, Photos: h.storage,
		Cache: h.cache, Tx: h.tx, Clock: h.clock, IDs: h.ids, Events: h.events,
	})

	v, err := h.svc.Storefront(h.owner(t))
	words, wordsErr := h.svc.StoreWords(h.staff(t))

	if err != nil || v.Template.Name != "Genérico" || wordsErr != nil || words != portal.GenericWords() {
		t.Errorf("view %+v, %v; words %+v, %v; want Genérico's built-in words", v.Template, err, words, wordsErr)
	}
}

func TestSaveLook_SetsTheColourAndBumpsTheVersion(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	v, err := h.svc.SaveLook(h.admin(t), appportal.LookInput{Colour: portal.Vinho, Version: 1})
	if err != nil || v.Colour != portal.Vinho || v.Version != 2 {
		t.Fatalf("SaveLook = %+v, %v; want vinho at version 2", v, err)
	}
	if _, err := h.svc.SaveLook(h.admin(t), appportal.LookInput{Colour: portal.Azul, Version: 1}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("a stale version: %v, want ErrVersionConflict", err)
	}
	if _, err := h.svc.SaveLook(h.admin(t), appportal.LookInput{Colour: "rosa", Version: 2}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("an unknown colour: %v, want ErrInvalid", err)
	}
	got, err := h.svc.Storefront(h.owner(t))
	if err != nil || got.Colour != portal.Vinho || got.Version != 2 {
		t.Errorf("stored = %+v, %v; the refused writes changed something", got, err)
	}
}

func TestSaveSections_ValidatesTheSectionsAndTheFilter(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	field := h.catalog.AddField(h.store1, "Moto", "CB 500X")
	foreign := h.catalog.AddField(h.store2, "Moto", "Biz")
	on := portal.Sections{Kits: true, Build: false, Tracking: true}

	v, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, Filter: field.ID, Version: 1})
	if err != nil || v.Sections != on || v.Filter != field.ID || v.Version != 2 {
		t.Fatalf("SaveSections = %+v, %v", v, err)
	}
	cases := map[string]struct {
		in    appportal.SectionsInput
		field string
	}{
		"kits and build both off": {appportal.SectionsInput{Sections: portal.Sections{Tracking: true}, Version: 2}, "sections"},
		"an unknown field":        {appportal.SectionsInput{Sections: on, Filter: shared.AttributeID(h.ids.NewID()), Version: 2}, "filterAttributeId"},
		"another store's field":   {appportal.SectionsInput{Sections: on, Filter: foreign.ID, Version: 2}, "filterAttributeId"},
	}
	for name, c := range cases {
		_, err := h.svc.SaveSections(h.owner(t), c.in)
		if !errors.Is(err, shared.ErrInvalid) || len(fieldsOf(t, err)) == 0 {
			t.Errorf("%s: %v, want a ValidationError", name, err)
		}
	}
	cleared, err := h.svc.SaveSections(h.owner(t), appportal.SectionsInput{Sections: on, Version: 2})
	if err != nil || !cleared.Filter.IsZero() {
		t.Errorf("a zero filter = %+v, %v; want none", cleared.Filter, err)
	}
}

func TestSaveInfo_StoresTheBlockOrNamesTheBadField(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	in := portal.Info{Description: "Bancos feitos à mão", Hours: "Seg a sex, 9h às 18h", Extra: []portal.InfoField{{Title: "Garantia", Text: "1 ano"}}}

	v, err := h.svc.SaveInfo(h.owner(t), appportal.InfoInput{Info: in, Version: 1})
	if err != nil || v.Info.Description != in.Description || len(v.Info.Extra) != 1 || v.Version != 2 {
		t.Fatalf("SaveInfo = %+v, %v", v.Info, err)
	}
	bad := portal.Info{Extra: []portal.InfoField{{Title: "", Text: "x"}}}
	_, err = h.svc.SaveInfo(h.owner(t), appportal.InfoInput{Info: bad, Version: 2})
	if fields := fieldsOf(t, err); len(fields) != 1 || fields[0] != "info.extra[0].title" {
		t.Errorf("fields = %v, want info.extra[0].title", fields)
	}
}

func TestSavePix_NormalizesRemovesAndPublishesAnEventWithoutTheKey(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	v, err := h.svc.SavePix(h.owner(t), appportal.PixInput{Pix: &appportal.PixFields{Kind: "email", Key: " Loja@Exemplo.com.br ", Receiver: "Zé"}, Version: 1})
	if err != nil || v.Pix == nil || v.Pix.Value != "loja@exemplo.com.br" || v.Pix.Kind != portal.PixEmail {
		t.Fatalf("SavePix = %+v, %v; want the key normalized", v.Pix, err)
	}
	if _, err := h.svc.SavePix(h.owner(t), appportal.PixInput{Pix: &appportal.PixFields{Kind: "cpf", Key: "123"}, Version: 2}); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a bad CPF: %v, want ErrInvalid", err)
	}
	removed, err := h.svc.SavePix(h.owner(t), appportal.PixInput{Version: 2})
	if err != nil || removed.Pix != nil {
		t.Errorf("removing = %+v, %v; want no key", removed.Pix, err)
	}
	events := h.events.Records()
	if len(events) != 2 || events[0].Name != "portal.pix_changed" || events[0].TenantID != h.store1 {
		t.Fatalf("events = %+v, want two portal.pix_changed in store1", events)
	}
	for _, e := range events {
		if string(e.Payload) == "" || containsAny(string(e.Payload), "exemplo", "Zé") {
			t.Errorf("payload %s holds the key or the receiver", e.Payload)
		}
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
	}
	return false
}

func TestPublish_NeedsPublishedCatalog(t *testing.T) {
	t.Parallel()
	h := newHarness(t)

	_, err := h.svc.Publish(h.owner(t), 1)
	if !errors.Is(err, portal.ErrNothingPublished) || !errors.Is(err, shared.ErrConflict) {
		t.Fatalf("an empty catalog: %v, want ErrNothingPublished", err)
	}
	if got, err := h.svc.Storefront(h.owner(t)); err != nil || got.Published || got.Version != 1 {
		t.Errorf("after the refusal = %+v, %v; want unpublished at version 1", got, err)
	}

	h.catalog.SetPublished(h.store1, true)
	v, err := h.svc.Publish(h.owner(t), 1)
	if err != nil || !v.Published || v.PublishedAt == nil || !v.PublishedAt.Equal(start) || v.Version != 2 {
		t.Fatalf("Publish = %+v, %v; want published at the clock's time", v, err)
	}
	h.clock.Advance(time.Hour)
	if again, err := h.svc.Publish(h.owner(t), 2); err != nil || !again.PublishedAt.Equal(start) {
		t.Errorf("publishing again = %+v, %v; want the first publication time kept", again.PublishedAt, err)
	}
	off, err := h.svc.Unpublish(h.owner(t), 3)
	if err != nil || off.Published || off.PublishedAt != nil {
		t.Errorf("Unpublish = %+v, %v", off, err)
	}
	h.catalog.SetPublished(h.store1, false)
	if _, err := h.svc.Publish(h.owner(t), 4); !errors.Is(err, portal.ErrNothingPublished) {
		t.Errorf("publishing after the catalog emptied: %v, want ErrNothingPublished", err)
	}
}

func TestSave_InvalidatesPageCache(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	field := h.catalog.AddField(h.store1, "Moto", "CB 500X")
	h.catalog.SetPublished(h.store1, true)
	version := 1
	writes := []struct {
		name string
		do   func(ctx context.Context, v int) (appportal.StorefrontView, error)
	}{
		{"SaveLook", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			return h.svc.SaveLook(ctx, appportal.LookInput{Colour: portal.Azul, Version: v})
		}},
		{"SaveSections", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			return h.svc.SaveSections(ctx, appportal.SectionsInput{Sections: portal.Sections{Kits: true}, Filter: field.ID, Version: v})
		}},
		{"SaveInfo", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			return h.svc.SaveInfo(ctx, appportal.InfoInput{Info: portal.Info{Description: "Olá"}, Version: v})
		}},
		{"SavePix", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			return h.svc.SavePix(ctx, appportal.PixInput{Pix: &appportal.PixFields{Kind: "email", Key: "a@b.com"}, Version: v})
		}},
		{"UseTemplate", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			a, err := h.svc.UseTemplate(ctx, appportal.UseTemplateInput{Key: "motos", Version: v})
			return a.Storefront, err
		}},
		{"SaveLook with a style", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			style := portal.MotosSport
			return h.svc.SaveLook(ctx, appportal.LookInput{Colour: portal.Azul, Presentation: &style, Hero: &portal.Hero{Title: "Olá"}, Version: v})
		}},
		{"Publish", func(ctx context.Context, v int) (appportal.StorefrontView, error) { return h.svc.Publish(ctx, v) }},
		{"Unpublish", func(ctx context.Context, v int) (appportal.StorefrontView, error) { return h.svc.Unpublish(ctx, v) }},
		{"SetPhoto remove", func(ctx context.Context, v int) (appportal.StorefrontView, error) {
			return h.svc.SetPhoto(ctx, appportal.PhotoInput{Slot: portal.SlotLogo, Version: v})
		}},
	}
	for _, w := range writes {
		if _, err := h.svc.Page(h.storePage(h.store1)); err != nil {
			t.Fatal(err)
		}
		if !h.cached(t, h.store1) {
			t.Fatalf("%s: the page was not cached before the write", w.name)
		}
		v, err := w.do(h.owner(t), version)
		if err != nil {
			t.Fatalf("%s: %v", w.name, err)
		}
		version = v.Version
		if h.cached(t, h.store1) {
			t.Errorf("%s: the cached page survived the write", w.name)
		}
	}
	// A refused write keeps the cache: nothing changed.
	if _, err := h.svc.Page(h.storePage(h.store1)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Version: 1}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Fatalf("a stale write: %v", err)
	}
	if !h.cached(t, h.store1) {
		t.Error("a refused write dropped the cache")
	}
	// Another store's write leaves this store's page alone.
	h.catalog.SetPublished(h.store2, true)
	if _, err := h.svc.SaveLook(h.as(t, h.store2, shared.RoleOwner), appportal.LookInput{Colour: portal.Roxo, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if !h.cached(t, h.store1) {
		t.Error("another store's write dropped this store's page")
	}
}

func TestSave_ADownCacheDoesNotFailTheWrite(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.cache.SetDown(true)

	if _, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Azul, Version: 1}); err != nil {
		t.Errorf("a write with the cache down: %v, want it to succeed", err)
	}
	if page, err := h.svc.Page(h.storePage(h.store1)); err != nil || page.Colour != portal.Azul {
		t.Errorf("a read with the cache down = %+v, %v; want the settings from the repository", page, err)
	}
}

func TestStoreWords_EveryStaffRole(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.svc.UseTemplate(h.owner(t), appportal.UseTemplateInput{Key: "motos", Version: 1}); err != nil {
		t.Fatal(err)
	}
	for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		words, err := h.svc.StoreWords(h.as(t, h.store1, role))
		if err != nil || words.Items != "Peças" || words.Fits != "Moto" || words.FitsQuestion != "Qual a sua moto?" {
			t.Errorf("%s: %+v, %v; want the Motos words", role, words, err)
		}
	}
	// Another store has its own template.
	other, err := h.svc.StoreWords(h.as(t, h.store2, shared.RoleViewer))
	if err != nil || other != portal.GenericWords() {
		t.Errorf("another store = %+v, %v; want Genérico's words", other, err)
	}
	for name, ctx := range map[string]context.Context{
		"no caller": context.Background(), "a client": h.client(t, shared.ClientAccountID(h.ids.NewID())),
		"no store": h.as(t, shared.TenantID{}, ""), "the store page": h.storePage(h.store1),
	} {
		if _, err := h.svc.StoreWords(ctx); err == nil {
			t.Errorf("%s: want a refusal", name)
		}
	}
}

// useCases lists every builder use case, called with valid input.
func (h *harness) useCases() map[string]func(ctx context.Context) error {
	ignore := func(_ any, err error) error { return err }
	return map[string]func(ctx context.Context) error{
		"Storefront": func(ctx context.Context) error { return ignore(h.svc.Storefront(ctx)) },
		"Templates":  func(ctx context.Context) error { return ignore(h.svc.Templates(ctx)) },
		"UseTemplate": func(ctx context.Context) error {
			return ignore(h.svc.UseTemplate(ctx, appportal.UseTemplateInput{Key: "motos", Version: 1}))
		},
		"SaveLook": func(ctx context.Context) error {
			return ignore(h.svc.SaveLook(ctx, appportal.LookInput{Colour: portal.Azul, Version: 1}))
		},
		"SaveSections": func(ctx context.Context) error {
			return ignore(h.svc.SaveSections(ctx, appportal.SectionsInput{Sections: portal.Sections{Kits: true}, Version: 1}))
		},
		"SaveInfo": func(ctx context.Context) error {
			return ignore(h.svc.SaveInfo(ctx, appportal.InfoInput{Info: portal.Info{Description: "Olá"}, Version: 1}))
		},
		"SavePix": func(ctx context.Context) error { return ignore(h.svc.SavePix(ctx, appportal.PixInput{Version: 1})) },
		"RequestPhotoUpload": func(ctx context.Context) error {
			return ignore(h.svc.RequestPhotoUpload(ctx, portal.SlotLogo, appportal.UploadRequest{ContentType: "image/png"}))
		},
		"SetPhoto": func(ctx context.Context) error {
			return ignore(h.svc.SetPhoto(ctx, appportal.PhotoInput{Slot: portal.SlotCover, Version: 1}))
		},
		"Publish":   func(ctx context.Context) error { return ignore(h.svc.Publish(ctx, 1)) },
		"Unpublish": func(ctx context.Context) error { return ignore(h.svc.Unpublish(ctx, 1)) },
	}
}

func TestPortal_ViewerRefused(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.catalog.SetPublished(h.store1, true)
	callers := map[string]struct {
		ctx  context.Context
		want error
	}{
		"a viewer":                       {h.viewer(t), shared.ErrForbidden},
		"a staff member":                 {h.staff(t), shared.ErrForbidden},
		"no caller":                      {context.Background(), shared.ErrUnauthenticated},
		"a client account":               {h.client(t, shared.ClientAccountID(h.ids.NewID())), shared.ErrForbidden},
		"no store selected":              {h.as(t, shared.TenantID{}, ""), authz.ErrTenantRequired},
		"the store page with no account": {h.storePage(h.store1), shared.ErrUnauthenticated},
	}
	before := len(h.tx.Scopes())
	for name, c := range callers {
		for use, call := range h.useCases() {
			if err := call(c.ctx); !errors.Is(err, c.want) {
				t.Errorf("%s: %s: %v, want %v", name, use, err, c.want)
			}
		}
	}
	if got := len(h.tx.Scopes()); got != before {
		t.Errorf("%d transactions started for refused callers, want none", got-before)
	}
	if _, ok := h.repo.Stored(h.store1); ok || len(h.events.Records()) != 0 {
		t.Error("a refused caller changed the store")
	}
}

func TestPortal_OwnerAndAdminMayBuild(t *testing.T) {
	t.Parallel()
	for _, role := range []shared.Role{shared.RoleOwner, shared.RoleAdmin} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			for use := range newHarness(t).useCases() {
				h := newHarness(t) // every call on a store of its own
				h.catalog.SetPublished(h.store1, true)
				if err := h.useCases()[use](h.as(t, h.store1, role)); err != nil {
					t.Errorf("%s: %s: %v", role, use, err)
				}
			}
		})
	}
}

func TestPortal_AnotherStoreCannotReachTheRow(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	if _, err := h.svc.SaveLook(h.owner(t), appportal.LookInput{Colour: portal.Vinho, Version: 1}); err != nil {
		t.Fatal(err)
	}

	v, err := h.svc.Storefront(h.as(t, h.store2, shared.RoleOwner))

	if err != nil || v.Colour != portal.Grafite || v.Version != 1 || v.Slug != "outra-loja" {
		t.Errorf("store2 read = %+v, %v; want its own defaults", v, err)
	}
	page, err := h.svc.Page(h.storePage(h.store2))
	if err != nil || page.Name != "Outra loja" || page.Colour != portal.Grafite {
		t.Errorf("store2 page = %+v, %v", page, err)
	}
}

func TestPortal_FailuresPassThrough(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"Get", "Save", "Template"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			h.repo.Fail(method, errBoom)
			ctx := h.owner(t)
			var err error
			switch method {
			case "Template":
				_, err = h.svc.UseTemplate(ctx, appportal.UseTemplateInput{Key: "motos", Version: 1})
			default:
				_, err = h.svc.SaveLook(ctx, appportal.LookInput{Colour: portal.Azul, Version: 1})
			}
			if !errors.Is(err, errBoom) {
				t.Errorf("%v, want it passed through", err)
			}
		})
	}
	t.Run("tenancy", func(t *testing.T) {
		t.Parallel()
		h := newHarness(t)
		h.tenancy.Fail(errBoom)
		if _, err := h.svc.Storefront(h.owner(t)); !errors.Is(err, errBoom) {
			t.Errorf("%v, want it passed through", err)
		}
	})
}
