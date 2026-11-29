//go:build integration

package redis_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/redis"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/test/contract/identityports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

func openOn(t *testing.T, url string) *redis.Client {
	t.Helper()
	c, err := redis.Open(config.Redis{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func rawClient(t *testing.T) *goredis.Client {
	t.Helper()
	opts, err := goredis.ParseURL(redisURL)
	if err != nil {
		t.Fatal(err)
	}
	rdb := goredis.NewClient(opts)
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func ottKey(purpose appidentity.OneTimePurpose, hash shared.SecretHash) string {
	return "g:ott:" + string(purpose) + ":" + hex.EncodeToString(hash[:])
}

// recordingTokens remembers the keys it put, so the harness can let time
// pass for them alone: the container is shared by parallel tests.
type recordingTokens struct {
	*redis.OneTimeTokens
	mu   sync.Mutex
	keys []string
}

func (r *recordingTokens) Put(ctx context.Context, p appidentity.OneTimePurpose, h shared.SecretHash, v string, ttl time.Duration) error {
	r.mu.Lock()
	r.keys = append(r.keys, ottKey(p, h))
	r.mu.Unlock()
	return r.OneTimeTokens.Put(ctx, p, h, v, ttl)
}

// wait takes d off the remaining time of every key put, as if d passed.
func (r *recordingTokens) wait(t *testing.T, rdb *goredis.Client, d time.Duration) {
	t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, k := range r.keys {
		left, err := rdb.PTTL(t.Context(), k).Result()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case left < 0: // gone already
		case left <= d:
			rdb.Del(t.Context(), k)
		default:
			rdb.PExpire(t.Context(), k, left-d)
		}
	}
}

func TestOneTimeTokens_Contract(t *testing.T) {
	t.Parallel()
	identityports.RunOneTimeTokensContract(t, func(t *testing.T) identityports.OneTimeHarness {
		rec := &recordingTokens{OneTimeTokens: redis.NewOneTimeTokens(openOn(t, redisURL))}
		rdb := rawClient(t)
		return identityports.OneTimeHarness{
			Tokens: rec, NewID: pgtest.NewID,
			Wait: func(t *testing.T, d time.Duration) { rec.wait(t, rdb, d) },
		}
	})
}

func newHash() shared.SecretHash {
	var s shared.Secret
	id := pgtest.NewID()
	copy(s[:], id[:])
	return s.Hash()
}

// TestOneTimeTokens_StoresUnderTheHashWithItsTTL: the key holds the hash,
// never the secret, under the global g:ott: prefix, and expires with it.
func TestOneTimeTokens_StoresUnderTheHashWithItsTTL(t *testing.T) {
	t.Parallel()
	tokens, rdb := redis.NewOneTimeTokens(openOn(t, redisURL)), rawClient(t)
	h := newHash()
	if err := tokens.Put(t.Context(), appidentity.PurposeGoogleLink, h, "sub\x00a@ex.com", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	key := ottKey(appidentity.PurposeGoogleLink, h)
	if v, err := rdb.Get(t.Context(), key).Result(); err != nil || v != "sub\x00a@ex.com" {
		t.Fatalf("stored %q, %v under %s", v, err, key)
	}
	if ttl := redisTTL(t, key); ttl <= 9*time.Minute || ttl > 10*time.Minute {
		t.Errorf("ttl = %v, want about 10m", ttl)
	}
	if err := tokens.Put(t.Context(), appidentity.PurposeGoogleNonce, h, "1", 0); err == nil {
		t.Error("a ttl of zero was stored, with no expiry")
	}
	if err := tokens.Put(t.Context(), "other", h, "1", time.Minute); err == nil {
		t.Error("an unknown purpose made a key")
	}
}

// TestOneTimeTokens_ConcurrentTakesOneWins: GETDEL is atomic, so a nonce
// raced from many requests serves one of them.
func TestOneTimeTokens_ConcurrentTakesOneWins(t *testing.T) {
	t.Parallel()
	tokens := redis.NewOneTimeTokens(openOn(t, redisURL))
	h := newHash()
	if err := tokens.Put(t.Context(), appidentity.PurposeGoogleNonce, h, "1", time.Minute); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won, missed := 0, 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := tokens.Take(context.Background(), appidentity.PurposeGoogleNonce, h)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won++
			case errors.Is(err, shared.ErrNotFound):
				missed++
			default:
				t.Errorf("Take: %v", err)
			}
		}()
	}
	wg.Wait()
	if won != 1 || missed != 19 {
		t.Errorf("%d took the nonce, %d missed; want exactly one", won, missed)
	}
}

// TestOneTimeTokens_RedisDownFailsClosed: unlike limits and caches, a
// one-time token that can't be read is refused (503), never found, and
// never missing either: ErrNotFound would read as a used nonce, which is
// right to refuse, but the outage must show as one.
func TestOneTimeTokens_RedisDownFailsClosed(t *testing.T) {
	t.Parallel()
	for name, url := range map[string]string{"connection refused": closedPortURL(t), "no answer": silentServerURL(t)} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tokens := redis.NewOneTimeTokens(openOn(t, url))
			start := time.Now()
			if err := tokens.Put(t.Context(), appidentity.PurposeGoogleNonce, newHash(), "1", time.Minute); !errors.Is(err, shared.ErrUnavailable) {
				t.Errorf("Put = %v, want ErrUnavailable", err)
			}
			v, err := tokens.Take(t.Context(), appidentity.PurposeGoogleNonce, newHash())
			if !errors.Is(err, shared.ErrUnavailable) || errors.Is(err, shared.ErrNotFound) || v != "" {
				t.Errorf("Take = %q, %v; want ErrUnavailable alone", v, err)
			}
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("took %v; want both bounded by the timeout", took)
			}
		})
	}
}

func newCodeSendLimiter(t *testing.T, url string, log *slog.Logger) (*redis.CodeSendLimiter, *sharedfake.Clock) {
	t.Helper()
	clock := sharedfake.NewClock(time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	names, err := ratelimit.NewPseudonyms(bytes.Repeat([]byte("p"), ratelimit.MinKeyLength))
	if err != nil {
		t.Fatal(err)
	}
	l, err := redis.NewCodeSendLimiter(redis.NewRateLimiter(openOn(t, url), clock, log), names)
	if err != nil {
		t.Fatal(err)
	}
	return l, clock
}

func TestCodeSendLimiter_Contract(t *testing.T) {
	t.Parallel()
	identityports.RunCodeSendLimiterContract(t, func(t *testing.T) identityports.SendLimitHarness {
		l, _ := newCodeSendLimiter(t, redisURL, slog.New(slog.DiscardHandler))
		return identityports.SendLimitHarness{
			Limiter: l, Limit: redis.CodeSendRule().Limit,
			NewEmail: func(*testing.T) string {
				return "envio-" + strings.ReplaceAll(pgtest.NewID().String(), "-", "") + "@ex.com"
			},
		}
	})
}

func clientEmail(t *testing.T, s string) identity.Email {
	t.Helper()
	e, err := identity.ParseClientEmail(s)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// TestCodeSendLimiter_FivePerHourPerEmail: ADR 0033's client-email-code
// rule by email, in any case, apart per email, and never with the address
// in a key.
func TestCodeSendLimiter_FivePerHourPerEmail(t *testing.T) {
	t.Parallel()
	l, clock := newCodeSendLimiter(t, redisURL, slog.New(slog.DiscardHandler))
	local := "cliente-" + strings.ReplaceAll(pgtest.NewID().String(), "-", "")
	email, upper, other := clientEmail(t, local+"@ex.com"), clientEmail(t, strings.ToUpper(local)+"@EX.com"), clientEmail(t, "outra-"+local+"@ex.com")

	for i := range 5 {
		e := email
		if i%2 == 1 {
			e = upper
		}
		if err := l.Allow(t.Context(), e); err != nil {
			t.Fatalf("code %d: %v", i+1, err)
		}
		clock.Advance(time.Minute)
	}
	var limited appidentity.CodeSendLimitedError
	if err := l.Allow(t.Context(), upper); !errors.As(err, &limited) || limited.Wait != 55*time.Minute {
		t.Fatalf("the sixth code = %v; want a CodeSendLimitedError for 55m", err)
	}
	if err := l.Allow(t.Context(), other); err != nil {
		t.Errorf("another email was held up: %v", err)
	}
	clock.Advance(55 * time.Minute)
	if err := l.Allow(t.Context(), email); err != nil {
		t.Errorf("an hour after the first code: %v", err)
	}
	keys, err := rawClient(t).Keys(t.Context(), "g:rl:client-email-code:email:*").Result()
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		if strings.Contains(strings.ToLower(k), local) {
			t.Errorf("a key carries the address: %s", k)
		}
	}
}

// TestCodeSendLimiter_RedisDownAllows: limits fail open (ADR 0021), so an
// outage never stops sign-in codes; the failure is logged without the
// address.
func TestCodeSendLimiter_RedisDownAllows(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	l, _ := newCodeSendLimiter(t, closedPortURL(t), slog.New(slog.NewTextHandler(&logs, nil)))
	if err := l.Allow(t.Context(), clientEmail(t, "cliente@ex.com")); err != nil {
		t.Errorf("Allow with Redis down = %v, want allowed", err)
	}
	if out := logs.String(); !strings.Contains(out, "client-email-code:email") || strings.Contains(out, "cliente@ex.com") {
		t.Errorf("log = %q; want the rule and not the address", out)
	}
}

func TestNewCodeSendLimiter_RefusesZeroPseudonyms(t *testing.T) {
	t.Parallel()
	rl := redis.NewRateLimiter(openOn(t, redisURL), sharedfake.NewClock(time.Now()), slog.New(slog.DiscardHandler))
	if l, err := redis.NewCodeSendLimiter(rl, ratelimit.Pseudonyms{}); err == nil || l != nil {
		t.Error("zero pseudonyms were accepted")
	}
}
