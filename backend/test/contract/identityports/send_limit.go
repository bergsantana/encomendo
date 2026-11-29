package identityports

import (
	"context"
	"errors"
	"strings"
	"testing"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
)

// SendLimitHarness is a CodeSendLimiter and the limit it keeps, in a window
// longer than the suite takes.
type SendLimitHarness struct {
	Limiter appidentity.CodeSendLimiter
	// Limit is how many codes one email may be sent per window.
	Limit int
	// NewEmail returns an ASCII address no other test counts, in lower case.
	NewEmail func(t *testing.T) string
}

// RunCodeSendLimiterContract checks the CodeSendLimiter port: an email gets
// Limit codes, then a CodeSendLimitedError with a wait; every case of an
// address shares one count; and emails count apart (ADR 0033).
func RunCodeSendLimiterContract(t *testing.T, newHarness func(t *testing.T) SendLimitHarness) {
	t.Run("an email gets its codes, then a wait", func(t *testing.T) { sendLimitRefuses(t, newHarness(t)) })
	t.Run("emails count apart", func(t *testing.T) { sendLimitApart(t, newHarness(t)) })
}

func sendLimitEmail(t *testing.T, s string) identity.Email {
	t.Helper()
	e, err := identity.ParseClientEmail(s)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func sendLimitRefuses(t *testing.T, h SendLimitHarness) {
	addr := h.NewEmail(t)
	lower, upper := sendLimitEmail(t, addr), sendLimitEmail(t, strings.ToUpper(addr))
	for i := range h.Limit {
		e := lower
		if i%2 == 1 {
			e = upper
		}
		if err := h.Limiter.Allow(context.Background(), e); err != nil {
			t.Fatalf("code %d of %d: %v", i+1, h.Limit, err)
		}
	}
	for _, e := range []identity.Email{lower, upper} {
		var limited appidentity.CodeSendLimitedError
		if err := h.Limiter.Allow(context.Background(), e); !errors.As(err, &limited) || limited.Wait <= 0 {
			t.Errorf("past the limit, %s: %v; want a CodeSendLimitedError with a wait", e, err)
		}
	}
}

func sendLimitApart(t *testing.T, h SendLimitHarness) {
	spent, other := sendLimitEmail(t, h.NewEmail(t)), sendLimitEmail(t, h.NewEmail(t))
	for range h.Limit {
		if err := h.Limiter.Allow(context.Background(), spent); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.Limiter.Allow(context.Background(), other); err != nil {
		t.Errorf("another email was held up: %v", err)
	}
}
