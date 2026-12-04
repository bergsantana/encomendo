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

// metaTables are the tables of 0034_meta_connections (ADR 0043): the
// store's Meta connection, under system_or_staff and fenced off from the
// store page.
var metaTables = []tenantTable{
	{
		// "Desconectar" deletes the row.
		name: "meta_connections", column: "tenant_id", grants: "siud", set: "state = 'needs_reconnect'", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`INSERT INTO meta_connections (tenant_id, state, business_id, token_ciphertext, token_key_id,
			connected_by, connected_at)
			VALUES ($1::uuid, 'choosing', '4242', gen_random_bytes(60), 'k1', gen_random_uuid(), now())`),
	},
}

// TestMetaTables_NoScopeWithoutAUserOrTheSystem: the sixth case of the
// skill (ADR 0024), and the invitation's scope too: a store page scope and a
// tenant with no user read no Meta connection and write none, though store
// A's row exists (rule 7: the store page never reaches a token).
func TestMetaTables_NoScopeWithoutAUserOrTheSystem(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	for _, tt := range metaTables {
		for name, scope := range map[string]appshared.Scope{"store page": storePage(w), "invitation": noUser(w)} {
			expectShut(t, app, w, tt, name, scope)
		}
	}
}

// TestMetaConnections_TheSystemReadsItsOwnStoreOnly: the worker of the later
// phases reads the token in the store's own system scope, and never another
// store's.
func TestMetaConnections_TheSystemReadsItsOwnStoreOnly(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	err := inScope(t, app, systemScope(w), func(ctx context.Context, tx *sql.Tx) error {
		got, err := ids(ctx, tx, `SELECT tenant_id::text FROM meta_connections`)
		if err == nil && !slices.Equal(got, sorted(w.a)) {
			t.Errorf("the system scope of A reads %v, want A only", got)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestMetaConnections_ColumnGrants: encomendo_app never rewrites the store
// or the creation time of a row, and no other role holds any grant on the
// table: no store function, no webhook function and no platform list reads
// a token.
func TestMetaConnections_ColumnGrants(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	updatable := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
		WHERE table_name = 'meta_connections' AND grantee = 'encomendo_app' AND privilege_type = 'UPDATE'`)
	for _, column := range []string{"tenant_id", "created_at"} {
		if slices.Contains(updatable, column) {
			t.Errorf("encomendo_app may update meta_connections.%s", column)
		}
	}
	others := tableNames(t, db, `SELECT DISTINCT grantee || ' ' || privilege_type FROM information_schema.column_privileges
		WHERE table_name = 'meta_connections' AND grantee NOT IN ('encomendo_app', 'encomendo_owner')`)
	if len(others) != 0 {
		t.Errorf("other roles hold grants on meta_connections: %v", others)
	}
}

// TestMetaConnections_NoTokenInTheAuditLog: a connection, a pick and a
// token change are audited without the ciphertext or the key id, and a
// change of the token alone is no entry (ADR 0034, ADR 0043).
func TestMetaConnections_NoTokenInTheAuditLog(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	staff := appshared.Scope{TenantID: w.a, UserID: w.ownerA}
	// inScope rolls back, so the audit rows are read in the same transaction.
	err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE meta_connections SET token_ciphertext = gen_random_bytes(70),
			token_key_id = 'k2', token_expires_at = now() + interval '60 days'`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE meta_connections SET state = 'connected', page_id = '1', page_name = 'Página',
			ad_account_id = 'act_2', ad_account_name = 'Conta', ad_account_currency = 'BRL', dataset_id = '3', dataset_name = 'Dados'`); err != nil {
			return err
		}
		var updates, leaked int
		if err := tx.QueryRowContext(ctx, `SELECT
			count(*) FILTER (WHERE action = 'update'),
			count(*) FILTER (WHERE new_row ? 'token_ciphertext' OR old_row ? 'token_ciphertext'
				OR new_row ? 'token_key_id' OR old_row ? 'token_key_id')
			FROM audit_log WHERE table_name = 'meta_connections' AND actor_user_id = $1`, w.ownerA.String()).Scan(&updates, &leaked); err != nil {
			return err
		}
		if updates != 1 || leaked != 0 {
			t.Errorf("audit: %d updates (want 1, the pick only), %d rows with the token or its key (want 0)", updates, leaked)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestMetaConnections_ChoiceIsWholeAndInReais: the table refuses a pick
// without its siblings, a connected row without picks, a choosing row with
// picks and an ad account in another currency, whatever the app sends.
func TestMetaConnections_ChoiceIsWholeAndInReais(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	staff := appshared.Scope{TenantID: w.a, UserID: w.ownerA}
	for name, set := range map[string]string{
		"a Page alone":          `page_id = '1', page_name = 'Página'`,
		"connected, no picks":   `state = 'connected'`,
		"an ad account in USD":  `state = 'connected', page_id = '1', page_name = 'P', ad_account_id = 'act_2', ad_account_name = 'C', ad_account_currency = 'USD', dataset_id = '3', dataset_name = 'D'`,
		"an ad account no act_": `state = 'connected', page_id = '1', page_name = 'P', ad_account_id = '2', ad_account_name = 'C', ad_account_currency = 'BRL', dataset_id = '3', dataset_name = 'D'`,
	} {
		err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `UPDATE meta_connections SET `+set)
			return err
		})
		if err == nil {
			t.Errorf("%s: the update was accepted", name)
		}
	}
}
