//go:build integration

package postgres

import (
	"context"
	"strings"
	"testing"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
)

// TestAuditRows_PageQueryJoinsThroughTheIndexes checks the plan of the
// transaction page query on a log of a few thousand rows: the second step,
// which reads the rows of the picked transactions, must reach audit_log
// through audit_log_tenant_xact_idx (real transactions) and the primary key
// (rows with no transaction), never a scan of the whole table. A cast on
// xact_id in the join, which the first version had, defeats the index.
func TestAuditRows_PageQueryJoinsThroughTheIndexes(t *testing.T) {
	seeder := env.Seeder(t)
	user := seeder.User()
	tenant := seeder.Tenant(user)
	other := seeder.Tenant(seeder.User())
	// Two rows per transaction for the store, one in ten with no
	// transaction; the same again for another store, so the tenant filter
	// is selective.
	for _, id := range []string{tenant.String(), other.String()} {
		_, err := seeder.DB().ExecContext(t.Context(), `
			INSERT INTO audit_log (tenant_id, table_name, action, actor_kind, new_row, xact_id, at)
			SELECT $1, 'probe_a', 'insert', 'system', '{"n": 1}'::jsonb,
				CASE WHEN i % 10 = 0 THEN NULL ELSE ((i / 2) + 1000)::text::xid8 END,
				now() - (i || ' seconds')::interval
			FROM generate_series(1, 4000) AS i`, id)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := seeder.DB().ExecContext(t.Context(), `ANALYZE audit_log`); err != nil {
		t.Fatal(err)
	}

	query, args := pageQuery(appaudit.RowFilter{Tenant: tenant, Tables: []string{"probe_a"}, SkipTables: []string{"probe_cost"}}, nil, 50)
	var plan []string
	tx := NewTxManager(openApp(t, 2))
	scope := appshared.Scope{TenantID: tenant, UserID: user}
	err := tx.WithinTx(appshared.WithScope(t.Context(), scope), func(ctx context.Context) error {
		db, err := conn(ctx)
		if err != nil {
			return err
		}
		rows, err := db.Raw("EXPLAIN "+query, args...).Rows()
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return err
			}
			plan = append(plan, line)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(plan, "\n")
	if strings.Contains(text, "Seq Scan on audit_log a") {
		t.Errorf("the second step scans the whole table:\n%s", text)
	}
	if !strings.Contains(text, "audit_log_tenant_xact_idx") {
		t.Errorf("the join does not use audit_log_tenant_xact_idx:\n%s", text)
	}
	if !strings.Contains(text, "audit_log_pkey") {
		t.Errorf("rows with no transaction are not joined through the primary key:\n%s", text)
	}
}
