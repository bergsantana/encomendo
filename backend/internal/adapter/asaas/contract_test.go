package asaas_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/test/contract/chargeports"
)

const encomendoWallet = "7f1e1a62-8c3a-4a56-9c10-0a1b2c3d4e5f"

func TestProvider_Contract_AgainstDocumentedAnswers(t *testing.T) {
	t.Parallel()
	chargeports.RunProviderContract(t, func(t *testing.T) chargeports.Harness {
		f := newFixtureServer(t)
		return chargeports.Harness{
			Provider: f.client(t), WalletID: encomendoWallet, Now: testNow,
			Approve: func(*testing.T, charge.CreatedAccount) {
				f.mu.Lock()
				f.approved = true
				f.mu.Unlock()
			},
			Pay:           func(_ *testing.T, id string) { f.pay(id) },
			FeesAvailable: true, AnticipationAvailable: true,
		}
	})
}

func TestProvider_Contract_AgainstTheFakeAsaas(t *testing.T) {
	t.Parallel()
	chargeports.RunProviderContract(t, func(t *testing.T) chargeports.Harness {
		fake := asaasfake.New(asaasfake.Options{
			ParentKey: parentKey, Now: func() time.Time { return testNow }, PublicURL: "http://fake.invalid",
			// No network in tests: webhooks are only recorded (Deliveries).
			Deliver: func(context.Context, string, string, []byte) error { return nil },
		})
		srv := httptest.NewServer(fake.Handler())
		t.Cleanup(srv.Close)
		client, err := asaas.New(asaas.Config{
			BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), Now: func() time.Time { return testNow },
			RetryDelay: func(int) time.Duration { return 0 },
		})
		if err != nil {
			t.Fatal(err)
		}
		return chargeports.Harness{
			Provider: client, WalletID: encomendoWallet, Now: testNow,
			Approve: func(t *testing.T, a charge.CreatedAccount) {
				if err := fake.Approve(a.ProviderAccountID); err != nil {
					t.Fatal(err)
				}
			},
			Pay: func(t *testing.T, id string) {
				if err := fake.Pay(id); err != nil {
					t.Fatal(err)
				}
			},
			FeesAvailable: true, AnticipationAvailable: true,
		}
	})
}

// TestProvider_Contract_AgainstTheFakeWithoutOptionalEndpoints runs the
// suite on an account that gives no fees and no anticipation, and whose key
// is at the root of the answer.
func TestProvider_Contract_AgainstTheFakeWithoutOptionalEndpoints(t *testing.T) {
	t.Parallel()
	chargeports.RunProviderContract(t, func(t *testing.T) chargeports.Harness {
		fake := asaasfake.New(asaasfake.Options{
			ParentKey: parentKey, Now: func() time.Time { return testNow }, PublicURL: "http://fake.invalid",
			KeyAtRoot: true, NoFees: true, NoAnticipation: true,
			Deliver: func(context.Context, string, string, []byte) error { return nil },
		})
		srv := httptest.NewServer(fake.Handler())
		t.Cleanup(srv.Close)
		client, err := asaas.New(asaas.Config{
			BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), Now: func() time.Time { return testNow },
			RetryDelay: func(int) time.Duration { return 0 },
		})
		if err != nil {
			t.Fatal(err)
		}
		return chargeports.Harness{
			Provider: client, WalletID: encomendoWallet, Now: testNow,
			Approve: func(t *testing.T, a charge.CreatedAccount) {
				if err := fake.Approve(a.ProviderAccountID); err != nil {
					t.Fatal(err)
				}
			},
			Pay: func(t *testing.T, id string) {
				if err := fake.Pay(id); err != nil {
					t.Fatal(err)
				}
			},
		}
	})
}
