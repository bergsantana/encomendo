//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"sort"
	"strings"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// m7Tables are the tenant tables of 0020_portal (ADR 0033).
var m7Tables = []tenantTable{
	{
		name: "storefronts", column: "tenant_id", grants: "siu", set: "colour = 'azul'", seeded: true,
		insert: insertSQL(`INSERT INTO storefronts (tenant_id) VALUES ($1::uuid)`),
	},
}

// storeAllowList is the fence's allow-list of 0021, written again: what a
// store page scope may do in each table with RLS, r(ead) i(nsert) u(pdate)
// d(elete). A table missing here gets nothing. TestStoreScope_FencePolicies
// checks the SQL against it, and TestStoreScope_FenceAllowList each answer.
var storeAllowList = map[string]string{
	"tenants": "r", "tenant_settings": "r", "storefronts": "r",
	"categories": "r", "attributes": "r", "attribute_values": "r", "items": "r",
	"item_attribute_values": "r", "customization_options": "r", "kits": "r", "kit_items": "r",
	"kit_item_alternatives": "r", "kit_attribute_values": "r", "photos": "r",
	"orders": "i", "order_lines": "i", "order_items": "i", "order_status_history": "i",
	"outbox_events": "i", "audit_log": "i",
	"order_counters": "riu", "idempotency_keys": "rid",
	// 0030: the store page quotes the frete from the Tabela de frete.
	"shipping_rules": "r",
	// 0038: the measuring of the order the store page is placing, through
	// store_place only (TestMeasurementPolicies).
	"order_ad_sources": "i", "ad_conversions": "i",
	// 0039: the finalizar aceite of the order the store page is placing,
	// through store_place only (TestConsents_StorePagePlacesItsOwnOrdersOnly).
	"consents": "i",
}

// globalReadTables have no RLS: every scope reads them and none writes them
// (grants). The store page reads them too.
var globalReadTables = []string{"billing_plans", "status_workflows", "templates", "workflow_statuses"}

// identityTables are the global identity tables, with RLS only for the
// fence (0021), and the SET clause of the update probe of each.
var identityTables = map[string]string{
	"users": "name = name", "client_accounts": "name = name", "client_identities": "email = email",
	"client_login_codes": "attempts = attempts", "client_login_attempts": "at = at",
	"password_reset_codes": "attempts = attempts", "refresh_families": "revoked_at = revoked_at",
	"refresh_tokens": "used_at = used_at",
}

// storeOf is the store page scope of tenant (ADR 0033).
func storeOf(tenant shared.TenantID) appshared.Scope {
	return appshared.Scope{TenantID: tenant, Store: true}
}

// fenceCommands are the commands of the fence, with the letter of each in
// storeAllowList.
var fenceCommands = []struct{ cmd, letter string }{
	{"select", "r"}, {"insert", "i"}, {"update", "u"}, {"delete", "d"},
}

// TestStoreScope_FencePolicies pins the fence's policies against
// storeAllowList: every table with RLS has the restrictive policies its
// entry calls for and no other, each for encomendo_app alone and reading
// only current_is_store(), plus those that narrow an allowed command.
func TestStoreScope_FencePolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var want []string
	for _, table := range rlsTables(t, db) {
		ops, listed := storeAllowList[table]
		if !listed {
			want = append(want, table+".not_store ALL")
			continue
		}
		for _, c := range fenceCommands {
			if !strings.Contains(ops, c.letter) {
				want = append(want, table+".not_store_"+c.cmd+" "+strings.ToUpper(c.cmd))
			}
		}
	}
	want = append(want, "ads.drafts_only DELETE", "audit_log.store_own_order INSERT", "idempotency_keys.store_expired_only DELETE",
		// ADR 0049: what staff may write of billing, and the system's alone
		// (TestSubscriptions_StaffGuard and the tests beside it).
		"billing_events.system_only ALL", "billing_invoices.staff_insert_open INSERT",
		"billing_invoices.system_update_only UPDATE", "billing_notices.system_only ALL",
		"billing_payments.staff_insert_creating INSERT", "billing_payments.system_update_only UPDATE",
		"subscriptions.staff_insert_new INSERT",
		"idempotency_keys.store_own_keys ALL", "outbox_events.store_own_events INSERT",
		"payment_accounts.staff_delete DELETE", // ADR 0047: only a staff scope unlinks an account
		"shipment_events.system_delete_pending_only DELETE", "shipment_events.system_insert_only INSERT",
		"shipment_events.system_update_only UPDATE")
	sort.Strings(want)
	got := tableNames(t, db, `SELECT tablename || '.' || policyname || ' ' || cmd FROM pg_policies
		WHERE schemaname = 'public' AND permissive = 'RESTRICTIVE'`)
	if !slices.Equal(got, want) {
		t.Errorf("restrictive policies = %v,\nwant from the allow-list %v", got, want)
	}
	loose := tableNames(t, db, `SELECT tablename || '.' || policyname FROM pg_policies
		WHERE schemaname = 'public' AND permissive = 'RESTRICTIVE' AND (roles <> '{encomendo_app}'
		  OR (policyname LIKE 'not\_store%' AND (coalesce(qual, '(NOT current_is_store())') <> '(NOT current_is_store())'
		      OR coalesce(with_check, '(NOT current_is_store())') <> '(NOT current_is_store())')))`)
	if len(loose) != 0 {
		t.Errorf("fence policies not for encomendo_app or not reading only current_is_store(): %v", loose)
	}
}

func rlsTables(t *testing.T, db *sql.DB) []string {
	t.Helper()
	return tableNames(t, db, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r' AND c.relrowsecurity`)
}

// probe is one statement of the fence walk, for one table.
type probe struct{ insert, update, delete string }

// probes builds the statements of the fence walk: an insert naming store A
// (RLS checks it before any constraint, so a refusal is the fence's or a
// policy's, never a missing value's), an update through the table's SET
// clause and a delete, both without a WHERE.
func probes(t *testing.T, table string) probe {
	t.Helper()
	set, identity := identityTables[table]
	if identity {
		return probe{"INSERT INTO " + table + " DEFAULT VALUES", "UPDATE " + table + " SET " + set, "DELETE FROM " + table}
	}
	for _, tt := range tenantTables {
		if tt.name == table {
			return probe{"INSERT INTO " + table + " (" + tt.column + ") VALUES ($1)", "UPDATE " + table + " SET " + tt.set,
				"DELETE FROM " + table}
		}
	}
	t.Fatalf("table %s is in no list of the RLS suite", table)
	return probe{}
}

// TestStoreScope_FenceAllowList walks pg_class: in a store page scope every
// table answers as the allow-list says (a refused read sees zero rows, a
// refused write is 42501 or changes nothing), and in an invitation's scope
// (a tenant, no user, no mark) the same statements answer as before 0021.
func TestStoreScope_FenceAllowList(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	isolated := tableNames(t, db, `SELECT tablename FROM pg_policies WHERE schemaname = 'public'
		AND policyname IN ('tenant_isolation', 'everyone') AND cmd = 'ALL'`)
	for _, table := range rlsTables(t, db) {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			p := probes(t, table)
			ops := storeAllowList[table]
			walkStore(t, app, w, table, ops, p)
			if slices.Contains(isolated, table) {
				walkNoUser(t, app, w, table, p)
			}
		})
	}
	t.Run("tables without RLS", func(t *testing.T) { walkGlobal(t, app, db, w) })
}

func walkStore(t *testing.T, app *sql.DB, w world, table, ops string, p probe) {
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, "SELECT count(*) FROM "+table)
		switch {
		case err != nil && !refused(err):
			return err
		case err == nil && !strings.Contains(ops, "r") && n != 0:
			t.Errorf("%s as a store page: %d rows, want 0 (not readable)", table, n)
		case err == nil && strings.Contains(ops, "r") && n == 0:
			t.Errorf("%s as a store page: 0 rows, want store A's (readable)", table)
		case err != nil && strings.Contains(ops, "r"):
			t.Errorf("%s as a store page: %v, want readable", table, err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("select %s as a store page: %v", table, err)
	}
	if !strings.Contains(ops, "i") {
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, p.insert, insertArgs(p.insert, w)...)
			return err
		})
		if !refused(err) {
			t.Errorf("%q as a store page: err = %v, want 42501", p.insert, err)
		}
	}
	for letter, query := range map[string]string{"u": p.update, "d": p.delete} {
		if strings.Contains(ops, letter) {
			continue
		}
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, query)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 0 {
				t.Errorf("%q as a store page changed %d rows", query, n)
			}
			return nil
		})
		if err != nil && !refused(err) {
			t.Errorf("%q as a store page: %v", query, err)
		}
	}
}

func insertArgs(query string, w world) []any {
	if strings.Contains(query, "$1") {
		return []any{w.a.String()}
	}
	return nil
}

// walkNoUser: a table under a FOR ALL policy that only checks the store (or
// none) still reads, takes an insert as far as its constraints, and changes
// rows in the scope of an invitation, as before the fence.
func walkNoUser(t *testing.T, app *sql.DB, w world, table string, p probe) {
	err := inScope(t, app, noUser(w), func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, "SELECT count(*) FROM "+table)
		if err == nil && n == 0 && table != "client_identities" && table != "client_login_codes" &&
			table != "client_login_attempts" && table != "password_reset_codes" && !strings.HasPrefix(table, "refresh_") {
			t.Errorf("%s with no user: 0 rows, want the store's (or every account's)", table)
		}
		return err
	})
	if err != nil && !refused(err) {
		t.Errorf("select %s with no user: %v", table, err)
	}
	err = inScope(t, app, noUser(w), func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, p.insert, insertArgs(p.insert, w)...)
		return err
	})
	if refused(err) {
		t.Errorf("%q with no user: refused (%v), want only a constraint to stop it", p.insert, err)
	}
}

// walkGlobal: the tables without RLS are the global read-only ones, read in
// a store page scope and written in none, and goose's own table, which
// encomendo_app cannot touch.
func walkGlobal(t *testing.T, app, db *sql.DB, w world) {
	plain := tableNames(t, db, `SELECT c.relname FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r' AND NOT c.relrowsecurity`)
	for _, table := range plain {
		if !slices.Contains(globalReadTables, table) {
			var any bool
			if err := db.QueryRowContext(t.Context(), `SELECT has_table_privilege('encomendo_app', $1,
				'SELECT, INSERT, UPDATE, DELETE')`, table).Scan(&any); err != nil || any {
				t.Errorf("%s has no RLS and is not a global read-only table, yet encomendo_app may use it (err %v)", table, err)
			}
			continue
		}
		err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
			n, err := count(ctx, tx, "SELECT count(*) FROM "+table)
			if err == nil && n == 0 {
				t.Errorf("%s as a store page: 0 rows, want the presets", table)
			}
			return err
		})
		if err != nil {
			t.Errorf("select %s as a store page: %v", table, err)
		}
		for _, query := range []string{"INSERT INTO " + table + " DEFAULT VALUES", "DELETE FROM " + table} {
			err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, query)
				return err
			})
			if !refused(err) {
				t.Errorf("%q as a store page: err = %v, want 42501", query, err)
			}
		}
	}
}

// TestIdentityTables_OnlyTheFence: the global identity tables have RLS
// enabled and forced with exactly "everyone" and the fence, so a store page
// reads none of their rows and every other scope reads them as before.
// Sign-in, refresh and reset keep working: test/integration/postgres runs
// their repositories in their own scopes.
func TestIdentityTables_OnlyTheFence(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	app := env.Open(t, pgtest.App)
	for table := range identityTables {
		var forced bool
		if err := db.QueryRowContext(t.Context(), `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class
			WHERE relname = $1 AND relnamespace = 'public'::regnamespace`, table).Scan(&forced); err != nil || !forced {
			t.Errorf("%s: RLS enabled and forced = %v (err %v), want both", table, forced, err)
		}
		got := tableNames(t, db, `SELECT policyname || ' ' || permissive || ' ' || cmd || ' ' || array_to_string(roles, ',')
			|| ' ' || coalesce(qual, '-') || ' ' || coalesce(with_check, '-') FROM pg_policies
			WHERE schemaname = 'public' AND tablename = $1`, table)
		want := []string{
			"everyone PERMISSIVE ALL public true true",
			"not_store RESTRICTIVE ALL encomendo_app (NOT current_is_store()) (NOT current_is_store())",
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s policies = %v, want %v", table, got, want)
		}
	}
	for name, scope := range map[string]appshared.Scope{
		"no scope": {}, "a user": {UserID: w.both}, "a client": {ClientAccountID: w.account},
		"an invitation": noUser(w), "staff": storeA(w), "the system": systemScope(w),
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			for _, table := range []string{"users", "client_accounts"} {
				if n, err := count(ctx, tx, "SELECT count(*) FROM "+table); err != nil || n == 0 {
					t.Errorf("%s in %s's scope: %d rows (err %v), want every row", table, name, n, err)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		for table := range identityTables {
			if n, err := count(ctx, tx, "SELECT count(*) FROM "+table); err != nil || n != 0 {
				t.Errorf("%s as a store page: %d rows (err %v), want 0", table, n, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestStoreFnRole: encomendo_store_fn logs in as nobody, bypasses nothing,
// inherits nothing, and encomendo_owner holds it without its grants; it
// owns exactly the store functions and the client views.
func TestStoreFnRole(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	var login, super, bypass, inherit, ownerInherits bool
	if err := db.QueryRowContext(t.Context(), `SELECT r.rolcanlogin, r.rolsuper, r.rolbypassrls, r.rolinherit,
		m.inherit_option FROM pg_roles r
		JOIN pg_auth_members m ON m.roleid = r.oid AND m.member = 'encomendo_owner'::regrole
		WHERE r.rolname = 'encomendo_store_fn'`).Scan(&login, &super, &bypass, &inherit, &ownerInherits); err != nil {
		t.Fatal(err)
	}
	if login || super || bypass || inherit || ownerInherits {
		t.Errorf("encomendo_store_fn login %v super %v bypassrls %v inherit %v, owner inherits it %v; want all false",
			login, super, bypass, inherit, ownerInherits)
	}
	owned := tableNames(t, db, `SELECT p.proname || ' ' || p.prosecdef FROM pg_proc p
		WHERE p.proowner = 'encomendo_store_fn'::regrole
		UNION ALL SELECT c.relname || ' ' || c.relkind::text || ' ' || array_to_string(c.reloptions, ',') FROM pg_class c
		WHERE c.relowner = 'encomendo_store_fn'::regrole`)
	want := []string{
		"client_order_items v security_barrier=true", "client_order_payments v security_barrier=true",
		"client_order_shipments v security_barrier=true",
		"client_orders v security_barrier=true", "client_unlink_own_orders true", "order_amount_open false",
		"staff_unlink_client true", "store_account_is true", "store_ad_exists true", "store_add_charge_attempt true", "store_asks_whatsapp_news true", "store_attempt_is true",
		"store_claim_order true",
		"store_customer true", "store_customer_document true", "store_first_deposit_status true", "store_measures_ads true", "store_open_charge true", "store_order_by_token true",
		"store_order_charges true", "store_order_checkout_check true", "store_order_claimed_now true", "store_order_deposit_check true", "store_order_document true",
		"store_order_is_new true", "store_order_payable false", "store_payment_key true", "store_payment_settings true",
		"store_plan true", "store_privacy true", "store_shipping_choice_ok true", "store_shipping_source true",
		"store_started_units true", "store_stock_available true", "store_tenant true",
	}
	if !slices.Equal(owned, want) {
		t.Errorf("owned by encomendo_store_fn = %v, want %v", owned, want)
	}
	// Every SECURITY DEFINER function is one of them, or one of the other
	// function roles' (TestWebhookFnRole, TestMetaFnRole, TestBillingFnRole):
	// none runs as the owner.
	others := tableNames(t, db, `SELECT p.proname FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace
		WHERE n.nspname = 'public' AND p.prosecdef
		  AND p.proowner NOT IN ('encomendo_store_fn'::regrole, 'encomendo_webhook_fn'::regrole, 'encomendo_online_fn'::regrole,
		      'encomendo_meta_fn'::regrole, 'encomendo_billing_fn'::regrole)`)
	if len(others) != 0 {
		t.Errorf("SECURITY DEFINER functions owned by another role: %v", others)
	}
}

// staffHandPaymentQual is payments' staff_insert and staff_update since 0029:
// staff write payments by hand only, never an online one (ADR 0039).
const staffHandPaymentQual = "((tenant_id = current_tenant_id()) AND (current_user_id() IS NOT NULL) AND (charge_attempt_id IS NULL))"

// staffHandPaymentInsert is payments' staff_insert since 0043: a payment by
// hand, never on a store page order, which is paid only through Asaas (ADR
// 0048 choice C).
const staffHandPaymentInsert = "((tenant_id = current_tenant_id()) AND (current_user_id() IS NOT NULL) AND (charge_attempt_id IS NULL) AND " +
	"(NOT (EXISTS ( SELECT 1\n   FROM orders o\n  WHERE ((o.tenant_id = payments.tenant_id) AND (o.id = payments.order_id) AND (o.origin = 'store'::text))))))"

// staffQual and tenantQual are the two expressions of the split tables'
// per-command policies.
const tenantQual = "(tenant_id = current_tenant_id())"

// TestSplitPolicies pins the per-command policies of orders, order_lines,
// order_items, payments and storefronts (0020, 0021), and every policy of
// encomendo_store_fn: by name, command and role, with the staff and tenant
// expressions checked where they are the whole policy.
func TestSplitPolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	got := tableNames(t, db, `SELECT tablename || '.' || policyname || ' ' || cmd || ' ' || array_to_string(roles, ',')
		FROM pg_policies WHERE schemaname = 'public' AND permissive = 'PERMISSIVE'
		  AND (tablename IN ('orders', 'order_lines', 'order_items', 'payments', 'storefronts', 'shipping_rules')
		    OR roles = '{encomendo_store_fn}')`)
	want := []string{
		"ads.store_fn_read SELECT encomendo_store_fn",
		"charge_attempts.store_fn_insert INSERT encomendo_store_fn", "charge_attempts.store_fn_read SELECT encomendo_store_fn",
		"charges.store_fn_insert INSERT encomendo_store_fn", "charges.store_fn_read SELECT encomendo_store_fn",
		"customers.store_fn_fill_document UPDATE encomendo_store_fn", "customers.store_fn_insert INSERT encomendo_store_fn", "customers.store_fn_read SELECT encomendo_store_fn",
		"items.store_fn_read SELECT encomendo_store_fn",
		"meta_connections.store_fn_read SELECT encomendo_store_fn",
		"order_item_progress.store_fn_read SELECT encomendo_store_fn",
		"order_items.staff_delete DELETE public", "order_items.staff_update UPDATE public",
		"order_items.store_fn_read SELECT encomendo_store_fn", "order_items.system_update UPDATE public",
		"order_items.system_upsert INSERT public",
		"order_items.tenant_insert INSERT public",
		"order_items.tenant_read SELECT public",
		"order_lines.staff_delete DELETE public", "order_lines.staff_update UPDATE public",
		"order_lines.store_fn_read SELECT encomendo_store_fn", "order_lines.system_update UPDATE public",
		"order_lines.system_upsert INSERT public",
		"order_lines.tenant_insert INSERT public",
		"order_lines.tenant_read SELECT public",
		"orders.online_fn_read SELECT encomendo_online_fn", // store_takes_online's bound in a client scope (0046, ADR 0049 C29)
		"orders.platform_list SELECT encomendo_platform",
		"orders.staff_delete DELETE public", "orders.staff_update UPDATE public",
		"orders.store_fn_link UPDATE encomendo_store_fn", "orders.store_fn_read SELECT encomendo_store_fn",
		"orders.system_update UPDATE public",
		"orders.tenant_insert INSERT public", "orders.tenant_read SELECT public",
		"payment_accounts.store_fn_read SELECT encomendo_store_fn",
		"payments.staff_delete DELETE public", "payments.staff_insert INSERT public",
		"payments.staff_update UPDATE public", "payments.store_fn_read SELECT encomendo_store_fn",
		"payments.system_insert INSERT public", "payments.system_update UPDATE public",
		"payments.tenant_read SELECT public",
		"shipment_events.store_fn_read SELECT encomendo_store_fn", "shipments.store_fn_read SELECT encomendo_store_fn",
		"shipping_connections.store_fn_read SELECT encomendo_store_fn",
		"shipping_rules.staff_delete DELETE public", "shipping_rules.staff_insert INSERT public",
		"shipping_rules.store_fn_read SELECT encomendo_store_fn", "shipping_rules.tenant_read SELECT public",
		"shipping_settings.store_fn_read SELECT encomendo_store_fn",
		"stock_items.store_fn_read SELECT encomendo_store_fn", "stock_movements.store_fn_read SELECT encomendo_store_fn",
		"stock_reservations.store_fn_read SELECT encomendo_store_fn",
		"storefronts.staff_insert INSERT public", "storefronts.staff_update UPDATE public",
		"storefronts.store_fn_read SELECT encomendo_store_fn", "storefronts.tenant_read SELECT public",
		"subscriptions.store_fn_read SELECT encomendo_store_fn",
		"tenant_settings.store_fn_client_read SELECT encomendo_store_fn",
		"tenant_settings.store_fn_read SELECT encomendo_store_fn", "tenants.store_fn_read SELECT encomendo_store_fn",
		"whatsapp_accounts.store_fn_read SELECT encomendo_store_fn",
	}
	if !slices.Equal(got, want) {
		t.Errorf("split and store function policies = %v,\nwant %v", got, want)
	}
	loose := tableNames(t, db, `SELECT tablename || '.' || policyname FROM pg_policies
		WHERE schemaname = 'public' AND permissive = 'PERMISSIVE'
		  AND ((policyname = 'tenant_read' AND qual <> $1)
		    OR (policyname IN ('staff_update', 'staff_delete') AND qual <> $2 AND tablename <> 'payments')
		    OR (policyname IN ('staff_update', 'staff_insert') AND with_check <> $2 AND tablename <> 'payments')
		    OR (tablename = 'payments' AND policyname = 'staff_update'
		        AND (coalesce(qual, $3) <> $3 OR coalesce(with_check, $3) <> $3))
		    OR (tablename = 'payments' AND policyname = 'staff_insert' AND (qual IS NOT NULL OR with_check <> $4))
		    OR (tablename = 'payments' AND policyname = 'staff_delete' AND qual <> $2))`,
		tenantQual, staffOnlyQual, staffHandPaymentQual, staffHandPaymentInsert)
	if len(loose) != 0 {
		t.Errorf("tenant_read or staff_* policies with another expression: %v", loose)
	}
	// Each store function policy is bounded by the store or the account.
	unbounded := tableNames(t, db, `SELECT tablename || '.' || policyname FROM pg_policies
		WHERE schemaname = 'public' AND roles = '{encomendo_store_fn}'
		  AND coalesce(qual, with_check) NOT LIKE '%current_tenant_id()%'`)
	if len(unbounded) != 0 {
		t.Errorf("store function policies not bounded by the scope: %v", unbounded)
	}
}

// TestStorefronts_StorePageReadsButNeverWrites is the store page's case of
// storefronts (the five cases run through tenantTables): it reads its own
// store's row and writes none.
func TestStorefronts_StorePageReadsButNeverWrites(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storePage(w), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT tenant_id::text FROM storefronts`)
		if err != nil {
			return err
		}
		if want := sorted(w.a); !slices.Equal(got, want) {
			t.Errorf("storefronts as store A's page = %v, want A's own %v", got, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`UPDATE storefronts SET colour = 'roxo'`,
		`INSERT INTO storefronts (tenant_id) VALUES ($1)`,
	} {
		err := inScope(t, app, storeOf(w.a), func(ctx context.Context, tx *sql.Tx) error {
			args := []any{}
			if strings.Contains(query, "$1") {
				args = append(args, w.a.String())
			}
			res, err := tx.ExecContext(ctx, query, args...)
			if err == nil {
				if n, _ := res.RowsAffected(); n != 0 {
					t.Errorf("%q as a store page changed %d rows", query, n)
				}
			}
			return err
		})
		if err != nil && !refused(err) {
			t.Errorf("%q as a store page: %v", query, err)
		}
		if strings.HasPrefix(query, "INSERT") && !refused(err) {
			t.Errorf("%q as a store page: err = %v, want 42501", query, err)
		}
	}
}
