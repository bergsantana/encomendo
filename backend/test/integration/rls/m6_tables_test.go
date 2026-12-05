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
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The parent rows a milestone 6 insert needs, as data-modifying CTEs for the
// tenant in $1, after cteItem (catalog) and the order chain (orders).
const (
	cteStockItem = `si AS (INSERT INTO stock_items (tenant_id, id, catalog_item_id, choice_key)
		SELECT tenant_id, gen_random_uuid(), id, '' FROM i RETURNING tenant_id, id)`
	// orderItemChain is every parent of an order item, its order id kept.
	orderItemChain = cteCustomer + `, ` + cteOrder + `, ` + cteLine + `, ` + cteOrderItemFull
	// cteStageList makes or keeps the store's list: production_stage_lists
	// is seeded too, so a stage's insert may meet its list already there.
	cteStageList = `psl AS (INSERT INTO production_stage_lists (tenant_id) VALUES ($1::uuid)
		ON CONFLICT (tenant_id) DO UPDATE SET version = production_stage_lists.version RETURNING tenant_id)`
)

// m6Tables are the tables of 0017_inventory, 0018_production and
// 0019_worker (ADR 0032). The stock and production tables are staff-only;
// the worker's and the item progress are system_or_staff.
var m6Tables = []tenantTable{
	{
		name: "stock_items", column: "tenant_id", grants: "siu", set: "min_quantity = 3", seeded: true, staffOnly: true,
		insert: insertSQL(`WITH ` + cteItem + `, ` + cteStockItem + ` SELECT 1`),
	},
	{
		name: "stock_movements", column: "tenant_id", grants: "si", set: "note = 'contado'", seeded: true, staffOnly: true,
		insert: insertSQL(`WITH ` + cteItem + `, ` + cteStockItem + `
			INSERT INTO stock_movements (tenant_id, id, stock_item_id, kind, quantity, at)
			SELECT tenant_id, gen_random_uuid(), id, 'entry', 3, now() FROM si`),
	},
	{
		name: "stock_reservations", column: "tenant_id", grants: "siu", set: "state = 'released', closed_at = now()",
		seeded: true, staffOnly: true,
		insert: insertSQL(`WITH ` + cteItem + `, ` + cteStockItem + `, ` + orderItemChain + `
			INSERT INTO stock_reservations (tenant_id, id, stock_item_id, order_id, order_item_id, quantity, state)
			SELECT si.tenant_id, gen_random_uuid(), si.id, oi.order_id, oi.id, 1, 'active' FROM si, oi`),
	},
	{
		name: "order_item_progress", column: "tenant_id", grants: "siu", set: "stock_state = 'not_used'",
		seeded: true, systemOrStaff: true,
		insert: insertSQL(`WITH ` + orderItemChain + `
			INSERT INTO order_item_progress (tenant_id, order_item_id, stock_state) SELECT tenant_id, id, 'reserved' FROM oi`),
	},
	{
		name: "production_stage_lists", column: "tenant_id", grants: "siu", set: "version = 2", seeded: true, staffOnly: true,
		insert: insertSQL(`INSERT INTO production_stage_lists (tenant_id) VALUES ($1::uuid)`),
	},
	{
		name: "production_stages", column: "tenant_id", grants: "sid", set: "name = 'Pintura'", seeded: true, staffOnly: true,
		insert: insertSQL(`WITH ` + cteStageList + `
			INSERT INTO production_stages (tenant_id, id, position, name) SELECT tenant_id, gen_random_uuid(), 1, 'Corte' FROM psl`),
	},
	{
		name: "production_jobs", column: "tenant_id", grants: "siu", set: "state = 'done'", seeded: true, staffOnly: true,
		insert: insertSQL(`WITH ` + orderItemChain + `
			INSERT INTO production_jobs (tenant_id, id, order_id, order_item_id, state)
			SELECT tenant_id, gen_random_uuid(), order_id, id, 'queued' FROM oi`),
	},
	{
		name: "daily_checks", column: "tenant_id", grants: "siu", set: "checked_on = current_date - 1", seeded: true,
		systemOrStaff: true,
		insert:        insertSQL(`INSERT INTO daily_checks (tenant_id, checked_on) VALUES ($1::uuid, current_date)`),
	},
	{
		name: "order_alert_marks", column: "tenant_id", grants: "sid", set: "since = current_date - 1", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`WITH ` + orderItemChain + `
			INSERT INTO order_alert_marks (tenant_id, order_item_id, kind, since) SELECT tenant_id, id, 'late', current_date FROM oi`),
	},
}

// systemScope is the worker's scope in store A: the store, no user, and
// app.system on (ADR 0032; security review of 6.1, M1).
func systemScope(w world) appshared.Scope { return appshared.Scope{TenantID: w.a, System: true} }

// TestSystemOrStaffTables: the worker's system scope reads store A's rows
// of every system_or_staff table and writes its own, but no other store's.
// TestStaffOnlyTables already shows a store page scope sees none of them.
func TestSystemOrStaffTables(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range tenantTables {
		if !tt.systemOrStaff {
			continue
		}
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
				n, err := count(ctx, tx, "SELECT count(*) FROM "+tt.name+" WHERE tenant_id <> $1", w.a.String())
				if err == nil && n != 0 {
					t.Errorf("%s as the system scope: %d rows of other stores", tt.name, n)
				}
				if n, err = count(ctx, tx, "SELECT count(*) FROM "+tt.name); err == nil && n == 0 {
					t.Errorf("%s as the system scope: no rows, want store A's", tt.name)
				}
				return err
			})
			if err != nil {
				t.Fatalf("select %s as the system scope: %v", tt.name, err)
			}
			err = inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
				query, args := tt.insert(w, w.b)
				_, err := tx.ExecContext(ctx, query, args...)
				return err
			})
			if !refused(err) {
				t.Errorf("insert into %s for store B as store A's system scope: err = %v, want 42501", tt.name, err)
			}
		})
	}
}

// TestSystemScope_ReadsNoStaffOnlyTable: the worker's scope is no staff
// user, so the internal tables stay shut to it (ADR 0024), but for those
// 0029 opens to its releases (systemReleaseTables, pinned by
// TestSystemReleasePolicies).
func TestSystemScope_ReadsNoStaffOnlyTable(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, name := range staffOnlyTables() {
		if slices.Contains(systemReleaseTables, name) {
			continue
		}
		err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
			n, err := count(ctx, tx, "SELECT count(*) FROM "+name)
			if err == nil && n != 0 {
				t.Errorf("%s as the system scope: %d rows, want 0", name, n)
			}
			return err
		})
		if err != nil {
			t.Errorf("select %s as the system scope: %v", name, err)
		}
	}
}

// systemOrStaffQual is the one expression a system_or_staff policy has.
const systemOrStaffQual = "((tenant_id = current_tenant_id()) AND ((current_user_id() IS NOT NULL) OR current_is_system()))"

// TestSystemOrStaffPolicies pins the worker's tier: the listed tables, and
// only they, carry it, FOR ALL with USING = WITH CHECK, and no other policy.
func TestSystemOrStaffPolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var want []string
	for _, tt := range tenantTables {
		if tt.systemOrStaff {
			want = append(want, tt.name)
		}
	}
	slices.Sort(want)
	got := tableNames(t, db, `SELECT tablename FROM pg_policies WHERE schemaname = 'public' AND policyname = 'system_or_staff'`)
	if !slices.Equal(got, want) {
		t.Errorf("tables with system_or_staff = %v, want %v", got, want)
	}
	loose := tableNames(t, db, `SELECT tablename || ': ' || coalesce(qual, '') FROM pg_policies
		WHERE schemaname = 'public' AND policyname = 'system_or_staff'
		  AND (cmd <> 'ALL' OR permissive <> 'PERMISSIVE' OR qual IS DISTINCT FROM with_check OR qual <> $1)`,
		systemOrStaffQual)
	if len(loose) != 0 {
		t.Errorf("system_or_staff policies not FOR ALL with USING = WITH CHECK = %s: %v", systemOrStaffQual, loose)
	}
	others := tableNames(t, db, `SELECT tablename || '.' || policyname FROM pg_policies
		WHERE schemaname = 'public' AND policyname NOT IN ('system_or_staff', 'platform_list') AND tablename = ANY($1)`+notM7Store, want)
	if len(others) != 0 {
		t.Errorf("system_or_staff tables with another policy: %v", others)
	}
}

// TestPlatformPolicies pins the platform role's store list (security review
// of 6.1, M4): one SELECT policy per table it reads, for encomendo_platform
// alone, and no other policy names that role. 0023 adds the outbox and 0029
// the Asaas inbox and accounts, where its column grants keep it to which
// stores have work (TestOutbox_PlatformColumns, TestPaymentTables_PlatformColumns).
// 0035 adds the ads and the Meta connection, to list the stores with ads to
// read (TestAds_PlatformListReadsStatusOnly).
func TestPlatformPolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	got := tableNames(t, db, `SELECT tablename || ' ' || policyname || ' ' || cmd || ' ' || array_to_string(roles, ',') || ' ' || qual
		FROM pg_policies WHERE schemaname = 'public' AND 'encomendo_platform' = ANY(roles)`)
	want := []string{
		"ad_conversions platform_list SELECT encomendo_platform true",
		"ads platform_list SELECT encomendo_platform true",
		"billing_events platform_list SELECT encomendo_platform true",
		"campaign_recipients platform_list SELECT encomendo_platform true",
		"campaigns platform_list SELECT encomendo_platform true",
		"charge_events platform_list SELECT encomendo_platform true",
		"daily_checks platform_list SELECT encomendo_platform true",
		"meta_connections platform_list SELECT encomendo_platform true",
		"meta_events platform_list SELECT encomendo_platform true",
		"order_ad_sources platform_list SELECT encomendo_platform true",
		"orders platform_list SELECT encomendo_platform true", // the checkout columns only (0040)
		"outbox_events platform_list SELECT encomendo_platform true",
		"payment_accounts platform_list SELECT encomendo_platform true",
		"shipment_events platform_list SELECT encomendo_platform true",
		"shipments platform_list SELECT encomendo_platform true",
		"shipping_connections platform_list SELECT encomendo_platform true",
		"subscriptions platform_list SELECT encomendo_platform true",
		"tenant_settings platform_list SELECT encomendo_platform true",
		"tenants platform_list SELECT encomendo_platform true",
		"whatsapp_accounts platform_list SELECT encomendo_platform true",
	}
	if !slices.Equal(got, want) {
		t.Errorf("policies naming encomendo_platform = %v, want %v", got, want)
	}
}

// TestPlatformRole_ListsStoresOnly: the worker's store list reads each
// store's id, status, time zone and last check, and nothing else, and
// writes nowhere.
func TestPlatformRole_ListsStoresOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	platform := env.Open(t, pgtest.Platform)
	ctx := t.Context()
	var n int
	if err := platform.QueryRowContext(ctx, `SELECT count(*) FROM tenants t
		JOIN tenant_settings s ON s.tenant_id = t.id
		LEFT JOIN daily_checks d ON d.tenant_id = t.id
		WHERE t.status = 'active' AND s.time_zone <> '' AND (d.checked_on IS NULL OR d.checked_on IS NOT NULL)`).Scan(&n); err != nil {
		t.Fatalf("list the stores: %v", err)
	}
	if n < 2 {
		t.Errorf("listed %d stores, want every seeded one", n)
	}
	for _, query := range []string{
		"SELECT slug FROM tenants LIMIT 1",
		"SELECT name FROM tenants LIMIT 1",
		"SELECT deposit_percent FROM tenant_settings LIMIT 1",
		// orders: only its tenant, cancel and checkout columns, to find the
		// unpaid checkouts past their deadline (0040, ADR 0046).
		"SELECT number FROM orders LIMIT 1",
		"SELECT placed_contact FROM orders LIMIT 1",
		"SELECT subtotal_cents FROM orders LIMIT 1",
		"SELECT count(*) FROM order_items",
		"SELECT count(*) FROM stock_items",
		"SELECT count(*) FROM customers",
		"SELECT count(*) FROM order_alert_marks",
	} {
		if _, err := platform.ExecContext(ctx, query); !refused(err) {
			t.Errorf("%q as encomendo_platform: err = %v, want 42501", query, err)
		}
	}
	_, err := platform.ExecContext(ctx, `UPDATE daily_checks SET checked_on = current_date WHERE tenant_id = $1`, w.a.String())
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || (pgErr.Code != "42501" && pgErr.Code != "25006") {
		t.Errorf("a write as encomendo_platform: err = %v, want refused", err)
	}
}

// TestStockMovements_AppendOnly: a movement is never changed or removed.
func TestStockMovements_AppendOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, query := range []string{
		"UPDATE stock_movements SET quantity = 9 WHERE tenant_id = $1",
		"DELETE FROM stock_movements WHERE tenant_id = $1",
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, query, w.a.String())
			return err
		})
		if !refused(err) {
			t.Errorf("%q: err = %v, want 42501", query, err)
		}
	}
}

// constraintError returns the Postgres error code of err.
func constraintError(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// TestPurchaseLines_OrderXorStock: a line is for an order or for the stock,
// never both and never neither; a pending line is a restock line with no
// pedido de compra; one pending restock line per item de estoque.
func TestPurchaseLines_OrderXorStock(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	restock := `WITH ` + cteItem + `, ` + cteStockItem + `, ` + cteSupplier + `,
		pl AS (INSERT INTO purchase_lines (tenant_id, id, supplier_id, stock_item_id, catalog_item_id, name, quantity, status, position)
			SELECT s.tenant_id, gen_random_uuid(), s.id, si.id, gen_random_uuid(), 'Dobradiça', 500, 'pending', 0 FROM s, si
			RETURNING tenant_id, stock_item_id, supplier_id)`
	for name, c := range map[string]struct {
		query string
		code  string
	}{
		"a pending restock line of 500": {restock + ` SELECT 1`, ""},
		"a second pending one for the same item": {restock + `
			INSERT INTO purchase_lines (tenant_id, id, supplier_id, stock_item_id, catalog_item_id, name, quantity, status, position)
			SELECT tenant_id, gen_random_uuid(), supplier_id, stock_item_id, gen_random_uuid(), 'Dobradiça', 1, 'pending', 1 FROM pl`, "23505"},
		"neither order nor stock": {`WITH ` + cteSupplier + `
			INSERT INTO purchase_lines (tenant_id, id, supplier_id, catalog_item_id, name, quantity, status, received_on, position)
			SELECT tenant_id, gen_random_uuid(), id, gen_random_uuid(), 'X', 1, 'received', current_date, 0 FROM s`, "23514"},
		"a pending order line": {purchaseChainPending, "23514"},
		"a restock line naming an order item": {`WITH ` + cteItem + `, ` + cteStockItem + `, ` + cteSupplier + `
			INSERT INTO purchase_lines (tenant_id, id, supplier_id, stock_item_id, order_item_id, catalog_item_id, name,
				quantity, status, position)
			SELECT s.tenant_id, gen_random_uuid(), s.id, si.id, gen_random_uuid(), gen_random_uuid(), 'Dobradiça', 1,
				'pending', 0 FROM s, si`, "23514"},
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, c.query, w.a.String())
			return err
		})
		if got := constraintError(err); got != c.code {
			t.Errorf("%s: err = %v (code %q), want code %q", name, err, got, c.code)
		}
	}
}

// purchaseChainPending writes an order's line as pending, which only a
// restock line may be.
const purchaseChainPending = `WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteLine + `, ` + cteOrderItemFull + `, ` + cteSupplier + `
	INSERT INTO purchase_lines (tenant_id, id, supplier_id, order_id, order_item_id, catalog_item_id, name, quantity, status, position)
	SELECT oi.tenant_id, gen_random_uuid(), s.id, oi.order_id, oi.id, gen_random_uuid(), 'Banco', 1, 'pending', 0 FROM oi, s`

// TestPurchaseLines_OnlyPendingChangesQuantity: once a line is sent, what
// the supplier was asked for never changes (security review of 6.1, L6),
// and no line goes back to pending to change it (review of 6.5, S2).
func TestPurchaseLines_OnlyPendingChangesQuantity(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for name, set := range map[string]string{
		"its quantity":         "quantity = 7",
		"its pedido de compra": "supplier_order_id = NULL",
		"its position":         "position = 9",
		"back to pending":      "status = 'pending'",
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE purchase_lines SET `+set+` WHERE tenant_id = $1 AND status = 'sent'`, w.a.String())
			return err
		})
		if got := constraintError(err); got != "23514" {
			t.Errorf("a sent line, %s: err = %v, want 23514", name, err)
		}
	}
}

// TestStockReservations_OneActive: an order item holds one reservation at
// a time.
func TestStockReservations_OneActive(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `WITH `+cteItem+`, `+cteStockItem+`, `+orderItemChain+`,
			r AS (INSERT INTO stock_reservations (tenant_id, id, stock_item_id, order_id, order_item_id, quantity, state)
				SELECT si.tenant_id, gen_random_uuid(), si.id, oi.order_id, oi.id, 1, 'active' FROM si, oi
				RETURNING tenant_id, stock_item_id, order_id, order_item_id)
			INSERT INTO stock_reservations (tenant_id, id, stock_item_id, order_id, order_item_id, quantity, state)
			SELECT tenant_id, gen_random_uuid(), stock_item_id, order_id, order_item_id, 2, 'active' FROM r`, w.a.String())
		return err
	})
	if got := constraintError(err); got != "23505" {
		t.Errorf("a second active reservation: err = %v, want 23505", err)
	}
}
