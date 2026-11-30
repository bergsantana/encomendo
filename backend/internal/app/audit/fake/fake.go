// Package fake holds in-memory versions of app/audit's driven ports.
package fake

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Rows is an appaudit.Rows over a slice of rows, with the transaction-page
// semantics of the Postgres repository: whole transactions, newest first by
// (latest row time, Xact, first row id), filtered on the store.
type Rows struct {
	mu      sync.Mutex
	rows    []audit.Row
	filters []appaudit.RowFilter
	purged  []time.Time
}

var _ appaudit.Rows = (*Rows)(nil)

// NewRows returns Rows holding rows.
func NewRows(rows ...audit.Row) *Rows { return &Rows{rows: slices.Clone(rows)} }

// Add appends rows to the log.
func (r *Rows) Add(rows ...audit.Row) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, rows...)
}

// Len returns how many rows the log holds.
func (r *Rows) Len() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.rows)
}

// Filters returns the filter of every Page call so far, oldest first.
func (r *Rows) Filters() []appaudit.RowFilter {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.filters)
}

// PurgeCutoffs returns the "before" of every Purge call so far.
func (r *Rows) PurgeCutoffs() []time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.purged)
}

// tx is one transaction's rows, in row order, with its position.
type tx struct {
	rows []audit.Row
	pos  appaudit.Position
}

// Page implements appaudit.Rows. Like the Postgres repository, it fails
// outside a transaction.
func (r *Rows) Page(ctx context.Context, f appaudit.RowFilter, after *appaudit.Position, limit int) (appaudit.RowPage, error) {
	if !sharedfake.InTx(ctx) {
		return appaudit.RowPage{}, appshared.ErrNoTransaction
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.filters = append(r.filters, f)
	var picked []tx
	for _, t := range r.transactions(f.Tenant, f.SkipTables) {
		if qualifies(t, f) && (after == nil || before(t.pos, *after)) {
			picked = append(picked, t)
		}
	}
	sort.Slice(picked, func(i, j int) bool { return before(picked[j].pos, picked[i].pos) })
	page := appaudit.RowPage{More: len(picked) > limit}
	for _, t := range picked[:min(limit, len(picked))] {
		page.Rows = append(page.Rows, t.rows...)
	}
	return page, nil
}

// transactions groups the store's rows, minus skip, into transactions: by
// Xact, or by row for a row with no Xact.
func (r *Rows) transactions(tenant shared.TenantID, skip []string) []tx {
	type key struct {
		xact uint64
		row  int64
	}
	groups := map[key]*tx{}
	var order []key
	for _, row := range r.rows {
		if row.Tenant != tenant || slices.Contains(skip, row.Table) {
			continue
		}
		k := key{xact: row.Xact}
		if row.Xact == 0 {
			k.row = row.ID
		}
		if groups[k] == nil {
			groups[k] = &tx{pos: appaudit.Position{At: row.At, Xact: row.Xact, FirstRow: row.ID}}
			order = append(order, k)
		}
		g := groups[k]
		g.rows = append(g.rows, row)
		if row.At.After(g.pos.At) {
			g.pos.At = row.At
		}
		g.pos.FirstRow = min(g.pos.FirstRow, row.ID)
	}
	out := make([]tx, 0, len(order))
	for _, k := range order {
		sort.Slice(groups[k].rows, func(i, j int) bool { return groups[k].rows[i].ID < groups[k].rows[j].ID })
		out = append(out, *groups[k])
	}
	return out
}

// qualifies applies the table, actor and date parts of the filter.
func qualifies(t tx, f appaudit.RowFilter) bool {
	if f.From != nil && t.pos.At.Before(*f.From) {
		return false
	}
	if f.To != nil && !t.pos.At.Before(*f.To) {
		return false
	}
	return slices.ContainsFunc(t.rows, func(row audit.Row) bool {
		switch {
		case len(f.Tables) > 0 && !slices.Contains(f.Tables, row.Table):
			return false
		case f.ActorKind != nil && row.ActorKind != *f.ActorKind:
			return false
		case f.Actor != nil && row.Actor != *f.Actor:
			return false
		}
		return true
	})
}

// before reports whether a sorts before b in the newest-first order, that
// is, whether a is older.
func before(a, b appaudit.Position) bool {
	if !a.At.Equal(b.At) {
		return a.At.Before(b.At)
	}
	if a.Xact != b.Xact {
		return a.Xact < b.Xact
	}
	return a.FirstRow < b.FirstRow
}

// Purge implements appaudit.Rows: it removes the store's rows older than
// before and no other store's.
func (r *Rows) Purge(ctx context.Context, tenant shared.TenantID, cutoff time.Time) (int64, error) {
	if !sharedfake.InTx(ctx) {
		return 0, appshared.ErrNoTransaction
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purged = append(r.purged, cutoff)
	var kept []audit.Row
	var n int64
	for _, row := range r.rows {
		if row.Tenant == tenant && row.At.Before(cutoff) {
			n++
			continue
		}
		kept = append(kept, row)
	}
	r.rows = kept
	return n, nil
}

// Names is an appaudit.Names over a map. A name the test did not add is
// unknown, as for a user the repository cannot find.
type Names struct {
	mu    sync.Mutex
	names map[shared.UserID]string
	calls int
}

var _ appaudit.Names = (*Names)(nil)

// NewNames returns Names that knows names.
func NewNames(names map[shared.UserID]string) *Names { return &Names{names: names} }

// Members implements appaudit.Names.
func (n *Names) Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error) {
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls++
	out := map[shared.UserID]string{}
	for _, id := range ids {
		if name, ok := n.names[id]; ok {
			out[id] = name
		}
	}
	return out, nil
}

// Calls returns how many times Members was called.
func (n *Names) Calls() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.calls
}

// Labels is an appaudit.Labels over a map. A subject the test did not add
// is one the reader may not read.
type Labels struct {
	mu     sync.Mutex
	labels map[audit.Subject]string
	asked  [][]audit.Subject
}

var _ appaudit.Labels = (*Labels)(nil)

// NewLabels returns Labels that knows labels, keyed by Kind and ID.
func NewLabels(labels map[audit.Subject]string) *Labels { return &Labels{labels: labels} }

// Labels implements appaudit.Labels.
func (l *Labels) Labels(ctx context.Context, subjects []audit.Subject) (map[audit.Subject]string, error) {
	if !sharedfake.InTx(ctx) {
		return nil, appshared.ErrNoTransaction
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked = append(l.asked, slices.Clone(subjects))
	out := map[audit.Subject]string{}
	for _, s := range subjects {
		if label, ok := l.labels[s]; ok {
			out[s] = label
		}
	}
	return out, nil
}

// Asked returns the subjects of every call, oldest first.
func (l *Labels) Asked() [][]audit.Subject {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.asked)
}

// Zone is an appaudit.StoreZone with a fixed time zone.
type Zone struct{ loc *time.Location }

var _ appaudit.StoreZone = Zone{}

// NewZone returns a store zone in loc.
func NewZone(loc *time.Location) Zone { return Zone{loc: loc} }

// Location implements appaudit.StoreZone.
func (z Zone) Location(context.Context) (*time.Location, error) { return z.loc, nil }
