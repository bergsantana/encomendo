//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// cteSource is a store page order's measuring consent for the order of
// cteOrder: the parent of an ad_conversions row.
const cteSource = `s AS (INSERT INTO order_ad_sources (tenant_id, order_id, via, consent_at, fbc, match_expires_at)
	SELECT tenant_id, id, 'store_page', now(), 'fb.1.1764800000000.IwAR0AbC', now() + interval '7 days' FROM o
	RETURNING tenant_id, order_id)`

// measureTables are the tables of 0038_order_measurement (ADR 0043, phase
// 4): the orders' ad sources and the queued conversions, under
// system_or_staff; the store page only inserts them while placing its own
// new order (TestMeasurement_StorePagePlacesItsOwnOrdersOnly).
var measureTables = []tenantTable{
	{
		// Kept for the order's life: never deleted by the app.
		name: "order_ad_sources", column: "tenant_id", grants: "siu", set: "fbc = NULL, contact_phone = NULL, match_expires_at = NULL",
		seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteSource + ` SELECT 1`),
	},
	{
		// Sent or dropped, never deleted by the app.
		name: "ad_conversions", column: "tenant_id", grants: "siu", set: "sent_at = now(), user_agent = NULL, client_ip = NULL",
		seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteSource + `
			INSERT INTO ad_conversions (tenant_id, id, order_id, kind, event_at, value_cents, currency, source_url,
				user_agent, client_ip)
			SELECT tenant_id, gen_random_uuid(), order_id, 'purchase', now(), 100000, 'BRL', 'https://loja.encomendo.com.br/',
				'Mozilla/5.0', '203.0.113.7' FROM s`),
	},
}

// TestMeasureTables_NoScopeWithoutAUserOrTheSystem: the sixth case (ADR
// 0024) and the invitation's scope: a store page scope and a tenant with no
// user read no ad source and no conversion, and change none (rule 7).
func TestMeasureTables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range measureTables {
		for name, scope := range map[string]appshared.Scope{"store page": storePage(w), "invitation": noUser(w)} {
			expectShut(t, app, w, tt, name, scope)
		}
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, "DELETE FROM "+tt.name)
			if err == nil {
				if n, _ := res.RowsAffected(); n != 0 {
					t.Errorf("delete of %s as a store page changed %d rows", tt.name, n)
				}
			}
			return err
		})
		if err != nil && !refused(err) {
			t.Errorf("delete of %s as a store page: %v", tt.name, err)
		}
	}
}

// TestMeasurementPolicies pins the store page's two insert policies whole.
func TestMeasurementPolicies(t *testing.T) {
	t.Parallel()
	got := tableNames(t, env.Seeder(t).DB(), `SELECT tablename || ' ' || cmd || ' ' || array_to_string(roles, ',') || ': ' || with_check
		FROM pg_policies WHERE schemaname = 'public' AND policyname = 'store_place'`)
	want := []string{
		"ad_conversions INSERT encomendo_app: ((tenant_id = current_tenant_id()) AND current_is_store() AND " +
			"store_order_is_new(order_id) AND (kind = 'purchase'::text) AND (sent_at IS NULL) AND (dropped_at IS NULL))",
		// 0039: the finalizar aceite (TestConsents_StorePagePlacesItsOwnOrdersOnly).
		"consents INSERT encomendo_app: ((tenant_id = current_tenant_id()) AND current_is_store() AND " +
			"store_order_is_new(order_id) AND (source = 'finalizar'::text) AND (given_by IS NULL) AND (lead_id IS NULL) AND " +
			"(closed_at IS NULL) AND (close_source IS NULL) AND (closed_by IS NULL))",
		"order_ad_sources INSERT encomendo_app: ((tenant_id = current_tenant_id()) AND current_is_store() AND " +
			"store_order_is_new(order_id) AND (via = 'store_page'::text) AND (stopped_at IS NULL) AND (stopped_by IS NULL))",
	}
	if !slices.Equal(got, want) {
		t.Errorf("store_place policies = %v,\nwant %v", got, want)
	}
}

const (
	storeSourceSQL = `INSERT INTO order_ad_sources (tenant_id, order_id, via, consent_at, fbc, contact_phone, match_expires_at)
		VALUES ($1, $2, 'store_page', now(), 'fb.1.1764800000000.IwAR0AbC', '92999990000', now() + interval '7 days')`
	storePurchaseSQL = `INSERT INTO ad_conversions (tenant_id, id, order_id, kind, event_at, value_cents, currency, source_url,
		user_agent, client_ip) VALUES ($1, gen_random_uuid(), $2, 'purchase', now(), 100000, 'BRL',
		'https://loja.encomendo.com.br/', 'Mozilla/5.0', '203.0.113.7')`
)

// TestMeasurement_StorePagePlacesItsOwnOrdersOnly: the store page keeps the
// consent and queues the Purchase of the order its transaction placed; the
// audit row of the source is the store's, without the click id. It cannot
// do it for an order it did not place now, nor write a lead form source, a
// stopped one or a "Pagamento".
func TestMeasurement_StorePagePlacesItsOwnOrdersOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	takesOrders(t, w)
	app := env.Open(t, pgtest.App)
	var p placed
	err := inScopeCommit(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var err error
		if p, err = place(ctx, tx, w.a, newStoreOrder()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, storeSourceSQL, w.a.String(), p.order); err != nil {
			return stmtErr("source", err)
		}
		if _, err := tx.ExecContext(ctx, storePurchaseSQL, w.a.String(), p.order); err != nil {
			return stmtErr("purchase", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("the store page's own new order: %v", err)
	}
	var kind string
	var hasFBC bool
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT actor_kind, new_row ?| array['fbc', 'contact_phone'] FROM audit_log
		WHERE tenant_id = $1 AND table_name = 'order_ad_sources' AND new_row ->> 'order_id' = $2`, w.a.String(), p.order).
		Scan(&kind, &hasFBC); err != nil {
		t.Fatalf("the source's audit row: %v", err)
	}
	if kind != "store" || hasFBC {
		t.Errorf("audit row: actor %q, click id or phone kept %v; want the store's, with neither", kind, hasFBC)
	}

	older := orderOf(t, w.a)
	for name, stmts := range map[string][]string{
		"an older order's source": {storeSourceSQL},
		"a lead form source": {`INSERT INTO order_ad_sources (tenant_id, order_id, via, ad_id)
			VALUES ($1, $2, 'lead_form', NULL)`},
		"a stopped source": {`INSERT INTO order_ad_sources (tenant_id, order_id, via, consent_at, stopped_at, stopped_by)
			VALUES ($1, $2, 'store_page', now(), now(), gen_random_uuid())`},
		"a Pagamento": {storeSourceSQL, `INSERT INTO ad_conversions (tenant_id, id, order_id, kind, event_at, value_cents, currency)
			VALUES ($1, gen_random_uuid(), $2, 'payment', now(), 100000, 'BRL')`},
	} {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			order := older
			if name != "an older order's source" {
				np, err := place(ctx, tx, w.a, newStoreOrder())
				if err != nil {
					return err
				}
				order = np.order
			}
			for _, stmt := range stmts {
				if _, err := tx.ExecContext(ctx, stmt, w.a.String(), order); err != nil {
					return err
				}
			}
			return nil
		})
		if !refused(err) {
			t.Errorf("%s as the store page: err = %v, want 42501", name, err)
		}
	}
}

// orderOf returns one of tenant's seeded orders, made before any test's
// transaction.
func orderOf(t *testing.T, tenant shared.TenantID) string {
	t.Helper()
	var id string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT id::text FROM orders WHERE tenant_id = $1 LIMIT 1`,
		tenant.String()).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// TestAdConversions_KeepNoBrowserOnceDone: a sent or dropped conversion
// holds no user agent or IP, and a "Pagamento" never holds one.
func TestAdConversions_KeepNoBrowserOnceDone(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	staff := storeA(w)
	for name, stmt := range map[string]string{
		"sent with its user agent": `UPDATE ad_conversions SET sent_at = now() WHERE tenant_id = $1`,
		"dropped with its IP":      `UPDATE ad_conversions SET dropped_at = now(), user_agent = NULL WHERE tenant_id = $1`,
		"a Pagamento with a user agent": `INSERT INTO ad_conversions (tenant_id, id, order_id, kind, event_at, value_cents,
			currency, user_agent) SELECT tenant_id, gen_random_uuid(), order_id, 'payment', now(), 1, 'BRL', 'Mozilla/5.0'
			FROM order_ad_sources WHERE tenant_id = $1 LIMIT 1`,
	} {
		err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt, w.a.String())
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("%s: err = %v, want 23514", name, err)
		}
	}
}

// TestMeasuringStoreFunctions: store_measures_ads says yes only for a
// connection with its dataset, connected or needing a new login, and
// store_ad_exists knows the store's own ads only; both refuse any scope but
// the store page's.
func TestMeasuringStoreFunctions(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	measures := func(tenant shared.TenantID) bool {
		t.Helper()
		var on bool
		err := inScope(t, app, storeOf(tenant), func(ctx context.Context, tx *sql.Tx) error {
			return tx.QueryRowContext(ctx, `SELECT store_measures_ads()`).Scan(&on)
		})
		if err != nil {
			t.Fatal(err)
		}
		return on
	}
	if measures(w.a) {
		t.Error("a connection still choosing measures")
	}
	connectPage(t, w.a)
	if !measures(w.a) {
		t.Error("a connected store with a dataset does not measure")
	}
	if _, err := db.ExecContext(t.Context(), `UPDATE meta_connections SET state = 'needs_reconnect' WHERE tenant_id = $1`,
		w.a.String()); err != nil {
		t.Fatal(err)
	}
	if !measures(w.a) {
		t.Error("a store that needs a new login stopped measuring")
	}
	if _, err := db.ExecContext(t.Context(), `DELETE FROM meta_connections WHERE tenant_id = $1`, w.b.String()); err != nil {
		t.Fatal(err)
	}
	if measures(w.b) {
		t.Error("a store with no connection measures")
	}

	var own, other string
	if err := db.QueryRowContext(t.Context(), `SELECT (SELECT id::text FROM ads WHERE tenant_id = $1 LIMIT 1),
		(SELECT id::text FROM ads WHERE tenant_id = $2 LIMIT 1)`, w.a.String(), w.b.String()).Scan(&own, &other); err != nil {
		t.Fatal(err)
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		var mine, theirs bool
		if err := tx.QueryRowContext(ctx, `SELECT store_ad_exists($1), store_ad_exists($2)`, own, other).Scan(&mine, &theirs); err != nil {
			return err
		}
		if !mine || theirs {
			t.Errorf("store_ad_exists: own %v, another store's %v; want true, false", mine, theirs)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, scope := range map[string]appshared.Scope{"staff": storeA(w), "system": systemScope(w), "invitation": noUser(w)} {
		for _, call := range []string{`SELECT store_measures_ads()`, `SELECT store_ad_exists(gen_random_uuid())`} {
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				var b bool
				return tx.QueryRowContext(ctx, call).Scan(&b)
			})
			if !refused(err) {
				t.Errorf("%s as %s: err = %v, want 42501", call, name, err)
			}
		}
	}
}
