package middleware

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

// StoreRef is the store a store page host names.
type StoreRef struct {
	Tenant shared.TenantID
	// Suspended is set when the platform suspended the store (ADR 0022).
	Suspended bool
}

// StoreResolver finds the store whose slug a store page host names (the
// tenancy repository's TenantBySlugForStore, through store_tenant, step
// 7.13). It returns an error matching shared.ErrNotFound when no store has
// the slug, and any other error only when the lookup failed. It is called
// before any scope is set, so it must not need one.
type StoreResolver interface {
	Resolve(ctx context.Context, slug tenancy.Slug) (StoreRef, error)
}

type storeRefKey struct{}

// StoreFrom returns the store the store page middleware resolved for this
// request, and whether there is one.
func StoreFrom(ctx context.Context) (StoreRef, bool) {
	ref, ok := ctx.Value(storeRefKey{}).(StoreRef)
	return ref, ok
}

// errScopeAlreadySet means a store page route ran behind a middleware that
// had already set a scope or a caller, such as authn: a wiring bug, so a
// 500, never a request served in the wrong scope.
var errScopeAlreadySet = errors.New("middleware: the store page middleware must run before any scope or caller is set")

// Storefront resolves the store of a store page request from its Host
// (ADR 0033, docs/architecture.md section 5.1).
type Storefront struct {
	resolver StoreResolver
	hosts    StoreHosts
	log      *slog.Logger
}

// NewStorefront returns the store page middleware over resolver and hosts.
// It returns an error for a nil resolver or logger, or zero hosts.
func NewStorefront(resolver StoreResolver, hosts StoreHosts, log *slog.Logger) (*Storefront, error) {
	if resolver == nil || hosts.IsZero() || log == nil {
		return nil, errors.New("middleware: the store page middleware needs a resolver, the store hosts and a logger")
	}
	return &Storefront{resolver: resolver, hosts: hosts, log: log}, nil
}

// Open returns the middleware of every store page route but tracking: it
// resolves the Host's store and refuses a suspended one with 404
// store_not_found, as it does a Host that names no store, a reserved label
// or a nested host.
func (s *Storefront) Open() Middleware { return s.middleware(false) }

// EvenSuspended returns the middleware of the tracking routes: a suspended
// store's clients may still follow their orders (ADR 0033, "The store comes
// from the Host").
func (s *Storefront) EvenSuspended() Middleware { return s.middleware(true) }

// middleware sets the store page scope ({TenantID, Store: true}, the only
// place Store is ever set) and puts the StoreRef in the context. It runs
// before OptionalClient, which leaves that scope as it is.
func (s *Storefront) middleware(allowSuspended bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			if _, caller := authz.PrincipalFrom(ctx); caller || appshared.ScopeFrom(ctx) != (appshared.Scope{}) {
				respond.StoreError(w, r, s.log, errScopeAlreadySet)
				return
			}
			slug, ok := s.hosts.Slug(r.Host)
			if !ok {
				respond.StoreNotFound(w, r)
				return
			}
			ref, err := s.resolver.Resolve(ctx, slug)
			switch {
			case errors.Is(err, shared.ErrNotFound):
				respond.StoreNotFound(w, r)
				return
			case err != nil:
				respond.StoreError(w, r, s.log, fmt.Errorf("resolve the store of a store page host: %w", err))
				return
			case ref.Tenant.IsZero():
				respond.StoreError(w, r, s.log, errors.New("middleware: the store resolver answered no store and no error"))
				return
			case ref.Suspended && !allowSuspended:
				respond.StoreNotFound(w, r)
				return
			}
			ctx = appshared.WithScope(ctx, appshared.Scope{TenantID: ref.Tenant, Store: true})
			next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, storeRefKey{}, ref)))
		})
	}
}

// StoreCacheTTL is how long a resolved store is kept: a suspension reaches
// the store page within it (code design 5.1).
const StoreCacheTTL = 60 * time.Second

// CachedStores is a StoreResolver that keeps each resolved store in the
// cache for StoreCacheTTL, under g:storefront:slug:{slug}, so a busy store
// page does not ask Postgres for its store on every request. An unknown
// slug is never cached: a store just created is found at once. A cache that
// fails is a miss, never a failed request (backend/CLAUDE.md, Redis).
//
// Nothing drops an entry before its TTL: a suspension, which the platform
// makes by SQL, reaches the store page within StoreCacheTTL. A use case
// that ever changes or frees a slug, or deletes a store, must delete
// g:storefront:slug:{old} after its commit, or the old slug would resolve
// to the old store for up to a minute.
type CachedStores struct {
	inner StoreResolver
	cache appshared.Cache
	log   *slog.Logger
}

var _ StoreResolver = (*CachedStores)(nil)

// NewCachedStores returns inner behind cache. It returns an error when a
// part is missing.
func NewCachedStores(inner StoreResolver, cache appshared.Cache, log *slog.Logger) (*CachedStores, error) {
	if inner == nil || cache == nil || log == nil {
		return nil, errors.New("middleware: the store cache needs a resolver, a cache and a logger")
	}
	return &CachedStores{inner: inner, cache: cache, log: log}, nil
}

// cachedStore is the cached form of a StoreRef.
type cachedStore struct {
	Tenant    string `json:"tenant"`
	Suspended bool   `json:"suspended"`
}

// Resolve answers from the cache, or from inner and then caches the answer.
func (c *CachedStores) Resolve(ctx context.Context, slug tenancy.Slug) (StoreRef, error) {
	key, err := appshared.GlobalKey("storefront", "slug", slug.String())
	if err != nil {
		return StoreRef{}, err
	}
	if ref, ok := c.cached(ctx, key); ok {
		return ref, nil
	}
	ref, err := c.inner.Resolve(ctx, slug)
	if err != nil {
		return StoreRef{}, err
	}
	err = c.cache.Set(ctx, key, cachedStore{Tenant: ref.Tenant.String(), Suspended: ref.Suspended}, StoreCacheTTL)
	c.cacheFailed(ctx, "set", err)
	return ref, nil
}

func (c *CachedStores) cached(ctx context.Context, key appshared.Key) (StoreRef, bool) {
	var v cachedStore
	found, err := c.cache.Get(ctx, key, &v)
	c.cacheFailed(ctx, "get", err)
	if err != nil || !found {
		return StoreRef{}, false
	}
	id, err := shared.ParseTenantID(v.Tenant)
	if err != nil || id.IsZero() {
		return StoreRef{}, false
	}
	return StoreRef{Tenant: id, Suspended: v.Suspended}, true
}

// cacheFailed logs a cache misuse; an outage the adapter already logged.
func (c *CachedStores) cacheFailed(ctx context.Context, op string, err error) {
	if err != nil && !errors.Is(err, shared.ErrUnavailable) {
		c.log.ErrorContext(ctx, "store page cache misused", "op", op, "err", err)
	}
}
