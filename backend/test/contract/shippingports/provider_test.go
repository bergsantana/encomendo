package shippingports

import (
	"testing"
	"time"

	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/app/shipping/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// The fake Provider the use case tests rely on passes the same suite as the
// adapters (adapter/melhorenvio runs it over recorded answers and mefake).
func TestFakeProvider_Contract(t *testing.T) {
	t.Parallel()
	RunProvider(t, func(t *testing.T) ProviderHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC))
		p := fake.NewProvider(clock)
		pac, sedex := labelOption(t), labelOption(t)
		sedex.ID, sedex.Service, sedex.ServiceName = shipping.MelhorEnvioOptionID("2"), "2", "SEDEX"
		sedex.Price = brl(t, 4500)
		p.SetOptions(pac, sedex)
		return ProviderHarness{
			Provider: p, Code: "good-code", BadCode: "", Expected: []shipping.Option{pac, sedex},
			BalanceCents: 100000, BalanceMoves: true,
			Post: func(_ *testing.T, id, code string) time.Time {
				at := clock.Now().Add(time.Hour)
				p.Post(id, code, at)
				return at
			},
			Deliver: func(_ *testing.T, id string) time.Time {
				at := clock.Now().Add(48 * time.Hour)
				p.Deliver(id, at)
				return at
			},
			SetBalance: func(t *testing.T, cents int64) { p.SetBalance(brl(t, cents)) },
			Revoke:     func(*testing.T) { p.Revoke(true) },
			Break: func(_ *testing.T, on bool) {
				if on {
					p.Fail("Calculate", appshipping.ErrProviderUnavailable)
					return
				}
				p.Fail("Calculate", nil)
			},
		}
	})
}
