//go:build integration

package postgres_test

import (
	"slices"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// seedCheckoutOrder writes, as the superuser, a store page order of tenant
// awaiting its checkout payment until expires (0040, ADR 0046).
func seedCheckoutOrder(t *testing.T, s *pgtest.Seeder, tenant shared.TenantID, n int, expires time.Time) {
	t.Helper()
	customer := seedCustomer(t, s, tenant, "Maria")
	_, err := s.DB().ExecContext(t.Context(), `INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version,
		status_key, delivery_date, assembly_days, safety_margin_days, deposit_percent, currency, subtotal_cents, handover,
		tracking_token_hash, origin, placed_contact, checkout_state, checkout_expires_at)
		SELECT $1, gen_random_uuid(), $2, $3, w.id, w.version, s.key, current_date + 20, 3, 2, 0, 'BRL', 5000, 'pickup',
			gen_random_bytes(32), 'store', '{"name": "Maria"}', 'awaiting', $4
		FROM status_workflows w JOIN workflow_statuses s ON s.workflow_id = w.id AND s.workflow_version = w.version
		WHERE w.is_default AND s.phase = 'awaiting_deposit' LIMIT 1`, tenant.String(), n, customer.String(), expires.UTC())
	if err != nil {
		t.Fatal(err)
	}
}

func TestPlatformStores_WithExpiredCheckouts(t *testing.T) {
	s := env.Seeder(t)
	now := time.Now().UTC()
	approved, plain, later := s.Tenant(s.User()), s.Tenant(s.User()), s.Tenant(s.User())
	approveAccount(t, s.DB(), approved)
	seedCheckoutOrder(t, s, approved, 1, now.Add(-time.Minute))
	seedCheckoutOrder(t, s, approved, 2, now.Add(-time.Hour))
	seedCheckoutOrder(t, s, plain, 1, now.Add(-time.Minute))
	seedCheckoutOrder(t, s, later, 1, now.Add(time.Hour))
	got, err := postgres.NewPlatformStores(openPlatform(t)).WithExpiredCheckouts(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	byAsaas := map[shared.TenantID]bool{}
	var listed []shared.TenantID
	for _, c := range got {
		byAsaas[c.Tenant] = c.ByAsaas
		listed = append(listed, c.Tenant)
	}
	if !slices.Contains(listed, approved) || !slices.Contains(listed, plain) || slices.Contains(listed, later) {
		t.Errorf("listed %v, want the approved and the plain store, not the one not yet due", listed)
	}
	if !byAsaas[approved] || byAsaas[plain] {
		t.Errorf("by Asaas = %v, want the approved store's only", byAsaas)
	}
	// Unpaid (ADR 0049), the approved store's orders stay the Asaas jobs':
	// they list it, and cancel its open payments at Asaas first (C27).
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'unpaid' WHERE id = $1`, approved.String()); err != nil {
		t.Fatal(err)
	}
	got, err = postgres.NewPlatformStores(openPlatform(t)).WithExpiredCheckouts(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got {
		if c.Tenant == approved && !c.ByAsaas {
			t.Error("an unpaid store is left to the stores' loop")
		}
	}
	// Suspended, the approved store's orders are the stores' loop's: Asaas
	// takes no payment for it.
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, approved.String()); err != nil {
		t.Fatal(err)
	}
	got, err = postgres.NewPlatformStores(openPlatform(t)).WithExpiredCheckouts(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range got {
		if c.Tenant == approved && c.ByAsaas {
			t.Error("a suspended store is left to the Asaas jobs")
		}
	}
}
