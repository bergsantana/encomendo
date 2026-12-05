package tenancy_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func (h *harness) notices(t *testing.T) *apptenancy.Notices {
	t.Helper()
	n, err := apptenancy.NewNotices(apptenancy.Deps{Tenants: h.store, Notices: h.store, Users: h.users, Tx: h.tx})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// emailsOf lists the addresses of an audience, in order.
func emailsOf(a apptenancy.Audience) []string {
	out := []string{}
	for _, r := range a.Recipients {
		out = append(out, r.Email.String())
	}
	return out
}

func systemOf(t *testing.T, tenant shared.TenantID) context.Context {
	t.Helper()
	p, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	return authz.WithPrincipal(context.Background(), p)
}

func TestMine_AnyRoleSeesItsOwnMembership(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	cases := []struct {
		name string
		user shared.UserID
		role shared.Role
		on   bool
	}{
		{"owner", tm.owner, shared.RoleOwner, true},
		{"admin", tm.admin, shared.RoleAdmin, false},
		{"staff", tm.staff, shared.RoleStaff, false},
		{"viewer", tm.viewer, shared.RoleViewer, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := h.svc.Mine(tm.as(t, c.user, c.role))
			if err != nil {
				t.Fatal(err)
			}
			want := apptenancy.MyMembershipView{Store: tm.store, StoreName: "Loja altarpm", Role: c.role, NotifyStoreOrders: c.on, NotifyNewLeads: c.on, Version: 1}
			if got != want {
				t.Errorf("Mine = %+v, want %+v", got, want)
			}
		})
	}
}

func TestMine_OwnStoreOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	other, otherOwner := h.newStore(t, "outra")
	h.join(t, other, tm.staff, shared.RoleAdmin)

	got, err := h.svc.Mine(as(t, tm.staff, other, shared.RoleAdmin))
	if err != nil || got.Store != other || got.Role != shared.RoleAdmin || got.StoreName != "Loja outra" {
		t.Errorf("in the second store: %+v, %v", got, err)
	}
	// A token for a store the user is not in finds no membership, even though
	// the other store's owner has one.
	if _, err := h.svc.Mine(as(t, tm.viewer, other, shared.RoleViewer)); !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("a stranger: err = %v, want ErrNotFound", err)
	}
	if got, err := h.svc.Mine(as(t, otherOwner, other, shared.RoleOwner)); err != nil || got.Store != other {
		t.Errorf("other owner: %+v, %v", got, err)
	}
}

func TestMine_RefusesWhoIsNotAStoreUser(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	if _, err := h.svc.Mine(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("no caller: err = %v, want ErrUnauthenticated", err)
	}
	if _, err := h.svc.Mine(as(t, tm.owner, shared.TenantID{}, "")); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("no store: err = %v, want ErrTenantRequired", err)
	}
	account, err := shared.NewClientPrincipal(shared.ClientAccountID(h.ids.NewID()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Mine(authz.WithPrincipal(context.Background(), account)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a client: err = %v, want ErrForbidden", err)
	}
	if _, err := h.svc.Mine(systemOf(t, tm.store)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a system principal: err = %v, want ErrForbidden", err)
	}
}

func TestSetNotifications_EveryRoleSetsItsOwnSwitch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	for _, c := range []struct {
		name string
		user shared.UserID
		role shared.Role
		on   bool
	}{
		{"owner turns it off", tm.owner, shared.RoleOwner, false},
		{"admin turns it on", tm.admin, shared.RoleAdmin, true},
		{"staff turns it on", tm.staff, shared.RoleStaff, true},
		{"viewer turns it on", tm.viewer, shared.RoleViewer, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := tm.as(t, c.user, c.role)
			got, err := h.svc.SetNotifications(ctx, apptenancy.SetNotificationsInput{StoreOrders: c.on, Version: 1})
			if err != nil {
				t.Fatal(err)
			}
			if got.NotifyStoreOrders != c.on || got.Version != 2 || got.Role != c.role || got.Store != tm.store {
				t.Errorf("view = %+v, want switch %v at version 2", got, c.on)
			}
			if again, err := h.svc.Mine(ctx); err != nil || again != got {
				t.Errorf("Mine = %+v, %v; want %+v", again, err, got)
			}
		})
	}
	// Each change touched its own member only.
	if r, _ := h.store.Member(tm.store, tm.owner); r.StoreOrderNotices || r.Version != 2 {
		t.Errorf("owner = %+v", r)
	}
	if r, _ := h.store.Member(tm.store, tm.viewer); !r.StoreOrderNotices || r.Version != 2 {
		t.Errorf("viewer = %+v", r)
	}
}

func TestSetNotifications_StaleVersionConflicts(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	ctx := tm.as(t, tm.staff, shared.RoleStaff)
	if _, err := h.svc.SetNotifications(ctx, apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	_, err := h.svc.SetNotifications(ctx, apptenancy.SetNotificationsInput{StoreOrders: false, Version: 1})
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Fatalf("stale version: err = %v, want ErrVersionConflict", err)
	}
	if r, _ := h.store.Member(tm.store, tm.staff); !r.StoreOrderNotices || r.Version != 2 {
		t.Errorf("the conflict changed the member: %+v", r)
	}
}

func TestSetNotifications_ConcurrentWriteConflicts(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	// The store refuses the write as a concurrent change would.
	h.store.Fail("UpdateStoreOrderNotices", shared.ErrVersionConflict)
	_, err := h.svc.SetNotifications(tm.as(t, tm.staff, shared.RoleStaff), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1})
	if !errors.Is(err, shared.ErrVersionConflict) {
		t.Errorf("err = %v, want ErrVersionConflict", err)
	}
}

func TestSetNotifications_OwnStoreOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	other, otherOwner := h.newStore(t, "outra")
	// A token naming a store the user is not in changes nothing.
	_, err := h.svc.SetNotifications(as(t, tm.staff, other, shared.RoleStaff), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1})
	if !errors.Is(err, shared.ErrNotFound) {
		t.Errorf("a stranger: err = %v, want ErrNotFound", err)
	}
	if r, _ := h.store.Member(other, otherOwner); !r.StoreOrderNotices || r.Version != 1 {
		t.Errorf("the other store's owner changed: %+v", r)
	}
	if _, err := h.svc.SetNotifications(as(t, tm.staff, shared.TenantID{}, ""), apptenancy.SetNotificationsInput{Version: 1}); !errors.Is(err, authz.ErrTenantRequired) {
		t.Errorf("no store: err = %v, want ErrTenantRequired", err)
	}
}

func TestChangeRole_KeepsTheSwitch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	if _, err := h.svc.SetNotifications(tm.as(t, tm.staff, shared.RoleStaff), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ChangeRole(tm.as(t, tm.owner, shared.RoleOwner), apptenancy.ChangeRoleInput{UserID: tm.staff, Role: "viewer"}); err != nil {
		t.Fatal(err)
	}
	if r, _ := h.store.Member(tm.store, tm.staff); r.Role != shared.RoleViewer || !r.StoreOrderNotices {
		t.Errorf("after the role change: %+v, want viewer with the switch on", r)
	}
}

func TestStoreOrderAudience_OnlyMembersWithTheSwitchOn(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	other, _ := h.newStore(t, "outra")

	got, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil {
		t.Fatal(err)
	}
	if got.StoreName != "Loja altarpm" || !slices.Equal(emailsOf(got), []string{"altarpm@ex.com"}) {
		t.Fatalf("audience = %+v, want the owner only", got)
	}

	for _, u := range []struct {
		user shared.UserID
		role shared.Role
	}{{tm.viewer, shared.RoleViewer}, {tm.admin, shared.RoleAdmin}} {
		if _, err := h.svc.SetNotifications(tm.as(t, u.user, u.role), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.svc.SetNotifications(tm.as(t, tm.owner, shared.RoleOwner), apptenancy.SetNotificationsInput{StoreOrders: false, Version: 1}); err != nil {
		t.Fatal(err)
	}
	got, err = h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil {
		t.Fatal(err)
	}
	if emails := emailsOf(got); !slices.Equal(emails, []string{"adm@ex.com", "vie@ex.com"}) {
		t.Errorf("recipients = %v, want the admin then the viewer (oldest first)", emails)
	}

	// The other store's audience is its own owner, never this store's members.
	if o, err := h.notices(t).StoreOrderAudience(systemOf(t, other)); err != nil || o.StoreName != "Loja outra" || len(o.Recipients) != 1 {
		t.Errorf("other store = %+v, %v", o, err)
	}
}

// TestOwnerAudience_TheDonosWhateverTheirSwitch: the e-mails about the
// store's plan and bills go to its owners only, even with "Avisos por
// e-mail" off, and never to another store's (ADR 0049). Without the Members
// port it is an error, not a panic; a staff caller is refused.
func TestOwnerAudience_TheDonosWhateverTheirSwitch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	other, _ := h.newStore(t, "outra")
	if _, err := h.svc.SetNotifications(tm.as(t, tm.owner, shared.RoleOwner), apptenancy.SetNotificationsInput{StoreOrders: false, Version: 1}); err != nil {
		t.Fatal(err)
	}
	n, err := apptenancy.NewNotices(apptenancy.Deps{Tenants: h.store, Notices: h.store, Members: h.store, Users: h.users, Tx: h.tx})
	if err != nil {
		t.Fatal(err)
	}
	got, err := n.OwnerAudience(systemOf(t, tm.store))
	if err != nil {
		t.Fatal(err)
	}
	if got.StoreName != "Loja altarpm" || !slices.Equal(emailsOf(got), []string{"altarpm@ex.com"}) {
		t.Errorf("audience = %+v, want the owner alone", got)
	}
	if o, err := n.OwnerAudience(systemOf(t, other)); err != nil || !slices.Equal(emailsOf(o), []string{"outra@ex.com"}) {
		t.Errorf("other store = %+v, %v", o, err)
	}
	if _, err := n.OwnerAudience(tm.as(t, tm.owner, shared.RoleOwner)); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a staff caller: %v, want ErrForbidden", err)
	}
	if _, err := h.notices(t).OwnerAudience(systemOf(t, tm.store)); err == nil {
		t.Error("without Members: no error")
	}
}

func TestNewLeadAudience_ItsOwnSwitch(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	on, off := true, false
	// The staff member asks for Interessados only; the owner turns them off
	// and keeps the store orders; nil leaves the admin's as stored.
	steps := []struct {
		user shared.UserID
		role shared.Role
		in   apptenancy.SetNotificationsInput
	}{
		{tm.staff, shared.RoleStaff, apptenancy.SetNotificationsInput{NewLeads: &on, Version: 1}},
		{tm.owner, shared.RoleOwner, apptenancy.SetNotificationsInput{StoreOrders: true, NewLeads: &off, Version: 1}},
		{tm.admin, shared.RoleAdmin, apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1}},
	}
	for _, s := range steps {
		got, err := h.svc.SetNotifications(tm.as(t, s.user, s.role), s.in)
		if err != nil || (s.in.NewLeads != nil && got.NotifyNewLeads != *s.in.NewLeads) {
			t.Fatalf("%s: %+v, %v", s.role, got, err)
		}
	}
	leads, err := h.notices(t).NewLeadAudience(systemOf(t, tm.store))
	if err != nil || !slices.Equal(emailsOf(leads), []string{"sta@ex.com"}) {
		t.Errorf("new lead audience = %v, %v; want the staff member only", emailsOf(leads), err)
	}
	orders, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil || slices.Contains(emailsOf(orders), "sta@ex.com") || !slices.Contains(emailsOf(orders), "altarpm@ex.com") {
		t.Errorf("store order audience = %v, %v", emailsOf(orders), err)
	}
	if _, err := h.notices(t).NewLeadAudience(tm.as(t, tm.owner, shared.RoleOwner)); err == nil {
		t.Error("a staff caller read the new lead audience")
	}
}

func TestStoreOrderAudience_NoRecipientsIsAnEmptyList(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	if _, err := h.svc.SetNotifications(tm.as(t, tm.owner, shared.RoleOwner), apptenancy.SetNotificationsInput{StoreOrders: false, Version: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil || got.Recipients == nil || len(got.Recipients) != 0 {
		t.Errorf("audience = %+v, %v; want a store name and no recipients", got, err)
	}
}

func TestStoreOrderAudience_LeavesOutAnUnusableEmail(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	legacy := h.user(t, "Antiga", "antiga@exemplo.com.br")
	h.users.Add(apptenancy.UserSummary{ID: legacy, Name: "Antiga", Email: "josé@ex.com"}) // from before ASCII-only emails
	h.join(t, tm.store, legacy, shared.RoleAdmin)
	if _, err := h.svc.SetNotifications(as(t, legacy, tm.store, shared.RoleAdmin), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil || !slices.Equal(emailsOf(got), []string{"altarpm@ex.com"}) {
		t.Errorf("audience = %+v, %v; want the owner only", got, err)
	}
}

func TestStoreOrderAudience_AMemberWhoWasRemovedIsGone(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	if _, err := h.svc.SetNotifications(tm.as(t, tm.staff, shared.RoleStaff), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1}); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.notices(t).StoreOrderAudience(systemOf(t, tm.store)); !slices.Contains(emailsOf(got), "sta@ex.com") {
		t.Fatalf("before the removal: %v, want the staff member in", emailsOf(got))
	}
	if err := h.svc.RemoveMember(tm.as(t, tm.owner, shared.RoleOwner), tm.staff); err != nil {
		t.Fatal(err)
	}
	got, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil || !slices.Equal(emailsOf(got), []string{"altarpm@ex.com"}) {
		t.Errorf("after the removal: %v, %v; want the owner only", emailsOf(got), err)
	}
}

func TestStoreOrderAudience_APendingInvitationIsNotInIt(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	if _, err := h.svc.InviteMember(tm.as(t, tm.owner, shared.RoleOwner), apptenancy.InviteMemberInput{Email: "convidado@ex.com", Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	got, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store))
	if err != nil || !slices.Equal(emailsOf(got), []string{"altarpm@ex.com"}) {
		t.Errorf("audience = %v, %v; want the owner only", emailsOf(got), err)
	}
}

func TestStoreOrderAudience_RefusesTheStorePageScope(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	page := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tm.store, Store: true})
	if _, err := h.notices(t).StoreOrderAudience(page); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("a store page with no caller: err = %v, want ErrUnauthenticated", err)
	}
	// A system principal on a store page scope keeps that scope, so the use
	// case fails closed instead of reading with the page's rights.
	p, err := shared.NewSystemPrincipal(tm.store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.notices(t).StoreOrderAudience(authz.WithPrincipal(page, p)); !errors.Is(err, authz.ErrScopeMismatch) {
		t.Errorf("a system principal on a store page: err = %v, want ErrScopeMismatch", err)
	}
}

func TestNewNotices_RefusesAMissingPort(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	good := apptenancy.Deps{Tenants: h.store, Notices: h.store, Users: h.users, Tx: h.tx}
	for name, edit := range map[string]func(*apptenancy.Deps){
		"no tenants": func(d *apptenancy.Deps) { d.Tenants = nil },
		"no notices": func(d *apptenancy.Deps) { d.Notices = nil },
		"no users":   func(d *apptenancy.Deps) { d.Users = nil },
		"no tx":      func(d *apptenancy.Deps) { d.Tx = nil },
	} {
		d := good
		edit(&d)
		if _, err := apptenancy.NewNotices(d); err == nil {
			t.Errorf("%s: Notices were made", name)
		}
	}
}

func TestSetNotifications_WithoutTheNoticesPortIsAnError(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	svc := apptenancy.NewService(apptenancy.Deps{Tenants: h.store, Members: h.store, Tx: h.tx})
	_, err := svc.SetNotifications(tm.as(t, tm.staff, shared.RoleStaff), apptenancy.SetNotificationsInput{StoreOrders: true, Version: 1})
	if err == nil {
		t.Error("SetNotifications worked with no MemberNotices port")
	}
}

func TestStoreOrderAudience_SystemOnly(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	n := h.notices(t)
	for name, ctx := range map[string]context.Context{
		"an owner":  tm.as(t, tm.owner, shared.RoleOwner),
		"an admin":  tm.as(t, tm.admin, shared.RoleAdmin),
		"no caller": context.Background(),
	} {
		if _, err := n.StoreOrderAudience(ctx); err == nil || !errors.Is(err, shared.ErrForbidden) && !errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s: err = %v, want a refusal", name, err)
		}
	}
	if _, err := n.StoreOrderAudience(tm.as(t, tm.owner, shared.RoleOwner)); !errors.Is(err, authz.ErrNotSystem) {
		t.Errorf("an owner: err = %v, want ErrNotSystem", err)
	}
}

func TestStoreOrderAudience_ReadFailuresPass(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	tm := h.team(t)
	h.store.Fail("NotifiedOfStoreOrders", errBoom)
	if _, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store)); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the read error", err)
	}
	h.store.Fail("NotifiedOfStoreOrders", nil)
	h.users.Fail(errBoom)
	if _, err := h.notices(t).StoreOrderAudience(systemOf(t, tm.store)); !errors.Is(err, errBoom) {
		t.Errorf("err = %v, want the directory error", err)
	}
}
