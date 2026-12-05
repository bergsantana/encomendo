//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// clientViewColumns is each client view's whole column list (ADR 0033,
// Client reads). A column added to a view fails here until it is reviewed:
// none may carry an expected date, a check, a raw item status, an address,
// the typed contact, the customer, the tracking hash, a payment's author or
// void reason, the safety margin or the assembly days. The store's PIX key
// and WhatsApp number (0022) are what anyone who orders there is shown.
var clientViewColumns = map[string][]string{
	"client_orders": {"id", "tenant_id", "number", "origin", "workflow_id", "workflow_version", "status_key",
		"cancelled", "delivery_date", "handover", "currency", "subtotal_cents", "freight_cents", "discount_cents",
		"deposit_percent", "deposit_confirmed_cents", "linked", "created_at", "store_name", "store_slug",
		"store_logo_key", "store_pickup_address", "store_pix_kind", "store_pix_value", "store_pix_receiver",
		"store_whatsapp_phone", "store_pays_online", "shipping_carrier_name", "shipping_service_name", "shipping_days",
		"ships_by_carrier", "checkout_state", "checkout_expires_at", "checkout_late_payment"},
	"client_order_items": {"id", "tenant_id", "order_id", "line_id", "line_position", "kit_name", "position", "name",
		"quantity", "options", "client_state"},
	"client_order_payments": {"tenant_id", "order_id", "kind", "currency", "amount_cents"},
	// 0030 (ADR 0038): never a label's cost, Melhor Envio's ids, the
	// protocol, the author or the lease.
	"client_order_shipments": {"tenant_id", "order_id", "id", "carrier", "carrier_name", "tracking_code", "service_name",
		"state", "posted_at", "delivered_at", "created_at", "events"},
}

// TestClientViews_ColumnsAreAnAllowList reads each view's columns from
// information_schema, in order, and checks that only encomendo_app may read
// them.
func TestClientViews_ColumnsAreAnAllowList(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	for view, want := range clientViewColumns {
		rows, err := db.QueryContext(t.Context(), `SELECT column_name FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 ORDER BY ordinal_position`, view)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				t.Fatal(err)
			}
			got = append(got, c)
		}
		_ = rows.Close() // read to the end
		if !slices.Equal(got, want) {
			t.Errorf("%s columns = %v, want %v", view, got, want)
		}
		grantees := tableNames(t, db, `SELECT grantee || ' ' || privilege_type FROM information_schema.role_table_grants
			WHERE table_schema = 'public' AND table_name = $1 AND grantee <> 'encomendo_store_fn'`, view)
		if !slices.Equal(grantees, []string{"encomendo_app SELECT"}) {
			t.Errorf("%s grants = %v, want SELECT to encomendo_app only", view, grantees)
		}
	}
}

// TestClientViews_RowsByScope: a client scope reads its own orders, a store
// page scope its store's, and every other scope none.
func TestClientViews_RowsByScope(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storePage(c.w), func(ctx context.Context, tx *sql.Tx) error {
		others, err := count(ctx, tx, `SELECT count(*) FROM client_orders WHERE tenant_id <> $1`, c.w.a.String())
		if err != nil {
			return err
		}
		own, err := count(ctx, tx, `SELECT count(*) FROM client_orders WHERE id = ANY($1::uuid[])`,
			"{"+c.firstOrders[0]+","+c.secondOrder+"}")
		if err != nil {
			return err
		}
		if others != 0 || own != 2 {
			t.Errorf("client_orders as store A's page: %d of other stores (want 0), %d of A's linked ones (want 2)", others, own)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, scope := range map[string]appshared.Scope{
		"staff": storeA(c.w), "the system": systemScope(c.w), "an invitation": noUser(c.w), "no scope": {},
		"a user": {UserID: c.w.both},
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			for view := range clientViews {
				if n, err := count(ctx, tx, "SELECT count(*) FROM "+view); err != nil || n != 0 {
					t.Errorf("%s in %s's scope: %d rows (err %v), want 0", view, name, n, err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestClientViews_StoresOfTheAccountOnly: through client_orders an account
// learns the name and address of the stores where it has an order, and no
// other; it reads no tenant or storefront row directly.
func TestClientViews_StoresOfTheAccountOnly(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, asClient(c.second), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT DISTINCT tenant_id::text || ' ' || store_name || ' ' || store_slug FROM client_orders`)
		if err != nil {
			return err
		}
		if len(got) != 1 || !strings.HasPrefix(got[0], c.w.a.String()+" Loja de teste loja-") {
			t.Errorf("stores in the second client's orders = %v, want store A only", got)
		}
		for _, table := range []string{"tenants", "storefronts"} {
			if n, err := count(ctx, tx, "SELECT count(*) FROM "+table); err != nil || n != 0 {
				t.Errorf("%s as a client: %d rows (err %v), want 0", table, n, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestClientOrderPayments_SumsWhatCounts: voided payments do not count.
func TestClientOrderPayments_SumsWhatCounts(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	own := c.firstOrders[0]
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `INSERT INTO payments (tenant_id, id, order_id, kind,
		amount_cents, currency, method, recorded_at, voided_at, void_reason)
		SELECT tenant_id, gen_random_uuid(), id, k, 999, 'BRL', 'pix', now(), v, r FROM orders,
		(VALUES ('deposit', NULL::timestamptz, NULL), ('deposit', now(), 'Errado'), ('balance', now(), 'Errado')) x (k, v, r)
		WHERE id = $1`, own); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT kind || ' ' || amount_cents || ' ' || currency FROM client_order_payments WHERE order_id = $1`, own)
		if err != nil {
			return err
		}
		if want := []string{"deposit 50999 BRL"}; !slices.Equal(got, want) {
			t.Errorf("payments of the order = %v, want %v", got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// itemStatuses are the statuses each sourcing mode's items may take (the
// order_items_mode_status_check of 0017).
var itemStatuses = map[catalog.SourcingMode][]order.ItemStatus{
	catalog.ModeToOrder: {order.ItemToBuy, order.ItemSentToSupplier, order.ItemInTransit, order.ItemReceived, order.ItemInstalled},
	catalog.ModeStock: {order.ItemToBuy, order.ItemSentToSupplier, order.ItemInTransit, order.ItemReceived, order.ItemReserved,
		order.ItemInstalled},
	catalog.ModeInHouse: {order.ItemPlanned, order.ItemInProduction, order.ItemReady, order.ItemInstalled},
}

// stateCase is one item of TestClientOrderItems_MatchesClientStateOf.
type stateCase struct {
	status order.ItemStatus
	mode   catalog.SourcingMode
	phase  workflow.Phase
}

// TestClientOrderItems_MatchesClientStateOf pins the view's client_state
// CASE to order.ClientStateOf: one order per status of every preset
// workflow, and a cancelled one per workflow, each with an item of every
// mode and status, read through the view in a store page scope.
func TestClientOrderItems_MatchesClientStateOf(t *testing.T) {
	t.Parallel()
	s := env.Seeder(t)
	tenant := s.Tenant(s.User())
	db := s.DB()
	ctx := t.Context()
	var customer string
	if err := db.QueryRowContext(ctx, `INSERT INTO customers (tenant_id, id, name, whatsapp_phone)
		VALUES ($1, gen_random_uuid(), 'Ana', $2) RETURNING id`, tenant.String(), newPhone()).Scan(&customer); err != nil {
		t.Fatal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT workflow_id, workflow_version, key, phase FROM workflow_statuses`)
	if err != nil {
		t.Fatal(err)
	}
	type status struct {
		workflow, key, phase string
		version              int
	}
	var statuses []status
	for rows.Next() {
		var st status
		if err := rows.Scan(&st.workflow, &st.version, &st.key, &st.phase); err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, st)
	}
	_ = rows.Close() // read to the end
	want := map[string]stateCase{}
	number := 0
	for _, st := range statuses {
		for _, cancelled := range []bool{false, true} {
			if cancelled && st.phase != string(workflow.PhaseSourcing) {
				continue // one cancelled order per sourcing status is enough
			}
			number++
			phase := workflow.Phase(st.phase)
			if cancelled {
				phase = workflow.PhaseCancelled
			}
			for id, c := range seedStateOrder(t, db, tenant.String(), customer, number, st.workflow, st.version, st.key, cancelled) {
				c.phase = phase
				want[id] = c
			}
		}
	}
	app := env.Open(t, pgtest.App)
	err = inScope(t, app, storeOf(tenant), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT id::text || ' ' || coalesce(client_state, '-') FROM client_order_items`)
		if err != nil {
			return err
		}
		if len(got) != len(want) {
			t.Errorf("client_order_items has %d rows, want %d", len(got), len(want))
		}
		for _, row := range got {
			id, state, _ := strings.Cut(row, " ")
			c := want[id]
			wantState := string(order.ClientStateOf(c.status, c.mode, c.phase))
			if wantState == "" {
				wantState = "-"
			}
			if state != wantState {
				t.Errorf("%s item %s in phase %s: client_state %s, ClientStateOf %s", c.mode, c.status, c.phase, state, wantState)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// seedStateOrder writes, as the superuser, one order at status key (or
// cancelled from it) with one line holding an item of every mode and
// status, and returns each item's id with its mode and status.
func seedStateOrder(t *testing.T, db *sql.DB, tenant, customer string, number int, wf string, version int, key string,
	cancelled bool) map[string]stateCase {
	t.Helper()
	ctx := t.Context()
	orderID, line := pgtest.NewID().String(), pgtest.NewID().String()
	cancel := "NULL, NULL"
	if cancelled {
		cancel = "now(), 'Desistiu'"
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id,
		workflow_version, status_key, delivery_date, assembly_days, safety_margin_days, deposit_percent, currency,
		subtotal_cents, handover, tracking_token_hash, cancelled_at, cancel_reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, current_date + 20, 3, 2, 50, 'BRL', 100000, 'pickup', gen_random_bytes(32), `+cancel+`)`,
		tenant, orderID, number, customer, wf, version, key); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, storeLineSQL, tenant, orderID, line); err != nil {
		t.Fatal(err)
	}
	out := map[string]stateCase{}
	position := 0
	for mode, list := range itemStatuses {
		for _, st := range list {
			position++
			id := pgtest.NewID().String()
			if _, err := db.ExecContext(ctx, `INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot,
				sourcing_mode, quantity, status, expected_date)
				VALUES ($1, $2, $3, $4, $5, '{"name": "Item"}', $6, 1, $7, current_date)`,
				tenant, id, orderID, line, position, string(mode), string(st)); err != nil {
				t.Fatalf("item %s %s: %v", mode, st, err)
			}
			out[id] = stateCase{status: st, mode: mode}
		}
	}
	return out
}

// TestClientOrderItems_OptionsAreLabelsOnly: the options column keeps each
// chosen option's name and label and drops its extra price and days.
func TestClientOrderItems_OptionsAreLabelsOnly(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	own := c.firstOrders[0]
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE order_items SET snapshot = snapshot || '{"options":
		[{"option": "o1", "choice": "c1", "name": "Cor", "label": "Preto", "extraPriceCents": 1500, "extraDays": 2}],
		"leadDays": 9, "unitPriceCents": 100}' WHERE order_id = $1`, own); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		var options, name string
		var quantity int
		if err := tx.QueryRowContext(ctx, `SELECT options::text, name, quantity FROM client_order_items WHERE order_id = $1`,
			own).Scan(&options, &name, &quantity); err != nil {
			return err
		}
		if options != `[{"name": "Cor", "label": "Preto"}]` || name != "Banco de couro" || quantity != 1 {
			t.Errorf("item = %s %q ×%s, want the name, the quantity and the option labels only", options, name, strconv.Itoa(quantity))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
