package authz

import (
	"context"
	"errors"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var (
	user    = shared.UserID(shared.NewV7(1, [10]byte{1}))
	tenant  = shared.TenantID(shared.NewV7(2, [10]byte{2}))
	account = shared.ClientAccountID(shared.NewV7(3, [10]byte{3}))
)

func staff(t *testing.T, role shared.Role) shared.Principal {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(user, tenant, role)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func tenantless(t *testing.T) shared.Principal {
	t.Helper()
	p, err := shared.NewBackofficePrincipal(user, shared.TenantID{}, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func client(t *testing.T) shared.Principal {
	t.Helper()
	p, err := shared.NewClientPrincipal(account)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRequire_GrantsWhatTheRoleAllows(t *testing.T) {
	t.Parallel()

	ctx := WithPrincipal(context.Background(), staff(t, shared.RoleAdmin))
	got, err := Require(ctx, identity.PermMembersManage)
	if err != nil {
		t.Fatalf("Require error = %v", err)
	}
	if got.UserID() != user || got.TenantID() != tenant {
		t.Errorf("Require returned %+v, want the caller", got)
	}
}

func TestRequire_Denies(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ctx     func(t *testing.T) context.Context
		perm    identity.Permission
		wantErr error
	}{
		{
			name:    "no principal",
			ctx:     func(*testing.T) context.Context { return context.Background() },
			perm:    identity.PermOrderRead,
			wantErr: shared.ErrUnauthenticated,
		},
		{
			name: "role lacks the permission",
			ctx: func(t *testing.T) context.Context {
				return WithPrincipal(context.Background(), staff(t, shared.RoleStaff))
			},
			perm:    identity.PermSettingsWrite,
			wantErr: shared.ErrForbidden,
		},
		{
			name:    "staff user without a tenant",
			ctx:     func(t *testing.T) context.Context { return WithPrincipal(context.Background(), tenantless(t)) },
			perm:    identity.PermOrderRead,
			wantErr: ErrTenantRequired,
		},
		{
			// Client accounts never use admin use cases (docs/architecture.md section 5.1).
			name:    "client account",
			ctx:     func(t *testing.T) context.Context { return WithPrincipal(context.Background(), client(t)) },
			perm:    identity.PermOrderRead,
			wantErr: shared.ErrForbidden,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			p, err := Require(tt.ctx(t), tt.perm)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Require error = %v, want %v", err, tt.wantErr)
			}
			if !p.IsZero() {
				t.Errorf("Require returned %+v on error, want the zero principal", p)
			}
		})
	}
}

func TestErrTenantRequired_IsForbidden(t *testing.T) {
	t.Parallel()

	if !errors.Is(ErrTenantRequired, shared.ErrForbidden) {
		t.Error("ErrTenantRequired should match shared.ErrForbidden")
	}
}

func TestRequireUser(t *testing.T) {
	t.Parallel()

	for _, p := range []shared.Principal{tenantless(t), staff(t, shared.RoleViewer)} {
		got, err := RequireUser(WithPrincipal(context.Background(), p))
		if err != nil || got != p {
			t.Errorf("RequireUser(%+v) = %+v, %v", p, got, err)
		}
	}
	if _, err := RequireUser(context.Background()); !errors.Is(err, shared.ErrUnauthenticated) {
		t.Errorf("no principal error = %v, want ErrUnauthenticated", err)
	}
	if _, err := RequireUser(WithPrincipal(context.Background(), client(t))); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("client error = %v, want ErrForbidden", err)
	}
}

func TestWithPrincipal_SetsTheStaffScope(t *testing.T) {
	t.Parallel()

	// A stale scope must not survive: the staff principal decides the tenant.
	stale := appshared.WithScope(context.Background(), appshared.Scope{TenantID: shared.TenantID(shared.NewV7(9, [10]byte{9}))})
	ctx := WithPrincipal(stale, staff(t, shared.RoleOwner))

	want := appshared.Scope{TenantID: tenant, UserID: user}
	if got := appshared.ScopeFrom(ctx); got != want {
		t.Errorf("scope = %+v, want %+v", got, want)
	}
	if got, ok := PrincipalFrom(ctx); !ok || got.UserID() != user {
		t.Errorf("PrincipalFrom = %+v, %v", got, ok)
	}

	noTenant := WithPrincipal(context.Background(), tenantless(t))
	if got := appshared.ScopeFrom(noTenant); got != (appshared.Scope{UserID: user}) {
		t.Errorf("tenant-less scope = %+v, want only the user", got)
	}
}

func TestWithPrincipal_ClientOnAStorePageKeepsOnlyTheStoreTenant(t *testing.T) {
	t.Parallel()

	// A logged-in client on a store page. Adding the account to the store's
	// scope would let RLS read the whole store plus the client's orders at
	// every other store (ADR 0009). The account stays on the principal for
	// use cases that write it as a column, such as checkout.
	store := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
	ctx := WithPrincipal(store, client(t))

	if got, want := appshared.ScopeFrom(ctx), (appshared.Scope{TenantID: tenant, Store: true}); got != want {
		t.Errorf("scope = %+v, want %+v", got, want)
	}
	if p, ok := PrincipalFrom(ctx); !ok || p.ClientAccountID() != account {
		t.Errorf("PrincipalFrom = %+v, %v; want the client", p, ok)
	}
}

func TestWithPrincipal_ClientAreaScopesTheAccountOnly(t *testing.T) {
	t.Parallel()

	// A stale user id must not survive into a client scope either.
	stale := appshared.WithScope(context.Background(), appshared.Scope{UserID: user})
	ctx := WithPrincipal(stale, client(t))

	if got, want := appshared.ScopeFrom(ctx), (appshared.Scope{ClientAccountID: account}); got != want {
		t.Errorf("scope = %+v, want %+v", got, want)
	}
}

func TestRequireClient(t *testing.T) {
	t.Parallel()

	ctx := WithPrincipal(context.Background(), client(t))
	got, err := RequireClient(ctx)
	if err != nil || got.ClientAccountID() != account {
		t.Fatalf("RequireClient = %+v, %v; want the client", got, err)
	}

	denied := []struct {
		name string
		ctx  context.Context
		want error
	}{
		{"no principal", context.Background(), shared.ErrUnauthenticated},
		{"staff token", WithPrincipal(context.Background(), staff(t, shared.RoleOwner)), shared.ErrForbidden},
		// A client-area call that went through the store page middleware: RLS
		// would see the whole store, so the client area refuses to run.
		{"client on a store scope", WithPrincipal(appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true}), client(t)), ErrScopeMismatch},
	}
	for _, d := range denied {
		if _, err := RequireClient(d.ctx); !errors.Is(err, d.want) {
			t.Errorf("%s: error = %v, want %v", d.name, err, d.want)
		}
	}
}

func TestRequire_RefusesAScopeThatDoesNotMatchTheCaller(t *testing.T) {
	t.Parallel()

	// A staff token for one store with the RLS scope of another, as when a
	// store page middleware runs after authn on a store host (ADR 0009).
	other := shared.TenantID(shared.NewV7(9, [10]byte{9}))
	ctx := appshared.WithScope(WithPrincipal(context.Background(), staff(t, shared.RoleOwner)), appshared.Scope{TenantID: other})

	if _, err := Require(ctx, identity.PermOrderRead); !errors.Is(err, ErrScopeMismatch) || !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Require error = %v, want ErrScopeMismatch", err)
	}
	if _, err := RequireUser(ctx); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("RequireUser error = %v, want ErrScopeMismatch", err)
	}
}

func TestWithPrincipal_IgnoresTheZeroPrincipal(t *testing.T) {
	t.Parallel()

	ctx := WithPrincipal(context.Background(), shared.Principal{})
	if _, ok := PrincipalFrom(ctx); ok {
		t.Error("PrincipalFrom reports a principal after WithPrincipal(zero)")
	}
	if got := appshared.ScopeFrom(ctx); got != (appshared.Scope{}) {
		t.Errorf("scope = %+v, want zero", got)
	}
}

func system(t *testing.T, store shared.TenantID) shared.Principal {
	t.Helper()
	p, err := shared.NewSystemPrincipal(store)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// TestWithPrincipal_SetsTheSystemScope: a platform job's scope is its store
// with System set, which RLS tells from a store page's (ADR 0032).
func TestWithPrincipal_SetsTheSystemScope(t *testing.T) {
	t.Parallel()
	ctx := WithPrincipal(context.Background(), system(t, tenant))
	if got, want := appshared.ScopeFrom(ctx), (appshared.Scope{TenantID: tenant, System: true}); got != want {
		t.Errorf("scope = %+v, want %+v", got, want)
	}
}

func TestRequireSystem(t *testing.T) {
	t.Parallel()
	if p, err := RequireSystem(WithPrincipal(context.Background(), system(t, tenant))); err != nil || p.TenantID() != tenant {
		t.Fatalf("RequireSystem = %v, %v; want the system principal", p, err)
	}
	for name, c := range map[string]struct {
		ctx  context.Context
		want error
	}{
		"nobody":           {context.Background(), shared.ErrUnauthenticated},
		"a staff owner":    {WithPrincipal(context.Background(), staff(t, shared.RoleOwner)), ErrNotSystem},
		"a client":         {WithPrincipal(context.Background(), client(t)), ErrNotSystem},
		"a store page":     {appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant}), shared.ErrUnauthenticated},
		"a replaced scope": {appshared.WithScope(WithPrincipal(context.Background(), system(t, tenant)), appshared.Scope{TenantID: tenant}), ErrScopeMismatch},
	} {
		if _, err := RequireSystem(c.ctx); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}

// TestRequireSystem_ScopeOfAnotherTenant: a job built for one store never
// runs in another's scope (security review of 6.1, L2).
func TestRequireSystem_ScopeOfAnotherTenant(t *testing.T) {
	t.Parallel()
	other := shared.TenantID(shared.NewV7(9, [10]byte{9}))
	ctx := appshared.WithScope(WithPrincipal(context.Background(), system(t, tenant)), appshared.Scope{TenantID: other, System: true})
	if _, err := RequireSystem(ctx); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("err = %v, want ErrScopeMismatch", err)
	}
}

// TestStaffUseCases_RefuseTheSystemPrincipal: a platform job holds no
// role, so no permission check passes for it.
func TestStaffUseCases_RefuseTheSystemPrincipal(t *testing.T) {
	t.Parallel()
	ctx := WithPrincipal(context.Background(), system(t, tenant))
	if _, err := Require(ctx, identity.PermOrderRead); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("Require = %v, want forbidden", err)
	}
	if _, err := RequireClient(ctx); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("RequireClient = %v, want forbidden", err)
	}
}

// TestGrantSystem: Require lets the system principal through for exactly
// the permissions GrantSystem granted, in its own store's system scope, and
// only there (ADR 0039, decided during the build).
func TestGrantSystem(t *testing.T) {
	t.Parallel()
	ctx, err := GrantSystem(WithPrincipal(context.Background(), system(t, tenant)), identity.PermOrderWrite)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Require(ctx, identity.PermOrderWrite); err != nil || got.TenantID() != tenant || got.Audience() != shared.AudienceSystem {
		t.Errorf("a granted permission: %+v, %v; want the system principal", got, err)
	}
	if _, err := Require(ctx, identity.PermOrderOverride); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a permission not granted: %v, want forbidden", err)
	}
	other := shared.TenantID(shared.NewV7(9, [10]byte{9}))
	moved := appshared.WithScope(ctx, appshared.Scope{TenantID: other, System: true})
	if _, err := Require(moved, identity.PermOrderWrite); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("the grant in another store's scope: %v, want ErrScopeMismatch", err)
	}
	// The grant is the system's: a staff caller keeps its own role's rights,
	// and another store's system principal finds no grant for its store.
	staffCtx := WithPrincipal(ctx, staff(t, shared.RoleViewer))
	if _, err := Require(staffCtx, identity.PermOrderWrite); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a Visualizador under the grant: %v, want forbidden", err)
	}
	otherSystem := WithPrincipal(ctx, system(t, other))
	if _, err := Require(otherSystem, identity.PermOrderWrite); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("another store's system principal under the grant: %v, want forbidden", err)
	}
	for name, c := range map[string]context.Context{
		"no caller": context.Background(), "a staff caller": WithPrincipal(context.Background(), staff(t, shared.RoleOwner)),
	} {
		if _, err := GrantSystem(c, identity.PermOrderWrite); err == nil {
			t.Errorf("GrantSystem for %s: no error, want RequireSystem's", name)
		}
	}
}

// storePage is the scope the store page middleware sets (ADR 0033).
func storePage() context.Context {
	return appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, Store: true})
}

func TestRequireStore(t *testing.T) {
	t.Parallel()

	system, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("anonymous on a store page", func(t *testing.T) {
		t.Parallel()
		got, err := RequireStore(storePage())
		if err != nil || got != (StoreCaller{Tenant: tenant}) {
			t.Errorf("RequireStore = %+v, %v", got, err)
		}
	})
	t.Run("a client on a store page", func(t *testing.T) {
		t.Parallel()
		ctx := WithPrincipal(storePage(), client(t))
		got, err := RequireStore(ctx)
		if err != nil || got != (StoreCaller{Tenant: tenant, Client: account}) {
			t.Errorf("RequireStore = %+v, %v", got, err)
		}
		if scope := appshared.ScopeFrom(ctx); scope != (appshared.Scope{TenantID: tenant, Store: true}) {
			t.Errorf("the client changed the scope to %+v", scope)
		}
	})
	refused := map[string]context.Context{
		"a staff token on a store page":   WithPrincipal(storePage(), staff(t, shared.RoleOwner)),
		"a platform job on a store page":  WithPrincipal(storePage(), system),
		"a tenant scope without the mark": appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant}),
		"the client area":                 WithPrincipal(context.Background(), client(t)),
		"a staff scope":                   WithPrincipal(context.Background(), staff(t, shared.RoleOwner)),
		"no scope":                        context.Background(),
		"a broken store scope":            appshared.WithScope(context.Background(), appshared.Scope{Store: true}),
	}
	for name, ctx := range refused {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := RequireStore(ctx); !errors.Is(err, ErrNotStore) || !errors.Is(err, shared.ErrForbidden) {
				t.Errorf("RequireStore = %v, want ErrNotStore", err)
			}
		})
	}
}

// A staff or system token that reached a store page keeps the store page
// scope, so no staff or platform use case runs on it (ADR 0033).
func TestWithPrincipal_StaffOnAStorePageFailsClosed(t *testing.T) {
	t.Parallel()

	ctx := WithPrincipal(storePage(), staff(t, shared.RoleOwner))
	if scope := appshared.ScopeFrom(ctx); scope != (appshared.Scope{TenantID: tenant, Store: true}) {
		t.Errorf("scope = %+v, want the store page's", scope)
	}
	if _, err := Require(ctx, identity.PermOrderRead); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("Require = %v, want ErrScopeMismatch", err)
	}
	system, err := shared.NewSystemPrincipal(tenant)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RequireSystem(WithPrincipal(storePage(), system)); !errors.Is(err, ErrScopeMismatch) {
		t.Errorf("RequireSystem = %v, want ErrScopeMismatch", err)
	}
}

// A client on a tenant scope without the store page mark (an invitation's,
// a sign-up's) gets its account alone, never that tenant (security review
// of PR B).
func TestWithPrincipal_ClientOnAnUnmarkedTenantScopeGetsItsAccount(t *testing.T) {
	t.Parallel()

	ctx := WithPrincipal(appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant}), client(t))
	if got := appshared.ScopeFrom(ctx); got != (appshared.Scope{ClientAccountID: account}) {
		t.Errorf("scope = %+v, want the account only", got)
	}
}
