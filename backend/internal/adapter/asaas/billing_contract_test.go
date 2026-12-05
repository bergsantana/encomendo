package asaas_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas/asaasfake"
	"github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/billing"
	"github.com/bergsantana/encomendo/backend/test/contract/billingports"
)

func TestBillingProvider_Contract_AgainstDocumentedAnswers(t *testing.T) {
	t.Parallel()
	billingports.RunProviderContract(t, func(t *testing.T) billingports.ProviderHarness {
		f := newBillingFixtures(t)
		return billingports.ProviderHarness{
			Provider: f.billing(t), Now: testNow, WebhookToken: billingHookToken, RatesAvailable: true,
			Generate:   func(t *testing.T, _ string) string { return f.generate(t) },
			Pay:        func(_ *testing.T, id string, m billing.Method) { f.pay(id, m) },
			Overdue:    func(_ *testing.T, id string) { f.setOverdue(id) },
			ChargeBack: func(_ *testing.T, id string, lost bool) { f.chargeBack(id, lost) },
			Webhooks: func(*testing.T) []billingports.RegisteredWebhook {
				var out []billingports.RegisteredWebhook
				for _, h := range f.registered() {
					out = append(out, billingports.RegisteredWebhook{URL: h.URL, Token: h.Token, Events: h.Events})
				}
				return out
			},
		}
	})
}

func TestBillingProvider_Contract_AgainstTheFakeAsaas(t *testing.T) {
	t.Parallel()
	billingports.RunProviderContract(t, func(t *testing.T) billingports.ProviderHarness {
		return fakeBillingHarness(t, asaasfake.Options{}, true)
	})
}

// TestBillingProvider_Contract_AgainstTheFakeWithoutFees runs the suite on a
// parent account whose fees the API does not give.
func TestBillingProvider_Contract_AgainstTheFakeWithoutFees(t *testing.T) {
	t.Parallel()
	billingports.RunProviderContract(t, func(t *testing.T) billingports.ProviderHarness {
		return fakeBillingHarness(t, asaasfake.Options{NoFees: true}, false)
	})
}

// TestBillingProvider_Contract_AgainstTheFakeKeepingPayments runs it on an
// Asaas that leaves a deleted subscription's pending payments alone.
func TestBillingProvider_Contract_AgainstTheFakeKeepingPayments(t *testing.T) {
	t.Parallel()
	billingports.RunProviderContract(t, func(t *testing.T) billingports.ProviderHarness {
		return fakeBillingHarness(t, asaasfake.Options{KeepPaymentsOnSubscriptionDelete: true}, true)
	})
}

func fakeBillingHarness(t *testing.T, opts asaasfake.Options, rates bool) billingports.ProviderHarness {
	t.Helper()
	opts.ParentKey, opts.Now, opts.PublicURL = parentKey, func() time.Time { return testNow }, "http://fake.invalid"
	// No network in tests: webhooks are only recorded (Deliveries).
	opts.Deliver = func(context.Context, string, string, []byte) error { return nil }
	fake := asaasfake.New(opts)
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	client, err := asaas.New(asaas.Config{
		BaseURL: srv.URL + "/v3", ParentKey: charge.NewSecret(parentKey), Now: func() time.Time { return testNow },
		RetryDelay: func(int) time.Duration { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	b, err := asaas.NewBilling(client, asaas.BillingConfig{WebhookToken: charge.NewSecret(billingHookToken)})
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Error(err)
		}
	}
	return billingports.ProviderHarness{
		Provider: b, Now: testNow, WebhookToken: billingHookToken, RatesAvailable: rates,
		Generate: func(t *testing.T, id string) string {
			pid, err := fake.GenerateNext(id)
			must(err)
			return pid
		},
		Pay: func(t *testing.T, id string, m billing.Method) {
			must(fake.PayWith(id, map[billing.Method]string{billing.MethodPix: "PIX", billing.MethodBoleto: "BOLETO", billing.MethodCard: "CREDIT_CARD"}[m]))
		},
		Overdue: func(t *testing.T, id string) { must(fake.Overdue(id)) },
		ChargeBack: func(t *testing.T, id string, lost bool) {
			must(fake.Chargeback(id))
			if lost {
				must(fake.ChargebackLost(id))
			}
		},
		Webhooks: func(*testing.T) []billingports.RegisteredWebhook {
			var out []billingports.RegisteredWebhook
			for _, h := range fake.ParentWebhooks() {
				out = append(out, billingports.RegisteredWebhook{URL: h.URL, Token: h.Token, Events: h.Events})
			}
			return out
		},
	}
}
