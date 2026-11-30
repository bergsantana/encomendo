package postgres

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AuditRows implements appaudit.Rows on audit_log. The staff_read policy
// (0010) shows the log to a scope with a store and a user, and the purge
// policies (0023) to the worker's system scope; every query also filters on
// the store (ADR 0034).
type AuditRows struct{}

var _ appaudit.Rows = (*AuditRows)(nil)

// NewAuditRows returns the audit log repository.
func NewAuditRows() *AuditRows { return &AuditRows{} }

// The audit page query reads whole transactions. A transaction is a group of
// rows: rows of one write share xact_id, and a row written before 0023 has
// none and is its own group, told apart by its id (own). A missing xact_id
// counts as 0, which sorts before every real one, as Position documents.
// The key stays a raw xid8, which has btree and hash support, so the second
// step can use audit_log_tenant_xact_idx.
//
// The picked step groups the store's rows, minus the skipped tables, keeps
// the groups that pass the filter (HAVING, built by pageHaving) and takes
// the newest limit+1 in Position order. Its last_at, first_row and the From
// and To window are therefore computed over exactly the rows the second step
// returns. The second step reads every row of the picked groups, again minus
// the skipped tables: the rows of real transactions by xact_id, and the rows
// that are their own transaction by primary key (two index paths, joined with
// UNION ALL, because one OR join cannot use either). Only fixed fragments
// are joined into the SQL; every value is bound.
const (
	auditPickedSQL = `WITH picked AS (
	SELECT COALESCE(xact_id, '0'::xid8) AS xk, CASE WHEN xact_id IS NULL THEN id ELSE 0 END AS own,
		max(at) AS last_at, min(id) AS first_row
	FROM audit_log
	WHERE tenant_id = ?`
	auditPickedTail = `
	GROUP BY xk, own`
	auditPickedEnd = `
	ORDER BY last_at DESC, xk DESC, first_row DESC
	LIMIT ?)
SELECT id, at, table_name, action, actor_user_id, actor_kind, old_row, new_row, xact FROM (`
	auditRowsSelect = `
	SELECT a.id, a.at, a.table_name, a.action, a.actor_user_id, a.actor_kind,
		a.old_row::text AS old_row, a.new_row::text AS new_row, a.xact_id::text AS xact,
		p.last_at, p.xk, p.first_row
	FROM picked p JOIN audit_log a ON a.tenant_id = ?`
	auditRowsByXact = ` AND p.own = 0 AND a.xact_id = p.xk`
	auditRowsByID   = ` AND p.own <> 0 AND a.id = p.own`
	auditRowsEnd    = `
) u
ORDER BY last_at DESC, xk DESC, first_row DESC, id`
)

// Page implements appaudit.Rows. It returns shared.ErrInvalid for a zero
// store or a limit below 1.
func (*AuditRows) Page(ctx context.Context, f appaudit.RowFilter, after *appaudit.Position, limit int) (appaudit.RowPage, error) {
	db, err := conn(ctx)
	if err != nil {
		return appaudit.RowPage{}, err
	}
	if limit < 1 || f.Tenant.IsZero() {
		return appaudit.RowPage{}, fmt.Errorf("audit page: a store and a limit of at least 1 are required: %w", shared.ErrInvalid)
	}
	query, args := pageQuery(f, after, limit)
	var rows []models.AuditRow
	if err := db.Raw(query, args...).Scan(&rows).Error; err != nil {
		return appaudit.RowPage{}, wrap("read the audit log", err)
	}
	return pageOfAuditRows(f.Tenant, rows, limit)
}

// pageQuery builds the transaction page query and its arguments.
func pageQuery(f appaudit.RowFilter, after *appaudit.Position, limit int) (string, []any) {
	tenant := f.Tenant.String()
	var q strings.Builder
	args := []any{tenant}
	q.WriteString(auditPickedSQL)
	if len(f.SkipTables) > 0 {
		q.WriteString(` AND table_name NOT IN ?`)
		args = append(args, f.SkipTables)
	}
	q.WriteString(auditPickedTail)
	if having, haveArgs := pageHaving(f, after); having != "" {
		q.WriteString(` HAVING ` + having)
		args = append(args, haveArgs...)
	}
	q.WriteString(auditPickedEnd)
	args = append(args, limit+1)
	for i, join := range []string{auditRowsByXact, auditRowsByID} {
		if i > 0 {
			q.WriteString(` UNION ALL`)
		}
		q.WriteString(auditRowsSelect + join)
		args = append(args, tenant)
		if len(f.SkipTables) > 0 {
			q.WriteString(` AND a.table_name NOT IN ?`)
			args = append(args, f.SkipTables)
		}
	}
	q.WriteString(auditRowsEnd)
	return q.String(), args
}

// pageHaving returns the conditions on a transaction as a whole: a row that
// qualifies, the window on its latest time, and a Position before after.
func pageHaving(f appaudit.RowFilter, after *appaudit.Position) (string, []any) {
	var conds, rowConds []string
	var args, rowArgs []any
	if len(f.Tables) > 0 {
		rowConds = append(rowConds, `table_name IN ?`)
		rowArgs = append(rowArgs, f.Tables)
	}
	if f.ActorKind != nil {
		rowConds = append(rowConds, `actor_kind = ?`)
		rowArgs = append(rowArgs, string(*f.ActorKind))
	}
	if f.Actor != nil {
		rowConds = append(rowConds, `actor_user_id = ?`)
		rowArgs = append(rowArgs, f.Actor.String())
	}
	if len(rowConds) > 0 {
		conds = append(conds, `bool_or(`+strings.Join(rowConds, ` AND `)+`)`)
		args = append(args, rowArgs...)
	}
	if f.From != nil {
		conds = append(conds, `max(at) >= ?`)
		args = append(args, *f.From)
	}
	if f.To != nil {
		conds = append(conds, `max(at) < ?`)
		args = append(args, *f.To)
	}
	if after != nil {
		conds = append(conds, `(max(at), COALESCE(xact_id, '0'::xid8), min(id)) < (CAST(? AS timestamptz), CAST(CAST(? AS text) AS xid8), CAST(? AS bigint))`)
		args = append(args, after.At, strconv.FormatUint(after.Xact, 10), after.FirstRow)
	}
	return strings.Join(conds, ` AND `), args
}

// pageOfAuditRows maps the rows, which arrive grouped by transaction, and
// drops the extra transaction the query read to learn whether more follow.
func pageOfAuditRows(tenant shared.TenantID, rows []models.AuditRow, limit int) (appaudit.RowPage, error) {
	type key struct {
		xact string
		id   int64
	}
	keyOf := func(m models.AuditRow) key {
		if m.Xact == nil {
			return key{id: m.ID}
		}
		return key{xact: *m.Xact}
	}
	page := appaudit.RowPage{Rows: make([]audit.Row, 0, len(rows))}
	groups := 0
	var current key
	for i, m := range rows {
		if k := keyOf(m); i == 0 || k != current {
			current = k
			groups++
			if groups > limit {
				page.More = true
				break
			}
		}
		row, err := m.ToDomain(tenant)
		if err != nil {
			return appaudit.RowPage{}, err
		}
		page.Rows = append(page.Rows, row)
	}
	return page, nil
}

// Purge implements appaudit.Rows. The purge policies (0023) delete only in
// the worker's system scope, only the scope's own store and only rows past
// 12 months, so a staff scope would delete nothing and look like success:
// Purge returns shared.ErrForbidden for a scope that is not the store's
// system scope. A cutoff inside the last 12 months leaves those rows.
func (*AuditRows) Purge(ctx context.Context, tenant shared.TenantID, before time.Time) (int64, error) {
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	scope := txScope(ctx)
	if !scope.System || scope.TenantID != tenant {
		return 0, fmt.Errorf("purge the audit log: the system scope of the store is required: %w", shared.ErrForbidden)
	}
	res := db.Exec(`DELETE FROM audit_log WHERE tenant_id = ? AND at < ?`, tenant.String(), before)
	if res.Error != nil {
		return 0, wrap("purge the audit log", res.Error)
	}
	return res.RowsAffected, nil
}
