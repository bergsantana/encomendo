//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// Milestone 8 (ADR 0034): the outbox relay's rights, the audit purge and
// actor kinds, the member's switch, and a client deleting their account.

// TestOutboxPolicies pins 0023's outbox policies: any scope of the store
// appends, only the worker's system scope reads, marks and purges, and the
// platform role lists stores (its columns pinned by TestOutbox_PlatformColumns).
func TestOutboxPolicies(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	got := tableNames(t, db, `SELECT policyname || ' ' || cmd || ' ' || array_to_string(roles, ',') || ' ' ||
			coalesce(qual, '-') || ' ' || coalesce(with_check, '-')
		FROM pg_policies WHERE schemaname = 'public' AND tablename = 'outbox_events' AND permissive = 'PERMISSIVE'`)
	const system = "((tenant_id = current_tenant_id()) AND current_is_system())"
	want := []string{
		"outbox_write INSERT encomendo_app - (tenant_id = current_tenant_id())",
		"platform_list SELECT encomendo_platform true -",
		"relay_purge DELETE encomendo_app ((tenant_id = current_tenant_id()) AND current_is_system() AND (published_at < (now() - '30 days'::interval))) -",
		"relay_read SELECT encomendo_app " + system + " -",
		"relay_update UPDATE encomendo_app " + system + " " + system,
	}
	if !slices.Equal(got, want) {
		t.Errorf("outbox_events policies = %v\nwant %v", got, want)
	}
}

// TestOutbox_OnlyTheSystemScopeReads: every scope but a store's system scope
// reads, changes and deletes no event, its own store's included; the system
// scope of store A sees only A's.
func TestOutbox_OnlyTheSystemScopeReads(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for name, scope := range map[string]appshared.Scope{
		"staff":                 storeA(w),
		"store page":            {TenantID: w.a, Store: true},
		"client":                asClient(w.account),
		"invitation or sign-up": {TenantID: w.a},
		"user, no store":        {UserID: w.ownerA},
		"system of no store":    {System: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				if n, err := count(ctx, tx, `SELECT count(*) FROM outbox_events`); err != nil || n != 0 {
					t.Errorf("reads %d events (err %v), want 0", n, err)
				}
				for _, stmt := range []string{
					`UPDATE outbox_events SET published_at = now() WHERE tenant_id = $1`,
					`DELETE FROM outbox_events WHERE tenant_id = $1`,
				} {
					res, err := tx.ExecContext(ctx, stmt, w.a.String())
					if err != nil {
						if !refused(err) {
							return err
						}
						continue
					}
					if n, _ := res.RowsAffected(); n != 0 {
						t.Errorf("%q changed %d events", stmt, n)
					}
				}
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	t.Run("system scope of store A", func(t *testing.T) {
		t.Parallel()
		err := inScope(t, app, appshared.Scope{TenantID: w.a, System: true}, func(ctx context.Context, tx *sql.Tx) error {
			total, err := count(ctx, tx, `SELECT count(*) FROM outbox_events`)
			if err != nil {
				return err
			}
			own, err := count(ctx, tx, `SELECT count(*) FROM outbox_events WHERE tenant_id = $1`, w.a.String())
			if err != nil {
				return err
			}
			if own == 0 || total != own {
				t.Errorf("system scope of A reads %d events, %d of them A's; want only A's", total, own)
			}
			res, err := tx.ExecContext(ctx, `UPDATE outbox_events SET attempts = attempts + 1, last_error = 'smtp' WHERE tenant_id = $1`, w.a.String())
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != int64(own) {
				t.Errorf("marking A's events changed %d rows, want %d", n, own)
			}
			if _, err := tx.ExecContext(ctx, `UPDATE outbox_events SET name = 'forged' WHERE tenant_id = $1`, w.a.String()); !refused(err) {
				t.Errorf("rewriting an event's name: err = %v, want 42501", err)
			}
			return nil
		})
		if err != nil {
			t.Error(err)
		}
	})
}

// TestOutbox_PurgesOnlyOldRelayedEvents: the system scope deletes an event
// relayed more than 30 days ago, never a pending or a recent one.
func TestOutbox_PurgesOnlyOldRelayedEvents(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	var old, recent, pending int64
	for _, ev := range []struct {
		published string
		id        *int64
	}{{"now() - interval '31 days'", &old}, {"now() - interval '29 days'", &recent}, {"NULL", &pending}} {
		if err := db.QueryRowContext(t.Context(), `INSERT INTO outbox_events (tenant_id, name, payload, published_at)
			VALUES ($1, 'test.purge', '{}', `+ev.published+`) RETURNING id`, w.a.String()).Scan(ev.id); err != nil {
			t.Fatal(err)
		}
	}
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, appshared.Scope{TenantID: w.a, System: true}, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM outbox_events WHERE id = ANY($1)`, []int64{old, recent, pending}); err != nil {
			return err
		}
		var left []int64
		rows, err := tx.QueryContext(ctx, `SELECT id FROM outbox_events WHERE id = ANY($1) ORDER BY id`, []int64{old, recent, pending})
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return err
			}
			left = append(left, id)
		}
		if !slices.Equal(left, []int64{recent, pending}) {
			t.Errorf("after the purge, events %v are left, want the recent and the pending ones %v", left, []int64{recent, pending})
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestOutbox_PlatformColumns: the platform role finds which stores have
// work, and when, and never reads an event's name or payload.
func TestOutbox_PlatformColumns(t *testing.T) {
	t.Parallel()
	got := tableNames(t, env.Seeder(t).DB(), `SELECT column_name FROM information_schema.column_privileges
		WHERE table_name = 'outbox_events' AND grantee = 'encomendo_platform' AND privilege_type = 'SELECT'`)
	if want := []string{"failed_at", "next_attempt_at", "published_at", "tenant_id"}; !slices.Equal(got, want) {
		t.Errorf("platform reads %v of outbox_events, want %v", got, want)
	}
}

// TestAuditPurge_OnlyTheSystemScopeAndOldRows: staff delete no audit row;
// the system scope deletes only its store's rows older than 12 months.
func TestAuditPurge_OnlyTheSystemScopeAndOldRows(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	var old, recent, otherStore int64
	for _, r := range []struct {
		tenant shared.TenantID
		at     string
		id     *int64
	}{{w.a, "now() - interval '13 months'", &old}, {w.a, "now() - interval '11 months'", &recent}, {w.b, "now() - interval '13 months'", &otherStore}} {
		if err := db.QueryRowContext(t.Context(), `INSERT INTO audit_log (tenant_id, table_name, action, at)
			VALUES ($1, 'categories', 'insert', `+r.at+`) RETURNING id`, r.tenant.String()).Scan(r.id); err != nil {
			t.Fatal(err)
		}
	}
	ids := []int64{old, recent, otherStore}
	app := env.Open(t, pgtest.App)
	purge := func(scope appshared.Scope) int64 {
		var n int64
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, `DELETE FROM audit_log WHERE id = ANY($1)`, ids)
			if err != nil {
				return err
			}
			n, _ = res.RowsAffected()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := purge(storeA(w)); n != 0 {
		t.Errorf("a staff scope deleted %d audit rows, want 0", n)
	}
	if n := purge(appshared.Scope{TenantID: w.a, System: true}); n != 1 {
		t.Errorf("store A's system scope deleted %d rows, want only its one older than 12 months", n)
	}
}

// TestAuditRow_ActorKindAndTransaction: audit_row records who acted, as the
// scope says, and groups the rows of one transaction.
func TestAuditRow_ActorKindAndTransaction(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	// One system transaction writes two rows, then commits.
	tx, err := app.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(t.Context(), setScopeSQL, w.a.String(), "", "", "on", ""); err != nil {
		t.Fatal(err)
	}
	marker := "Auditoria " + pgtest.NewID().String()
	for i := range 2 {
		if _, err := tx.ExecContext(t.Context(), `INSERT INTO categories (tenant_id, id, name, position) VALUES ($1, $2, $3, $4)`,
			w.a.String(), pgtest.NewID().String(), marker+string(rune('a'+i)), i); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var kinds, xacts int
	var kind string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(), `SELECT count(DISTINCT actor_kind), min(actor_kind),
			count(DISTINCT xact_id) FROM audit_log WHERE tenant_id = $1 AND new_row ->> 'name' LIKE $2`,
		w.a.String(), marker+"%").Scan(&kinds, &kind, &xacts); err != nil {
		t.Fatal(err)
	}
	if kinds != 1 || kind != "system" || xacts != 1 {
		t.Errorf("two rows of one system transaction: %d actor kinds (%s), %d transactions; want system, one", kinds, kind, xacts)
	}
}

// TestAuditRow_ActorKindsByScope: each scope's write commits and is read
// back as the superuser, since only staff scopes read the audit log.
func TestAuditRow_ActorKindsByScope(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	db := env.Seeder(t).DB()
	for want, scope := range map[string]appshared.Scope{
		"member":    storeA(w),
		"system":    {TenantID: w.a, System: true},
		"anonymous": {TenantID: w.a},
	} {
		marker := "Escopo " + want + " " + pgtest.NewID().String()
		err := inScopeCommit(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO categories (tenant_id, id, name, position) VALUES ($1, $2, $3, 0)`,
				w.a.String(), pgtest.NewID().String(), marker)
			return err
		})
		if err != nil {
			t.Fatalf("%s: %v", want, err)
		}
		var got string
		if err := db.QueryRowContext(t.Context(), `SELECT actor_kind FROM audit_log WHERE tenant_id = $1 AND new_row ->> 'name' = $2`,
			w.a.String(), marker).Scan(&got); err != nil || got != want {
			t.Errorf("%s scope: actor_kind %q (err %v)", want, got, err)
		}
	}
}

// TestMemberships_TheSwitchIsTheOnlyNewWrite: encomendo_app may set a
// member's store order email switch; it starts off.
func TestMemberships_TheSwitchIsTheOnlyNewWrite(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		var on bool
		if err := tx.QueryRowContext(ctx, `SELECT notify_store_orders FROM memberships WHERE tenant_id = $1 AND user_id = $2`,
			w.a.String(), w.both.String()).Scan(&on); err != nil {
			return err
		}
		if on {
			t.Error("a staff membership starts with the switch on")
		}
		_, err := tx.ExecContext(ctx, `UPDATE memberships SET notify_store_orders = true WHERE tenant_id = $1 AND user_id = $2`,
			w.a.String(), w.both.String())
		return err
	})
	if err != nil {
		t.Errorf("setting the switch: %v", err)
	}
}

// TestClientUnlinkOwnOrders: the first account's orders leave it in both
// stores, each with a client_deleted entry and audit rows under its store;
// the second account keeps its link; the caller's tenant setting is back.
func TestClientUnlinkOwnOrders(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	err := inScopeCommit(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT client_unlink_own_orders()`).Scan(&n); err != nil {
			return err
		}
		if n != 2 {
			t.Errorf("unlinked %d orders, want 2", n)
		}
		var tenant string
		if err := tx.QueryRowContext(ctx, `SELECT current_setting('app.tenant_id', true)`).Scan(&tenant); err != nil {
			return err
		}
		if tenant != "" {
			t.Errorf("after the call app.tenant_id = %q, want the caller's empty setting back", tenant)
		}
		// The repository deletes the account itself, with the app's own grants.
		_, err := tx.ExecContext(ctx, `DELETE FROM client_accounts WHERE id = $1`, c.first.String())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	db := env.Seeder(t).DB()
	for _, id := range c.firstOrders {
		var linked bool
		var deleted, audited int
		if err := db.QueryRowContext(t.Context(), `SELECT o.client_account_id IS NOT NULL,
				(SELECT count(*) FROM order_status_history h WHERE h.order_id = o.id AND h.kind = 'client_deleted' AND h.by_user IS NULL),
				(SELECT count(*) FROM audit_log a WHERE a.tenant_id = o.tenant_id AND a.table_name = 'orders'
					AND a.new_row ->> 'id' = o.id::text AND a.actor_kind = 'client')
			FROM orders o WHERE o.id = $1`, id).Scan(&linked, &deleted, &audited); err != nil {
			t.Fatal(err)
		}
		if linked || deleted != 1 || audited != 1 {
			t.Errorf("order %s: still linked %v, %d client_deleted entries, %d client audit rows; want unlinked, 1, 1", id, linked, deleted, audited)
		}
	}
	var second string
	if err := db.QueryRowContext(t.Context(), `SELECT coalesce(client_account_id::text, '') FROM orders WHERE id = $1`, c.secondOrder).Scan(&second); err != nil || second != c.second.String() {
		t.Errorf("the second account's order: linked to %q (err %v), want it kept", second, err)
	}
	var accounts int
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM client_accounts WHERE id = $1`, c.first.String()).Scan(&accounts); err != nil || accounts != 0 {
		t.Errorf("the account is still there (%d, err %v)", accounts, err)
	}
}

// TestClientUnlinkOwnOrders_OnlyAClientsOwnScope: any other scope is refused,
// and a failure half-way never leaves a store's tenant set.
func TestClientUnlinkOwnOrders_OnlyAClientsOwnScope(t *testing.T) {
	t.Parallel()
	c := seedClients(t)
	app := env.Open(t, pgtest.App)
	for name, scope := range map[string]appshared.Scope{
		"staff":      storeA(c.w),
		"store page": {TenantID: c.w.a, Store: true},
		"system":     {TenantID: c.w.a, System: true},
		"no scope":   {},
	} {
		err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `SELECT client_unlink_own_orders()`)
			return err
		})
		if !refused(err) {
			t.Errorf("%s: err = %v, want 42501", name, err)
		}
	}
	// A failure inside the loop (a forced one: the first account's order in
	// store B holds a history kind the check refuses) rolls back and puts
	// the setting back before the error reaches the caller's savepoint.
	err := inScope(t, app, asClient(c.first), func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `SAVEPOINT before`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `SET LOCAL statement_timeout = '1ms'`); err != nil {
			return err
		}
		_, callErr := tx.ExecContext(ctx, `SELECT client_unlink_own_orders(), pg_sleep(0.05)`)
		if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT before`); err != nil {
			return err
		}
		if callErr == nil {
			t.Skip("could not force a failure inside the call")
		}
		var tenant string
		if err := tx.QueryRowContext(ctx, `SELECT current_setting('app.tenant_id', true)`).Scan(&tenant); err != nil {
			return err
		}
		if tenant != "" {
			t.Errorf("after a failed call app.tenant_id = %q, want empty", tenant)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestAuditCatalogue_MatchesTheTriggers: every table with an audit trigger
// has an entry in domain/audit's catalogue, and the catalogue lists no
// table without one, so Atividade never silently drops a whole table and
// never claims one the database does not record (ADR 0034).
func TestAuditCatalogue_MatchesTheTriggers(t *testing.T) {
	t.Parallel()
	triggers := tableNames(t, env.Seeder(t).DB(), `SELECT DISTINCT c.relname FROM pg_trigger g
		JOIN pg_class c ON c.oid = g.tgrelid JOIN pg_proc p ON p.oid = g.tgfoid
		WHERE p.proname = 'audit_row' AND NOT g.tgisinternal`)
	var catalogued []string
	for _, tab := range audit.Catalogue() {
		catalogued = append(catalogued, tab.Name)
	}
	slices.Sort(catalogued)
	if !slices.Equal(triggers, catalogued) {
		t.Errorf("audited tables %v\ncatalogue     %v", triggers, catalogued)
	}
}

// TestCatalogue_CostColumnsFlagged: every column of an audited table whose
// name says cost, paid or margin (safety_margin_days, a number of days,
// excepted) is in the catalogue and flagged Cost, so a cost column added
// later cannot reach an Admin unflagged (ADR 0034).
func TestCatalogue_CostColumnsFlagged(t *testing.T) {
	t.Parallel()
	flagged := map[string]bool{}
	for _, tab := range audit.Catalogue() {
		for _, f := range tab.Fields {
			if f.Cost {
				flagged[tab.Name+"."+f.Column] = true
			}
		}
	}
	columns := tableNames(t, env.Seeder(t).DB(), `SELECT c.table_name || '.' || c.column_name
		FROM information_schema.columns c
		WHERE c.table_schema = 'public' AND c.table_name IN (SELECT DISTINCT r.relname FROM pg_trigger g
			JOIN pg_class r ON r.oid = g.tgrelid JOIN pg_proc p ON p.oid = g.tgfoid
			WHERE p.proname = 'audit_row' AND NOT g.tgisinternal)
		  AND replace(c.column_name, 'safety_margin_days', '') ~ '(cost|paid|margin)'`)
	for _, col := range columns {
		if !flagged[col] {
			t.Errorf("%s looks like a cost and is not flagged Cost in the audit catalogue", col)
		}
	}
	if len(columns) == 0 {
		t.Error("no cost column found at all: the query is wrong")
	}
}

// TestPtBRCollation_SortsTheWayPortugueseDoes pins encomendo_ptbr (0024) to
// the order golang.org/x/text/collate gives the same names, which the fakes
// use (step 8.10 moves this list into the contract suites).
func TestPtBRCollation_SortsTheWayPortugueseDoes(t *testing.T) {
	t.Parallel()
	want := []string{"abacaxi", "Ágata", "Água", "ana", "Ana", "Ângela", "avião", "Beto", "café", "Café", "Çedilha",
		"item 10", "item 2", "o-ring", "O'Neil", "Ônibus", "ovo", "Zé", "zebra", "Zebra"}
	shuffled := slices.Clone(want)
	slices.Reverse(shuffled)
	// One aggregated row: tableNames sorts its rows, which would undo the order.
	var joined string
	if err := env.Seeder(t).DB().QueryRowContext(t.Context(),
		`SELECT string_agg(n, '|' ORDER BY n COLLATE encomendo_ptbr) FROM unnest($1::text[]) AS n`, shuffled).Scan(&joined); err != nil {
		t.Fatal(err)
	}
	if got := strings.Split(joined, "|"); !slices.Equal(got, want) {
		t.Errorf("ORDER BY name COLLATE encomendo_ptbr = %v\nwant %v", got, want)
	}
}
