package redis

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

func downConfirmationLimiter(t *testing.T, logs *bytes.Buffer) *ConfirmationLimiter {
	t.Helper()
	c, err := Open(config.Redis{URL: "redis://127.0.0.1:1/0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	names, err := ratelimit.NewPseudonyms(bytes.Repeat([]byte("p"), ratelimit.MinKeyLength))
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewConfirmationLimiter(NewRateLimiter(c, sharedfake.NewClock(time.Now()), slog.New(slog.NewJSONHandler(logs, nil))), names)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// TestConfirmationLimiter_RedisDownFailsClosed: unlike the other limits, the
// confirmation email limit protects a stranger's inbox, so a count that
// cannot be made sends nothing. The address stays out of the log.
func TestConfirmationLimiter_RedisDownFailsClosed(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	l := downConfirmationLimiter(t, &logs)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	ok, err := l.Allow(ctx, "estranho@ex.com")

	if ok || err == nil {
		t.Errorf("Allow = %v, %v; want refused with an error", ok, err)
	}
	if !strings.Contains(logs.String(), `"rule":"store-confirmation-email:email"`) {
		t.Errorf("the failure is not logged with its rule: %s", logs.String())
	}
	if strings.Contains(logs.String(), "estranho") || (err != nil && strings.Contains(err.Error(), "estranho")) {
		t.Errorf("the address reached a log or an error: %s / %v", logs.String(), err)
	}
}

func TestConfirmationLimiter_RefusesWhatIsNotAnEmail(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	l := downConfirmationLimiter(t, &logs)
	for _, recipient := range []string{"", "sem-arroba", "a@b", "kelvin@example\u212a.com"} {
		ok, err := l.Allow(t.Context(), recipient)
		if ok || err == nil {
			t.Errorf("Allow(%q) = %v, %v; want refused with an error", recipient, ok, err)
		}
		if err != nil && recipient != "" && strings.Contains(err.Error(), recipient) {
			t.Errorf("the error names the recipient %q: %v", recipient, err)
		}
	}
	if logs.Len() != 0 {
		t.Errorf("a recipient that never reached Redis was logged: %s", logs.String())
	}
}

func TestConfirmationRule_IsThreeAnHour(t *testing.T) {
	t.Parallel()
	r := ConfirmationRule()
	if r.Name != "store-confirmation-email" || r.Limit != 3 || r.Window != time.Hour {
		t.Errorf("rule = %+v, want 3 an hour (ADR 0033)", r)
	}
}

func TestNewConfirmationLimiter_NeedsItsParts(t *testing.T) {
	t.Parallel()
	if _, err := NewConfirmationLimiter(nil, ratelimit.Pseudonyms{}); err == nil {
		t.Error("a nil limiter and zero pseudonyms were accepted")
	}
}
