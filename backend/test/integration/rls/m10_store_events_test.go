//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// storeEvent is the outbox insert of the adapter (postgres.Outbox), as the
// store page scope runs it.
const storeEvent = `INSERT INTO outbox_events (tenant_id, name, payload) VALUES ($1, $2, $3::jsonb)`

// TestStoreScope_PublishesItsOwnPaymentEvents: besides order.created, the
// store page publishes the three events milestone 10 gave it (ADR 0039,
// step 10.5b and section 9), each bounded to its own store: the release of a
// new order with no sinal (order.placed_without_deposit), a payment its check
// saw at Asaas (charge.payment_seen, for an attempt of the store), and a key
// Asaas refused (charge.key_rejected, for the store's own account). Bug found
// by the step 10.11 end to end: the 0021 policy took order.created only, so a
// store page order with no sinal failed with a 500.
func TestStoreScope_PublishesItsOwnPaymentEvents(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	_, attempt := onlineCharge(t, w.a)
	_, otherAttempt := onlineCharge(t, w.b)
	// of returns an attempt's Cobrança and Asaas payment id.
	of := func(id string) (charge, provider string) {
		if err := db.QueryRowContext(t.Context(), `SELECT charge_id, provider_payment_id FROM charge_attempts WHERE id = $1`,
			id).Scan(&charge, &provider); err != nil {
			t.Fatal(err)
		}
		return charge, provider
	}
	account := func(tenant string) string {
		var id string
		if err := db.QueryRowContext(t.Context(), `SELECT id FROM payment_accounts WHERE tenant_id = $1`, tenant).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	seen := func(charge, attempt, payment string) string {
		return `{"charge": "` + charge + `", "attempt": "` + attempt + `", "providerPayment": "` + payment + `"}`
	}
	charge, payment := of(attempt)
	otherCharge, otherPayment := of(otherAttempt)
	old := oldStoreOrder(t, w.a)

	for _, c := range []struct {
		name, event string
		payload     func(newOrder string) string
		ok          bool
	}{
		{"the release of the order it places", "order.placed_without_deposit", func(o string) string { return `{"order": "` + o + `"}` }, true},
		{"the release of an older order", "order.placed_without_deposit", func(string) string { return `{"order": "` + old.order + `"}` }, false},
		{"a payment seen of its own attempt", "charge.payment_seen", func(string) string { return seen(charge, attempt, payment) }, true},
		{"a payment seen under another payment id", "charge.payment_seen", func(string) string { return seen(charge, attempt, "pay_other") }, false},
		{"a payment seen under another Cobrança", "charge.payment_seen", func(string) string { return seen(pgtest.NewID().String(), attempt, payment) }, false},
		{"a payment seen of another store's attempt", "charge.payment_seen", func(string) string { return seen(otherCharge, otherAttempt, otherPayment) }, false},
		{"a payment seen naming nothing", "charge.payment_seen", func(string) string { return `{}` }, false},
		{"a key refused naming no account", "charge.key_rejected", func(string) string { return `{}` }, false},
		{"a release naming no order", "order.placed_without_deposit", func(string) string { return `{}` }, false},
		{"its own key refused", "charge.key_rejected", func(string) string { return `{"account": "` + account(w.a.String()) + `"}` }, true},
		{"another store's key refused", "charge.key_rejected", func(string) string { return `{"account": "` + account(w.b.String()) + `"}` }, false},
		{"an event of the worker's", "order.amount_due_changed", func(o string) string { return `{"order": "` + o + `"}` }, false},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			p, err := place(ctx, tx, w.a, newStoreOrder())
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, storeEvent, w.a.String(), c.event, c.payload(p.order))
			return err
		})
		switch {
		case c.ok && err != nil:
			t.Errorf("%s as a store page: %v, want it published", c.name, err)
		case !c.ok && !refused(err):
			t.Errorf("%s as a store page: err = %v, want 42501", c.name, err)
		}
	}
}
