package http

import (
	"log/slog"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// routerLimits is the per-IP and per-principal limits every router needs
// (ADR 0034), counting with l. Its key is a constant of the right length,
// so it cannot fail.
func routerLimits(l ratelimit.Limiter) *middleware.RateLimits {
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		panic(err)
	}
	return middleware.NewRateLimits(l, ratelimit.NewClientIP(config.DefaultTrustedProxies()), p, slog.New(slog.DiscardHandler))
}
