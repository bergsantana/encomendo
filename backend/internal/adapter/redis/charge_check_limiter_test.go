package redis

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

type countedKeys struct {
	keys []string
	ok   bool
	err  error
}

func (c *countedKeys) AllowStrict(_ context.Context, key string, _ int, _ time.Duration) (bool, time.Duration, error) {
	c.keys = append(c.keys, key)
	return c.ok, 0, c.err
}

// A read-back is counted per attempt under its own rule, and a count that
// cannot be made reads as "asked too often", never as permission.
func TestChargeCheckLimiter_CountsPerAttemptAndFailsClosed(t *testing.T) {
	t.Parallel()
	attempt := shared.ChargeAttemptID(shared.NewV7(1, [10]byte{3}))
	for name, tc := range map[string]struct {
		counter *countedKeys
		want    bool
	}{
		"within the limit": {&countedKeys{ok: true}, true},
		"past the limit":   {&countedKeys{}, false},
		"redis down":       {&countedKeys{err: errors.New("down")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := &ChargeCheckLimiter{limiter: tc.counter, rule: ratelimit.StoreChargeCheck}
			got, err := l.Allow(context.Background(), shared.TenantID{1}, attempt)
			if err != nil || got != tc.want {
				t.Errorf("Allow = %v, %v; want %v with no error", got, err, tc.want)
			}
			if want := ratelimit.StoreChargeCheck.Key(attempt.String()); len(tc.counter.keys) != 1 || tc.counter.keys[0] != want {
				t.Errorf("counted %v, want %q", tc.counter.keys, want)
			}
		})
	}
	if _, err := NewChargeCheckLimiter(nil); err == nil {
		t.Error("a nil rate limiter was accepted")
	}
}
