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

// appearanceColumns are the store appearance columns of 0027 (ADR 0037).
var appearanceColumns = []string{
	"catalog_display", "footer", "footer_key", "header", "hero_label", "hero_panel", "hero_shade", "strip", "theme",
}

// setAppearance writes every appearance column at once, except the footer
// photo key, whose shape names the store's own folder.
const setAppearance = `UPDATE storefronts SET theme = '{"preset":"noite"}', header = '{"brand":"logo"}',
	strip = '{"visible":true}', catalog_display = '{"priority":"cash"}', footer = '{"visible":true}',
	hero_label = 'Ver kits', hero_shade = 40, hero_panel = true WHERE tenant_id = $1`

// TestStorefronts_AppearanceColumns pins the columns of 0027: only
// encomendo_app holds a privilege on them (the client views' owner reads
// none), a store's staff write them on its own row, and another store's
// staff, the store page and a scope with no tenant change nothing.
func TestStorefronts_AppearanceColumns(t *testing.T) {
	t.Parallel()
	w := seed(t)
	holders := tableNames(t, env.Seeder(t).DB(), `SELECT DISTINCT grantee || ' ' || privilege_type FROM information_schema.column_privileges
		WHERE table_name = 'storefronts' AND column_name = ANY($1)
		  AND grantee <> (SELECT tableowner FROM pg_tables WHERE schemaname = 'public' AND tablename = 'storefronts')`,
		appearanceColumns)
	if want := []string{"encomendo_app INSERT", "encomendo_app SELECT", "encomendo_app UPDATE"}; !slices.Equal(holders, want) {
		t.Errorf("privileges on the appearance columns = %v, want %v", holders, want)
	}

	app := env.Open(t, pgtest.App)
	cases := []struct {
		name  string
		scope appshared.Scope
		want  int64
	}{
		{"store A's owner", storeA(w), 1},
		{"store B's owner", appshared.Scope{TenantID: w.b, UserID: w.ownerB}, 0},
		{"store A's page", storeOf(w.a), 0},
		{"no tenant", appshared.Scope{}, 0},
		{"a client", appshared.Scope{ClientAccountID: w.account}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := inScope(t, app, tc.scope, func(ctx context.Context, tx *sql.Tx) error {
				res, err := tx.ExecContext(ctx, setAppearance, w.a.String())
				if err != nil {
					return err
				}
				if n, _ := res.RowsAffected(); n != tc.want {
					t.Errorf("changed %d of store A's rows, want %d", n, tc.want)
				}
				return nil
			})
			if err != nil && (tc.want == 1 || !refused(err)) {
				t.Errorf("err = %v", err)
			}
		})
	}
}

// TestStorefronts_PhotoKeysNameTheirOwnFolder: the CHECKs of 0020 and 0027
// are the last guard on the page's photo keys. A store's row takes a key of
// its own folder and slot only: another store's key, or this store's key of
// another slot, is refused, so the store page can never serve another
// store's object as this store's photo (security review of ADR 0037).
func TestStorefronts_PhotoKeysNameTheirOwnFolder(t *testing.T) {
	t.Parallel()
	w := seed(t)
	app := env.Open(t, pgtest.App)
	const object = "/0190f3c4-5e1a-7b2c-8d3e-000000000001"
	for _, column := range []string{"logo", "cover", "footer"} {
		other := "cover"
		if column == "cover" {
			other = "logo"
		}
		cases := []struct {
			name string
			key  string
			ok   bool
		}{
			{"its own", "t/" + w.a.String() + "/portal/" + column + object, true},
			{"another store's", "t/" + w.b.String() + "/portal/" + column + object, false},
			{"its own of another slot", "t/" + w.a.String() + "/portal/" + other + object, false},
		}
		for _, tc := range cases {
			t.Run(column+" "+tc.name, func(t *testing.T) {
				t.Parallel()
				// The column name comes from the fixed list above, never from input.
				query := `UPDATE storefronts SET ` + column + `_key = $1 WHERE tenant_id = $2`
				err := inScope(t, app, storeA(w), func(ctx context.Context, tx *sql.Tx) error {
					res, err := tx.ExecContext(ctx, query, tc.key, w.a.String())
					if err != nil {
						return err
					}
					if n, _ := res.RowsAffected(); n != 1 {
						t.Errorf("changed %d rows, want 1", n)
					}
					return nil
				})
				switch {
				case tc.ok && err != nil:
					t.Errorf("err = %v, want the key taken", err)
				case !tc.ok && sqlState(err) != "23514":
					t.Errorf("err = %v, want the column's CHECK (23514)", err)
				}
			})
		}
	}
}
