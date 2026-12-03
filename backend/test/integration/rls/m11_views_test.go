//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestClientOrderShipments_GrantsAreTheViewsColumns: encomendo_store_fn, the
// view's owner, reads of shipments and their events exactly the columns
// the view shows (section 11, M6), so no later view or function of that
// role can reach a label's cost, Melhor Envio's ids, the protocol, the
// author or the lease. TestClientViews_ColumnsAreAnAllowList pins the
// view's own columns.
func TestClientOrderShipments_GrantsAreTheViewsColumns(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	for table, want := range map[string][]string{
		"shipments": {"carrier", "carrier_name", "created_at", "delivered_at", "id", "order_id", "posted_at", "service_name",
			"state", "tenant_id", "tracking_code"},
		"shipment_events": {"applied_at", "kind", "occurred_at", "shipment_id", "tenant_id"},
	} {
		got := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
			WHERE table_name = $1 AND grantee = 'encomendo_store_fn' AND privilege_type = 'SELECT'`, table)
		if !slices.Equal(got, want) {
			t.Errorf("encomendo_store_fn reads %v of %s, want %v", got, table, want)
		}
	}
	never := tableNames(t, db, `SELECT c FROM unnest(ARRAY['label_cost_cents', 'provider_order_id', 'protocol',
		'service_ref', 'created_by', 'lease_until']) AS c
		WHERE has_column_privilege('encomendo_store_fn', 'shipments', c, 'SELECT')`)
	if len(never) != 0 {
		t.Errorf("encomendo_store_fn may read %v of shipments", never)
	}
	tables := tableNames(t, db, `SELECT table_name || ' ' || privilege_type FROM information_schema.role_table_grants
		WHERE grantee = 'encomendo_store_fn' AND table_name IN ('shipments', 'shipment_events', 'shipping_settings',
			'shipping_connections', 'shipping_rules')`)
	if len(tables) != 0 {
		t.Errorf("encomendo_store_fn holds table-wide grants %v; want column grants only", tables)
	}
}

// shipmentFixture is the shipments of seedClients' orders: what each scope
// must see of them through client_order_shipments.
type shipmentFixture struct {
	typedA1, generatedA1, typedB1, typedA2 string // visible to someone
	hidden                                 []string
}

// shipmentRow writes, as the superuser, a shipment of order: a typed one
// when state is "typed", else a label in state with its volume.
func shipmentRow(t *testing.T, tenant shared.TenantID, order, state string, volume int) string {
	t.Helper()
	if state == "typed" {
		return pick(t, `INSERT INTO shipments (tenant_id, id, order_id, kind, state, carrier, tracking_code, created_by)
			VALUES ($1, gen_random_uuid(), $2, 'typed', 'posted', 'jadlog', 'JD0123456789', gen_random_uuid())
			RETURNING id::text`, tenant.String(), order)
	}
	return pick(t, `INSERT INTO shipments (tenant_id, id, order_id, kind, state, carrier, service_ref, service_name,
			provider_order_id, protocol, label_cost_cents, volume, volumes, created_by)
		VALUES ($1, gen_random_uuid(), $2, 'label', $3, 'correios', '1', 'PAC', $4, 'ORD-1', 2190, $5, 5, gen_random_uuid())
		RETURNING id::text`, tenant.String(), order, state, newProviderID(), volume)
}

func (f shipmentFixture) all() []string {
	return append([]string{f.typedA1, f.generatedA1, f.typedB1, f.typedA2}, f.hidden...)
}

func seedShipments(t *testing.T, c twoClients) shipmentFixture {
	t.Helper()
	a1, b1 := c.firstOrders[0], c.firstOrders[1]
	f := shipmentFixture{
		typedA1:     shipmentRow(t, c.w.a, a1, "typed", 0),
		generatedA1: shipmentRow(t, c.w.a, a1, "generated", 1),
		typedB1:     shipmentRow(t, c.w.b, b1, "typed", 0),
		typedA2:     shipmentRow(t, c.w.a, c.secondOrder, "typed", 0),
	}
	for volume, state := range []string{"cart", "paid", "draft", "cancelled"} {
		f.hidden = append(f.hidden, shipmentRow(t, c.w.a, a1, state, volume+2))
	}
	db := env.Seeder(t).DB()
	for _, e := range []struct {
		kind    string
		applied bool
	}{{"posted", true}, {"out_for_delivery", false}, {"cancelled", true}} {
		if _, err := db.ExecContext(t.Context(), `INSERT INTO shipment_events (tenant_id, id, shipment_id, kind,
			occurred_at, source, applied_at) VALUES ($1, gen_random_uuid(), $2, $3, now(), 'poll',
			CASE WHEN $4 THEN now() END)`, c.w.a.String(), f.generatedA1, e.kind, e.applied); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

// TestClientOrderShipments_RowsByScope: a client reads the shipments of its
// own orders, a store page its store's, every other scope none; a label in
// the cart, unpaid, a draft or cancelled never shows, and only applied
// events of the kinds a client may see do.
func TestClientOrderShipments_RowsByScope(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	f := seedShipments(t, c)
	app := env.Open(t, pgtest.App)
	for name, s := range map[string]struct {
		scope appshared.Scope
		want  []string
	}{
		"first client":     {asClient(c.first), []string{f.typedA1, f.generatedA1, f.typedB1}},
		"second client":    {asClient(c.second), []string{f.typedA2}},
		"store A's page":   {storeOf(c.w.a), []string{f.typedA1, f.generatedA1, f.typedA2}},
		"store B's page":   {storeOf(c.w.b), []string{f.typedB1}},
		"store A's staff":  {storeA(c.w), nil},
		"store A's system": {systemScope(c.w), nil},
		"invitation":       {noUser(c.w), nil},
		"empty":            {appshared.Scope{}, nil},
	} {
		err := inScope(t, app, s.scope, func(ctx context.Context, tx *sql.Tx) error {
			// seed gave each store a shipment of its own too: only the fixture's count.
			got, err := ids(ctx, tx, `SELECT id::text FROM client_order_shipments WHERE id::text = ANY($1)`, f.all())
			if want := slices.Sorted(slices.Values(s.want)); err == nil && !slices.Equal(got, want) {
				t.Errorf("client_order_shipments as the %s = %v, want %v", name, got, want)
			}
			return err
		})
		if err != nil {
			t.Fatalf("client_order_shipments as the %s: %v", name, err)
		}
	}
	err := inScope(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		var raw []byte
		if err := tx.QueryRowContext(ctx, `SELECT events FROM client_order_shipments WHERE id = $1`, f.generatedA1).
			Scan(&raw); err != nil {
			return err
		}
		var events []struct{ Kind string }
		if err := json.Unmarshal(raw, &events); err != nil {
			return err
		}
		if len(events) != 1 || events[0].Kind != "posted" {
			t.Errorf("events of the generated label = %s, want only the applied posted", raw)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
