package tenancy_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/app/tenancy/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

var (
	start   = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	errBoom = errors.New("postgres is down")
)

type harness struct {
	svc       *apptenancy.Service
	lookup    *apptenancy.Lookup
	store     *fake.Store
	users     *fake.Users
	workflows *fake.Workflows
	mailer    *fake.Mailer
	events    *sharedfake.Events
	tx        *sharedfake.TxManager
	clock     *sharedfake.Clock
	ids       *sharedfake.IDs
	secrets   *sharedfake.Secrets
	preset    tenancy.WorkflowRef
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	clock := sharedfake.NewClock(start)
	ids := sharedfake.NewIDs(clock)
	h := &harness{
		store: fake.NewStore(), users: fake.NewUsers(), mailer: fake.NewMailer(), events: sharedfake.NewEvents(),
		tx: sharedfake.NewTxManager(), clock: clock, ids: ids, secrets: sharedfake.NewSecrets(),
		preset: tenancy.WorkflowRef{ID: shared.WorkflowID(ids.NewID()), Version: 1, Name: "Encomenda com montagem"},
	}
	h.workflows = fake.NewWorkflows(h.preset)
	deps := apptenancy.Deps{
		Tenants: h.store, Members: h.store, Notices: h.store, Invitations: h.store,
		Users: h.users, Workflows: h.workflows, Mailer: h.mailer,
		Tx: h.tx, Clock: h.clock, IDs: h.ids, Secrets: h.secrets, Events: h.events,
		Slugs: tenancy.NewSlugPolicy("painel", "api-encomendo"),
	}
	h.svc = apptenancy.NewService(deps)
	h.lookup = apptenancy.NewLookup(deps)
	return h
}

var _ apptenancy.UseCases = (*apptenancy.Service)(nil)
var _ apptenancy.MyMembership = (*apptenancy.Service)(nil)

// user adds a staff account to the directory.
func (h *harness) user(t *testing.T, name, email string) shared.UserID {
	t.Helper()
	id := shared.UserID(h.ids.NewID())
	h.users.Add(apptenancy.UserSummary{ID: id, Name: name, Email: email})
	return id
}

// as returns a context of a staff user acting in tenant with role, as the
// authn middleware builds it.
func as(t *testing.T, user shared.UserID, tenant shared.TenantID, role shared.Role) context.Context {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(user, tenant, role)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

// newStore creates a store owned by a new user and returns both.
func (h *harness) newStore(t *testing.T, slug string) (shared.TenantID, shared.UserID) {
	t.Helper()
	owner := h.user(t, "Dona "+slug, slug+"@ex.com")
	tv, err := h.svc.CreateTenant(as(t, owner, shared.TenantID{}, ""), apptenancy.CreateTenantInput{Name: "Loja " + slug, Slug: slug})
	if err != nil {
		t.Fatalf("CreateTenant(%s): %v", slug, err)
	}
	return tv.ID, owner
}

// join adds user to tenant with role, directly in the store.
func (h *harness) join(t *testing.T, tenant shared.TenantID, user shared.UserID, role shared.Role) {
	t.Helper()
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant})
	err := h.tx.WithinTx(ctx, func(ctx context.Context) error {
		inv, err := tenancy.NewInvitation(tenancy.InvitationSpec{
			ID: shared.InvitationID(h.ids.NewID()), Tenant: tenant, Email: mustEmail(t, "x@ex.com"), Role: role,
			Hash: shared.Secret{9}.Hash(), InvitedBy: user,
		}, h.clock.Now())
		if err != nil {
			return err
		}
		m, err := tenancy.NewMembershipFrom(inv, user, h.clock.Now())
		if err != nil {
			return err
		}
		return h.store.InsertMembership(ctx, m)
	})
	if err != nil {
		t.Fatal(err)
	}
	h.clock.Advance(time.Second) // members join in a clear order
}

func fieldsOf(t *testing.T, err error) []string {
	t.Helper()
	var ve *shared.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("err = %v, want a ValidationError", err)
	}
	var names []string
	for _, f := range ve.Fields {
		names = append(names, f.Field)
	}
	return names
}

// ---- CreateTenant ----

func TestCreateTenant_MakesTheCallerOwnerWithDefaults(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	owner := h.user(t, "Ana", "ana@ex.com")

	tv, err := h.svc.CreateTenant(as(t, owner, shared.TenantID{}, ""), apptenancy.CreateTenantInput{Name: " Alta RPM ", Slug: "altarpm"})
	if err != nil {
		t.Fatal(err)
	}

	if tv.Name != "Alta RPM" || tv.Slug != "altarpm" || !tv.CreatedAt.Equal(start) || tv.ID.IsZero() {
		t.Errorf("tenant = %+v", tv)
	}
	m, ok := h.store.Member(tv.ID, owner)
	if !ok || m.Role != shared.RoleOwner {
		t.Errorf("owner membership = %+v, %v", m, ok)
	}
	// The user alone, to read every store of theirs (ADR 0049 C28), then
	// the new store's own scope, with the creator for the audit trail (ADR
	// 0009).
	if got := h.tx.Scopes(); !slices.Equal(got, []appshared.Scope{{UserID: owner}, {TenantID: tv.ID, UserID: owner}}) {
		t.Errorf("scopes = %+v", got)
	}
	s, err := h.svc.Settings(as(t, owner, tv.ID, shared.RoleOwner))
	if err != nil {
		t.Fatal(err)
	}
	if s.Workflow.Ref != h.preset || s.Editable.DepositPercent != 50 || s.Currency != "BRL" || s.Version != 1 {
		t.Errorf("settings = %+v; want the defaults and the default workflow", s)
	}
	if s.Editable.TimeZone != tenancy.ZoneSaoPaulo || len(s.Workflow.Statuses) != 2 || s.Workflow.Statuses[0].Phase != workflow.PhaseDraft {
		t.Errorf("settings = %+v; want Brasília time and the workflow's statuses", s)
	}
	if got := h.events.Names(); !slices.Equal(got, []string{"tenancy.tenant_created"}) {
		t.Errorf("events = %v", got)
	}
	if e, _ := h.events.Published()[0].(tenancy.TenantCreated); e.Owner != owner || e.Slug != "altarpm" || h.events.Records()[0].TenantID != tv.ID {
		t.Errorf("event = %+v", h.events.Records()[0])
	}
}

func TestCreateTenant_WorksFromAnotherStoreToo(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	first, owner := h.newStore(t, "primeira")

	tv, err := h.svc.CreateTenant(as(t, owner, first, shared.RoleOwner), apptenancy.CreateTenantInput{Name: "Segunda", Slug: "segunda"})

	if err != nil || tv.ID == first {
		t.Fatalf("CreateTenant from a store: %+v, %v", tv, err)
	}
}

func TestCreateTenant_Refuses(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.newStore(t, "altarpm")
	owner := h.user(t, "Bia", "bia@ex.com")
	ctx := as(t, owner, shared.TenantID{}, "")

	_, taken := h.svc.CreateTenant(ctx, apptenancy.CreateTenantInput{Name: "Outra", Slug: "altarpm"})
	_, bad := h.svc.CreateTenant(ctx, apptenancy.CreateTenantInput{Name: "", Slug: "Alta RPM"})
	_, reserved := h.svc.CreateTenant(ctx, apptenancy.CreateTenantInput{Name: "Painel", Slug: "painel"})
	_, anonymous := h.svc.CreateTenant(context.Background(), apptenancy.CreateTenantInput{Name: "X", Slug: "xyz"})
	client, _ := shared.NewClientPrincipal(shared.ClientAccountID(h.ids.NewID()))
	_, asClient := h.svc.CreateTenant(authz.WithPrincipal(context.Background(), client), apptenancy.CreateTenantInput{Name: "X", Slug: "xyz"})

	if !errors.Is(taken, tenancy.ErrSlugTaken) {
		t.Errorf("taken slug: %v, want ErrSlugTaken", taken)
	}
	if got := fieldsOf(t, bad); !slices.Equal(got, []string{"name", "slug"}) {
		t.Errorf("bad input: fields %v", got)
	}
	if got := fieldsOf(t, reserved); !slices.Equal(got, []string{"slug"}) {
		t.Errorf("the admin host's label: fields %v", got)
	}
	if !errors.Is(anonymous, shared.ErrUnauthenticated) || !errors.Is(asClient, shared.ErrForbidden) {
		t.Errorf("no caller: %v; client: %v", anonymous, asClient)
	}
}

// TestCreateTenant_RefusesTheOwnerOfAnUnpaidStore: the Dono of a store
// suspended for not paying Encomendo opens no new store, and so no new
// trial, from that store or from none (ADR 0049 C28). A member of the
// unpaid store who owns nothing there, and the Dono of a store the
// platform suspended, still can; the Dono can again once the store is paid.
func TestCreateTenant_RefusesTheOwnerOfAnUnpaidStore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	unpaid, owner := h.newStore(t, "devedora")
	other, _ := h.newStore(t, "outra")
	h.join(t, other, owner, shared.RoleAdmin)
	staff := h.user(t, "Caio", "caio@ex.com")
	h.join(t, unpaid, staff, shared.RoleStaff)
	h.store.MarkUnpaid(unpaid)
	events := len(h.events.Names())

	for name, ctx := range map[string]context.Context{
		"from no store":       as(t, owner, shared.TenantID{}, ""),
		"from the unpaid one": as(t, owner, unpaid, shared.RoleOwner),
		"from a paid one":     as(t, owner, other, shared.RoleAdmin),
	} {
		if _, err := h.svc.CreateTenant(ctx, apptenancy.CreateTenantInput{Name: "Nova", Slug: "nova"}); !errors.Is(err, tenancy.ErrOwnsUnpaidStore) ||
			errors.Is(err, tenancy.ErrTenantUnpaid) {
			t.Errorf("%s: err = %v, want ErrOwnsUnpaidStore", name, err)
		}
	}
	if got := h.events.Names(); len(got) != events {
		t.Errorf("a refused store published %v", got[events:])
	}

	if _, err := h.svc.CreateTenant(as(t, staff, unpaid, shared.RoleStaff), apptenancy.CreateTenantInput{Name: "Do Caio", Slug: "docaio"}); err != nil {
		t.Errorf("a member who owns nothing unpaid: %v", err)
	}
	suspended, suspendedOwner := h.newStore(t, "suspensa")
	h.store.Suspend(suspended)
	if _, err := h.svc.CreateTenant(as(t, suspendedOwner, shared.TenantID{}, ""), apptenancy.CreateTenantInput{Name: "Outra", Slug: "outra2"}); err != nil {
		t.Errorf("the Dono of a store the platform suspended: %v", err)
	}
}

func TestCreateTenant_ReadingTheCallersStoresFailsAsAServerError(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	owner := h.user(t, "Ana", "ana@ex.com")
	h.store.Fail("MembershipsOfUser", errBoom)
	_, err := h.svc.CreateTenant(as(t, owner, shared.TenantID{}, ""), apptenancy.CreateTenantInput{Name: "X", Slug: "xyz"})
	if !errors.Is(err, errBoom) || errors.Is(err, shared.ErrConflict) {
		t.Errorf("err = %v", err)
	}
}

func TestCreateTenant_FailuresStayServerErrors(t *testing.T) {
	t.Parallel()

	for name, breakIt := range map[string]func(h *harness){
		"workflow":   func(h *harness) { h.workflows.Fail(errBoom) },
		"tenant":     func(h *harness) { h.store.Fail("InsertTenant", errBoom) },
		"settings":   func(h *harness) { h.store.Fail("InsertSettings", errBoom) },
		"membership": func(h *harness) { h.store.Fail("InsertMembership", errBoom) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := newHarness(t)
			owner := h.user(t, "Ana", "ana@ex.com")
			breakIt(h)
			_, err := h.svc.CreateTenant(as(t, owner, shared.TenantID{}, ""), apptenancy.CreateTenantInput{Name: "X", Slug: "xyz"})
			if !errors.Is(err, errBoom) || errors.Is(err, shared.ErrConflict) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// ---- Settings ----

func TestSettings_EveryRoleReadsThem(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, _ := h.newStore(t, "altarpm")
	viewer := h.user(t, "Vi", "vi@ex.com")
	h.join(t, store, viewer, shared.RoleViewer)

	s, err := h.svc.Settings(as(t, viewer, store, shared.RoleViewer))

	if err != nil || s.Version != 1 {
		t.Errorf("viewer reading settings: %+v, %v", s, err)
	}
	if _, err := h.svc.Settings(as(t, viewer, shared.TenantID{}, "")); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("no store selected: %v, want ErrTenantRequired", err)
	}
}

func TestUpdateSettings(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	next := tenancy.Editable{
		StockEnabled: true, AsksDeposit: true, DepositPercent: 30, AssemblyDays: 5, SafetyMarginDays: 1,
		WhatsAppPhone: "5592991234567", TimeZone: tenancy.ZoneManaus,
	}

	saved, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: next, Version: 1})
	if err != nil {
		t.Fatal(err)
	}

	if saved.Editable != next || saved.Version != 2 {
		t.Errorf("saved = %+v; want the new settings at version 2", saved)
	}
	if read, _ := h.svc.Settings(ctx); !equalSettings(read, saved) {
		t.Errorf("read back %+v, want %+v", read, saved)
	}
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: next, Version: 1}); !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("stale version: %v, want ErrVersionConflict", err)
	}
	_, err = h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: tenancy.Editable{DepositPercent: 101}, Version: 2})
	if got := fieldsOf(t, err); !slices.Equal(got, []string{"depositPercent"}) {
		t.Errorf("invalid: fields %v", got)
	}
	_, err = h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: tenancy.Editable{TimeZone: "UTC"}, Version: 2})
	if got := fieldsOf(t, err); !slices.Equal(got, []string{"timeZone"}) {
		t.Errorf("a zone outside the four: fields %v", got)
	}
	if ev, ok := h.events.Published()[len(h.events.Published())-1].(tenancy.SettingsUpdated); !ok || ev.Version != 2 || ev.By != owner {
		t.Errorf("last event = %+v; want settings_updated at version 2 by the owner", h.events.Published()[len(h.events.Published())-1])
	}
}

// equalSettings compares views, whose statuses make them incomparable with ==.
func equalSettings(a, b apptenancy.SettingsView) bool {
	return a.Editable == b.Editable && a.Currency == b.Currency && a.Version == b.Version &&
		a.Workflow.Ref == b.Workflow.Ref && slices.Equal(a.Workflow.Statuses, b.Workflow.Statuses)
}

// "Pedir sinal" (ADR 0039 section 9) changes only when the input says so:
// a client that leaves it out keeps the stored switch, whatever its
// Settings.AsksDeposit holds; the percent is kept while it is off. Only
// settings:write changes it.
func TestUpdateSettings_AsksDeposit(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	next := tenancy.Editable{DepositPercent: 40, AssemblyDays: 3, SafetyMarginDays: 2, TimeZone: tenancy.ZoneManaus}
	steps := []struct {
		name string
		set  *bool
		want bool
	}{
		{"left out keeps it on", nil, true},
		{"turned off", ptrBool(false), false},
		{"left out keeps it off", nil, false},
		{"turned on", ptrBool(true), true},
	}
	for i, step := range steps {
		next.AsksDeposit = !step.want // ignored: the pointer decides
		saved, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: next, AsksDeposit: step.set, Version: i + 1})
		if err != nil || saved.Editable.AsksDeposit != step.want || saved.Editable.DepositPercent != 40 {
			t.Errorf("%s: %+v, %v; want asks %v with the percent kept", step.name, saved.Editable, err, step.want)
		}
	}
	admin := h.user(t, "Ad", "ad@ex.com")
	h.join(t, store, admin, shared.RoleAdmin)
	_, err := h.svc.UpdateSettings(as(t, admin, store, shared.RoleAdmin),
		apptenancy.UpdateSettingsInput{Settings: next, AsksDeposit: ptrBool(false), Version: len(steps) + 1})
	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("an admin turning it off: %v, want ErrForbidden", err)
	}
}

func ptrBool(b bool) *bool { return &b }

// An older client leaves timeZone out of the PUT: the stored zone stays, it
// never falls back to São Paulo (docs/api/openapi.yaml, TimeZone).
func TestUpdateSettings_OmittedTimeZoneKeepsTheStoredOne(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	withZone := tenancy.Editable{DepositPercent: 50, TimeZone: tenancy.ZoneRioBranco}
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: withZone, Version: 1}); err != nil {
		t.Fatal(err)
	}

	saved, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: tenancy.Editable{DepositPercent: 40}, Version: 2})

	if err != nil {
		t.Fatal(err)
	}
	if saved.Editable.TimeZone != tenancy.ZoneRioBranco || saved.Editable.DepositPercent != 40 {
		t.Errorf("saved = %+v, want the deposit changed and America/Rio_Branco kept", saved.Editable)
	}
	read, err := h.svc.Settings(ctx)
	if err != nil || read.Editable.TimeZone != tenancy.ZoneRioBranco {
		t.Errorf("read back zone %q, %v; want America/Rio_Branco", read.Editable.TimeZone, err)
	}
}

// "Capacidade por semana" has no zero to say "leave it": KeepWeeklyCapacity
// keeps the stored value, and without it 0 clears it.
func TestUpdateSettings_WeeklyCapacityKeptOrCleared(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	set := tenancy.Editable{DepositPercent: 50, WeeklyCapacity: 40}
	if _, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: set, Version: 1}); err != nil {
		t.Fatal(err)
	}

	kept, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{
		Settings: tenancy.Editable{DepositPercent: 40, WeeklyCapacity: 7}, KeepWeeklyCapacity: true, Version: 2,
	})
	if err != nil || kept.Editable.WeeklyCapacity != 40 || kept.Editable.DepositPercent != 40 {
		t.Fatalf("kept = %+v, %v; want the capacity 40 and the deposit 40", kept.Editable, err)
	}

	cleared, err := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Settings: tenancy.Editable{DepositPercent: 40}, Version: 3})
	if err != nil || cleared.Editable.WeeklyCapacity != 0 {
		t.Errorf("cleared = %+v, %v; want no limit", cleared.Editable, err)
	}
}

// ---- Status workflow choice ----

// otherPreset publishes a second preset the owner can choose.
func (h *harness) otherPreset() tenancy.WorkflowRef {
	ref := tenancy.WorkflowRef{ID: shared.WorkflowID(h.ids.NewID()), Version: 1, Name: "Pronta entrega"}
	h.workflows.Add(ref, []apptenancy.WorkflowStatus{
		{Key: "draft", Label: "Rascunho", ClientLabel: "Pedido recebido", Phase: workflow.PhaseDraft},
		{Key: "picked_up", Label: "Retirado", ClientLabel: "Retirado", Phase: workflow.PhaseHandedOver},
		{Key: "extra", Label: "Extra", ClientLabel: "Extra", Phase: workflow.PhaseHandedOver},
	})
	return ref
}

func TestChooseStatusWorkflow_SavesItAndPublishesTheEventInTheTransaction(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	other := h.otherPreset()
	before := len(h.events.Published())

	saved, err := h.svc.ChooseStatusWorkflow(ctx, apptenancy.ChooseWorkflowInput{Workflow: other.ID, Version: 1, ExpectedVersion: 1})

	if err != nil {
		t.Fatal(err)
	}
	if saved.Workflow.Ref != other || len(saved.Workflow.Statuses) != 3 || saved.Version != 2 {
		t.Errorf("saved = %+v; want the new workflow with its statuses at version 2", saved)
	}
	if read, err := h.svc.Settings(ctx); err != nil || !equalSettings(read, saved) {
		t.Errorf("read back %+v, %v; want %+v", read, err, saved)
	}
	published := h.events.Published()
	if len(published) != before+1 {
		t.Fatalf("%d events published, want one more", len(published)-before)
	}
	ev, ok := published[before].(tenancy.WorkflowChosen)
	if !ok || ev.Workflow != other.ID || ev.Version != 1 || ev.EventName() != "tenancy.workflow_chosen" {
		t.Errorf("event = %+v", published[before])
	}
	if rec := h.events.Records()[before]; rec.TenantID != store {
		t.Errorf("event stored under %v, want the store", rec.TenantID)
	}
}

func TestChooseStatusWorkflow_OnlyTheOwner(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, _ := h.newStore(t, "altarpm")
	other := h.otherPreset()
	in := apptenancy.ChooseWorkflowInput{Workflow: other.ID, Version: 1, ExpectedVersion: 1}
	for _, role := range []shared.Role{shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		user := h.user(t, string(role), string(role)+"@ex.com")
		h.join(t, store, user, role)

		if _, err := h.svc.ChooseStatusWorkflow(as(t, user, store, role), in); !errors.Is(err, shared.ErrForbidden) {
			t.Errorf("%s: %v, want ErrForbidden", role, err)
		}
	}
	if _, err := h.svc.ChooseStatusWorkflow(context.Background(), in); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("no caller: %v, want ErrUnauthenticated", err)
	}
	if got := h.events.Names(); slices.Contains(got, "tenancy.workflow_chosen") {
		t.Errorf("events = %v; a refused call published one", got)
	}
}

func TestChooseStatusWorkflow_UnknownPresetIsNotFound(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)

	for name, in := range map[string]apptenancy.ChooseWorkflowInput{
		"unknown id":      {Workflow: shared.WorkflowID(h.ids.NewID()), Version: 1, ExpectedVersion: 1},
		"unknown version": {Workflow: h.preset.ID, Version: 9, ExpectedVersion: 1},
		"zero id":         {Version: 1, ExpectedVersion: 1},
	} {
		_, err := h.svc.ChooseStatusWorkflow(ctx, in)
		if !errors.Is(err, tenancy.ErrWorkflowNotFound) || !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("%s: %v, want ErrWorkflowNotFound", name, err)
		}
	}
	if read, _ := h.svc.Settings(ctx); read.Workflow.Ref != h.preset || read.Version != 1 {
		t.Errorf("settings = %+v; a refused choice changed them", read)
	}
}

func TestChooseStatusWorkflow_StaleVersionConflicts(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	other := h.otherPreset()

	_, err := h.svc.ChooseStatusWorkflow(ctx, apptenancy.ChooseWorkflowInput{Workflow: other.ID, Version: 1, ExpectedVersion: 7})

	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("err = %v, want ErrVersionConflict", err)
	}
	if read, _ := h.svc.Settings(ctx); read.Workflow.Ref != h.preset {
		t.Errorf("workflow = %+v; a stale choice changed it", read.Workflow.Ref)
	}
}

func TestChooseStatusWorkflow_FailuresAreNotHidden(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	ctx := as(t, owner, store, shared.RoleOwner)
	other := h.otherPreset()
	in := apptenancy.ChooseWorkflowInput{Workflow: other.ID, Version: 1, ExpectedVersion: 1}

	h.workflows.Fail(errBoom)
	if _, err := h.svc.ChooseStatusWorkflow(ctx, in); !errors.Is(err, errBoom) || errors.Is(err, tenancy.ErrWorkflowNotFound) {
		t.Errorf("a failing preset read: %v, want it passed through", err)
	}
	h.workflows.Fail(nil)
	h.store.Fail("SettingsOf", shared.ErrNotFound)
	if _, err := h.svc.ChooseStatusWorkflow(ctx, in); err == nil || errors.Is(err, shared.ErrNotFound) {
		t.Errorf("a missing settings row: %v, want a 500 that matches no sentinel", err)
	}
	h.store.Fail("SettingsOf", nil)
	h.store.Fail("UpdateSettings", errBoom)
	if _, err := h.svc.ChooseStatusWorkflow(ctx, in); !errors.Is(err, errBoom) {
		t.Errorf("a failing save: %v", err)
	}
	h.store.Fail("UpdateSettings", nil)
	if read, _ := h.svc.Settings(ctx); read.Workflow.Ref != h.preset || read.Version != 1 {
		t.Errorf("settings = %+v; a failed choice must change nothing", read)
	}
}

// A store whose workflow has no published statuses is a bug, not a 404 the
// apps would read as "no such store".
func TestSettings_AMissingWorkflowIsABug(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	h.workflows.Remove(h.preset)

	_, err := h.svc.Settings(as(t, owner, store, shared.RoleOwner))

	if err == nil || errors.Is(err, shared.ErrNotFound) {
		t.Errorf("err = %v, want an error that matches no sentinel", err)
	}
}

// TestSettings_AMissingRowIsABug: every store has settings, so their
// absence is a 500, never a 404 the apps would read as "no such store".
func TestSettings_AMissingRowIsABug(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "altarpm")
	h.store.Fail("SettingsOf", shared.ErrNotFound)
	ctx := as(t, owner, store, shared.RoleOwner)

	_, readErr := h.svc.Settings(ctx)
	_, saveErr := h.svc.UpdateSettings(ctx, apptenancy.UpdateSettingsInput{Version: 1})

	for name, err := range map[string]error{"read": readErr, "update": saveErr} {
		if err == nil || errors.Is(err, shared.ErrNotFound) {
			t.Errorf("%s: %v, want an unmatched error", name, err)
		}
	}
}

func TestUpdateSettings_OnlyTheOwner(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, _ := h.newStore(t, "altarpm")
	admin := h.user(t, "Adm", "adm@ex.com")
	h.join(t, store, admin, shared.RoleAdmin)

	_, err := h.svc.UpdateSettings(as(t, admin, store, shared.RoleAdmin), apptenancy.UpdateSettingsInput{Version: 1})

	if !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("admin: %v, want ErrForbidden", err)
	}
}

// CheckStore refuses a suspended store, passes an active one, and leaves a
// session without a store to the use cases' tenant_required (ADR 0022).
func TestService_CheckStore(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	active, owner := h.newStore(t, "ativa")
	paused, pausedOwner := h.newStore(t, "pausada")
	h.store.Suspend(paused)

	if err := h.svc.CheckStore(as(t, owner, active, shared.RoleOwner)); err != nil {
		t.Errorf("active store: %v", err)
	}
	if err := h.svc.CheckStore(as(t, pausedOwner, paused, shared.RoleOwner)); !errors.Is(err, tenancy.ErrTenantSuspended) {
		t.Errorf("suspended store: %v, want ErrTenantSuspended", err)
	}
	if err := h.svc.CheckStore(as(t, owner, shared.TenantID{}, "")); err != nil {
		t.Errorf("no store selected: %v, want nil", err)
	}
	if err := h.svc.CheckStore(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("no caller: %v", err)
	}
}

// CheckStore in an unpaid store (ADR 0049 section 8): its Dono gets
// ErrUnpaidOwner, which only the routes that work while unpaid let
// through; every other role gets ErrTenantUnpaid. The token's role
// decides, as every use case's authorization does.
func TestService_CheckStoreUnpaid(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "devendo")
	h.store.MarkUnpaid(store)

	if err := h.svc.CheckStore(as(t, owner, store, shared.RoleOwner)); !errors.Is(err, tenancy.ErrUnpaidOwner) {
		t.Errorf("the Dono: %v, want ErrUnpaidOwner", err)
	}
	for _, role := range []shared.Role{shared.RoleAdmin, shared.RoleStaff, shared.RoleViewer} {
		err := h.svc.CheckStore(as(t, owner, store, role))
		if !errors.Is(err, tenancy.ErrTenantUnpaid) || errors.Is(err, tenancy.ErrUnpaidOwner) {
			t.Errorf("%s: %v, want ErrTenantUnpaid and not the Dono's answer", role, err)
		}
	}
}

// A status that cannot be read fails the check, so the request fails closed.
func TestService_CheckStoreFailsClosed(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "falha")
	h.store.Fail("TenantByID", errBoom)

	err := h.svc.CheckStore(as(t, owner, store, shared.RoleOwner))
	if !errors.Is(err, errBoom) || !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("CheckStore = %v, want the read's failure as ErrUnavailable (a 503)", err)
	}
}

// Unpaid reaches the summaries identity reads through the lookup, the
// store not marked suspended (ADR 0049 C17).
func TestLookup_MembershipsCarryUnpaid(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "devendo")
	h.store.MarkUnpaid(store)

	ctx := appshared.WithScope(context.Background(), appshared.Scope{UserID: owner})
	var roles []apptenancy.StoreRole
	err := h.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		roles, err = h.lookup.MembershipsOf(ctx, owner)
		return err
	})
	if err != nil || len(roles) != 1 || !roles[0].Tenant.Unpaid || roles[0].Tenant.Suspended {
		t.Errorf("MembershipsOf = %+v, %v; want the store marked unpaid, not suspended", roles, err)
	}
}

// Suspended reaches the summaries identity reads through the lookup.
func TestLookup_MembershipsCarrySuspension(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	store, owner := h.newStore(t, "marcada")
	h.store.Suspend(store)

	ctx := appshared.WithScope(context.Background(), appshared.Scope{UserID: owner})
	var roles []apptenancy.StoreRole
	err := h.tx.WithinTx(ctx, func(ctx context.Context) error {
		var err error
		roles, err = h.lookup.MembershipsOf(ctx, owner)
		return err
	})
	if err != nil || len(roles) != 1 || !roles[0].Tenant.Suspended {
		t.Errorf("MembershipsOf = %+v, %v; want the store marked suspended", roles, err)
	}
}
