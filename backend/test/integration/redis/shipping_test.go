//go:build integration

package redis_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

func oauthState(t *testing.T, at time.Time) appshipping.OAuthState {
	t.Helper()
	return appshipping.OAuthState{
		Tenant: newTenant(), User: shared.UserID(pgtest.NewID()), Binding: shared.SecretHash(sha256.Sum256([]byte("cookie"))), IssuedAt: at,
	}
}

func oauthKey(h shared.SecretHash) string { return "g:ott:shipping-oauth:" + hex.EncodeToString(h[:]) }

// TestOAuthStates_PutTakeOnce: a started connection is kept under the hash
// of its state with the key's global prefix and its ttl, comes back whole,
// and serves once.
func TestOAuthStates_PutTakeOnce(t *testing.T) {
	t.Parallel()
	states, rdb := redis.NewOAuthStates(openOn(t, redisURL)), rawClient(t)
	h := newHash()
	want := oauthState(t, time.Date(2026, 12, 3, 15, 0, 0, 123456000, time.UTC))
	if err := states.Put(t.Context(), h, want, appshipping.OAuthStateTTL); err != nil {
		t.Fatal(err)
	}
	if ttl := redisTTL(t, oauthKey(h)); ttl <= 9*time.Minute || ttl > 10*time.Minute {
		t.Errorf("ttl = %v, want about 10m", ttl)
	}
	raw, err := rdb.Get(t.Context(), oauthKey(h)).Result()
	if err != nil || strings.Contains(raw, "cookie") {
		t.Fatalf("stored %q, %v: the key holds the state's hash and the value no secret", raw, err)
	}
	got, ok, err := states.Take(t.Context(), h)
	if err != nil || !ok || got != want {
		t.Fatalf("Take = %+v, %v, %v, want %+v", got, ok, err, want)
	}
	if _, ok, err := states.Take(t.Context(), h); ok || err != nil {
		t.Errorf("a second Take = %v, %v, want nothing and no error", ok, err)
	}
	if _, ok, err := states.Take(t.Context(), newHash()); ok || err != nil {
		t.Errorf("an unknown state = %v, %v, want nothing and no error", ok, err)
	}
}

// TestOAuthStates_ConcurrentTakesOneWins: GETDEL is atomic, so a callback
// raced from many requests serves one of them.
func TestOAuthStates_ConcurrentTakesOneWins(t *testing.T) {
	t.Parallel()
	states := redis.NewOAuthStates(openOn(t, redisURL))
	h := newHash()
	if err := states.Put(t.Context(), h, oauthState(t, time.Now()), time.Minute); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok, err := states.Take(t.Context(), h); ok && err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Errorf("%d takes got the state, want exactly 1", won)
	}
}

// TestOAuthStates_RefusesWhatItCannotKeep: no ttl, no store or no user, and
// a stored value that is not a state, which is taken and then an error.
func TestOAuthStates_RefusesWhatItCannotKeep(t *testing.T) {
	t.Parallel()
	states, rdb := redis.NewOAuthStates(openOn(t, redisURL)), rawClient(t)
	ok := oauthState(t, time.Now())
	if err := states.Put(t.Context(), newHash(), ok, 0); err == nil {
		t.Error("a ttl of zero was stored, with no expiry")
	}
	for name, bad := range map[string]appshipping.OAuthState{
		"no store": {User: ok.User, Binding: ok.Binding, IssuedAt: ok.IssuedAt},
		"no user":  {Tenant: ok.Tenant, Binding: ok.Binding, IssuedAt: ok.IssuedAt},
	} {
		if err := states.Put(t.Context(), newHash(), bad, time.Minute); err == nil {
			t.Errorf("%s: a state was stored", name)
		}
	}
	h := newHash()
	if err := rdb.Set(t.Context(), oauthKey(h), "not json", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, found, err := states.Take(t.Context(), h); found || err == nil {
		t.Errorf("a corrupt value = %v, %v, want an error", found, err)
	}
	if n := rdb.Exists(t.Context(), oauthKey(h)).Val(); n != 0 {
		t.Error("a corrupt value stayed for another try")
	}
}

// TestOAuthStates_FailsClosed: with Redis down a put fails and a take is an
// error matching shared.ErrUnavailable, never "not found" and never a state.
func TestOAuthStates_FailsClosed(t *testing.T) {
	t.Parallel()
	down := redis.NewOAuthStates(openOn(t, closedPortURL(t)))
	if err := down.Put(t.Context(), newHash(), oauthState(t, time.Now()), time.Minute); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("Put with Redis down = %v, want ErrUnavailable", err)
	}
	if s, ok, err := down.Take(t.Context(), newHash()); !errors.Is(err, shared.ErrUnavailable) || ok || s != (appshipping.OAuthState{}) {
		t.Errorf("Take with Redis down = %+v, %v, %v, want ErrUnavailable", s, ok, err)
	}
}

func newBudget(t *testing.T, url string, clock *sharedfake.Clock) *redis.ProviderBudget {
	t.Helper()
	b, err := redis.NewProviderBudget(redis.NewRateLimiter(openOn(t, url), clock, slog.New(slog.DiscardHandler)))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestProviderBudget_PerStoreAndKeyShape: 600 quotes per store in 10
// minutes, counted apart for each store, under g:rl:melhor-envio-quote:store.
func TestProviderBudget_PerStoreAndKeyShape(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	budget, rdb := newBudget(t, redisURL, clock), rawClient(t)
	a, b := newTenant(), newTenant()
	for i := range providerQuotes {
		if !budget.Allow(t.Context(), a) {
			t.Fatalf("quote %d was refused inside the budget", i+1)
		}
	}
	if budget.Allow(t.Context(), a) {
		t.Error("the 601st quote of a store was allowed")
	}
	if !budget.Allow(t.Context(), b) {
		t.Error("another store's budget was spent by the first")
	}
	if n := rdb.Exists(t.Context(), "g:rl:melhor-envio-quote:store:"+a.String()).Val(); n != 1 {
		t.Error("the budget is not under g:rl:melhor-envio-quote:store:{tenant}")
	}
	clock.Advance(10*time.Minute + time.Second)
	if !budget.Allow(t.Context(), a) {
		t.Error("the budget did not reopen after the window")
	}
}

// providerQuotes is the budget of ADR 0038, amendment A7.
const providerQuotes = 600

// TestProviderBudget_FailsOpen: with Redis down a quote is allowed; the rate
// limiter has logged why.
func TestProviderBudget_FailsOpen(t *testing.T) {
	t.Parallel()
	budget := newBudget(t, closedPortURL(t), sharedfake.NewClock(time.Now()))
	if !budget.Allow(context.Background(), newTenant()) {
		t.Error("a quote was refused because Redis is down")
	}
}

// TestQuoteCache_KeysAreIsolatedByStore: a quote is cached under the store's
// own prefix, one store's write drops only its own quotes, and a key without
// the tenant is refused (RLS does not protect Redis).
func TestQuoteCache_KeysAreIsolatedByStore(t *testing.T) {
	t.Parallel()
	env := newCache(t)
	ctx := t.Context()
	a, b := newTenant(), newTenant()
	ka := tenantKey(t, a, "shipping", "quote", "01310100", "fp1")
	kb := tenantKey(t, b, "shipping", "quote", "01310100", "fp1")
	for _, k := range []string{ka.String(), kb.String()} {
		if !strings.HasPrefix(k, "t:") || !strings.Contains(k, ":shipping:quote:") {
			t.Errorf("key %s is not tenant-prefixed", k)
		}
	}
	if ka.String() == kb.String() {
		t.Fatal("two stores share a quote key")
	}
	if err := env.cache.Set(ctx, ka, view{Name: "a"}, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := env.cache.Set(ctx, kb, view{Name: "b"}, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	// A settings write drops the quotes of the store that wrote.
	prefix := tenantKey(t, a, "shipping", "quote")
	if err := env.cache.DeleteByPrefix(ctx, prefix); err != nil {
		t.Fatal(err)
	}
	var got view
	if found, err := env.cache.Get(ctx, ka, &got); found || err != nil {
		t.Errorf("store A's quote survived its settings write: %v, %v", found, err)
	}
	if found, err := env.cache.Get(ctx, kb, &got); !found || err != nil || got.Name != "b" {
		t.Errorf("store B's quote = %v, %v, %+v, want it kept", found, err, got)
	}
}
