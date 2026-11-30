//go:build integration

// Package postgres_test runs the Postgres adapter against a real Postgres
// started with the same init scripts as docker compose: the migrations, the
// role setup tenant isolation depends on, the shared port contracts and the
// seeded status workflows.
package postgres_test

import (
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// env is one Postgres, migrated, shared by the tests of this package.
var env *pgtest.Env

func TestMain(m *testing.M) {
	os.Exit(pgtest.Run(m, &env))
}

func openApp(t *testing.T) *postgres.DB {
	t.Helper()
	db, err := postgres.Open(t.Context(), config.Database{
		URL:                env.DSN(pgtest.App),
		MaxOpenConns:       4,
		MaxIdleConns:       2,
		ConnMaxLifetime:    time.Minute,
		StatementTimeout:   5 * time.Second,
		SlowQueryThreshold: time.Second,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestMigrations_UpDownUp runs on its own database, because it drops
// everything the other tests use.
func TestMigrations_UpDownUp(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("first up: %v", err)
	}
	if _, err := provider.DownTo(ctx, 0); err != nil {
		t.Fatalf("down to 0: %v", err)
	}
	var leftover int
	if err := fresh.Open(t, pgtest.Superuser).QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace
		 WHERE n.nspname = 'public' AND c.relkind IN ('r', 'v', 'S', 'f')
		   AND c.relname NOT IN ('goose_db_version', 'goose_db_version_id_seq'))
		+ (SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public')`).
		Scan(&leftover); err != nil {
		t.Fatal(err)
	}
	if leftover != 0 {
		t.Errorf("%d tables, sequences or functions left after down to 0; every Down must undo its Up", leftover)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("second up: %v", err)
	}

	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sources := provider.ListSources()
	if want := sources[len(sources)-1].Version; version != want {
		t.Errorf("database version = %d, want %d", version, want)
	}
}

// TestAppRole_CannotBypassTenantIsolation guards the role setup that RLS
// relies on: the API role is not a superuser, cannot bypass RLS, does not own
// the schema and cannot create tables.
func TestAppRole_CannotBypassTenantIsolation(t *testing.T) {
	t.Parallel()
	app := env.Open(t, pgtest.App)
	ctx := t.Context()

	var superuser, bypassRLS bool
	err := app.QueryRowContext(ctx,
		`SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user`).Scan(&superuser, &bypassRLS)
	if err != nil {
		t.Fatalf("read role: %v", err)
	}
	if superuser || bypassRLS {
		t.Errorf("encomendo_app: superuser=%v bypassrls=%v, want both false", superuser, bypassRLS)
	}

	if _, err := app.ExecContext(ctx, `CREATE TABLE should_fail (id int)`); err == nil {
		t.Error("encomendo_app created a table; it must not have CREATE on the schema")
	}
	// A temporary table could shadow a table a function names without a
	// schema (deploy/postgres/database.sqlinc revokes TEMP with the rest).
	var temp bool
	if err := app.QueryRowContext(ctx, `SELECT has_database_privilege(current_database(), 'TEMP')`).Scan(&temp); err != nil {
		t.Fatal(err)
	}
	if temp {
		t.Error("encomendo_app may create temporary tables")
	}
}

// TestOpen_ConnectsAsAppRole checks the adapter the API uses: pool settings
// apply, the statement timeout is set on every connection, and Ping works.
func TestOpen_ConnectsAsAppRole(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, err := postgres.Open(ctx, config.Database{
		URL:                env.DSN(pgtest.App),
		MaxOpenConns:       4,
		MaxIdleConns:       2,
		ConnMaxLifetime:    time.Minute,
		StatementTimeout:   1500 * time.Millisecond,
		SlowQueryThreshold: time.Second,
	}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if err := db.Ping(ctx); err != nil {
		t.Fatalf("Ping: %v", err)
	}
	var timeout, user string
	if err := db.Gorm().WithContext(ctx).Raw("SELECT current_setting('statement_timeout'), current_user").
		Row().Scan(&timeout, &user); err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if timeout != "1500ms" || user != pgtest.App.User() {
		t.Errorf("statement_timeout = %q as %q, want 1500ms as %s", timeout, user, pgtest.App.User())
	}
}

func TestOpen_FailsFastOnBadCredentials(t *testing.T) {
	t.Parallel()
	cfg := config.Database{
		URL:          env.DSN(pgtest.App.WithPassword("wrong")),
		MaxOpenConns: 1, MaxIdleConns: 1, StatementTimeout: time.Second,
	}
	if _, err := postgres.Open(t.Context(), cfg, slog.New(slog.DiscardHandler)); err == nil {
		t.Fatal("Open succeeded with a wrong password")
	}
}

// TestMigration0016_DownDropsPromisedDateHistory: stepping 0016 down with a
// supplier's promised date in an order's history works, so the old kind
// CHECK can come back. The owner is bound by FORCE RLS, so Down lifts it
// for its delete (security review of 5.5).
func TestMigration0016_DownDropsPromisedDateHistory(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	_, err := db.ExecContext(ctx, `WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-down', 'Loja') RETURNING id),
		c AS (INSERT INTO customers (tenant_id, id, name, whatsapp_phone) SELECT id, gen_random_uuid(), 'João', '5592981234567' FROM t RETURNING tenant_id, id),
		o AS (INSERT INTO orders (tenant_id, id, number, customer_id, workflow_id, workflow_version, status_key, delivery_date,
				assembly_days, safety_margin_days, deposit_percent, currency, subtotal_cents, handover, tracking_token_hash)
			SELECT c.tenant_id, gen_random_uuid(), 1, c.id, w.id, w.version,
				(SELECT key FROM workflow_statuses s WHERE s.workflow_id = w.id AND s.workflow_version = w.version AND s.position = 1),
				current_date + 20, 3, 2, 50, 'BRL', 100000, 'pickup', gen_random_bytes(32)
			FROM c, status_workflows w WHERE w.is_default RETURNING tenant_id, id)
		INSERT INTO order_status_history (tenant_id, id, order_id, kind, at, detail)
		SELECT tenant_id, gen_random_uuid(), id, 'promised_date', now(), '{"ref": "C-0001"}' FROM o`)
	if err != nil {
		t.Fatalf("seed a promised_date entry: %v", err)
	}
	if _, err := provider.DownTo(ctx, 15); err != nil {
		t.Fatalf("down to 15 with a promised_date entry: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM order_status_history WHERE kind = 'promised_date'`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	var forced bool
	if err := db.QueryRowContext(ctx, `SELECT relforcerowsecurity FROM pg_class WHERE relname = 'order_status_history'`).Scan(&forced); err != nil {
		t.Fatal(err)
	}
	if left != 0 || !forced {
		t.Errorf("after down: %d promised_date entries, FORCE RLS %v; want none, forced", left, forced)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

// TestMigration0023_Backfills: rows written before 0023 get an actor kind
// from what they hold, events with no consumer are marked published, and
// only owners start with the store order email on (ADR 0034).
func TestMigration0023_Backfills(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 22); err != nil {
		t.Fatalf("up to 22: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	_, err := db.ExecContext(ctx, `
		WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-backfill', 'Loja') RETURNING id),
		owner AS (INSERT INTO users (id, email, name, password_hash) VALUES (gen_random_uuid(), 'dona-backfill@teste.encomendo.com.br', 'Dona', 'x') RETURNING id),
		staff AS (INSERT INTO users (id, email, name, password_hash) VALUES (gen_random_uuid(), 'func-backfill@teste.encomendo.com.br', 'Func', 'x') RETURNING id),
		m AS (INSERT INTO memberships (tenant_id, user_id, role) SELECT t.id, owner.id, 'owner' FROM t, owner
			UNION ALL SELECT t.id, staff.id, 'staff' FROM t, staff RETURNING tenant_id),
		a AS (INSERT INTO audit_log (tenant_id, table_name, action, actor_user_id, old_row, new_row)
			SELECT t.id, 'categories', 'insert', owner.id, NULL::jsonb, '{}'::jsonb FROM t, owner
			UNION ALL SELECT t.id, 'orders', 'insert', NULL, NULL, '{}' FROM t
			UNION ALL SELECT t.id, 'customers', 'insert', NULL, NULL, '{}' FROM t
			UNION ALL SELECT t.id, 'orders', 'update', NULL, '{"client_account_id": null}'::jsonb, '{"client_account_id": "x"}'::jsonb FROM t
			UNION ALL SELECT t.id, 'memberships', 'insert', NULL, NULL, '{}' FROM t RETURNING tenant_id)
		INSERT INTO outbox_events (tenant_id, name, payload) SELECT id, 'order.created', '{}' FROM t`)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if _, err := provider.UpTo(ctx, 23); err != nil {
		t.Fatalf("up to 23: %v", err)
	}
	var kinds string
	if err := db.QueryRowContext(ctx, `SELECT string_agg(table_name || '/' || action || '=' || actor_kind, ' ' ORDER BY id)
		FROM audit_log WHERE xact_id IS NULL`).Scan(&kinds); err != nil {
		t.Fatal(err)
	}
	// The last two are the seeded memberships' own trigger rows: no one signed in.
	want := "categories/insert=member orders/insert=store customers/insert=store orders/update=store memberships/insert=anonymous" +
		" memberships/insert=anonymous memberships/insert=anonymous"
	if kinds != want {
		t.Errorf("backfilled kinds = %s\nwant %s", kinds, want)
	}
	var pending int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM outbox_events WHERE published_at IS NULL`).Scan(&pending); err != nil || pending != 0 {
		t.Errorf("events left pending = %d (err %v), want 0", pending, err)
	}
	var switches string
	if err := db.QueryRowContext(ctx, `SELECT string_agg(role || '=' || notify_store_orders, ' ' ORDER BY role) FROM memberships`).Scan(&switches); err != nil ||
		switches != "owner=true staff=false" {
		t.Errorf("switches = %q (err %v), want the owner's on only", switches, err)
	}
	var audited int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE table_name = 'memberships' AND action = 'update'`).Scan(&audited); err != nil || audited != 0 {
		t.Errorf("the switch backfill wrote %d audit rows (err %v), want none", audited, err)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up: %v", err)
	}
}
