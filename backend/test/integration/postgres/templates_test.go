//go:build integration

package postgres_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/bergsantana/encomendo/backend/internal/domain/portal"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestTemplates_SeedRowsParseAndEqualTestdata: the four templates of
// 0020_portal, in their order, parse with portal.ParseTemplate, and each
// row's data equals domain/portal/testdata/{key}.json, which the domain's
// own tests read (TestParseTemplate_Seeds).
func TestTemplates_SeedRowsParseAndEqualTestdata(t *testing.T) {
	t.Parallel()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("locate the test file")
	}
	testdata := filepath.Join(filepath.Dir(file), "../../../internal/domain/portal/testdata")
	rows, err := env.Seeder(t).DB().QueryContext(t.Context(), `SELECT key, name, data FROM templates ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var keys []string
	for rows.Next() {
		var key, name string
		var data []byte
		if err := rows.Scan(&key, &name, &data); err != nil {
			t.Fatal(err)
		}
		keys = append(keys, key)
		if _, err := portal.ParseTemplate(key, name, data); err != nil {
			t.Errorf("template %s: %v", key, err)
		}
		file, err := os.ReadFile(filepath.Join(testdata, key+".json"))
		if err != nil {
			t.Fatalf("template %s has no testdata: %v", key, err)
		}
		var stored, want any
		if err := json.Unmarshal(data, &stored); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(file, &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(stored, want) {
			t.Errorf("template %s data = %v, want testdata's %v", key, stored, want)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"generico", "motos", "solar", "moveis"}; !slices.Equal(keys, want) {
		t.Errorf("templates = %v, want %v", keys, want)
	}
}

// TestTenantSlugs_EveryReservedWordRefusedInSQL keeps 0021's
// tenants_slug_check equal to domain/tenancy ReservedSlugs: the database
// refuses each reserved word, and takes an ordinary slug.
func TestTenantSlugs_EveryReservedWordRefusedInSQL(t *testing.T) {
	t.Parallel()
	db := env.Seeder(t).DB()
	insert := func(slug string) error {
		_, err := db.ExecContext(t.Context(), `INSERT INTO tenants (id, slug, name) VALUES ($1, $2, 'Loja')`,
			pgtest.NewID().String(), slug)
		return err
	}
	for _, slug := range tenancy.ReservedSlugs() {
		var pgErr *pgconn.PgError
		if err := insert(slug); !errors.As(err, &pgErr) || pgErr.ConstraintName != "tenants_slug_check" {
			t.Errorf("a store at %q: err = %v, want tenants_slug_check", slug, err)
		}
	}
	if err := insert("reservada-nao-" + pgtest.NewID().String()[24:]); err != nil {
		t.Errorf("an ordinary slug: %v", err)
	}
}

// TestTemplates_ReadOnlyEverywhere: every scope reads the templates, none
// writes them, and tenants.niche takes only a template's key.
func TestTemplates_ReadOnlyEverywhere(t *testing.T) {
	t.Parallel()
	s := env.Seeder(t)
	tenant := s.Tenant(s.User())
	app := env.Open(t, pgtest.App)
	var n int
	if err := app.QueryRowContext(t.Context(), `SELECT count(*) FROM templates`).Scan(&n); err != nil || n != 4 {
		t.Errorf("templates as encomendo_app: %d rows (err %v), want 4", n, err)
	}
	for _, q := range []string{`UPDATE templates SET name = 'x'`, `DELETE FROM templates`,
		`INSERT INTO templates (key, name, position, data) VALUES ('novo', 'Novo', 9, '{}')`} {
		if _, err := app.ExecContext(t.Context(), q); err == nil {
			t.Errorf("%q as encomendo_app succeeded", q)
		}
	}
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE tenants SET niche = 'inexistente' WHERE id = $1`, tenant.String()); err == nil {
		t.Error("a niche that is no template's key was accepted")
	}
	if _, err := s.DB().ExecContext(t.Context(), `UPDATE tenants SET niche = 'motos' WHERE id = $1`, tenant.String()); err != nil {
		t.Errorf("niche motos: %v", err)
	}
}
