//go:build integration

package rls_test

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// presentationColumns are the store style and hero columns of 0026 (ADR 0036).
var presentationColumns = []string{
	"cover_focal_x", "cover_focal_y", "hero_cta", "hero_text", "hero_title", "presentation_key",
}

// setPresentation writes every presentation column at once.
const setPresentation = `UPDATE storefronts SET presentation_key = 'motos_sport', hero_title = 'Peças para a sua moto',
	hero_text = 'Monte o seu kit', hero_cta = 'fit', cover_focal_x = 30, cover_focal_y = 70 WHERE tenant_id = $1`

// TestStorefronts_PresentationColumnGrants pins who reaches the columns of
// 0026 and 0027: encomendo_app updates them beside the columns of 0020, and no other
// role holds any privilege on them. The client views' owner,
// encomendo_store_fn, still reads exactly the columns of 0021 and 0022.
func TestStorefronts_PresentationColumnGrants(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()

	updates := tableNames(t, db, `SELECT column_name FROM information_schema.column_privileges
		WHERE table_name = 'storefronts' AND grantee = 'encomendo_app' AND privilege_type = 'UPDATE'`)
	wantUpdates := slices.Sorted(slices.Values(slices.Concat(presentationColumns, appearanceColumns, []string{
		"colour", "cover_key", "filter_attribute_id", "info", "logo_key", "pix_kind", "pix_receiver",
		"pix_value", "published_at", "sections", "updated_at", "version",
	})))
	if !slices.Equal(updates, wantUpdates) {
		t.Errorf("encomendo_app updates %v of storefronts,\nwant %v", updates, wantUpdates)
	}

	storeFn := tableNames(t, db, `SELECT privilege_type || ' ' || column_name FROM information_schema.column_privileges
		WHERE table_name = 'storefronts' AND grantee = 'encomendo_store_fn'`)
	wantStoreFn := []string{
		"SELECT footer_email", "SELECT info", "SELECT logo_key", "SELECT pix_kind", "SELECT pix_receiver", "SELECT pix_value", "SELECT tenant_id",
	}
	if !slices.Equal(storeFn, wantStoreFn) {
		t.Errorf("encomendo_store_fn holds %v on storefronts, want %v", storeFn, wantStoreFn)
	}

	// Table-wide grants show here once per column, so this also catches a
	// table grant to PUBLIC or to another role.
	holders := tableNames(t, db, `SELECT DISTINCT grantee || ' ' || privilege_type FROM information_schema.column_privileges
		WHERE table_name = 'storefronts' AND column_name = ANY($1)
		  AND grantee <> (SELECT tableowner FROM pg_tables WHERE schemaname = 'public' AND tablename = 'storefronts')`,
		presentationColumns)
	if want := []string{"encomendo_app INSERT", "encomendo_app SELECT", "encomendo_app UPDATE"}; !slices.Equal(holders, want) {
		t.Errorf("privileges on the presentation columns = %v, want %v", holders, want)
	}
}

// TestStorefronts_PresentationAsStaff is the positive case: a store's staff
// write the new columns on its own row, on the first save (an insert) and
// on later ones, so a policy or grant that refuses everything cannot pass
// the isolation cases below.
func TestStorefronts_PresentationAsStaff(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)

	err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, setPresentation, w.a.String())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Errorf("store A's owner updated %d of its storefront rows, want 1", n)
		}
		var key, cta string
		if err := tx.QueryRowContext(ctx, `SELECT presentation_key, hero_cta FROM storefronts WHERE tenant_id = $1`,
			w.a.String()).Scan(&key, &cta); err != nil {
			return err
		}
		if key != "motos_sport" || cta != "fit" {
			t.Errorf("read back key %q, cta %q; want motos_sport, fit", key, cta)
		}
		return nil
	})
	if err != nil {
		t.Errorf("update own presentation: %v", err)
	}

	fresh := shared.TenantID(pgtest.NewID())
	err = inScope(t, app, appshared.Scope{TenantID: fresh, UserID: w.ownerA}, func(ctx context.Context, tx *sql.Tx) error {
		create, args := tenantTables[0].insert(w, fresh)
		if _, err := tx.ExecContext(ctx, create, args...); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO storefronts (tenant_id, presentation_key, hero_title, hero_text, hero_cta,
			cover_focal_x, cover_focal_y) VALUES ($1, 'motos_cruiser_1', 'Custom', 'Kits prontos', 'kits', 0, 100)`, fresh.String())
		return err
	})
	if err != nil {
		t.Errorf("first save with a style and a hero: %v", err)
	}
}

// TestStorefronts_PresentationIsolation runs the isolation cases on the new
// columns: another store's staff, the store page scope (ADR 0033 fence) and
// every scope without a tenant change nothing, and an insert for another
// store is refused.
func TestStorefronts_PresentationIsolation(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	staffB := appshared.Scope{TenantID: w.b, UserID: w.ownerB}

	writes := []struct {
		name  string
		scope appshared.Scope
		query string
	}{
		{"store B's owner, every column", staffB, setPresentation},
		{"store B's owner, the key", staffB, `UPDATE storefronts SET presentation_key = 'motos_sport' WHERE tenant_id = $1`},
		{"store A's page, the key", storeOf(w.a), `UPDATE storefronts SET presentation_key = 'motos_sport' WHERE tenant_id = $1`},
		{"store A's page, the title", storeOf(w.a), `UPDATE storefronts SET hero_title = 'Invadida' WHERE tenant_id = $1`},
		{"no tenant", appshared.Scope{}, setPresentation},
		{"a user with no store", appshared.Scope{UserID: w.ownerA}, setPresentation},
		{"a client", appshared.Scope{ClientAccountID: w.account}, setPresentation},
	}
	for _, tc := range writes {
		t.Run("update as "+tc.name+" changes nothing", func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, tc.scope, func(ctx context.Context, tx *sql.Tx) error {
				res, err := tx.ExecContext(ctx, tc.query, w.a.String())
				if err != nil {
					return err
				}
				if n, _ := res.RowsAffected(); n != 0 {
					t.Errorf("changed %d of store A's rows", n)
				}
				return nil
			})
			if err != nil && !refused(err) {
				t.Errorf("err = %v, want none or 42501", err)
			}
		})
	}

	inserts := []struct {
		name  string
		scope appshared.Scope
	}{
		{"store B's owner", staffB},
		{"store A's page", storeOf(w.a)},
		{"no tenant", appshared.Scope{}},
	}
	for _, tc := range inserts {
		t.Run("insert for store A as "+tc.name+" is refused", func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, tc.scope, func(ctx context.Context, tx *sql.Tx) error {
				_, err := tx.ExecContext(ctx, `INSERT INTO storefronts (tenant_id, presentation_key, hero_title)
					VALUES ($1, 'motos_sport', 'Invadida')`, w.a.String())
				return err
			})
			if !refused(err) {
				t.Errorf("err = %v, want 42501", err)
			}
		})
	}
}

// TestStorefronts_PresentationReads runs the read cases on styled rows: the
// superuser writes a style and a hero on the rows of stores A, B and C, and
// each scope reads storefronts with no filter of its own, so a policy that
// let a styled row through would show here. Store A's page and staff read
// A's row only; a scope with no tenant reads none.
func TestStorefronts_PresentationReads(t *testing.T) {
	t.Parallel()
	w := seed(t)
	for _, tenant := range []shared.TenantID{w.a, w.b, w.c} {
		if _, err := env.Seeder(t).DB().ExecContext(t.Context(), setPresentation, tenant.String()); err != nil {
			t.Fatalf("style store %s: %v", tenant, err)
		}
	}
	app := env.Open(t, pgtest.App)

	for name, scope := range map[string]appshared.Scope{"store A's page": storeOf(w.a), "store A's owner": storeA(w)} {
		t.Run(name+" reads its own row only", func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				got, err := ids(ctx, tx, `SELECT tenant_id::text FROM storefronts`)
				if err != nil {
					return err
				}
				if want := sorted(w.a); !slices.Equal(got, want) {
					t.Errorf("storefronts as %s = %v, want A's own %v", name, got, want)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}

	for name, scope := range map[string]appshared.Scope{
		"no tenant": {}, "a user with no store": {UserID: w.ownerA}, "a client": {ClientAccountID: w.account},
	} {
		t.Run(name+" reads no row", func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, scope, func(ctx context.Context, tx *sql.Tx) error {
				n, err := count(ctx, tx, `SELECT count(*) FROM storefronts`)
				if err == nil && n != 0 {
					t.Errorf("%s read %d storefront rows, want 0", name, n)
				}
				return err
			})
			if err != nil {
				t.Errorf("select as %s: %v", name, err)
			}
		})
	}
}

// TestStorefronts_PresentationStoreFnDenied: the client views' owner,
// encomendo_store_fn, is refused the style and the hero by column while it
// still reads the logo, so a future role membership that handed it
// encomendo_app's privileges would fail here even where the grants pin
// above still held.
func TestStorefronts_PresentationStoreFnDenied(t *testing.T) {
	t.Parallel()
	w := seed(t)
	db := env.Seeder(t).DB()
	for _, tc := range []struct {
		column string
		denied bool
	}{
		{"hero_title", true}, {"presentation_key", true}, {"logo_key", false},
	} {
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = storeFnRead(t.Context(), tx, w.a, tc.column)
		_ = tx.Rollback() // read only
		switch {
		case tc.denied && !refused(err):
			t.Errorf("SELECT %s as encomendo_store_fn: err = %v, want 42501", tc.column, err)
		case !tc.denied && err != nil:
			t.Errorf("SELECT %s as encomendo_store_fn: %v, want it allowed", tc.column, err)
		}
	}
}

// storeFnRead selects column from storefronts as encomendo_store_fn in
// tenant's store page scope.
func storeFnRead(ctx context.Context, tx *sql.Tx, tenant shared.TenantID, column string) (int, error) {
	if _, err := tx.ExecContext(ctx, setScopeSQL, tenant.String(), "", "", "", "on"); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL ROLE encomendo_store_fn`); err != nil {
		return 0, err
	}
	return count(ctx, tx, `SELECT count(`+column+`) FROM storefronts`)
}
