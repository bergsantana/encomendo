//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// TestBillingWebhooks_Store: the parent account's webhook stores an event
// through asaas_billing_event (0046) in an empty scope, whatever scope the
// request carries: once per event id for the store whose Asaas customer it
// names, when the event's object is the store's; anything else is unknown
// and stores nothing. A body the function refuses is shared.ErrInvalid.
func TestBillingWebhooks_Store(t *testing.T) {
	w := newOrderWorld(t)
	tenant, user := w.store(t)
	sub := orderedID()
	if _, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO subscriptions (tenant_id, id, state, plan_key, plan_cycle,
			plan_version, asaas_customer_id) VALUES ($1, $2, 'trialing', 'profissional', 'monthly', 1, 'cus_000000000001')`,
		tenant.String(), sub.String()); err != nil {
		t.Fatalf("seed the subscription: %v", err)
	}
	inbox := postgres.NewBillingWebhooks(w.tx)
	staff, err := shared.NewBackofficePrincipal(user, tenant, shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	// A request scope the adapter must leave behind: the function runs only
	// in an empty one.
	ctx := appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: staff.UserID()})
	event := func(id, customer string) appbilling.WebhookDelivery {
		body := `{"id":"` + id + `","event":"PAYMENT_RECEIVED","payment":{"id":"pay_1","customer":"` + customer +
			`","externalReference":"` + sub.String() + `"}}`
		return appbilling.WebhookDelivery{CustomerID: customer, EventID: id, EventType: "PAYMENT_RECEIVED", Body: []byte(body)}
	}
	for _, c := range []struct {
		name string
		d    appbilling.WebhookDelivery
		want appbilling.WebhookOutcome
	}{
		{"the store's event", event("evt_1&1", "cus_000000000001"), appbilling.WebhookStored},
		{"a replay", event("evt_1&1", "cus_000000000001"), appbilling.WebhookDuplicate},
		{"an unknown customer", event("evt_2&1", "cus_nobody"), appbilling.WebhookUnknown},
		{"no customer", appbilling.WebhookDelivery{EventID: "evt_3&1", EventType: "TRANSFER_DONE", Body: []byte(`{"id":"evt_3&1"}`)}, appbilling.WebhookUnknown},
	} {
		got, err := inbox.Store(ctx, c.d)
		if err != nil || got != c.want {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	if n := scalarInt(t, w.seed.DB(), `SELECT count(*) FROM billing_events WHERE tenant_id = '`+tenant.String()+`'`); n != 1 {
		t.Errorf("%d events stored, want 1", n)
	}

	big := event("evt_4&1", "cus_000000000001")
	big.Body = []byte(`{"id":"evt_4&1","event":"PAYMENT_RECEIVED","payment":{"customer":"cus_000000000001","externalReference":"` +
		sub.String() + `"},"pad":"` + strings.Repeat("a", 300<<10) + `"}`)
	if _, err := inbox.Store(ctx, big); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a body over the inbox's limit: %v, want ErrInvalid", err)
	}
	nul := event("evt_5&1", "cus_000000000001")
	nul.Body = []byte(`{"id":"evt_5&1","event":"x","payment":{"customer":"cus_000000000001","note":"\u0000"}}`)
	if _, err := inbox.Store(ctx, nul); !errors.Is(err, shared.ErrInvalid) {
		t.Errorf("a body Postgres cannot take: %v, want ErrInvalid", err)
	}
}
