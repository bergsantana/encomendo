package melhorenvio_test

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio/mefake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/test/contract/shippingports"
)

func brl(t *testing.T, cents int64) shared.Money {
	t.Helper()
	m, err := shared.NewMoney(cents, shipping.Currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func box(t *testing.T, g, h, w, l int) shipping.Package {
	t.Helper()
	p, err := shipping.RestorePackage(g, h, w, l)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// recordedOptions is what calculate.json must map to.
func recordedOptions(t *testing.T) []shipping.Option {
	t.Helper()
	big := []shipping.Volume{{Package: box(t, 700, 10, 20, 31), Products: []shipping.VolumeProduct{{Ref: "item:aaaa", Quantity: 2}}}}
	small := []shipping.Volume{{Package: box(t, 700, 2, 11, 16), Products: []shipping.VolumeProduct{{Ref: "item:aaaa", Quantity: 2}}}}
	opt := func(service string, carrier shipping.Carrier, company, name string, cents int64, days int, packed []shipping.Volume) shipping.Option {
		return shipping.Option{
			ID: shipping.MelhorEnvioOptionID(service), Source: shipping.SourceMelhorEnvio, Service: service,
			Carrier: carrier, CarrierName: company, ServiceName: name, Price: brl(t, cents), Days: days, Packed: packed,
		}
	}
	return []shipping.Option{
		opt("1", shipping.CarrierCorreios, "Correios", "PAC", 2350, 7, big),
		opt("2", shipping.CarrierCorreios, "Correios", "SEDEX", 3210, 2, big),
		opt("3", shipping.CarrierJadlog, "Jadlog", ".Package", 2700, 4, big),
		opt("17", shipping.CarrierCorreios, "Correios", "Mini Envios", 1100, 6, small),
	}
}

func TestProvider_Contract_OverRecordedAnswers(t *testing.T) {
	t.Parallel()
	shippingports.RunProvider(t, func(t *testing.T) shippingports.ProviderHarness {
		rp := newReplay(t, 100000)
		return shippingports.ProviderHarness{
			Provider: newClient(t, rp.srv.URL), Code: "good-code", BadCode: "bad-code",
			Expected: recordedOptions(t), ErroredService: "4", BalanceCents: 100000, BalanceMoves: true,
			Post:       func(_ *testing.T, id, code string) time.Time { return rp.post(id, code) },
			Deliver:    func(_ *testing.T, id string) time.Time { return rp.deliver(id) },
			SetBalance: func(_ *testing.T, cents int64) { rp.setBalance(cents) },
			Revoke:     func(*testing.T) { rp.revoke() },
			Break:      func(_ *testing.T, on bool) { rp.setBroken(on) },
		}
	})
}

func TestProvider_Contract_OverTheFakeServer(t *testing.T) {
	t.Parallel()
	shippingports.RunProvider(t, func(t *testing.T) shippingports.ProviderHarness {
		fake := mefake.New(mefake.Options{
			ClientID: "client-id-1", ClientSecret: testSecret, Now: func() time.Time { return testNow }, BalanceCents: 50000,
		})
		var broken atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if broken.Load() {
				http.Error(w, "maintenance", http.StatusServiceUnavailable)
				return
			}
			fake.Handler().ServeHTTP(w, r)
		}))
		t.Cleanup(srv.Close)
		return shippingports.ProviderHarness{
			Provider: newClient(t, srv.URL), Code: fake.IssueCode(), BadCode: "bad-code",
			BalanceCents: 50000, BalanceMoves: true,
			Post: func(t *testing.T, id, code string) time.Time {
				if _, err := fake.Event(t.Context(), id, "posted", code, true); err != nil {
					t.Fatal(err)
				}
				return testNow
			},
			Deliver: func(t *testing.T, id string) time.Time {
				if _, err := fake.Event(t.Context(), id, "delivered", "", true); err != nil {
					t.Fatal(err)
				}
				return testNow
			},
			SetBalance: func(_ *testing.T, cents int64) { fake.SetBalance(cents, "") },
			Revoke:     func(*testing.T) { fake.RevokeAll() },
			Break:      func(_ *testing.T, on bool) { broken.Store(on) },
		}
	})
}
