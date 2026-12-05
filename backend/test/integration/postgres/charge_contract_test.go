//go:build integration

package postgres_test

import (
	"context"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
	"github.com/bergsantana/encomendo/backend/test/contract/chargeports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// placeStoreOrder stores a store page order of two items for the store and
// returns it with its token and what it owes: its whole total, since
// nothing is paid. It is stored as one placed before ADR 0048, with no
// checkout term, so it owes a saldo payable only through Asaas whatever
// the store's account; the store page itself places an order only under the
// term with an approved account (0043), so it goes in through the staff
// insert, without its pending history.
func placeStoreOrder(t *testing.T, w *orderWorld, tenant shared.TenantID) chargeports.StoreOrder {
	t.Helper()
	w.mu.Lock()
	customer, user := w.customers[tenant], w.staff[tenant]
	w.mu.Unlock()
	var tok shared.Secret
	copy(tok[:], pgtest.RandomHash())
	var o *order.Order
	err := w.tx.WithinTx(appshared.WithScope(context.Background(), appshared.Scope{TenantID: tenant, UserID: user}), func(ctx context.Context) error {
		n, err := w.orders.NextNumber(ctx, tenant)
		if err != nil {
			return err
		}
		spec := testkit.NewOrder().FromStore().WithItems(2).Spec(t)
		spec.Tenant, spec.Customer, spec.Number, spec.Tracking, spec.Workflow = tenant, customer, n, tok.Hash(), w.wf
		placed, err := order.New(spec)
		if err != nil {
			return err
		}
		r := placed.Record()
		r.Checkout = nil
		if o, err = order.Restore(r, w.wf); err != nil {
			return err
		}
		return w.orders.Insert(ctx, o)
	})
	if err != nil {
		t.Fatalf("place a store page order: %v", err)
	}
	total, err := o.Total()
	if err != nil {
		t.Fatal(err)
	}
	return chargeports.StoreOrder{ID: o.ID(), Token: tok, Owed: total.Cents()}
}

// The charge repositories' contract, the same suite the fake ledger passes
// in test/contract/chargeports. It runs as encomendo_app against real rows,
// real RLS, the real column grants and the store functions of 0029. The store
// functions the security review amended (store_payment_settings and
// store_payment_key replace store_payment_account) need the migration of
// m10/migration: until it is merged the store page cases fail here.
func TestChargeRepositories_Contract(t *testing.T) {
	w := newOrderWorld(t)
	chargeports.RunReposContract(t, func(*testing.T) chargeports.ReposHarness {
		return chargeports.ReposHarness{
			Accounts: postgres.NewPaymentAccounts(), Charges: postgres.NewCharges(), StoreCharges: postgres.NewStoreCharges(),
			Inbox: postgres.NewChargeInbox(), Reports: postgres.NewChargeReports(), Tx: w.tx, NewID: orderedID,
			NewStore: func(t *testing.T) chargeports.Store {
				tenant, user := w.store(t)
				return chargeports.Store{Tenant: tenant, User: user}
			},
			NewOrder: func(t *testing.T, tenant shared.TenantID) shared.OrderID {
				id, _ := w.order(t, tenant, catalog.ModeToOrder, 1)
				return id
			},
			NewStoreOrder: func(t *testing.T, tenant shared.TenantID) chargeports.StoreOrder {
				return placeStoreOrder(t, w, tenant)
			},
			Deliver: func(t *testing.T, s chargeports.Store, providerEventID, body string) bool {
				// The webhook function (asaas_webhook_event) is tested with the
				// handler; here the row is written as it would write it.
				res, err := w.seed.DB().ExecContext(t.Context(), `INSERT INTO charge_events (tenant_id, id, provider_event_id, event_type, body)
					VALUES ($1, $2, $3, 'PAYMENT_RECEIVED', $4::jsonb) ON CONFLICT (tenant_id, provider_event_id) DO NOTHING`,
					s.Tenant.String(), orderedID().String(), providerEventID, body)
				if err != nil {
					t.Fatalf("deliver an event: %v", err)
				}
				n, _ := res.RowsAffected()
				return n == 1
			},
		}
	})
}

// TestChargeRepositories_TheKeyAndTheTokenAreNeverInAnAuditEntry: the audit
// trigger of payment_accounts drops every _ciphertext and _hash column and
// account_ref, so the sealed key, the token's hash and the webhook
// reference never reach the log.
func TestChargeRepositories_TheKeyAndTheTokenAreNeverInAnAuditEntry(t *testing.T) {
	w := newOrderWorld(t)
	h := chargeports.ReposHarness{Accounts: postgres.NewPaymentAccounts(), Tx: w.tx, NewID: orderedID}
	tenant, user := w.store(t)
	s := chargeports.Store{Tenant: tenant, User: user}
	h.NewStore = func(*testing.T) chargeports.Store { return s }
	chargeports.NewAccountForTest(t, h, s)
	var found int
	err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND table_name = 'payment_accounts'
		AND (new_row::text LIKE '%ciphertext%' OR new_row::text LIKE '%webhook_token%' OR new_row::text LIKE '%sealed-%'
			OR new_row ? 'account_ref' OR old_row ? 'account_ref')`, tenant.String()).Scan(&found)
	if err != nil || found != 0 {
		t.Errorf("audit entries with secrets = %d, %v", found, err)
	}
	var entries int
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND table_name = 'payment_accounts'`, tenant.String()).Scan(&entries); err != nil || entries == 0 {
		t.Errorf("the account was not audited: %d, %v", entries, err)
	}
}
