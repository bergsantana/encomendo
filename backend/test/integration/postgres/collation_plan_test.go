//go:build integration

package postgres_test

import (
	"database/sql"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// explain returns the plan Postgres picks for query, one line per row.
func explain(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), "EXPLAIN "+query, args...)
	if err != nil {
		t.Fatalf("EXPLAIN: %v", err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(plan, "\n")
}

// TestNamePages_UseThePtBRIndex checks that a name page, the first one and
// one that follows a cursor, reads migration 0024's index in order, with no
// sort step: that is what keeps a deep page cheap (ADR 0034). The table
// holds two stores' rows, so the plan has to narrow by tenant too.
func TestNamePages_UseThePtBRIndex(t *testing.T) {
	s := env.Seeder(t)
	mine := s.Tenant(s.User())
	other := s.Tenant(s.User())
	seed := func(tenant shared.TenantID) {
		_, err := s.DB().ExecContext(t.Context(), `INSERT INTO suppliers (tenant_id, id, name, whatsapp_phone)
			SELECT $1::uuid, gen_random_uuid(), 'Fornecedor ' || n, '5511987654321' FROM generate_series(1, 5000) n`, tenant.String())
		if err != nil {
			t.Fatalf("seed suppliers: %v", err)
		}
	}
	seed(mine)
	seed(other)
	if _, err := s.DB().ExecContext(t.Context(), `ANALYZE suppliers`); err != nil {
		t.Fatalf("ANALYZE: %v", err)
	}
	cursor := pgtest.NewID()
	queries := map[string]struct {
		sql  string
		args []any
	}{
		"the first page": {
			`SELECT * FROM suppliers WHERE tenant_id = $1 ORDER BY name COLLATE encomendo_ptbr, id LIMIT 21`,
			[]any{mine.String()},
		},
		"a page after a cursor": {
			`SELECT * FROM suppliers WHERE tenant_id = $1 AND (name COLLATE encomendo_ptbr, id) > ($2, $3)
				ORDER BY name COLLATE encomendo_ptbr, id LIMIT 21`,
			[]any{mine.String(), "Fornecedor 2500", cursor.String()},
		},
	}
	for name, q := range queries {
		t.Run(name, func(t *testing.T) {
			plan := explain(t, s.DB(), q.sql, q.args...)
			t.Logf("plan:\n%s", plan)
			if !strings.Contains(plan, "suppliers_tenant_name_ptbr_idx") {
				t.Errorf("the plan does not use suppliers_tenant_name_ptbr_idx:\n%s", plan)
			}
			if strings.Contains(plan, "Sort") {
				t.Errorf("the plan sorts, so the index order is not used:\n%s", plan)
			}
		})
	}
}
