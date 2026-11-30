//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/auditports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// seedAuditRows stores rows past RLS as the superuser, the way the trigger
// would have, and returns them with their ids.
func seedAuditRows(t *testing.T, s *pgtest.Seeder, rows ...audit.Row) []audit.Row {
	t.Helper()
	out := make([]audit.Row, len(rows))
	for i, r := range rows {
		var xact, actor, oldRow, newRow *string
		if r.Xact != 0 {
			v := formatUint(r.Xact)
			xact = &v
		}
		if r.ActorKind == audit.ActorMember {
			v := r.Actor.String()
			actor = &v
		}
		oldRow, newRow = jsonImage(t, r.Old), jsonImage(t, r.New)
		err := s.DB().QueryRowContext(t.Context(),
			`INSERT INTO audit_log (tenant_id, table_name, action, actor_user_id, actor_kind, old_row, new_row, xact_id, at)
			 VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::text::xid8, $9) RETURNING id`,
			r.Tenant.String(), r.Table, string(r.Action), actor, string(r.ActorKind), oldRow, newRow, xact, r.At).Scan(&r.ID)
		if err != nil {
			t.Fatalf("seed an audit row: %v", err)
		}
		out[i] = r
	}
	return out
}

func formatUint(v uint64) string {
	b, _ := json.Marshal(v) // a JSON number is its decimal digits
	return string(b)
}

func jsonImage(t *testing.T, m map[string]json.RawMessage) *string {
	t.Helper()
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	return &s
}

func auditHarness(t *testing.T) auditports.Harness {
	s := env.Seeder(t)
	return auditports.Harness{
		Rows: postgres.NewAuditRows(),
		Tx:   postgres.NewTxManager(openApp(t)),
		NewTenant: func(t *testing.T) shared.TenantID {
			return s.Tenant(s.User())
		},
		NewUser: func(*testing.T) shared.UserID { return s.User() },
		Seed:    func(t *testing.T, rows ...audit.Row) []audit.Row { return seedAuditRows(t, s, rows...) },
		Now:     storeNow(),
	}
}

func TestAuditRows_Contract(t *testing.T) {
	auditports.RunRowsContract(t, auditHarness)
}

// TestAuditRows_ReadsWhatTheTriggerWrites reads rows a real write made: two
// writes of one transaction share a Xact and name the member, while the
// seeder's separate statements are separate transactions.
func TestAuditRows_ReadsWhatTheTriggerWrites(t *testing.T) {
	h := auditHarness(t)
	owner := h.NewUser(t)
	tenant := env.Seeder(t).Tenant(owner)
	members := postgres.NewMembers()
	scope := appshared.Scope{TenantID: tenant, UserID: owner}
	flip := func(ctx context.Context, on bool) error {
		m, err := members.MembershipOf(ctx, tenant, owner)
		if err != nil {
			return err
		}
		if err := m.SetStoreOrderNotices(owner, on); err != nil {
			return err
		}
		return members.UpdateStoreOrderNotices(ctx, m)
	}
	err := h.Tx.WithinTx(appshared.WithScope(t.Context(), scope), func(ctx context.Context) error {
		if err := flip(ctx, false); err != nil {
			return err
		}
		return flip(ctx, true)
	})
	if err != nil {
		t.Fatal(err)
	}
	kind := audit.ActorMember
	var page appaudit.RowPage
	err = h.Tx.WithinTx(appshared.WithScope(t.Context(), scope), func(ctx context.Context) error {
		var err error
		page, err = h.Rows.Page(ctx, appaudit.RowFilter{Tenant: tenant, Tables: []string{"memberships"}, ActorKind: &kind, Actor: &owner}, nil, 10)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Rows) != 2 || page.More {
		t.Fatalf("rows = %d, more = %v; want the two updates of one transaction", len(page.Rows), page.More)
	}
	a, b := page.Rows[0], page.Rows[1]
	if a.Xact == 0 || a.Xact != b.Xact || a.ActorKind != audit.ActorMember || a.Actor != owner || a.Action != audit.RowUpdate {
		t.Errorf("rows = %+v, %+v; want one real transaction by the member", a, b)
	}
	if string(a.New["notify_store_orders"]) != "false" || string(b.New["notify_store_orders"]) != "true" || a.Old == nil {
		t.Errorf("images = %s then %s, want the switch off then on, with old rows", a.New["notify_store_orders"], b.New["notify_store_orders"])
	}
}

// TestAuditRows_PageStaysInTheScopeStore: RLS and the SQL filter both keep a
// reader to their own store, even when the filter names another one.
func TestAuditRows_PageStaysInTheScopeStore(t *testing.T) {
	h := auditHarness(t)
	mine, other := h.NewTenant(t), h.NewTenant(t)
	rows := seedAuditRows(t, env.Seeder(t),
		audit.Row{Tenant: other, At: h.Now, Table: "probe_a", Action: audit.RowInsert, ActorKind: audit.ActorSystem, New: map[string]json.RawMessage{"a": json.RawMessage(`1`)}})
	read := func(scope appshared.Scope, f appaudit.RowFilter) int {
		var n int
		err := h.Tx.WithinTx(appshared.WithScope(t.Context(), scope), func(ctx context.Context) error {
			p, err := h.Rows.Page(ctx, f, nil, 10)
			n = len(p.Rows)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	f := appaudit.RowFilter{Tenant: other, Tables: []string{"probe_a"}}
	if n := read(appshared.Scope{TenantID: mine, UserID: h.NewUser(t)}, f); n != 0 {
		t.Errorf("another store's rows through this store's scope: %d, want 0", n)
	}
	if n := read(appshared.Scope{TenantID: other, System: true}, f); n != 0 {
		t.Errorf("a system scope reads the log: %d rows, want 0 (the purge policies only delete)", n)
	}
	if n := read(appshared.Scope{TenantID: other, UserID: h.NewUser(t)}, f); n != len(rows) {
		t.Errorf("the store's own staff: %d rows, want %d", n, len(rows))
	}
}

// TestAuditRows_PurgeNeedsTheSystemScopeAndRespectsRetention: a staff scope
// is refused, and the policies keep rows inside twelve months whatever the
// cutoff says.
func TestAuditRows_PurgeNeedsTheSystemScopeAndRespectsRetention(t *testing.T) {
	h := auditHarness(t)
	tenant := h.NewTenant(t)
	day := 24 * time.Hour
	seedAuditRows(t, env.Seeder(t),
		audit.Row{Tenant: tenant, At: h.Now.Add(-100 * day), Table: "probe_a", Action: audit.RowInsert, ActorKind: audit.ActorSystem},
		audit.Row{Tenant: tenant, At: h.Now.Add(-400 * day), Table: "probe_a", Action: audit.RowInsert, ActorKind: audit.ActorSystem})
	purge := func(scope appshared.Scope) (int64, error) {
		var n int64
		err := h.Tx.WithinTx(appshared.WithScope(t.Context(), scope), func(ctx context.Context) error {
			var err error
			n, err = h.Rows.Purge(ctx, tenant, h.Now)
			return err
		})
		return n, err
	}
	if _, err := purge(appshared.Scope{TenantID: tenant, UserID: h.NewUser(t)}); !errors.Is(err, shared.ErrForbidden) {
		t.Errorf("a staff scope: %v, want ErrForbidden", err)
	}
	// The cutoff is now, so the 100-day-old row is before it, but it is
	// inside the twelve months the policy protects.
	n, err := purge(appshared.Scope{TenantID: tenant, System: true})
	if err != nil || n != 1 {
		t.Errorf("Purge = %d, %v; want only the 400-day-old row", n, err)
	}
}
