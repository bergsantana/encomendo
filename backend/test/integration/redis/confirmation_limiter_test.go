//go:build integration

package redis_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestConfirmationLimiter_ThreeAnHourPerRecipient: ADR 0033's
// store-confirmation-email rule, by address in any case, apart per address,
// and never with the address in a key.
func TestConfirmationLimiter_ThreeAnHourPerRecipient(t *testing.T) {
	t.Parallel()
	clock := sharedfake.NewClock(time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC))
	names, err := ratelimit.NewPseudonyms(bytes.Repeat([]byte("p"), ratelimit.MinKeyLength))
	if err != nil {
		t.Fatal(err)
	}
	l, err := redis.NewConfirmationLimiter(redis.NewRateLimiter(openOn(t, redisURL), clock, slog.New(slog.DiscardHandler)), names)
	if err != nil {
		t.Fatal(err)
	}
	local := "pedido-" + strings.ReplaceAll(pgtest.NewID().String(), "-", "")
	address, upper, other := local+"@ex.com", strings.ToUpper(local)+"@EX.com", "outro-"+local+"@ex.com"

	for i, recipient := range []string{address, upper, address} {
		ok, err := l.Allow(t.Context(), recipient)
		if err != nil || !ok {
			t.Fatalf("email %d: %v, %v; want allowed", i+1, ok, err)
		}
		clock.Advance(time.Minute)
	}
	if ok, err := l.Allow(t.Context(), upper); err != nil || ok {
		t.Errorf("the fourth email = %v, %v; want held back", ok, err)
	}
	if ok, err := l.Allow(t.Context(), other); err != nil || !ok {
		t.Errorf("another address = %v, %v; want allowed", ok, err)
	}
	clock.Advance(58 * time.Minute)
	if ok, err := l.Allow(t.Context(), address); err != nil || !ok {
		t.Errorf("an hour after the first email = %v, %v; want allowed", ok, err)
	}
	keys, err := rawClient(t).Keys(t.Context(), "g:rl:store-confirmation-email:email:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if strings.Contains(strings.ToLower(k), local) {
			t.Errorf("a key carries the address: %s", k)
		}
	}
}
