//go:build integration

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// storefrontBefore0026 is a storefront row as 0025 knows it, without the
// columns of 0026, so it compares equal across up and down.
const storefrontBefore0026 = `SELECT (to_jsonb(s) - ARRAY['presentation_key', 'hero_title', 'hero_text', 'hero_cta',
	'cover_focal_x', 'cover_focal_y'])::text FROM storefronts s WHERE tenant_id = $1`

// TestMigration0026_StorePresentations: the style and hero columns (ADR
// 0036) arrive null on an existing storefront, which is Padrão, leave the
// rest of the row as it was, and go away again with data written in them.
func TestMigration0026_StorePresentations(t *testing.T) {
	fresh := pgtest.StartForTest(t)
	provider := fresh.Provider(t)
	ctx := t.Context()
	if _, err := provider.UpTo(ctx, 25); err != nil {
		t.Fatalf("up to 25: %v", err)
	}
	db := fresh.Open(t, pgtest.Superuser)
	var tenant string
	if err := db.QueryRowContext(ctx, `
		WITH t AS (INSERT INTO tenants (id, slug, name) VALUES (gen_random_uuid(), 'loja-estilo', 'Loja') RETURNING id)
		INSERT INTO storefronts (tenant_id, colour, info, pix_kind, pix_value, pix_receiver, published_at, version)
		SELECT id, 'vinho', '{"description": "Peças para motos"}', 'email', 'pix@teste.encomendo.com.br', 'Loja', now(), 3 FROM t
		RETURNING tenant_id`).Scan(&tenant); err != nil {
		t.Fatalf("seed a storefront: %v", err)
	}
	before := storefrontRow(ctx, t, db, tenant)

	if _, err := provider.UpTo(ctx, 26); err != nil {
		t.Fatalf("up to 26: %v", err)
	}
	if after := storefrontRow(ctx, t, db, tenant); after != before {
		t.Errorf("row after 0026 = %s\nwant %s", after, before)
	}
	var set int
	if err := db.QueryRowContext(ctx, `SELECT num_nonnulls(presentation_key, hero_title, hero_text, hero_cta,
		cover_focal_x, cover_focal_y) FROM storefronts WHERE tenant_id = $1`, tenant).Scan(&set); err != nil || set != 0 {
		t.Errorf("new columns set on an existing row = %d (err %v), want none: the row is Padrão", set, err)
	}

	t.Run("checks", func(t *testing.T) { checkPresentationConstraints(t, db, tenant) })

	if _, err := db.ExecContext(ctx, `UPDATE storefronts SET presentation_key = 'motos_cruiser_2', hero_title = 'Clássica',
		hero_text = 'Kits prontos', hero_cta = 'build', cover_focal_x = 50, cover_focal_y = 40 WHERE tenant_id = $1`, tenant); err != nil {
		t.Fatalf("write a presentation: %v", err)
	}
	if _, err := provider.DownTo(ctx, 25); err != nil {
		t.Fatalf("down to 25 with a presentation written: %v", err)
	}
	var left int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_name = 'storefronts' AND column_name IN ('presentation_key', 'hero_title', 'hero_text', 'hero_cta',
			'cover_focal_x', 'cover_focal_y')`).Scan(&left); err != nil || left != 0 {
		t.Errorf("presentation columns left after down = %d (err %v), want 0", left, err)
	}
	if after := storefrontRow(ctx, t, db, tenant); after != before {
		t.Errorf("row after down = %s\nwant %s", after, before)
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func storefrontRow(ctx context.Context, t *testing.T, db *sql.DB, tenant string) string {
	t.Helper()
	var row string
	if err := db.QueryRowContext(ctx, storefrontBefore0026, tenant).Scan(&row); err != nil {
		t.Fatalf("read the storefront: %v", err)
	}
	return row
}

// checkPresentationConstraints writes each value as the superuser, so only
// the CHECKs of 0026 answer: the edges pass, and each bad value is a 23514.
func checkPresentationConstraints(t *testing.T, db *sql.DB, tenant string) {
	cases := []struct {
		name, set string
		ok        bool
	}{
		{"a registry key", "presentation_key = 'motos_cruiser_1'", true},
		{"a retired key still has the shape", "presentation_key = 'motos_old_style_9'", true},
		{"a key in capitals", "presentation_key = 'Motos'", false},
		{"a key of one letter", "presentation_key = 'm'", false},
		{"a key with a hyphen", "presentation_key = 'motos-sport'", false},
		{"a title of 1", "hero_title = 'A'", true},
		{"a title of 60 accented letters", "hero_title = repeat('é', 60)", true},
		{"an empty title", "hero_title = ''", false},
		{"a title of 61", "hero_title = repeat('a', 61)", false},
		{"a newline in the title", `hero_title = E'Peças\nmotos'`, false},
		{"a tab in the title", `hero_title = E'Peças\tmotos'`, false},
		{"a DEL in the title", `hero_title = E'Peças\x7fmotos'`, false},
		{"a U+0085 in the title", `hero_title = E'Peças\u0085motos'`, false},
		{"a U+2028 in the title", `hero_title = E'Peças\u2028motos'`, false},
		{"a U+2029 in the title", `hero_title = E'Peças\u2029motos'`, false},
		{"a title with an em dash and an emoji", `hero_title = 'Peças — motos 🏍️'`, true},
		{"a text of 160", "hero_text = repeat('ç', 160)", true},
		{"an empty text", "hero_text = ''", false},
		{"a text of 161", "hero_text = repeat('a', 161)", false},
		{"a newline in the text", `hero_text = E'Kits\nprontos'`, false},
		{"a carriage return in the text", `hero_text = E'Kits\rprontos'`, false},
		{"a U+0085 in the text", `hero_text = E'Kits\u0085prontos'`, false},
		{"a U+2028 in the text", `hero_text = E'Kits\u2028prontos'`, false},
		{"a U+2029 in the text", `hero_text = E'Kits\u2029prontos'`, false},
		{"a text with an em dash and an emoji", `hero_text = 'Kits — prontos 🏍️'`, true},
		{"each target", "hero_cta = 'kits'", true},
		{"the fit target", "hero_cta = 'fit'", true},
		{"another target", "hero_cta = 'other'", false},
		{"the focal corners", "cover_focal_x = 0, cover_focal_y = 100", true},
		{"focal x of -1", "cover_focal_x = -1, cover_focal_y = 50", false},
		{"focal x of 101", "cover_focal_x = 101, cover_focal_y = 50", false},
		{"focal y of 101", "cover_focal_x = 50, cover_focal_y = 101", false},
		{"focal x without y", "cover_focal_x = 50, cover_focal_y = NULL", false},
		{"focal y without x", "cover_focal_x = NULL, cover_focal_y = 50", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Each write rolls back, so the cases do not build on each other
			// and the row stays as the up step left it.
			tx, err := db.BeginTx(t.Context(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			_, err = tx.ExecContext(t.Context(), "UPDATE storefronts SET "+tc.set+" WHERE tenant_id = $1", tenant)
			var pgErr *pgconn.PgError
			switch {
			case tc.ok && err != nil:
				t.Errorf("SET %s: %v, want it accepted", tc.set, err)
			case !tc.ok && (!errors.As(err, &pgErr) || pgErr.Code != "23514"):
				t.Errorf("SET %s: err = %v, want a check violation (23514)", tc.set, err)
			case !tc.ok && !strings.HasPrefix(pgErr.ConstraintName, "storefronts_"):
				t.Errorf("SET %s: refused by %q, want a storefronts constraint", tc.set, pgErr.ConstraintName)
			}
		})
	}
}
