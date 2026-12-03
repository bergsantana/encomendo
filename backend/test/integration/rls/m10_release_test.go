//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// systemReleaseTables are the staff-only tables 0029 opens, each for the
// commands of its release policies, to the worker's system scope: what an
// Asaas payment and a release by the system read and write (ADR 0039).
var systemReleaseTables = []string{
	"item_costs", "order_item_sourcing", "stock_items", "stock_movements", "stock_reservations", "supplier_items",
	"suppliers",
}

// notSystemRelease leaves the release policies of 0029 out of the generic
// policy checks: TestSystemReleasePolicies pins them whole.
const notSystemRelease = ` AND tablename || '.' || policyname NOT IN ('orders.system_update', 'order_lines.system_update',
	'order_items.system_update', 'order_lines.system_upsert', 'order_items.system_upsert', 'order_item_sourcing.system_read', 'order_item_sourcing.system_insert',
	'order_item_sourcing.system_update', 'item_costs.system_read', 'supplier_items.system_read', 'suppliers.system_read',
	'stock_items.system_read', 'stock_items.system_lock', 'stock_movements.system_read', 'stock_reservations.system_read',
	'stock_reservations.system_insert', 'stock_reservations.system_update')`

// systemQual is the one expression of the release policies: the row's own
// store, in the system scope.
const systemQual = "((tenant_id = current_tenant_id()) AND current_is_system())"

// TestSystemReleasePolicies pins the release policies of 0029: by table,
// name, command and both expressions, each for every role, permissive.
// stock_items' lock has WITH CHECK false, so it locks a row and changes
// none.
func TestSystemReleasePolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	got := tableNames(t, db, `SELECT tablename || '.' || policyname || ' ' || cmd || ' ' || coalesce(qual, '-') || ' '
		|| coalesce(with_check, '-') FROM pg_policies WHERE schemaname = 'public' AND permissive = 'PERMISSIVE'
		AND roles = '{public}' AND policyname IN ('system_read', 'system_insert', 'system_update', 'system_lock', 'system_upsert')
		AND tablename <> 'payments'`)
	q, both := systemQual, systemQual+" "+systemQual
	want := []string{
		"item_costs.system_read SELECT " + q + " -",
		"order_item_sourcing.system_insert INSERT - " + q,
		"order_item_sourcing.system_read SELECT " + q + " -",
		"order_item_sourcing.system_update UPDATE " + both,
		"order_items.system_update UPDATE " + q + " ((tenant_id = current_tenant_id()) AND current_is_system() AND order_item_stored(tenant_id, id, line_id))",
		"order_items.system_upsert INSERT - ((tenant_id = current_tenant_id()) AND current_is_system() AND order_item_stored(tenant_id, id, line_id))",
		"order_lines.system_update UPDATE " + q + " ((tenant_id = current_tenant_id()) AND current_is_system() AND order_line_stored(tenant_id, id, order_id))",
		"order_lines.system_upsert INSERT - ((tenant_id = current_tenant_id()) AND current_is_system() AND order_line_stored(tenant_id, id, order_id))",
		"orders.system_update UPDATE " + both,
		"stock_items.system_lock UPDATE " + q + " false",
		"stock_items.system_read SELECT " + q + " -",
		"stock_movements.system_read SELECT " + q + " -",
		"stock_reservations.system_insert INSERT - " + q,
		"stock_reservations.system_read SELECT " + q + " -",
		"stock_reservations.system_update UPDATE " + both,
		"supplier_items.system_read SELECT " + q + " -",
		"suppliers.system_read SELECT " + q + " -",
	}
	if !slices.Equal(got, want) {
		t.Errorf("release policies = %v,\nwant %v", got, want)
	}
}

// pick returns, past RLS, the first column of the first row of query.
func pick(t *testing.T, query string, args ...any) string {
	t.Helper()
	var v string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

// probeWant is what a probe expects: rows changed or read (more than
// zero), none, or an error code.
type probeWant string

const (
	wantRows probeWant = "rows"
	wantNone probeWant = "none"
)

type releaseProbe struct {
	name  string
	scope appshared.Scope
	query string
	args  []any
	want  probeWant // wantRows, wantNone, or a SQLSTATE
}

// runProbe runs p in its scope, rolled back, and checks its answer.
func runProbe(t *testing.T, app *sql.DB, p releaseProbe) {
	t.Helper()
	var n int64
	err := inScope(t, app, p.scope, func(ctx context.Context, tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, p.query, p.args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			n++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return rows.Close()
	})
	switch {
	case p.want == wantRows && (err != nil || n == 0):
		t.Errorf("%s: %d rows (err %v), want some", p.name, n, err)
	case p.want == wantNone && (err != nil || n != 0):
		t.Errorf("%s: %d rows (err %v), want none", p.name, n, err)
	case p.want != wantRows && p.want != wantNone && sqlState(err) != string(p.want):
		t.Errorf("%s: err = %v, want %s", p.name, err, p.want)
	}
}

// TestSystemScope_ReleaseWrites: in store A's system scope the worker
// changes A's orders, lines and items in place, reads and writes their
// sourcing, reads the catalog's sourcing and the stock, locks a stock item
// and holds stock; it adds and removes no line or item, changes no stock
// item, cost or supplier, and reaches nothing of store B. A store page and
// an invitation's scope do none of it. Every statement ends in RETURNING
// or is a SELECT, so the probe counts what it touched.
func TestSystemScope_ReleaseWrites(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	sys, page, invite := systemScope(w), storePage(w), noUser(w)
	a, b := w.a.String(), w.b.String()
	bare := `SELECT i.id FROM order_items i WHERE i.tenant_id = $1 AND NOT EXISTS (SELECT 1 FROM order_item_sourcing s
		WHERE s.tenant_id = i.tenant_id AND s.order_item_id = i.id) LIMIT 1`
	free := `SELECT i.id FROM order_items i WHERE i.tenant_id = $1 AND NOT EXISTS (SELECT 1 FROM stock_reservations r
		WHERE r.tenant_id = i.tenant_id AND r.order_item_id = i.id AND r.state = 'active') LIMIT 1`
	itemA, itemB := pick(t, bare, a), pick(t, bare, b)
	freeA, freeB := pick(t, free, a), pick(t, free, b)
	stockA := pick(t, `SELECT id FROM stock_items WHERE tenant_id = $1 LIMIT 1`, a)
	stockB := pick(t, `SELECT id FROM stock_items WHERE tenant_id = $1 LIMIT 1`, b)
	lineA := pick(t, `SELECT id FROM order_lines WHERE tenant_id = $1 LIMIT 1`, a)
	itemOfLineA := pick(t, `SELECT id FROM order_items WHERE tenant_id = $1 LIMIT 1`, a)

	const (
		updOrders = `UPDATE orders SET version = version + 1 WHERE tenant_id = $1 RETURNING id`
		updLines  = `UPDATE order_lines SET position = position WHERE tenant_id = $1 RETURNING id`
		updItems  = `UPDATE order_items SET position = position WHERE tenant_id = $1 RETURNING id`
		delItems  = `DELETE FROM order_items WHERE tenant_id = $1 RETURNING id`
		addLine   = `INSERT INTO order_lines (tenant_id, id, order_id, position, price_cents)
			SELECT tenant_id, gen_random_uuid(), order_id, 9, 100 FROM order_lines WHERE id = $1`
		upsertItem = `INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity,
			status, expected_date) SELECT tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity, status,
			expected_date FROM order_items WHERE id = $1
			ON CONFLICT (id) DO UPDATE SET position = excluded.position RETURNING id`
		upsertNewItem = `INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity,
			status, expected_date) SELECT tenant_id, gen_random_uuid(), order_id, line_id, 99, snapshot, sourcing_mode, quantity,
			status, expected_date FROM order_items WHERE id = $1
			ON CONFLICT (id) DO UPDATE SET position = excluded.position RETURNING id`
		moveItem = `INSERT INTO order_items (tenant_id, id, order_id, line_id, position, snapshot, sourcing_mode, quantity,
			status, expected_date) SELECT tenant_id, id, order_id, gen_random_uuid(), position, snapshot, sourcing_mode, quantity,
			status, expected_date FROM order_items WHERE id = $1
			ON CONFLICT (id) DO UPDATE SET position = excluded.position RETURNING id`
		readSourcing = `SELECT 1 FROM order_item_sourcing WHERE tenant_id = $1`
		addSourcing  = `INSERT INTO order_item_sourcing (tenant_id, order_item_id) VALUES ($1, $2) RETURNING order_item_id`
		updSourcing  = `UPDATE order_item_sourcing SET supplier_name = supplier_name WHERE tenant_id = $1 RETURNING order_item_id`
		lockStock    = `SELECT id FROM stock_items WHERE tenant_id = $1 FOR UPDATE`
		updStock     = `UPDATE stock_items SET min_quantity = 9 WHERE tenant_id = $1 RETURNING id`
		addMovement  = `INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, at)
			VALUES ($1, gen_random_uuid(), $2, 'entry', 1, now()) RETURNING id`
		hold = `INSERT INTO stock_reservations (tenant_id, id, stock_item_id, order_id, order_item_id, quantity, state)
			SELECT $1::uuid, gen_random_uuid(), $2::uuid, (SELECT order_id FROM order_items WHERE id = $3::uuid), $3::uuid, 1, 'active'
			RETURNING id`
		unhold  = `UPDATE stock_reservations SET state = 'released', closed_at = now() WHERE tenant_id = $1 AND state = 'active' RETURNING id`
		updCost = `UPDATE item_costs SET cost_cents = 1 WHERE tenant_id = $1 RETURNING item_id`
	)
	probes := []releaseProbe{
		{"system updates A's orders", sys, updOrders, []any{a}, wantRows},
		{"system updates B's orders", sys, updOrders, []any{b}, wantNone},
		{"store page updates A's orders", page, updOrders, []any{a}, wantNone},
		{"invitation updates A's orders", invite, updOrders, []any{a}, wantNone},
		{"system updates A's lines", sys, updLines, []any{a}, wantRows},
		{"system updates A's items", sys, updItems, []any{a}, wantRows},
		{"system updates B's items", sys, updItems, []any{b}, wantNone},
		{"store page updates A's items", page, updItems, []any{a}, wantNone},
		{"system upserts A's stored item in place", sys, upsertItem, []any{itemOfLineA}, wantRows},
		{"system adds an item to A's order", sys, upsertNewItem, []any{itemOfLineA}, "42501"},
		{"system moves A's item to another line", sys, moveItem, []any{itemOfLineA}, "42501"},
		{"store page upserts A's stored item (it reads none)", page, upsertItem, []any{itemOfLineA}, wantNone},
		{"system adds a line to A's order", sys, addLine, []any{lineA}, "42501"},
		{"system deletes A's items", sys, delItems, []any{a}, wantNone},
		{"system reads A's sourcing", sys, readSourcing, []any{a}, wantRows},
		{"system reads B's sourcing", sys, readSourcing, []any{b}, wantNone},
		{"store page reads A's sourcing", page, readSourcing, []any{a}, wantNone},
		{"system fills A's sourcing", sys, addSourcing, []any{a, itemA}, wantRows},
		{"system fills B's sourcing", sys, addSourcing, []any{b, itemB}, "42501"},
		{"invitation fills A's sourcing", invite, addSourcing, []any{a, itemA}, "42501"},
		{"system updates A's sourcing", sys, updSourcing, []any{a}, wantRows},
		{"system reads A's item costs", sys, `SELECT 1 FROM item_costs WHERE tenant_id = $1`, []any{a}, wantRows},
		{"system changes A's item costs", sys, updCost, []any{a}, wantNone},
		{"system reads A's supplier links", sys, `SELECT 1 FROM supplier_items WHERE tenant_id = $1`, []any{a}, wantRows},
		{"system reads A's suppliers", sys, `SELECT 1 FROM suppliers WHERE tenant_id = $1`, []any{a}, wantRows},
		{"system reads B's suppliers", sys, `SELECT 1 FROM suppliers WHERE tenant_id = $1`, []any{b}, wantNone},
		{"store page reads A's suppliers", page, `SELECT 1 FROM suppliers WHERE tenant_id = $1`, []any{a}, wantNone},
		{"system locks A's stock items", sys, lockStock, []any{a}, wantRows},
		{"system changes A's stock items", sys, updStock, []any{a}, "42501"},
		{"system reads A's movements", sys, `SELECT 1 FROM stock_movements WHERE tenant_id = $1`, []any{a}, wantRows},
		{"system adds a movement", sys, addMovement, []any{a, stockA}, "42501"},
		{"system holds A's stock", sys, hold, []any{a, stockA, freeA}, wantRows},
		{"system holds B's stock", sys, hold, []any{b, stockB, freeB}, "42501"},
		{"store page holds A's stock", page, hold, []any{a, stockA, freeA}, "42501"},
		{"system releases A's holds", sys, unhold, []any{a}, wantRows},
		{"system releases B's holds", sys, unhold, []any{b}, wantNone},
	}
	for _, p := range probes {
		runProbe(t, app, p)
	}
}

// TestHistory_SystemKinds: the system's entries "Pedido sem sinal:
// liberado pelo sistema" and the Asaas refund have no author, and only a
// scope other than the store page writes them (ADR 0039).
func TestHistory_SystemKinds(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	order := pick(t, `SELECT id FROM orders WHERE tenant_id = $1 LIMIT 1`, w.a.String())
	const entry = `INSERT INTO order_status_history (tenant_id, id, order_id, kind, by_user, at, detail)
		VALUES ($1, gen_random_uuid(), $2, $3, $4, now(), '{}')`
	for _, c := range []struct {
		name  string
		scope appshared.Scope
		kind  string
		by    any
		want  string
	}{
		{"a release with no sinal, by the system", systemScope(w), "released_no_deposit", nil, ""},
		{"a refund, by the system", systemScope(w), "payment_refunded", nil, ""},
		{"an Asaas payment, by the system", systemScope(w), "payment", nil, ""},
		{"a release with no sinal, with an author", storeA(w), "released_no_deposit", w.ownerA.String(), "23514"},
		{"a refund, with an author", storeA(w), "payment_refunded", w.ownerA.String(), "23514"},
		{"a release with no sinal, by the store page", storePage(w), "released_no_deposit", nil, "42501"},
		{"a made-up kind", systemScope(w), "refund", nil, "23514"},
	} {
		err := inScope(t, app, c.scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, entry, w.a.String(), order, c.kind, c.by)
			return err
		})
		if sqlState(err) != c.want || (c.want == "" && err != nil) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}
