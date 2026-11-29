package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

var (
	storeA = shared.TenantID(shared.ID{0xa})
	storeS = shared.TenantID(shared.ID{0x5})
)

// stores is a fake StoreResolver: altarpm is a working store, pausada a
// suspended one, and any other slug none. It counts its lookups.
type stores struct {
	mu    sync.Mutex
	calls []string
	err   error
}

func (s *stores) Resolve(_ context.Context, slug tenancy.Slug) (middleware.StoreRef, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, slug.String())
	if s.err != nil {
		return middleware.StoreRef{}, s.err
	}
	switch slug.String() {
	case "altarpm":
		return middleware.StoreRef{Tenant: storeA}, nil
	case "pausada":
		return middleware.StoreRef{Tenant: storeS, Suspended: true}, nil
	case "vazia":
		// A resolver bug: no store and no error.
		return middleware.StoreRef{}, nil
	}
	return middleware.StoreRef{}, shared.ErrNotFound
}

func storeHosts(t *testing.T, https bool) middleware.StoreHosts {
	t.Helper()
	base := "encomendo.com.br"
	if !https {
		base = "localhost"
	}
	h, err := middleware.NewStoreHosts(base, https, tenancy.NewSlugPolicy("admin", "api"))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// storeSeen is what a store page handler saw.
type storeSeen struct {
	reached bool
	scope   appshared.Scope
	ref     middleware.StoreRef
	hasRef  bool
}

func throughStorefront(t *testing.T, r *stores, host string, evenSuspended bool) (*httptest.ResponseRecorder, storeSeen) {
	t.Helper()
	sf, err := middleware.NewStorefront(r, storeHosts(t, true), discard())
	if err != nil {
		t.Fatal(err)
	}
	mw := sf.Open()
	if evenSuspended {
		mw = sf.EvenSuspended()
	}
	var seen storeSeen
	h := mw(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		seen.reached = true
		seen.scope = appshared.ScopeFrom(r.Context())
		seen.ref, seen.hasRef = middleware.StoreFrom(r.Context())
	}))
	req := httptest.NewRequest(http.MethodGet, "/api/v1/store/page", nil)
	req.Host = host
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, seen
}

func wantStoreNotFound(t *testing.T, rec *httptest.ResponseRecorder, seen storeSeen) {
	t.Helper()
	if seen.reached || rec.Code != http.StatusNotFound || problem(t, rec).Code != "store_not_found" {
		t.Errorf("reached=%v %d %s, want 404 store_not_found", seen.reached, rec.Code, rec.Body.String())
	}
}

// The Host's one label under the base domain is the store; the scope is the
// store page's, the only place Store is set (ADR 0033).
func TestStorefront_ResolvesSlug(t *testing.T) {
	t.Parallel()

	rec, seen := throughStorefront(t, &stores{}, "altarpm.encomendo.com.br", false)
	if !seen.reached {
		t.Fatalf("not reached: %d %s", rec.Code, rec.Body.String())
	}
	if want := (appshared.Scope{TenantID: storeA, Store: true}); seen.scope != want {
		t.Errorf("scope = %+v, want %+v", seen.scope, want)
	}
	if !seen.hasRef || seen.ref.Tenant != storeA {
		t.Errorf("StoreRef = %+v %v", seen.ref, seen.hasRef)
	}
	if err := seen.scope.Validate(); err != nil {
		t.Errorf("the scope does not validate: %v", err)
	}
}

// Only exactly one valid, unreserved label under the base domain names a
// store: the base itself, nested hosts, other domains, reserved labels
// (conta and the configured admin and API hosts included) and malformed
// ones are all 404, and none reaches the resolver.
func TestStorefront_ReservedAndNestedHosts404(t *testing.T) {
	t.Parallel()

	for _, host := range []string{
		"encomendo.com.br",
		"a.altarpm.encomendo.com.br",
		"altarpm.encomendo.com.br.evil.example",
		"altarpm.example.com",
		"conta.encomendo.com.br",
		"admin.encomendo.com.br",
		"api.encomendo.com.br",
		"www.encomendo.com.br",
		"entrar.encomendo.com.br",
		"ab.encomendo.com.br",
		"-altarpm.encomendo.com.br",
		"alta_rpm.encomendo.com.br",
		"altarpm.encomendo.com.br.",
		"[::1]:443",
		"203.0.113.7",
		"",
	} {
		t.Run(host, func(t *testing.T) {
			t.Parallel()

			r := &stores{}
			rec, seen := throughStorefront(t, r, host, false)
			wantStoreNotFound(t, rec, seen)
			if len(r.calls) != 0 {
				t.Errorf("the resolver was asked for %v", r.calls)
			}
		})
	}
	t.Run("unknown slug", func(t *testing.T) {
		t.Parallel()

		rec, seen := throughStorefront(t, &stores{}, "ninguem.encomendo.com.br", false)
		wantStoreNotFound(t, rec, seen)
	})
}

// A suspended store refuses every route but tracking, with the same 404 as
// no store at all.
func TestStorefront_SuspendedOnlyTracking(t *testing.T) {
	t.Parallel()

	rec, seen := throughStorefront(t, &stores{}, "pausada.encomendo.com.br", false)
	wantStoreNotFound(t, rec, seen)

	rec, seen = throughStorefront(t, &stores{}, "pausada.encomendo.com.br", true)
	if !seen.reached || seen.scope != (appshared.Scope{TenantID: storeS, Store: true}) || !seen.ref.Suspended {
		t.Errorf("tracking on a suspended store: reached=%v scope=%+v ref=%+v; %d %s",
			seen.reached, seen.scope, seen.ref, rec.Code, rec.Body.String())
	}
}

// The port is not part of the store, and case is not either.
func TestStorefront_PortStripped(t *testing.T) {
	t.Parallel()

	for _, host := range []string{"altarpm.encomendo.com.br:443", "AltaRPM.Encomendo.com.br:8443"} {
		rec, seen := throughStorefront(t, &stores{}, host, false)
		if !seen.reached || seen.scope.TenantID != storeA {
			t.Errorf("%s: reached=%v scope=%+v; %d %s", host, seen.reached, seen.scope, rec.Code, rec.Body.String())
		}
	}
}

// A lookup that fails is the server's fault, never "no such store".
func TestStorefront_ResolverFailureIsNotA404(t *testing.T) {
	t.Parallel()

	rec, seen := throughStorefront(t, &stores{err: errors.New("postgres: connection refused")}, "altarpm.encomendo.com.br", false)
	if seen.reached || rec.Code != http.StatusInternalServerError {
		t.Errorf("reached=%v %d, want 500", seen.reached, rec.Code)
	}
	rec, _ = throughStorefront(t, &stores{err: shared.ErrUnavailable}, "altarpm.encomendo.com.br", false)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("an outage = %d, want 503", rec.Code)
	}
	rec, seen = throughStorefront(t, &stores{}, "vazia.encomendo.com.br", false)
	if seen.reached || rec.Code != http.StatusInternalServerError {
		t.Errorf("no store and no error: reached=%v %d, want 500", seen.reached, rec.Code)
	}
}

// The store page middleware runs first: behind anything that set a caller
// or a scope, it refuses rather than serve in the wrong scope.
func TestStorefront_RefusesARequestThatAlreadyHasAScope(t *testing.T) {
	t.Parallel()

	sf, err := middleware.NewStorefront(&stores{}, storeHosts(t, true), discard())
	if err != nil {
		t.Fatal(err)
	}
	reached := false
	h := sf.Open()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	staff, err := shared.NewBackofficePrincipal(shared.UserID(shared.ID{1}), storeA, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/store/page", nil)
	req.Host = "altarpm.encomendo.com.br"
	req = req.WithContext(authz.WithPrincipal(req.Context(), staff))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if reached || rec.Code != http.StatusInternalServerError {
		t.Errorf("reached=%v %d, want 500", reached, rec.Code)
	}
}

func TestNewStorefront_NeedsItsParts(t *testing.T) {
	t.Parallel()

	if _, err := middleware.NewStorefront(nil, storeHosts(t, true), discard()); err == nil {
		t.Error("no resolver accepted")
	}
	if _, err := middleware.NewStorefront(&stores{}, middleware.StoreHosts{}, discard()); err == nil {
		t.Error("zero hosts accepted")
	}
	if _, err := middleware.NewStorefront(&stores{}, storeHosts(t, true), nil); err == nil {
		t.Error("no logger accepted")
	}
	for _, base := range []string{"", "Encomendo.com.br", "encomendo.com.br:443", ".encomendo.com.br", "encomendo.com.br."} {
		if _, err := middleware.NewStoreHosts(base, true, tenancy.NewSlugPolicy()); err == nil {
			t.Errorf("base domain %q accepted", base)
		}
	}
}

// A resolved store is cached for 60 s under g:storefront:slug:{slug}; an
// unknown slug is not, and a cache that is down is a miss.
func TestCachedStores(t *testing.T) {
	t.Parallel()

	clock := sharedfake.NewClock(time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC))
	cache := sharedfake.NewCache(clock)
	inner := &stores{}
	cached, err := middleware.NewCachedStores(inner, cache, discard())
	if err != nil {
		t.Fatal(err)
	}
	slug := func(s string) tenancy.Slug {
		sl, err := tenancy.RestoreSlug(s)
		if err != nil {
			t.Fatal(err)
		}
		return sl
	}
	ctx := context.Background()

	for range 3 {
		if ref, err := cached.Resolve(ctx, slug("altarpm")); err != nil || ref.Tenant != storeA {
			t.Fatalf("Resolve = %+v, %v", ref, err)
		}
	}
	if len(inner.calls) != 1 {
		t.Errorf("%d lookups for three requests, want 1", len(inner.calls))
	}
	key, err := appshared.GlobalKey("storefront", "slug", "altarpm")
	if err != nil {
		t.Fatal(err)
	}
	var stored struct{ Tenant string }
	if found, _ := cache.Get(ctx, key, &stored); !found || stored.Tenant != storeA.String() {
		t.Errorf("cache under %s = %+v %v", key, stored, found)
	}
	clock.Advance(middleware.StoreCacheTTL + time.Second)
	if _, err := cached.Resolve(ctx, slug("altarpm")); err != nil || len(inner.calls) != 2 {
		t.Errorf("after the TTL: %v, %d lookups, want 2", err, len(inner.calls))
	}

	for range 2 {
		if _, err := cached.Resolve(ctx, slug("ninguem")); !errors.Is(err, shared.ErrNotFound) {
			t.Errorf("unknown slug = %v", err)
		}
	}
	if len(inner.calls) != 4 {
		t.Errorf("%d lookups, want an unknown slug asked each time", len(inner.calls))
	}

	// An entry that does not name a store is a miss, never a zero tenant.
	bad, err := appshared.GlobalKey("storefront", "slug", "pausada")
	if err != nil {
		t.Fatal(err)
	}
	if err := cache.Set(ctx, bad, map[string]any{"tenant": "not-an-id", "suspended": false}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if ref, err := cached.Resolve(ctx, slug("pausada")); err != nil || ref.Tenant != storeS || !ref.Suspended || len(inner.calls) != 5 {
		t.Errorf("a malformed entry: %+v, %v, %d lookups; want the resolver's answer", ref, err, len(inner.calls))
	}

	cache.SetDown(true)
	if ref, err := cached.Resolve(ctx, slug("pausada")); err != nil || !ref.Suspended {
		t.Errorf("cache down: %+v, %v, want the resolver's answer", ref, err)
	}
	if _, err := middleware.NewCachedStores(nil, cache, discard()); err == nil {
		t.Error("no resolver accepted")
	}
}
