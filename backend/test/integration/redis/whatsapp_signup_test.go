//go:build integration

package redis_test

import (
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestWhatsAppSignupStates_PutTakeOnce: a started "Conectar o WhatsApp" is
// kept under its own prefix with its ttl, comes back whole and serves once;
// the Meta login's states never take it.
func TestWhatsAppSignupStates_PutTakeOnce(t *testing.T) {
	t.Parallel()
	c := openOn(t, redisURL)
	states, meta := redis.NewWhatsAppSignupStates(c), redis.NewMetaOAuthStates(c)
	h := newHash()
	want := appcampaigns.SignupState{
		Tenant: newTenant(), User: shared.UserID(pgtest.NewID()), IssuedAt: time.Date(2026, 12, 4, 15, 0, 0, 123456000, time.UTC),
	}
	if err := states.Put(t.Context(), h, want, appcampaigns.SignupTTL); err != nil {
		t.Fatal(err)
	}
	if ttl := redisTTL(t, "g:ott:whatsapp-signup:"+hex.EncodeToString(h[:])); ttl <= 9*time.Minute || ttl > 10*time.Minute {
		t.Errorf("ttl = %v, want about 10m", ttl)
	}
	if _, ok, err := meta.Take(t.Context(), h); ok || err != nil {
		t.Errorf("the Meta login took a WhatsApp state: %v, %v", ok, err)
	}
	got, ok, err := states.Take(t.Context(), h)
	if err != nil || !ok || got != want {
		t.Fatalf("Take = %+v, %v, %v, want %+v", got, ok, err, want)
	}
	if _, ok, err := states.Take(t.Context(), h); ok || err != nil {
		t.Errorf("a second Take = %v, %v", ok, err)
	}
	if err := states.Put(t.Context(), h, appcampaigns.SignupState{}, time.Minute); err == nil {
		t.Error("a state with no store was kept")
	}
}

// TestWhatsAppSignupStates_FailsClosed: with Redis down both sides fail with
// shared.ErrUnavailable.
func TestWhatsAppSignupStates_FailsClosed(t *testing.T) {
	t.Parallel()
	down := redis.NewWhatsAppSignupStates(openOn(t, closedPortURL(t)))
	s := appcampaigns.SignupState{Tenant: newTenant(), User: shared.UserID(pgtest.NewID())}
	if err := down.Put(t.Context(), newHash(), s, time.Minute); !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("Put = %v", err)
	}
	if _, ok, err := down.Take(t.Context(), newHash()); !errors.Is(err, shared.ErrUnavailable) || ok {
		t.Errorf("Take = %v, %v", ok, err)
	}
}
