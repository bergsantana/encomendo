package authz

import (
	"context"
	"fmt"
	"slices"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Authorization errors. Both match shared.ErrForbidden.
var (
	// ErrTenantRequired means a staff user called a tenant use case before
	// picking a store: right after sign-up, or with several stores and none
	// chosen (ADR 0010). The API reports it as tenant_required so the apps
	// can open the store picker.
	ErrTenantRequired = fmt.Errorf("authz: no store selected: %w", shared.ErrForbidden)
	// ErrScopeMismatch means the RLS scope in the context is not the one the
	// caller's token gives, so RLS and authorization would judge different
	// rows. It happens when something replaced the scope after WithPrincipal,
	// such as a store page middleware running on a staff request or on a
	// client area route (ADR 0009).
	ErrScopeMismatch = fmt.Errorf("authz: request scope does not match the caller: %w", shared.ErrForbidden)
	// ErrNotSystem means a use case that only a platform job may run (the
	// daily deadline check, ADR 0032) was called by anyone else: a staff
	// user, a client account, or nobody.
	ErrNotSystem = fmt.Errorf("authz: not a platform job: %w", shared.ErrForbidden)
	// ErrNotStore means a store page use case was called outside a store
	// page scope, or by a staff user or a platform job (ADR 0033). Staff
	// preview the store page through admin routes.
	ErrNotStore = fmt.Errorf("authz: not a store page request: %w", shared.ErrForbidden)
)

// StoreCaller is who calls a store page use case: the store, and the client
// account when a client token came with the request.
type StoreCaller struct {
	Tenant shared.TenantID
	Client shared.ClientAccountID // zero when no one is logged in
}

type principalKey struct{}

// WithPrincipal returns a copy of ctx that carries p and the Scope that
// matches it, so RLS never sees more than the caller may:
//   - a staff principal replaces the scope with its own tenant and user;
//   - a system principal (a platform job in one store, ADR 0032) replaces
//     it with its store and System set, which RLS tells from a store page;
//   - a client principal on a store page (the scope already has the store's
//     tenant and the Store mark, set by the store page middleware, which
//     runs first) leaves the scope alone: the account never joins a tenant
//     scope;
//   - a client principal anywhere else gets a scope of its account only;
//   - any other principal on a store page scope leaves the scope alone too,
//     so every use case it reaches fails closed: RequireStore refuses the
//     principal, and Require, RequireUser and RequireSystem refuse the
//     scope (ADR 0033).
//
// The zero principal leaves ctx unchanged. Store page routes attach client
// principals only, and answer 401 to any other token before this runs.
func WithPrincipal(ctx context.Context, p shared.Principal) context.Context {
	if p.IsZero() {
		return ctx
	}
	ctx = context.WithValue(ctx, principalKey{}, p)
	if appshared.ScopeFrom(ctx).Store {
		return ctx
	}
	if p.Audience() == shared.AudienceSystem {
		return appshared.WithScope(ctx, systemScope(p))
	}
	if p.Audience() != shared.AudienceClient {
		return appshared.WithScope(ctx, staffScope(p))
	}
	return appshared.WithScope(ctx, appshared.Scope{ClientAccountID: p.ClientAccountID()})
}

func staffScope(p shared.Principal) appshared.Scope {
	return appshared.Scope{TenantID: p.TenantID(), UserID: p.UserID()}
}

func systemScope(p shared.Principal) appshared.Scope {
	return appshared.Scope{TenantID: p.TenantID(), System: true}
}

// RequireSystem returns the caller when it is a system principal whose RLS
// scope is exactly its own store with System set: the use cases only
// cmd/worker runs call it first (ADR 0032). It returns
// shared.ErrUnauthenticated without a caller, ErrNotSystem for any other
// caller, and ErrScopeMismatch when the scope is not the principal's own
// store, so a job never acts on a store it was not built for (security
// review of 6.1, L2).
func RequireSystem(ctx context.Context) (shared.Principal, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return shared.Principal{}, shared.ErrUnauthenticated
	}
	if p.Audience() != shared.AudienceSystem || !p.HasTenant() {
		return shared.Principal{}, ErrNotSystem
	}
	if appshared.ScopeFrom(ctx) != systemScope(p) {
		return shared.Principal{}, ErrScopeMismatch
	}
	return p, nil
}

// PrincipalFrom returns the caller in ctx and whether there is one.
func PrincipalFrom(ctx context.Context) (shared.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(shared.Principal)
	return p, ok
}

// Require returns the caller when it is a staff user acting in a tenant
// whose role grants perm. Every tenant use case calls it first. It returns
// shared.ErrUnauthenticated without a caller, ErrTenantRequired when no store
// is selected, ErrScopeMismatch when the RLS scope is not the caller's, and
// an error matching shared.ErrForbidden for a client account or a role
// without perm.
//
// A system principal passes only where GrantSystem granted it perm in ctx
// (see GrantSystem), in its own store's system scope; anywhere else it is
// refused as before.
func Require(ctx context.Context, perm identity.Permission) (shared.Principal, error) {
	if p, ok := PrincipalFrom(ctx); ok && p.Audience() == shared.AudienceSystem {
		return requireGranted(ctx, p, perm)
	}
	p, err := RequireUser(ctx)
	if err != nil {
		return shared.Principal{}, err
	}
	if !p.HasTenant() {
		return shared.Principal{}, ErrTenantRequired
	}
	if !identity.Allows(p.Role(), perm) {
		return shared.Principal{}, fmt.Errorf("authz: role %s lacks %s: %w", p.Role(), perm, shared.ErrForbidden)
	}
	return p, nil
}

type grantKey struct{}

// systemGrant is what GrantSystem put in a context: the store it was made
// for and the permissions it grants there.
type systemGrant struct {
	tenant shared.TenantID
	perms  []identity.Permission
}

// GrantSystem returns a copy of ctx in which Require grants perms to the
// system principal of ctx, in its own store's system scope, and the error
// of RequireSystem when ctx has no such caller.
//
// It exists for the few system use cases that run a staff write path for
// the worker: app/order's System records an online payment and releases a
// store page order with no sinal due exactly as staff would, so the
// catalog's sourcing, the supplier names and the stock reservations it
// reaches through the order's ports authorize it as they authorize staff
// (ADR 0039, decided during the build). Only those use cases call it, and
// only for the permissions that path needs; no staff use case is reached
// with it, and a system principal stays refused everywhere else.
func GrantSystem(ctx context.Context, perms ...identity.Permission) (context.Context, error) {
	p, err := RequireSystem(ctx)
	if err != nil {
		return nil, err
	}
	return context.WithValue(ctx, grantKey{}, systemGrant{tenant: p.TenantID(), perms: slices.Clone(perms)}), nil
}

// requireGranted is Require for a system principal p: it passes when ctx
// carries GrantSystem's grant of perm for p's store, and p is a system
// caller of its own store's scope (RequireSystem).
func requireGranted(ctx context.Context, p shared.Principal, perm identity.Permission) (shared.Principal, error) {
	g, ok := ctx.Value(grantKey{}).(systemGrant)
	if !ok || g.tenant != p.TenantID() || !slices.Contains(g.perms, perm) {
		return shared.Principal{}, fmt.Errorf("authz: %s token on a staff use case: %w", p.Audience(), shared.ErrForbidden)
	}
	return RequireSystem(ctx)
}

// RequireClient returns the caller when it is a client account whose RLS
// scope is its account alone. Client area use cases (Minhas encomendas)
// call it first. A client-area call that picked up a store's tenant scope,
// as it would behind the store page middleware, would let RLS show the whole
// store, so it fails closed with ErrScopeMismatch. It returns
// shared.ErrUnauthenticated without a caller and an error matching
// shared.ErrForbidden for a staff token (docs/architecture.md section 5.1).
func RequireClient(ctx context.Context) (shared.Principal, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return shared.Principal{}, shared.ErrUnauthenticated
	}
	if p.Audience() != shared.AudienceClient {
		return shared.Principal{}, fmt.Errorf("authz: %s token on a client area use case: %w", p.Audience(), shared.ErrForbidden)
	}
	if appshared.ScopeFrom(ctx) != (appshared.Scope{ClientAccountID: p.ClientAccountID()}) {
		return shared.Principal{}, ErrScopeMismatch
	}
	return p, nil
}

// RequireUser returns the caller when it is a staff user, with or without a
// tenant, whose RLS scope is still the one WithPrincipal gave it. Use cases
// that work across stores call it, such as creating a store. It returns
// shared.ErrUnauthenticated without a caller, ErrScopeMismatch when the
// scope was replaced, and an error matching shared.ErrForbidden for a
// client account.
func RequireUser(ctx context.Context) (shared.Principal, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return shared.Principal{}, shared.ErrUnauthenticated
	}
	if p.Audience() != shared.AudienceBackoffice {
		return shared.Principal{}, fmt.Errorf("authz: %s token on a staff use case: %w", p.Audience(), shared.ErrForbidden)
	}
	if appshared.ScopeFrom(ctx) != staffScope(p) {
		return shared.Principal{}, ErrScopeMismatch
	}
	return p, nil
}

// RequireStore returns the caller of a store page use case. The scope must
// be a store page scope (a tenant, Store set, no user, not System), set by
// the store page middleware, with no principal or a client principal. A
// staff or system principal, and any other scope (an invitation's or a
// sign-up's tenant scope included), is ErrNotStore (ADR 0033).
func RequireStore(ctx context.Context) (StoreCaller, error) {
	scope := appshared.ScopeFrom(ctx)
	if !scope.Store || scope.Validate() != nil {
		return StoreCaller{}, ErrNotStore
	}
	caller := StoreCaller{Tenant: scope.TenantID}
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return caller, nil
	}
	if p.Audience() != shared.AudienceClient {
		return StoreCaller{}, ErrNotStore
	}
	caller.Client = p.ClientAccountID()
	return caller, nil
}
