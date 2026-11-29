package inproc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/inproc"
	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	tenancyfake "github.com/bergsantana/encomendo/backend/internal/app/tenancy/fake"
	appworkflow "github.com/bergsantana/encomendo/backend/internal/app/workflow"
	workflowfake "github.com/bergsantana/encomendo/backend/internal/app/workflow/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The real services stand behind the ports they are wired to.
var (
	_ inproc.CatalogForPortal = (*appcatalog.Service)(nil)
	_ inproc.TenancyForPortal = (*apptenancy.Service)(nil)
	_ inproc.PresetSource     = (*appworkflow.Service)(nil)
)

type portalRig struct {
	tenancy  *apptenancy.Service
	store    *tenancyfake.Store
	workflow *appworkflow.Service
	ids      *sharedfake.IDs
}

func newPortalRig(t *testing.T) *portalRig {
	t.Helper()
	clock := sharedfake.NewClock(time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC))
	tx := sharedfake.NewTxManager()
	repo := workflowfake.NewRepository()
	for _, w := range testkit.Presets(t) {
		repo.Add(w, w.Key() == testkit.PresetEncomendaMontagem)
	}
	source := appworkflow.NewService(repo, tx, sharedfake.NewCache(clock))
	store := tenancyfake.NewStore()
	ids := sharedfake.NewIDs(clock)
	return &portalRig{
		store: store, workflow: source, ids: ids,
		tenancy: apptenancy.NewService(apptenancy.Deps{
			Tenants: store, Members: store, Invitations: store, Users: tenancyfake.NewUsers(),
			Workflows: inproc.NewTenancyWorkflows(source), Mailer: tenancyfake.NewMailer(),
			Tx: tx, Clock: clock, IDs: ids, Secrets: sharedfake.NewSecrets(), Events: sharedfake.NewEvents(),
			Slugs: tenancy.NewSlugPolicy("painel"),
		}),
	}
}

// createStore makes a store and returns it with its owner's context.
func (r *portalRig) createStore(t *testing.T, name, slug string) (shared.TenantID, context.Context) {
	t.Helper()
	owner := shared.UserID(r.ids.NewID())
	p, err := shared.NewBackofficePrincipal(owner, shared.TenantID{}, "")
	if err != nil {
		t.Fatal(err)
	}
	created, err := r.tenancy.CreateTenant(authz.WithPrincipal(context.Background(), p), apptenancy.CreateTenantInput{Name: name, Slug: slug})
	if err != nil {
		t.Fatal(err)
	}
	return created.ID, staff(t, owner, created.ID, shared.RoleOwner)
}

func TestPortalTenancy_SetNicheStoreFactsAndStores(t *testing.T) {
	t.Parallel()
	r := newPortalRig(t)
	altaID, alta := r.createStore(t, "Alta RPM", "altarpm")
	otherID, _ := r.createStore(t, "Outra Loja", "outraloja")
	port := inproc.NewPortalTenancy(r.tenancy)

	if err := port.SetNiche(alta, "motos"); err != nil || r.store.Niche(altaID) != "motos" {
		t.Fatalf("SetNiche: err = %v, niche = %q", err, r.store.Niche(altaID))
	}
	viewer := staff(t, shared.UserID(r.ids.NewID()), altaID, shared.RoleViewer)
	if err := port.SetNiche(viewer, "solar"); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("SetNiche by a viewer: err = %v, want forbidden", err)
	}

	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: altaID, Store: true})
	facts, err := port.StoreFacts(page)
	if err != nil || facts.Slug != "altarpm" || facts.Name != "Alta RPM" || facts.Workflow.Name == "" {
		t.Errorf("StoreFacts = %+v, %v; want the store's identity and its workflow", facts, err)
	}
	if _, err := port.StoreFacts(context.Background()); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("StoreFacts without a tenant: err = %v, want ErrTenantRequired", err)
	}

	// A staff or store page scope sees its own store among the ids, and no
	// other.
	for name, ctx := range map[string]context.Context{"store page": page, "staff": alta} {
		got, err := port.Stores(ctx, []shared.TenantID{otherID, altaID})
		if err != nil || len(got) != 1 || got[0].Tenant != altaID || got[0].Slug != "altarpm" || got[0].Name != "Alta RPM" {
			t.Errorf("%s: Stores = %+v, %v; want only its own store", name, got, err)
		}
		if got, err := port.Stores(ctx, []shared.TenantID{otherID}); err != nil || len(got) != 0 {
			t.Errorf("%s: Stores of another store = %+v, %v; want none", name, got, err)
		}
	}

	// A client scope reads its stores from the client order views.
	account, err := shared.NewClientPrincipal(shared.ClientAccountID(r.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.Stores(authz.WithPrincipal(context.Background(), account), []shared.TenantID{altaID}); err == nil || errors.Is(err, shared.ErrNotFound) {
		t.Errorf("Stores in a client scope: err = %v, want a wiring error", err)
	}
}

func TestPortalWorkflows_PresetByKey(t *testing.T) {
	t.Parallel()
	r := newPortalRig(t)
	_, owner := r.createStore(t, "Alta RPM", "altarpm")
	port := inproc.NewPortalWorkflows(r.workflow)

	for _, key := range []string{testkit.PresetEncomendaMontagem, testkit.PresetProntaEntrega} {
		w, err := port.Preset(owner, key)
		if err != nil || w.Key() != key || len(w.Statuses()) == 0 {
			t.Errorf("Preset(%s) = %q with %d statuses, %v", key, w.Key(), len(w.Statuses()), err)
		}
	}
	if _, err := port.Preset(owner, "nao_existe"); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("Preset of an unknown key: err = %v, want not found", err)
	}
	// app/workflow's settings:read applies: no caller, no presets.
	if _, err := port.Preset(context.Background(), testkit.PresetProntaEntrega); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("Preset with no caller: err = %v, want unauthenticated", err)
	}
}

type portalCatalogStub struct {
	published bool
	ensured   []string
	field     appcatalog.StoreAttribute
	err       error
}

func (s *portalCatalogStub) HasPublished(context.Context) (bool, error) { return s.published, s.err }

func (s *portalCatalogStub) EnsureCategories(_ context.Context, names []string) error {
	s.ensured = names
	return s.err
}

func (s *portalCatalogStub) EnsureField(context.Context, string, []string) (shared.AttributeID, error) {
	return s.field.ID, s.err
}

func (s *portalCatalogStub) FieldForStore(context.Context, shared.AttributeID) (appcatalog.StoreAttribute, error) {
	return s.field, s.err
}

func TestPortalCatalog_MapsFieldAndPassesTheRestThrough(t *testing.T) {
	t.Parallel()
	id := shared.AttributeID(shared.NewV7(1, [10]byte{1}))
	a, b := shared.AttributeValueID(shared.NewV7(1, [10]byte{2})), shared.AttributeValueID(shared.NewV7(1, [10]byte{3}))
	stub := &portalCatalogStub{published: true, field: appcatalog.StoreAttribute{
		ID: id, Name: "Serve em", Position: 4,
		Values: []appcatalog.StoreAttributeValue{{ID: a, Label: "CB 500X"}, {ID: b, Label: "Tenere 700"}},
	}}
	port := inproc.NewPortalCatalog(stub)
	ctx := context.Background()

	f, err := port.Field(ctx, id)
	if err != nil || f.ID != id || f.Name != "Serve em" || len(f.Values) != 2 || f.Values[0].ID != a || f.Values[1].Label != "Tenere 700" {
		t.Errorf("Field = %+v, %v; want the values in order", f, err)
	}
	if ok, err := port.HasPublished(ctx); err != nil || !ok {
		t.Errorf("HasPublished = %v, %v", ok, err)
	}
	if err := port.EnsureCategories(ctx, []string{"Bancos", "Rodas"}); err != nil || len(stub.ensured) != 2 {
		t.Errorf("EnsureCategories: err = %v, ensured = %v", err, stub.ensured)
	}
	if got, err := port.EnsureField(ctx, "Serve em", nil); err != nil || got != id {
		t.Errorf("EnsureField = %v, %v", got, err)
	}

	stub.err = appcatalog.ErrNotOnStore
	if _, err := port.Field(ctx, id); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("Field with a refusal: err = %v, want the catalog's error", err)
	}
	if _, err := port.HasPublished(ctx); err == nil {
		t.Error("HasPublished hid the catalog's error")
	}
}
