//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/adapter/system"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/test/contract/orderports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

var customerPhones atomic.Int64

// defaultWorkflow reads the workflow new stores start on, the one the
// migrations seed, as the app does.
func defaultWorkflow(t *testing.T, tx appshared.TxManager) workflow.Workflow {
	t.Helper()
	var wf workflow.Workflow
	err := tx.WithinTx(context.Background(), func(ctx context.Context) error {
		var err error
		wf, err = postgres.NewWorkflows().Default(ctx)
		return err
	})
	if err != nil {
		t.Fatalf("read the default workflow: %v", err)
	}
	return wf
}

// seedCustomer inserts, as the superuser, a customer of the store with a
// number nobody else in the run has.
func seedCustomer(t testing.TB, s *pgtest.Seeder, tenant shared.TenantID, name string) shared.CustomerID {
	t.Helper()
	id := pgtest.NewID()
	phone := fmt.Sprintf("559288%07d", customerPhones.Add(1))
	_, err := s.DB().ExecContext(t.Context(),
		`INSERT INTO customers (tenant_id, id, name, whatsapp_phone) VALUES ($1, $2, $3, $4)`,
		tenant.String(), id.String(), name, phone)
	if err != nil {
		t.Fatalf("seed customer: %v", err)
	}
	return shared.CustomerID(id)
}

func seedNamedUser(t testing.TB, s *pgtest.Seeder, name string) shared.UserID {
	t.Helper()
	user := s.User()
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE users SET name = $2 WHERE id = $1`, user.String(), name); err != nil {
		t.Fatalf("name user: %v", err)
	}
	return user
}

// clientStoreOf reads, as the superuser, what the client views join for a
// seeded store: its name and slug, the logo, pickup address and PIX key of
// its page settings, and its WhatsApp number.
func clientStoreOf(t *testing.T, s *pgtest.Seeder, tenant shared.TenantID) apporder.ClientStore {
	t.Helper()
	var c apporder.ClientStore
	var logo, pickup, kind, value, receiver, phone *string
	if err := s.DB().QueryRowContext(t.Context(), `SELECT t.name, t.slug, f.logo_key, f.info ->> 'pickupAddress',
		f.pix_kind, f.pix_value, f.pix_receiver, ts.whatsapp_phone
		FROM tenants t JOIN tenant_settings ts ON ts.tenant_id = t.id LEFT JOIN storefronts f ON f.tenant_id = t.id
		WHERE t.id = $1`, tenant.String()).Scan(&c.Name, &c.Slug, &logo, &pickup, &kind, &value, &receiver, &phone); err != nil {
		t.Fatal(err)
	}
	c.LogoKey, c.PickupAddress, c.WhatsApp = text(logo), text(pickup), text(phone)
	if kind != nil {
		c.Pix = portal.PixKey{Kind: portal.PixKind(*kind), Value: text(value), Receiver: text(receiver)}
	}
	return c
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// setClientStore writes, as the superuser, the page settings and the
// WhatsApp number the client views join.
func setClientStore(t *testing.T, s *pgtest.Seeder, tenant shared.TenantID, c apporder.ClientStore) {
	t.Helper()
	db := s.DB()
	var kind, value, receiver any
	if !c.Pix.Zero() {
		kind, value, receiver = string(c.Pix.Kind), c.Pix.Value, c.Pix.Receiver
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO storefronts (tenant_id, logo_key, info, pix_kind, pix_value, pix_receiver)
		VALUES ($1, nullif($2, ''), jsonb_build_object('pickupAddress', $3::text), $4, $5, nullif($6::text, ''))
		ON CONFLICT (tenant_id) DO UPDATE SET logo_key = excluded.logo_key, info = excluded.info,
			pix_kind = excluded.pix_kind, pix_value = excluded.pix_value, pix_receiver = excluded.pix_receiver`,
		tenant.String(), c.LogoKey, c.PickupAddress, kind, value, receiver); err != nil {
		t.Fatalf("set the page settings: %v", err)
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE tenant_settings SET whatsapp_phone = nullif($2, '') WHERE tenant_id = $1`,
		tenant.String(), c.WhatsApp); err != nil {
		t.Fatalf("set the WhatsApp number: %v", err)
	}
}

// seedChargeAttempt writes, as the superuser, a store page Cobrança of the
// order with one confirmed attempt of method ("pix" or "card") and
// installments, and returns both ids. The charge context's own repositories
// write these rows in the product (ADR 0039).
func seedChargeAttempt(t *testing.T, db *sql.DB, tenant shared.TenantID, o shared.OrderID, method string, installments int) (shared.ChargeID, shared.ChargeAttemptID) {
	t.Helper()
	var charge, attempt string
	err := db.QueryRowContext(t.Context(), `WITH c AS (INSERT INTO charges (tenant_id, id, order_id, kind, amount_cents, currency,
			origin) VALUES ($1, gen_random_uuid(), $2, 'deposit', 100000, 'BRL', 'store_page') RETURNING id)
		INSERT INTO charge_attempts (tenant_id, id, charge_id, provider_payment_id, method, installments, amount_cents, currency,
			fee_cents, fee_basis_points, state)
		SELECT $1, gen_random_uuid(), id, 'pay_' || md5(random()::text), $3, $4, 100000, 'BRL', 1000, 100, 'confirmed'
		FROM c RETURNING charge_id, id`, tenant.String(), o.String(), method, installments).Scan(&charge, &attempt)
	if err != nil {
		t.Fatalf("seed a charge attempt: %v", err)
	}
	c, err := shared.ParseChargeID(charge)
	if err != nil {
		t.Fatal(err)
	}
	a, err := shared.ParseChargeAttemptID(attempt)
	if err != nil {
		t.Fatal(err)
	}
	return c, a
}

// The order port contract, the same suite the fake passes in
// test/contract. Stores, customers and users are seeded as the superuser, so
// the suite runs as encomendo_app against real rows, real RLS and the real
// column grants.
func TestOrderRepository_Contract(t *testing.T) {
	tx := postgres.NewTxManager(openApp(t))
	s := env.Seeder(t)
	wf := defaultWorkflow(t, tx)
	orders := postgres.NewOrders(system.NewIDs(), pgtest.DocumentBox(t))
	orderports.RunRepositoryContract(t, func(*testing.T) orderports.Harness {
		return orderports.Harness{
			Orders:    orders,
			Tx:        tx,
			NewID:     pgtest.NewID,
			NewTenant: func(*testing.T) shared.TenantID { return s.Tenant(s.User()) },
			Workflow:  wf,
			NewCustomer: func(t *testing.T, tenant shared.TenantID, name string) shared.CustomerID {
				return seedCustomer(t, s, tenant, name)
			},
			NewUser:          func(t *testing.T, name string) shared.UserID { return seedNamedUser(t, s, name) },
			NewClientAccount: func(*testing.T) shared.ClientAccountID { return s.ClientAccount() },
			ClientStore:      func(t *testing.T, tenant shared.TenantID) apporder.ClientStore { return clientStoreOf(t, s, tenant) },
			SetClientStore:   func(t *testing.T, tenant shared.TenantID, c apporder.ClientStore) { setClientStore(t, s, tenant, c) },
			NewChargeAttempt: func(t *testing.T, tenant shared.TenantID, o shared.OrderID, installments int) (shared.ChargeID, shared.ChargeAttemptID) {
				return seedChargeAttempt(t, s.DB(), tenant, o, "card", installments)
			},
			EnableCheckout: func(t *testing.T, tenant shared.TenantID) { enableCheckout(t, s.DB(), tenant) },
		}
	})
}

// enableCheckout turns tenant's "Pagar ao fazer o pedido" on with an
// approved Asaas account, as the superuser (0040, ADR 0046).
func enableCheckout(t *testing.T, db *sql.DB, tenant shared.TenantID) {
	t.Helper()
	ctx := t.Context()
	if _, err := db.ExecContext(ctx, `UPDATE tenant_settings SET pays_at_checkout = true WHERE tenant_id = $1`, tenant.String()); err != nil {
		t.Fatal(err)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO payment_accounts (tenant_id, id, provider_account_id, wallet_id,
		api_key_ciphertext, api_key_key_id, webhook_token_hash, account_ref, state, installment_cost, terms_version,
		terms_accepted_by, terms_accepted_at)
		VALUES ($1, gen_random_uuid(), 'acc_1', 'wallet_1', gen_random_bytes(60), 'k1', gen_random_bytes(32),
			replace(gen_random_uuid()::text, '-', ''), 'approved', 'client', '2026-12-02', gen_random_uuid(), now())
		ON CONFLICT (tenant_id) DO UPDATE SET state = 'approved'`, tenant.String())
	if err != nil {
		t.Fatal(err)
	}
}
