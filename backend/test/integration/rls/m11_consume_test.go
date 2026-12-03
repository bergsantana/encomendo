//go:build integration

package rls_test

import (
	"slices"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// notSystemConsume leaves the consumption policies of 0030 out of the
// generic policy checks: TestSystemConsumePolicies pins them whole.
const notSystemConsume = ` AND tablename || '.' || policyname NOT IN ('stock_movements.system_consume',
	'stock_items.system_raise_version')`

// TestSystemConsumePolicies pins the policies 0030 adds for the carrier's
// hand-over (ADR 0038 answer 13): by table, name, command and both
// expressions, for every role, permissive.
func TestSystemConsumePolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	got := tableNames(t, db, `SELECT tablename || '.' || policyname || ' ' || permissive || ' ' || cmd || ' '
		|| coalesce(qual, '-') || ' ' || coalesce(with_check, '-') FROM pg_policies WHERE schemaname = 'public'
		AND roles = '{public}' AND policyname IN ('system_consume', 'system_raise_version')`)
	want := []string{
		"stock_items.system_raise_version PERMISSIVE UPDATE " + systemQual +
			" ((tenant_id = current_tenant_id()) AND current_is_system() AND stock_item_raised(tenant_id, id, min_quantity, version))",
		"stock_movements.system_consume PERMISSIVE INSERT - ((tenant_id = current_tenant_id()) AND current_is_system()" +
			" AND (kind = 'consumption'::text) AND (by_user IS NULL))",
	}
	if !slices.Equal(got, want) {
		t.Errorf("consume policies = %v,\nwant %v", got, want)
	}
}

// TestSystemScope_ConsumeWrites: in store A's system scope the worker
// stores a consumption of A's stock written by no one and raises the
// version of A's stock item; it stores no other kind of movement, no
// consumption with a staff author, nothing of store B, and changes no
// Estoque mínimo nor lowers a version. A store page, an invitation's scope
// and a client account (even one with an order of A) do none of it, and
// staff still store any kind.
func TestSystemScope_ConsumeWrites(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	sys, page, invite, staff, client := systemScope(w), storePage(w), noUser(w), storeA(w), asClient(w.account)
	a, b := w.a.String(), w.b.String()
	stockA := pick(t, `SELECT id FROM stock_items WHERE tenant_id = $1 LIMIT 1`, a)
	stockB := pick(t, `SELECT id FROM stock_items WHERE tenant_id = $1 LIMIT 1`, b)
	orderA := pick(t, `SELECT id FROM orders WHERE tenant_id = $1 LIMIT 1`, a)
	orderB := pick(t, `SELECT id FROM orders WHERE tenant_id = $1 LIMIT 1`, b)

	const (
		consume = `INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, order_id, ref, at)
			VALUES ($1, gen_random_uuid(), $2, 'consumption', -1, $3, 'P-0001', now()) RETURNING id`
		consumeBy = `INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, order_id, by_user, at)
			VALUES ($1, gen_random_uuid(), $2, 'consumption', -1, $3, $4, now()) RETURNING id`
		writeOff = `INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, order_id, at)
			VALUES ($1, gen_random_uuid(), $2, 'write_off', -1, $3, now()) RETURNING id`
		entry = `INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, at)
			VALUES ($1, gen_random_uuid(), $2, 'entry', 1, now()) RETURNING id`
		adjust = `INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, reason, at)
			VALUES ($1, gen_random_uuid(), $2, 'adjustment', -1, 'loss', now()) RETURNING id`
		raise = `UPDATE stock_items SET version = version + 1, updated_at = now() WHERE tenant_id = $1 RETURNING id`
		lower = `UPDATE stock_items SET version = version - 1 WHERE tenant_id = $1 AND version > 1 RETURNING id`
		// Never NULL in either direction, so the change is always a change.
		setMin = `UPDATE stock_items SET version = version + 1, min_quantity = coalesce(min_quantity, 0) + 1
			WHERE tenant_id = $1 RETURNING id`
		staleRaise = `UPDATE stock_items SET version = version WHERE tenant_id = $1 RETURNING id`
	)
	// A version above 1 in A, so lowering one has a row to try.
	if _, err := env.Seeder(t).DB().ExecContext(t.Context(), `UPDATE stock_items SET version = 2 WHERE tenant_id = $1`, a); err != nil {
		t.Fatal(err)
	}
	// The client account's own order of A: the most a client can reach in A.
	env.Seeder(t).LinkOrder(w.a, orderA, w.account)
	probes := []releaseProbe{
		{"system consumes A's stock", sys, consume, []any{a, stockA, orderA}, wantRows},
		{"system consumes B's stock", sys, consume, []any{b, stockB, orderB}, "42501"},
		{"system consumes with a staff author", sys, consumeBy, []any{a, stockA, orderA, w.ownerA.String()}, "42501"},
		{"system writes A's stock off", sys, writeOff, []any{a, stockA, orderA}, "42501"},
		{"system enters A's stock", sys, entry, []any{a, stockA}, "42501"},
		{"system adjusts A's stock", sys, adjust, []any{a, stockA}, "42501"},
		{"store page consumes A's stock", page, consume, []any{a, stockA, orderA}, "42501"},
		{"invitation consumes A's stock", invite, consume, []any{a, stockA, orderA}, "42501"},
		{"client consumes A's stock for its order", client, consume, []any{a, stockA, orderA}, "42501"},
		{"staff consume A's stock", staff, consumeBy, []any{a, stockA, orderA, w.ownerA.String()}, wantRows},
		{"staff enter A's stock", staff, entry, []any{a, stockA}, wantRows},
		{"staff adjust A's stock", staff, adjust, []any{a, stockA}, wantRows},
		{"system raises A's stock item versions", sys, raise, []any{a}, wantRows},
		{"system raises B's stock item versions", sys, raise, []any{b}, wantNone},
		{"system lowers A's stock item versions", sys, lower, []any{a}, "42501"},
		{"system keeps A's stock item versions", sys, staleRaise, []any{a}, "42501"},
		{"system changes A's Estoque mínimo", sys, setMin, []any{a}, "42501"},
		{"store page raises A's stock item versions", page, raise, []any{a}, wantNone},
		{"invitation raises A's stock item versions", invite, raise, []any{a}, wantNone},
		{"client raises A's stock item versions", client, raise, []any{a}, wantNone},
		{"staff change A's Estoque mínimo", staff, setMin, []any{a}, wantRows},
	}
	for _, p := range probes {
		runProbe(t, app, p)
	}
}
