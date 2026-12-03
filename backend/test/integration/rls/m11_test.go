//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// cteShipment is a typed shipment of the order o (a code staff typed), for
// the tenant in $1 after cteCustomer and cteOrder.
const cteShipment = `sh AS (INSERT INTO shipments (tenant_id, id, order_id, kind, state, carrier, tracking_code, created_by)
		SELECT tenant_id, gen_random_uuid(), id, 'typed', 'posted', 'correios', 'AA123456789BR', gen_random_uuid()
		FROM o RETURNING tenant_id, id)`

// m11Tables are the tables of 0030_shipping (ADR 0038): four under
// system_or_staff, and the Tabela de frete, which every scope of the store
// reads and only staff write.
var m11Tables = []tenantTable{
	{
		name: "shipping_settings", column: "tenant_id", grants: "siu", set: "declare_value = false", seeded: true,
		systemOrStaff: true,
		insert:        insertSQL(`INSERT INTO shipping_settings (tenant_id) VALUES ($1::uuid)`),
	},
	{
		// Disconnecting deletes the row.
		name: "shipping_connections", column: "tenant_id", grants: "siud", set: "account_name = 'Oficina'", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`INSERT INTO shipping_connections (tenant_id, state, access_token_ciphertext,
			refresh_token_ciphertext, token_key_id, access_expires_at, refresh_expires_at, connected_by, connected_at)
			VALUES ($1::uuid, 'connected', gen_random_bytes(60), gen_random_bytes(60), 'k1', now() + interval '30 days',
				now() + interval '45 days', gen_random_uuid(), now())`),
	},
	{
		// Replaced whole on save: no UPDATE.
		name: "shipping_rules", column: "tenant_id", grants: "sid", set: "label = 'Outra regra'", seeded: true,
		insert: insertSQL(`INSERT INTO shipping_rules (tenant_id, id, position, label, region, price_cents, days)
			VALUES ($1::uuid, gen_random_uuid(), 0, 'Entrega local', 'all', 2500, 3)`),
	},
	{
		name: "shipments", column: "tenant_id", grants: "siud", set: "carrier_name = 'Transportadora'", seeded: true,
		systemOrStaff: true,
		insert:        insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteShipment + ` SELECT 1`),
	},
	{
		// Written by the poll (system scope) and melhor_envio_webhook_event,
		// and applied by the worker: the grants hold INSERT, but a
		// restrictive policy refuses it to staff, so the own-tenant insert
		// case is TestShipmentEvents_OnlyTheSystemWrites's. DELETE is
		// granted for Events.Drop, and a restrictive policy leaves it to
		// the system and to pending events (TestShipmentEvents_OnlyPendingAreDropped).
		name: "shipment_events", column: "tenant_id", grants: "sud", set: "applied_at = now()", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteCustomer + `, ` + cteOrder + `, ` + cteShipment + `
			INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source)
			SELECT tenant_id, gen_random_uuid(), id, 'posted', now(), 'poll' FROM sh`),
	},
}

// TestM11Tables_NoScopeWithoutAUserOrTheSystem: the sixth case of the
// skill, and the invitation's scope too: a tenant with no user and no
// system mark reads zero rows of settings, connections, shipments and
// events and writes none, though store A's rows exist.
func TestM11Tables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range m11Tables {
		if !tt.systemOrStaff {
			continue
		}
		for name, scope := range map[string]appshared.Scope{"store page": storePage(w), "invitation": noUser(w)} {
			expectShut(t, app, w, tt, name, scope)
		}
	}
}

// expectShut checks that scope reads no row of tt, inserts none and
// updates none.
func expectShut(t *testing.T, app *sql.DB, w world, tt tenantTable, name string, scope appshared.Scope) {
	t.Helper()
	err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
		n, err := count(ctx, tx, "SELECT count(*) FROM "+tt.name)
		if err == nil && n != 0 {
			t.Errorf("%s as a %s: %d rows, want 0", tt.name, name, n)
		}
		return err
	})
	if err != nil {
		t.Errorf("select %s as a %s: %v", tt.name, name, err)
	}
	err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
		query, args := tt.insert(w, w.a)
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
	if !refused(err) {
		t.Errorf("insert into %s as a %s: err = %v, want 42501", tt.name, name, err)
	}
	err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE "+tt.name+" SET "+tt.set)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 0 {
				t.Errorf("update of %s as a %s changed %d rows", tt.name, name, n)
			}
		}
		return err
	})
	if err != nil && !refused(err) {
		t.Errorf("update of %s as a %s: %v", tt.name, name, err)
	}
}

// TestShippingRules_EveryScopeOfTheStoreReadsOnlyStaffWrite: the Tabela de
// frete is the store page's to read (it quotes from it), and the
// invitation's and the system's, each its own store's only; none of them
// writes a rule, which only staff do (ADR 0038, A3).
func TestShippingRules_EveryScopeOfTheStoreReadsOnlyStaffWrite(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	rule := m11Tables[2]
	for name, scope := range map[string]appshared.Scope{
		"store page": storePage(w), "invitation": noUser(w), "system": systemScope(w),
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			got, err := ids(ctx, tx, `SELECT tenant_id::text FROM shipping_rules`)
			if err == nil && !slices.Equal(got, sorted(w.a)) {
				t.Errorf("shipping_rules as the %s = %v, want store A's own", name, got)
			}
			return err
		})
		if err != nil {
			t.Fatalf("select shipping_rules as the %s: %v", name, err)
		}
		err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			query, args := rule.insert(w, w.a)
			_, err := tx.ExecContext(ctx, query, args...)
			return err
		})
		if !refused(err) {
			t.Errorf("a rule written as the %s: err = %v, want 42501", name, err)
		}
		err = inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `DELETE FROM shipping_rules`)
			if n, _ := rowsOf(res); err == nil && n != 0 {
				t.Errorf("rules deleted as the %s: %d, want 0", name, n)
			}
			return err
		})
		if err != nil {
			t.Errorf("delete of rules as the %s: %v", name, err)
		}
	}
}

func rowsOf(res sql.Result) (int64, error) {
	if res == nil {
		return 0, nil
	}
	return res.RowsAffected()
}

// TestPlatform_ShippingLists: the worker's store lists (code design
// section 2.4) read which stores have a connection to refresh, labels to
// poll or events to apply, and nothing else: never a token, a key id, a
// code, the account or a Melhor Envio id; and they write nothing.
func TestPlatform_ShippingLists(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	for table, want := range map[string][]string{
		"shipping_connections": {"access_expires_at", "state", "tenant_id"},
		"shipments":            {"kind", "state", "tenant_id"},
		"shipment_events":      {"applied_at", "tenant_id"},
		"shipping_settings":    nil,
		"shipping_rules":       nil,
	} {
		got := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
			WHERE table_name = $1 AND grantee = 'encomendo_platform' AND privilege_type = 'SELECT'`, table)
		if !slices.Equal(got, want) {
			t.Errorf("platform reads %v of %s, want %v", got, table, want)
		}
	}
	w := seed(t)
	platform := env.Open(t, pgtest.Platform)
	var due int
	if err := platform.QueryRowContext(t.Context(), `SELECT count(DISTINCT d.tenant_id) FROM (
		SELECT tenant_id FROM shipping_connections WHERE access_expires_at < now() + interval '7 days'
		UNION SELECT tenant_id FROM shipments WHERE kind = 'label' AND state IN ('generated', 'posted')
		UNION SELECT tenant_id FROM shipment_events WHERE applied_at IS NULL) d
		WHERE d.tenant_id IN ($1, $2, $3)`, w.a.String(), w.b.String(), w.c.String()).Scan(&due); err != nil {
		t.Fatalf("list the stores with shipping work: %v", err)
	}
	if due != 3 {
		t.Errorf("%d stores with shipping work, want the three seeded (an event each)", due)
	}
	expectPlatformRefused(t, platform, w)
}

func expectPlatformRefused(t *testing.T, platform *sql.DB, w world) {
	t.Helper()
	for _, query := range []string{
		"SELECT access_token_ciphertext FROM shipping_connections LIMIT 1",
		"SELECT refresh_token_ciphertext FROM shipping_connections LIMIT 1",
		"SELECT token_key_id FROM shipping_connections LIMIT 1",
		"SELECT account_email FROM shipping_connections LIMIT 1",
		"SELECT tracking_code FROM shipments LIMIT 1",
		"SELECT provider_order_id FROM shipments LIMIT 1",
		"SELECT label_cost_cents FROM shipments LIMIT 1",
		"SELECT kind FROM shipment_events LIMIT 1",
		"SELECT count(*) FROM shipping_settings",
		"SELECT count(*) FROM shipping_rules",
	} {
		if _, err := platform.ExecContext(t.Context(), query); !refused(err) {
			t.Errorf("%q as encomendo_platform: err = %v, want 42501", query, err)
		}
	}
	for _, query := range []string{
		"UPDATE shipments SET state = 'delivered' WHERE tenant_id = $1",
		"UPDATE shipment_events SET applied_at = now() WHERE tenant_id = $1",
		"DELETE FROM shipping_connections WHERE tenant_id = $1",
	} {
		_, err := platform.ExecContext(t.Context(), query, w.a.String())
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || (pgErr.Code != "42501" && pgErr.Code != "25006") {
			t.Errorf("%q as encomendo_platform: err = %v, want refused", query, err)
		}
	}
}

// TestAuditLog_NoTokens: a connection made, refreshed, marked to reconnect
// and reconnected is audited without its tokens or the id of the key that
// sealed them (audit_row drops *_ciphertext and *_key_id; section 11, M5),
// and a refresh alone is no entry. The same holds for the Asaas key's id.
func TestAuditLog_NoTokens(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	before := auditedConnections(t, w)
	refresh := `access_token_ciphertext = gen_random_bytes(60), refresh_token_ciphertext = gen_random_bytes(60),
		token_key_id = 'k2', access_expires_at = now() + interval '30 days', refresh_expires_at = now() + interval '45 days',
		refreshed_at = now(), version = version + 1, updated_at = now()`
	for _, stmt := range []string{
		`DELETE FROM shipping_connections`,
		m11Tables[1].insertQuery(w),
		`UPDATE shipping_connections SET ` + refresh,
		`UPDATE shipping_connections SET state = 'needs_reconnect', version = version + 1`,
		`UPDATE shipping_connections SET state = 'connected', account_email = 'loja@exemplo.com.br', connected_at = now(),
			` + refresh,
	} {
		if err := inScopeCommit(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt, argsFor(stmt, w)...)
			return err
		}); err != nil {
			t.Fatalf("%q as store A's owner: %v", stmt, err)
		}
	}
	if got := auditedConnections(t, w); got != before+4 {
		t.Errorf("audit rows of the connection = %d, want %d (delete, insert, needs reconnect, reconnect; no refresh)",
			got, before+4)
	}
	newAsaasAccount(t, w.a, "approved")
	var leaked int
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT count(*) FROM audit_log a,
		jsonb_object_keys(coalesce(a.old_row, '{}') || coalesce(a.new_row, '{}')) k
		WHERE a.tenant_id = $1 AND (k LIKE '%\_ciphertext' OR k LIKE '%\_key\_id' OR k LIKE '%\_hash')`,
		w.a.String()).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Errorf("%d audit fields of store A hold a ciphertext, a key id or a hash", leaked)
	}
}

func (tt tenantTable) insertQuery(w world) string {
	query, _ := tt.insert(w, w.a)
	return query
}

func argsFor(stmt string, w world) []any {
	if strings.Contains(stmt, "$1") {
		return []any{w.a.String()}
	}
	return nil
}

func auditedConnections(t *testing.T, w world) int {
	t.Helper()
	n, err := strconv.Atoi(pick(t, `SELECT count(*) FROM audit_log WHERE tenant_id = $1
		AND table_name = 'shipping_connections'`, w.a.String()))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// TestCEPStates_MatchesSQL keeps cep_uf, the SQL a UF rule matches on in
// store_shipping_choice_ok, equal to domain/shipping's table (section 11,
// H1): both edges of every range and the CEPs just outside them, and a
// sweep of the whole CEP space, get the same UF (or none) from both.
func TestCEPStates_MatchesSQL(t *testing.T) {
	t.Parallel()
	var probes []string
	for _, r := range shipping.CEPStates() {
		from, _ := strconv.Atoi(r.From)
		to, _ := strconv.Atoi(r.To)
		for _, n := range []int{from - 1, from, to, to + 1} {
			if n >= 0 && n <= 99_999_999 {
				probes = append(probes, fmt.Sprintf("%08d", n))
			}
		}
	}
	for n := 0; n <= 99_999_999; n += 9_973 {
		probes = append(probes, fmt.Sprintf("%08d", n))
	}
	probes = append(probes, "1234567", "abcdefgh", "")
	rows, err := env.Seeder(t).DB().QueryContext(t.Context(),
		`SELECT c, coalesce(cep_uf(c::char(8)), '') FROM unnest($1::text[]) AS c`, probes)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	checked := 0
	for rows.Next() {
		var cep, uf string
		if err := rows.Scan(&cep, &uf); err != nil {
			t.Fatal(err)
		}
		if want := shipping.StateOfCEP(cep); uf != want {
			t.Errorf("cep_uf(%q) = %q, domain/shipping says %q", cep, uf, want)
		}
		checked++
	}
	if err := rows.Err(); err != nil || checked != len(probes) {
		t.Fatalf("checked %d of %d CEPs (err %v)", checked, len(probes), err)
	}
}

// TestShippingSettings_OriginDocument: the origin's document is a CPF of 11
// digits or a CNPJ of 14 characters, alphanumeric since July 2026 (twelve
// digits or upper-case letters, two check digits); the kind follows the
// length. Written as store A's owner, through RLS and the column grants.
func TestShippingSettings_OriginDocument(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, c := range []struct {
		kind, document string
		ok             bool
	}{
		{"cpf", "12345678909", true},
		{"cnpj", "11222333000181", true},
		{"cnpj", "12ABC34501DE35", true},
		{"cnpj", "12abc34501de35", false},
		{"cnpj", "12ABC34501DE3X", false},
		{"cpf", "1234567890A", false},
		{"cpf", "11222333000181", false},
		{"cnpj", "12345678909", false},
	} {
		err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE shipping_settings SET origin_name = 'Oficina', origin_document_kind = $1,
				origin_document = $2, origin_phone = '92991234567', origin_email = 'loja@exemplo.com.br',
				origin_postal_code = '69057000', origin_street = 'Rua A', origin_number = '10', origin_district = 'Centro',
				origin_city = 'Manaus', origin_state = 'AM'`, c.kind, c.document)
			return err
		})
		if got := err == nil; got != c.ok || (!c.ok && sqlState(err) != "23514") {
			t.Errorf("origin %s %q: err = %v, want accepted %v (or a CHECK)", c.kind, c.document, err, c.ok)
		}
	}
}

// TestShipmentEvents_OnlyTheSystemWrites: a staff scope reads its store's
// tracking events but neither records one nor applies one; the worker's
// system scope does both (security review of 11.4, L-c).
func TestShipmentEvents_OnlyTheSystemWrites(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	insert := `INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source)
		SELECT tenant_id, gen_random_uuid(), id, 'delivered', now(), 'poll' FROM shipments LIMIT 1`
	apply := `UPDATE shipment_events SET applied_at = now()`
	for name, c := range map[string]struct {
		scope  appshared.Scope
		writes bool
	}{"staff": {storeA(w), false}, "system": {systemScope(w), true}} {
		err := inScope(t, app, c.scope, func(ctx context.Context, tx *sql.Tx) error {
			if n, err := count(ctx, tx, `SELECT count(*) FROM shipment_events`); err != nil || n == 0 {
				t.Errorf("events as the %s: %d (err %v), want store A's", name, n, err)
			}
			_, err := tx.ExecContext(ctx, insert)
			return err
		})
		if c.writes != (err == nil) || (!c.writes && !refused(err)) {
			t.Errorf("an event recorded as the %s: err = %v, want allowed %v", name, err, c.writes)
		}
		err = inScope(t, app, c.scope, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, apply)
			if n, _ := rowsOf(res); err == nil && (n != 0) != c.writes {
				t.Errorf("events applied as the %s: %d rows, want some %v", name, n, c.writes)
			}
			return err
		})
		if err != nil {
			t.Errorf("apply as the %s: %v", name, err)
		}
	}
}

// TestShipmentEvents_OnlyPendingAreDropped: the worker drops a pending event
// Melhor Envio contradicted (Events.Drop); staff never delete one, and an
// applied event, which a client may have read, is deleted by no one.
func TestShipmentEvents_OnlyPendingAreDropped(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	// drop deletes the matching events of the scope after the system has
	// recorded one applied event of store A, and reports how many went.
	drop := func(scope appshared.Scope, where string) int64 {
		var n int64
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			if scope.System && scope.TenantID == w.a {
				if _, err := tx.ExecContext(ctx, `INSERT INTO shipment_events (tenant_id, id, shipment_id, kind, occurred_at, source, applied_at)
					SELECT tenant_id, gen_random_uuid(), shipment_id, 'delivered', now(), 'poll', now()
					FROM shipment_events LIMIT 1`); err != nil {
					return err
				}
			}
			res, err := tx.ExecContext(ctx, `DELETE FROM shipment_events WHERE `+where)
			if err != nil {
				return err
			}
			n, _ = rowsOf(res)
			return nil
		})
		if err != nil {
			t.Fatalf("delete as %+v: %v", scope, err)
		}
		return n
	}
	if n := drop(storeA(w), "applied_at IS NULL"); n != 0 {
		t.Errorf("staff deleted %d pending events, want none", n)
	}
	if n := drop(systemScope(w), "applied_at IS NOT NULL"); n != 0 {
		t.Errorf("the system deleted %d applied events, want none", n)
	}
	if n := drop(systemScope(w), "applied_at IS NULL"); n == 0 {
		t.Error("the system could not drop a pending event")
	}
	if n := drop(appshared.Scope{TenantID: w.b, System: true}, "tenant_id = '"+w.a.String()+"'"); n != 0 {
		t.Errorf("store B's system scope deleted %d of store A's events", n)
	}
}
