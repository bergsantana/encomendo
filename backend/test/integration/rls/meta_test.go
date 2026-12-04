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

// cteAd is a page ad of the store in $1, as a draft: the parent of an
// ad_results row.
const cteAd = `ad AS (INSERT INTO ads (tenant_id, id, kind, name, text, target_kind, photo_source, status,
	daily_budget_cents, area_city_key, area_city_name, area_radius_km, starts_on, created_by)
	VALUES ($1::uuid, gen_random_uuid(), 'traffic', 'Anúncio', 'Texto', 'page', 'store_cover', 'draft', 2000,
	'2673660', 'Campinas', 10, current_date, gen_random_uuid()) RETURNING tenant_id, id)`

// metaTables are the tables of 0034_meta_connections and 0035_ads (ADR
// 0043): the store's Meta connection, its ads and their results, under
// system_or_staff and fenced off from the store page.
var metaTables = []tenantTable{
	{
		// "Desconectar" deletes the row.
		name: "meta_connections", column: "tenant_id", grants: "siud", set: "state = 'needs_reconnect'", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`INSERT INTO meta_connections (tenant_id, state, business_id, token_ciphertext, token_key_id,
			connected_by, connected_at)
			VALUES ($1::uuid, 'choosing', '4242', gen_random_bytes(60), 'k1', gen_random_uuid(), now())`),
	},
	{
		// "Excluir rascunho" deletes a draft.
		name: "ads", column: "tenant_id", grants: "siud", set: "daily_budget_cents = 3000", seeded: true,
		systemOrStaff: true,
		insert:        insertSQL(`WITH ` + cteAd + ` SELECT 1`),
	},
	{
		name: "ad_results", column: "tenant_id", grants: "siu", set: "clicks = 7", seeded: true,
		systemOrStaff: true,
		insert: insertSQL(`WITH ` + cteAd + `
			INSERT INTO ad_results (tenant_id, ad_id, day, spend_cents, fetched_at)
			SELECT tenant_id, id, current_date, 150, now() FROM ad`),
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
// table but the worker's store list, which reads the store and the state
// (0035), and the Meta webhook's function, which reads the store and the
// Page (0037): no store function, no webhook function and no list reads a
// token.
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
	others := tableNames(t, db, `SELECT DISTINCT grantee || ' ' || privilege_type || ' ' || column_name
		FROM information_schema.column_privileges
		WHERE table_name = 'meta_connections' AND grantee NOT IN ('encomendo_app', 'encomendo_owner') ORDER BY 1`)
	// 0038: store_measures_ads reads the store's state and whether it has a
	// dataset, never a token.
	want := []string{"encomendo_meta_fn SELECT page_id", "encomendo_meta_fn SELECT tenant_id",
		"encomendo_platform SELECT state", "encomendo_platform SELECT tenant_id",
		"encomendo_store_fn SELECT dataset_id", "encomendo_store_fn SELECT state", "encomendo_store_fn SELECT tenant_id"}
	if !slices.Equal(others, want) {
		t.Errorf("other roles hold grants on meta_connections: %v, want %v", others, want)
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

// TestAds_TargetIsAnItemOrKitOfTheStore: an ad's item or kit must be the
// store's own; another store's id, or one that is no item at all, is
// refused by ads_target_of_store, whatever the app sends.
func TestAds_TargetIsAnItemOrKitOfTheStore(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	insert := func(scope appshared.Scope, kind, target string) error {
		return inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, `INSERT INTO ads (tenant_id, id, kind, name, text, target_kind, target_id,
				photo_source, status, daily_budget_cents, area_city_key, area_city_name, area_radius_km, starts_on, created_by)
				VALUES ($1::uuid, gen_random_uuid(), 'traffic', 'A', 'T', $2, $3::uuid, 'store_cover', 'draft', 2000, '1',
				'Campinas', 10, current_date, $4::uuid)`, scope.TenantID.String(), kind, target, scope.UserID.String())
			return err
		})
	}
	var itemA, kitB string
	db := env.Seeder(t).DB()
	if err := db.QueryRowContext(t.Context(), `SELECT id::text FROM items WHERE tenant_id = $1 LIMIT 1`, w.a.String()).Scan(&itemA); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), `SELECT id::text FROM kits WHERE tenant_id = $1 LIMIT 1`, w.b.String()).Scan(&kitB); err != nil {
		t.Fatal(err)
	}
	staffA := appshared.Scope{TenantID: w.a, UserID: w.ownerA}
	if err := insert(staffA, "item", itemA); err != nil {
		t.Errorf("the store's own item: %v", err)
	}
	if err := insert(staffA, "kit", kitB); err == nil {
		t.Error("another store's kit was accepted")
	}
	if err := insert(staffA, "kit", itemA); err == nil {
		t.Error("an item as a kit was accepted")
	}
}

// TestAds_PlatformListReadsStatusOnly: the worker's store list reads the
// status and end time of ads and the state of the connection, and nothing
// else of either (0035).
func TestAds_PlatformListReadsStatusOnly(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	for table, want := range map[string][]string{
		"ads": {"ended_at", "status", "tenant_id"}, "ad_results": nil, "meta_connections": {"state", "tenant_id"},
	} {
		got := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
			WHERE table_name = $1 AND grantee = 'encomendo_platform' AND privilege_type = 'SELECT' ORDER BY 1`, table)
		if !slices.Equal(got, want) {
			t.Errorf("platform reads %v of %s, want %v", got, table, want)
		}
	}
	w := seed(t)
	platform := env.Open(t, pgtest.Platform)
	var seen, stored int
	if err := platform.QueryRowContext(t.Context(), `SELECT count(*) FROM ads WHERE tenant_id IN ($1, $2)`,
		w.a.String(), w.b.String()).Scan(&seen); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), `SELECT count(*) FROM ads WHERE tenant_id IN ($1, $2)`,
		w.a.String(), w.b.String()).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if seen != stored || seen == 0 {
		t.Errorf("platform counts %d ads of A and B, want %d", seen, stored)
	}
}

// TestAds_AuditLeavesTheWorkersWritesOut: the worker's results, the send's
// lease and Meta's ids are no entry; a budget change is one.
func TestAds_AuditLeavesTheWorkersWritesOut(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	staff := appshared.Scope{TenantID: w.a, UserID: w.ownerA}
	// inScope rolls back, so the audit rows are read in the same transaction.
	err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
		const one = `id = (SELECT id FROM ads ORDER BY id LIMIT 1)`
		if _, err := tx.ExecContext(ctx, `UPDATE ads SET total_clicks = 9, results_fetched_at = now(),
			submitting_since = now(), meta_campaign_id = '123' WHERE `+one); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE ads SET daily_budget_cents = 4100 WHERE `+one); err != nil {
			return err
		}
		var updates int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM audit_log
			WHERE table_name = 'ads' AND action = 'update' AND actor_user_id = $1`, w.ownerA.String()).Scan(&updates); err != nil {
			return err
		}
		if updates != 1 {
			t.Errorf("audit: %d updates, want 1 (the budget only)", updates)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestAds_OnlyADraftIsDeleted: the database keeps every ad past draft,
// whatever the app sends (0035's drafts_only).
func TestAds_OnlyADraftIsDeleted(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	staff := appshared.Scope{TenantID: w.a, UserID: w.ownerA}
	err := inScope(t, app, staff, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE ads SET status = 'in_review', meta_campaign_id = '1', meta_adset_id = '2',
			meta_creative_id = '3', meta_ad_id = '4' || floor(random() * 1e9)::bigint`); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM ads`)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 0 {
			t.Errorf("deleted %d ads past draft, want 0", n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
