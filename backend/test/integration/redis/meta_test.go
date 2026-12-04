//go:build integration

package redis_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestMetaOAuthStates_PutTakeOnce: a started "Conectar a Meta" is kept under
// its own prefix, apart from Melhor Envio's, with its ttl, comes back whole,
// and serves once.
func TestMetaOAuthStates_PutTakeOnce(t *testing.T) {
	t.Parallel()
	c := openOn(t, redisURL)
	states, shipping, rdb := redis.NewMetaOAuthStates(c), redis.NewOAuthStates(c), rawClient(t)
	h := newHash()
	want := appads.OAuthState{
		Tenant: newTenant(), User: shared.UserID(pgtest.NewID()), Binding: shared.SecretHash(sha256.Sum256([]byte("cookie"))),
		IssuedAt: time.Date(2026, 12, 4, 15, 0, 0, 123456000, time.UTC),
	}
	if err := states.Put(t.Context(), h, want, appads.OAuthStateTTL); err != nil {
		t.Fatal(err)
	}
	key := "g:ott:meta-oauth:" + hex.EncodeToString(h[:])
	if ttl := redisTTL(t, key); ttl <= 9*time.Minute || ttl > 10*time.Minute {
		t.Errorf("ttl = %v, want about 10m", ttl)
	}
	raw, err := rdb.Get(t.Context(), key).Result()
	if err != nil || strings.Contains(raw, "cookie") {
		t.Fatalf("stored %q, %v", raw, err)
	}
	if _, ok, err := shipping.Take(t.Context(), h); ok || err != nil {
		t.Errorf("the Melhor Envio store took a Meta state: %v, %v", ok, err)
	}
	got, ok, err := states.Take(t.Context(), h)
	if err != nil || !ok || got != want {
		t.Fatalf("Take = %+v, %v, %v, want %+v", got, ok, err, want)
	}
	if _, ok, err := states.Take(t.Context(), h); ok || err != nil {
		t.Errorf("a second Take = %v, %v", ok, err)
	}
	if err := states.Put(t.Context(), h, appads.OAuthState{}, time.Minute); err == nil {
		t.Error("a state with no store was kept")
	}
	if err := states.Put(t.Context(), h, want, 0); err == nil {
		t.Error("a state with no ttl was kept")
	}
}

// TestMetaOAuthStates_FailsClosed: with Redis down a put fails and a take is
// an error matching shared.ErrUnavailable, never "not found".
func TestMetaOAuthStates_FailsClosed(t *testing.T) {
	t.Parallel()
	down := redis.NewMetaOAuthStates(openOn(t, closedPortURL(t)))
	if err := down.Put(t.Context(), newHash(), appads.OAuthState{Tenant: newTenant(), User: shared.UserID(pgtest.NewID())}, time.Minute); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("Put = %v", err)
	}
	if _, ok, err := down.Take(t.Context(), newHash()); !errors.Is(err, shared.ErrUnavailable) || ok {
		t.Errorf("Take = %v, %v", ok, err)
	}
}
