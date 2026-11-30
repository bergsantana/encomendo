package auditports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The tables the suite writes. They are not in the catalogue: the port reads
// rows, it does not explain them.
const (
	tableA    = "probe_a"
	tableB    = "probe_b"
	tableCost = "probe_cost"
)

var probeTables = []string{tableA, tableB, tableCost}

// Harness is the Rows port with what the suite needs to use it.
type Harness struct {
	Rows appaudit.Rows
	Tx   appshared.TxManager
	// NewTenant returns a store the rows may belong to.
	NewTenant func(t *testing.T) shared.TenantID
	// NewUser returns a staff user id, for the reader's scope and the
	// member rows' actor.
	NewUser func(t *testing.T) shared.UserID
	// Seed stores rows in order, as the audit trigger would have, and
	// returns them with the ids the store gave them (ascending, in the
	// order given). Row.Tenant, At, Xact, Table, Action, Actor, ActorKind,
	// Old and New are kept; a zero Xact is a row with no transaction.
	Seed func(t *testing.T, rows ...audit.Row) []audit.Row
	// Now is a time at the store's precision (microseconds for Postgres).
	Now time.Time
}

func (h Harness) read(t *testing.T, tenant shared.TenantID, fn func(ctx context.Context) error) {
	t.Helper()
	s := appshared.Scope{TenantID: tenant, UserID: h.NewUser(t)}
	if err := h.Tx.WithinTx(appshared.WithScope(context.Background(), s), fn); err != nil {
		t.Fatal(err)
	}
}

func (h Harness) page(t *testing.T, f appaudit.RowFilter, after *appaudit.Position, limit int) appaudit.RowPage {
	t.Helper()
	var got appaudit.RowPage
	h.read(t, f.Tenant, func(ctx context.Context) error {
		var err error
		got, err = h.Rows.Page(ctx, f, after, limit)
		return err
	})
	return got
}

func (h Harness) probe(tenant shared.TenantID) appaudit.RowFilter {
	return appaudit.RowFilter{Tenant: tenant, Tables: probeTables}
}

// row builds a system row of the tenant, seconds after Now.
func (h Harness) row(tenant shared.TenantID, xact uint64, secs int, table string) audit.Row {
	return audit.Row{
		Tenant: tenant, Xact: xact, At: h.Now.Add(time.Duration(secs) * time.Second), Table: table,
		Action: audit.RowInsert, ActorKind: audit.ActorSystem,
		New: map[string]json.RawMessage{"name": json.RawMessage(`"x"`)},
	}
}

// RunRowsContract checks audit.Rows: whole transactions, their order, the
// cursor, the store filter, the skipped tables, the date window, the row
// filters, the row mapping and the purge.
func RunRowsContract(t *testing.T, newHarness func(t *testing.T) Harness) {
	t.Run("a page holds whole transactions, newest first, rows in id order", func(t *testing.T) { wholeTransactions(t, newHarness(t)) })
	t.Run("a transaction sits at its latest row", func(t *testing.T) { sitsAtLatestRow(t, newHarness(t)) })
	t.Run("the cursor pages without skips or repeats, ties and rows with no transaction included", func(t *testing.T) { cursorPaging(t, newHarness(t)) })
	t.Run("the store filter drops another store's rows of a shared transaction", func(t *testing.T) { storeFilter(t, newHarness(t)) })
	t.Run("skipped tables never move a transaction", func(t *testing.T) { skippedTables(t, newHarness(t)) })
	t.Run("from and to bound a transaction's latest returned row", func(t *testing.T) { dateWindow(t, newHarness(t)) })
	t.Run("a transaction qualifies by one row and returns them all", func(t *testing.T) { rowFilters(t, newHarness(t)) })
	t.Run("rows map back with their images, actor and transaction", func(t *testing.T) { rowMapping(t, newHarness(t)) })
	t.Run("purge deletes the store's old rows only", func(t *testing.T) { purge(t, newHarness(t)) })
	t.Run("needs a transaction", func(t *testing.T) { needsTx(t, newHarness(t)) })
}

func ids(rows []audit.Row) []int64 {
	out := make([]int64, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

func want(t *testing.T, what string, got []audit.Row, wantIDs ...int64) {
	t.Helper()
	if g := ids(got); !slices.Equal(g, wantIDs) {
		t.Errorf("%s = %v, want %v", what, g, wantIDs)
	}
}

func wholeTransactions(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	r := h.Seed(t,
		h.row(tn, 100, 1, tableA), // r[0], transaction 100
		h.row(tn, 200, 2, tableA), // r[1], transaction 200
		h.row(tn, 100, 1, tableB), // r[2], transaction 100 again, not adjacent
		h.row(tn, 200, 2, tableB), // r[3]
	)
	got := h.page(t, h.probe(tn), nil, 10)
	// 200 is later than 100; each lists its rows in id order.
	want(t, "rows", got.Rows, r[1].ID, r[3].ID, r[0].ID, r[2].ID)
	if got.More {
		t.Error("More = true on the only page")
	}
	one := h.page(t, h.probe(tn), nil, 1)
	want(t, "a page of one transaction", one.Rows, r[1].ID, r[3].ID)
	if !one.More {
		t.Error("More = false with an older transaction left")
	}
}

func sitsAtLatestRow(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	r := h.Seed(t,
		h.row(tn, 100, 10, tableA), // transaction 100 starts early ...
		h.row(tn, 200, 30, tableA),
		h.row(tn, 100, 50, tableB), // ... and ends last: it sorts first
	)
	got := h.page(t, h.probe(tn), nil, 10)
	want(t, "rows", got.Rows, r[0].ID, r[2].ID, r[1].ID)
}

// positionOf is what the service rebuilds from the rows of the last
// transaction of a page.
func positionOf(rows []audit.Row) appaudit.Position {
	last := rows[len(rows)-1]
	p := appaudit.Position{At: last.At, Xact: last.Xact, FirstRow: last.ID}
	for _, r := range rows {
		if r.Xact != last.Xact || (r.Xact == 0 && r.ID != last.ID) {
			continue
		}
		if r.At.After(p.At) {
			p.At = r.At
		}
		p.FirstRow = min(p.FirstRow, r.ID)
	}
	return p
}

// lastTransaction returns the rows of the last transaction of a page.
func lastTransaction(rows []audit.Row) []audit.Row {
	last := rows[len(rows)-1]
	var out []audit.Row
	for _, r := range rows {
		if r.Xact == last.Xact && (r.Xact != 0 || r.ID == last.ID) {
			out = append(out, r)
		}
	}
	return out
}

func cursorPaging(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	r := h.Seed(t,
		h.row(tn, 100, 1, tableA), // r0  T1
		h.row(tn, 200, 2, tableA), // r1  T2
		h.row(tn, 0, 2, tableA),   // r2  T3, no transaction, ties with T2 on time
		h.row(tn, 100, 1, tableB), // r3  T1
		h.row(tn, 0, 3, tableA),   // r4  T4
		h.row(tn, 0, 3, tableA),   // r5  T5, ties with T4: the later row id sorts first
		h.row(tn, 300, 3, tableA), // r6  T6, ties on time: a real transaction before none
		h.row(tn, 50, 0, tableA),  // r7  T7
	)
	all := h.page(t, h.probe(tn), nil, 100)
	want(t, "everything", all.Rows, r[6].ID, r[5].ID, r[4].ID, r[1].ID, r[2].ID, r[0].ID, r[3].ID, r[7].ID)
	for _, limit := range []int{1, 2, 3, 7} {
		var got []audit.Row
		var after *appaudit.Position
		for pages := 0; ; pages++ {
			if pages > 20 {
				t.Fatalf("limit %d: more than 20 pages", limit)
			}
			p := h.page(t, h.probe(tn), after, limit)
			got = append(got, p.Rows...)
			if !p.More {
				break
			}
			next := positionOf(lastTransaction(p.Rows))
			after = &next
		}
		if !slices.Equal(ids(got), ids(all.Rows)) {
			t.Errorf("limit %d: paged = %v, want %v (no skips, no repeats)", limit, ids(got), ids(all.Rows))
		}
	}
}

func storeFilter(t *testing.T, h Harness) {
	x, y := h.NewTenant(t), h.NewTenant(t)
	r := h.Seed(t,
		h.row(x, 500, 10, tableA), // r0: the shared transaction, in store x at 10 ...
		h.row(y, 500, 99, tableA), // r1: ... and in store y at 99
		h.row(x, 600, 50, tableA), // r2: x's other transaction, in between
	)
	got := h.page(t, h.probe(x), nil, 10)
	// The shared transaction sits at 10 for x, below 600 at 50: y's row never
	// lifts it, and never appears.
	want(t, "x's rows", got.Rows, r[2].ID, r[0].ID)
	want(t, "y's rows", h.page(t, h.probe(y), nil, 10).Rows, r[1].ID)
	if n := len(h.page(t, h.probe(h.NewTenant(t)), nil, 10).Rows); n != 0 {
		t.Errorf("a store with no rows: %d rows", n)
	}
}

func skippedTables(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	r := h.Seed(t,
		h.row(tn, 100, 10, tableA),    // r0: transaction 100 ...
		h.row(tn, 100, 90, tableCost), // r1: ... with a late cost row
		h.row(tn, 200, 50, tableA),    // r2
		h.row(tn, 300, 70, tableCost), // r3: a transaction of cost rows only
	)
	f := h.probe(tn)
	want(t, "no skip", h.page(t, f, nil, 10).Rows, r[0].ID, r[1].ID, r[3].ID, r[2].ID)
	f.SkipTables = []string{tableCost}
	// The cost row neither shows nor lifts transaction 100 to 90, and the
	// cost-only transaction is no transaction at all: not a page slot, not
	// More.
	got := h.page(t, f, nil, 10)
	want(t, "skipping cost", got.Rows, r[2].ID, r[0].ID)
	one := h.page(t, f, nil, 1)
	want(t, "a page of one", one.Rows, r[2].ID)
	if !one.More {
		t.Error("More = false with transaction 100 left")
	}
	next := positionOf(one.Rows)
	last := h.page(t, f, &next, 1)
	want(t, "the next page", last.Rows, r[0].ID)
	if last.More {
		t.Error("More = true, but only a cost-only transaction is left")
	}
}

func dateWindow(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	r := h.Seed(t,
		h.row(tn, 100, 10, tableA),
		h.row(tn, 100, 90, tableCost),
		h.row(tn, 200, 50, tableA),
	)
	at := func(secs int) *time.Time { v := h.Now.Add(time.Duration(secs) * time.Second); return &v }
	f := h.probe(tn)
	f.From, f.To = at(5), at(60)
	// With the cost row, transaction 100 ends at 90, past To.
	want(t, "with cost rows", h.page(t, f, nil, 10).Rows, r[2].ID)
	// Without it, 100 ends at 10, inside the window.
	f.SkipTables = []string{tableCost}
	want(t, "without cost rows", h.page(t, f, nil, 10).Rows, r[2].ID, r[0].ID)
	// From is included and To excluded.
	f.From, f.To = at(10), at(50)
	want(t, "from included, to excluded", h.page(t, f, nil, 10).Rows, r[0].ID)
}

func rowFilters(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	ana := h.NewUser(t)
	member := h.row(tn, 100, 1, tableA)
	member.ActorKind, member.Actor = audit.ActorMember, ana
	r := h.Seed(t,
		member,                    // r0: transaction 100 by Ana
		h.row(tn, 100, 1, tableB), // r1: same transaction, by the system
		h.row(tn, 200, 2, tableB), // r2: system only
	)
	f := h.probe(tn)
	f.Tables = []string{tableA}
	want(t, "by table", h.page(t, f, nil, 10).Rows, r[0].ID, r[1].ID)
	f = h.probe(tn)
	kind := audit.ActorMember
	f.ActorKind = &kind
	want(t, "by actor kind", h.page(t, f, nil, 10).Rows, r[0].ID, r[1].ID)
	f.Actor = &ana
	want(t, "by member", h.page(t, f, nil, 10).Rows, r[0].ID, r[1].ID)
	other := h.NewUser(t)
	f.Actor = &other
	want(t, "by another member", h.page(t, f, nil, 10).Rows)
	system := audit.ActorSystem
	f = h.probe(tn)
	f.ActorKind = &system
	want(t, "by system", h.page(t, f, nil, 10).Rows, r[2].ID, r[0].ID, r[1].ID)
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y bytes.Buffer
	return json.Compact(&x, a) == nil && json.Compact(&y, b) == nil && bytes.Equal(x.Bytes(), y.Bytes())
}

func rowMapping(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	ana := h.NewUser(t)
	update := h.row(tn, 100, 1, tableA)
	update.Action, update.ActorKind, update.Actor = audit.RowUpdate, audit.ActorMember, ana
	update.Old = map[string]json.RawMessage{"name": json.RawMessage(`"Banco"`), "price_cents": json.RawMessage(`1500`), "note": json.RawMessage(`null`)}
	update.New = map[string]json.RawMessage{"name": json.RawMessage(`"Banco de couro"`), "price_cents": json.RawMessage(`1800`), "note": json.RawMessage(`null`)}
	insert := h.row(tn, 0, 2, tableA)
	insert.ActorKind = audit.ActorStore
	del := h.row(tn, 300, 3, tableB)
	del.Action, del.Old, del.New = audit.RowDelete, map[string]json.RawMessage{"ok": json.RawMessage(`true`)}, nil
	seeded := h.Seed(t, update, insert, del)
	got := h.page(t, h.probe(tn), nil, 10).Rows
	if len(got) != 3 {
		t.Fatalf("got %d rows, want 3", len(got))
	}
	for _, s := range seeded {
		var g audit.Row
		for _, r := range got {
			if r.ID == s.ID {
				g = r
			}
		}
		if g.ID != s.ID || g.Tenant != tn || g.Xact != s.Xact || !g.At.Equal(s.At) || g.Table != s.Table || g.Action != s.Action ||
			g.ActorKind != s.ActorKind || g.Actor != s.Actor {
			t.Errorf("row %d = %+v, want %+v", s.ID, g, s)
		}
		sameImage(t, s.ID, "old", g.Old, s.Old)
		sameImage(t, s.ID, "new", g.New, s.New)
	}
}

// sameImage checks a row image read back: absent stays absent, and every
// value is the same JSON.
func sameImage(t *testing.T, id int64, name string, got, want map[string]json.RawMessage) {
	t.Helper()
	if (got == nil) != (want == nil) || len(got) != len(want) {
		t.Errorf("row %d %s = %v, want %v", id, name, got, want)
		return
	}
	for k, v := range want {
		if !sameJSON(got[k], v) {
			t.Errorf("row %d %s[%s] = %s, want %s", id, name, k, got[k], v)
		}
	}
}

func purge(t *testing.T, h Harness) {
	tn, other := h.NewTenant(t), h.NewTenant(t)
	day := 24 * time.Hour
	old := func(tenant shared.TenantID, days int, table string) audit.Row {
		r := h.row(tenant, 0, 0, table)
		r.At = h.Now.Add(-time.Duration(days) * day)
		return r
	}
	// Past 12 months the purge policies allow; 400 and 380 days are past
	// them and before the cutoff, 300 days is inside the retention.
	r := h.Seed(t,
		old(tn, 400, tableA),    // r0 deleted
		old(tn, 380, tableB),    // r1 deleted
		old(tn, 300, tableA),    // r2 kept: newer than the cutoff
		old(other, 400, tableA), // r3 kept: another store's
	)
	cutoff := h.Now.Add(-350 * day)
	var n int64
	scope := appshared.Scope{TenantID: tn, System: true}
	err := h.Tx.WithinTx(appshared.WithScope(context.Background(), scope), func(ctx context.Context) error {
		var err error
		n, err = h.Rows.Purge(ctx, tn, cutoff)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("Purge = %d rows, want 2", n)
	}
	want(t, "the store's rows after", h.page(t, h.probe(tn), nil, 10).Rows, r[2].ID)
	want(t, "the other store's rows after", h.page(t, h.probe(other), nil, 10).Rows, r[3].ID)
}

func needsTx(t *testing.T, h Harness) {
	tn := h.NewTenant(t)
	if _, err := h.Rows.Page(context.Background(), h.probe(tn), nil, 10); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Page outside a transaction: %v, want ErrNoTransaction", err)
	}
	if _, err := h.Rows.Purge(context.Background(), tn, h.Now); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Purge outside a transaction: %v, want ErrNoTransaction", err)
	}
}
