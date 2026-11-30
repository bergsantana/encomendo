package audit

import (
	"context"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Position is where a page of transactions ended: the last transaction it
// held. Transactions are ordered by (At, Xact, FirstRow), newest first, and
// the next page starts strictly after the position. FirstRow breaks the tie
// for rows written before 0023, which carry no transaction (Xact 0) and are
// each their own.
type Position struct {
	At       time.Time // the latest row time of the transaction
	Xact     uint64
	FirstRow int64 // the lowest row id of the transaction
}

// RowFilter says which transactions Rows.Page picks.
//
// A row qualifies when it belongs to Tenant, is in Tables (any table when
// Tables is empty), is not in SkipTables, and matches ActorKind and Actor
// when they are set. A transaction qualifies when it has a qualifying row
// and its latest row time is within From (included) and To (excluded). Page
// returns every row of a qualifying transaction that belongs to Tenant and
// is not in SkipTables, so one write is never cut in the middle.
//
// A transaction's "latest row time", its "first row id" (so its Position)
// and the From and To window are computed only over those returned rows: the
// rows of Tenant that are not in SkipTables. A row of another store (one
// transaction can write under several, such as a client deleting their
// account) or a skipped cost row never moves a transaction's place or lets
// it in or out of the window, so the Position the service rebuilds from the
// returned rows is the one the query ordered by.
type RowFilter struct {
	// Tenant is the reader's store. The repository filters on it as well as
	// on RLS, which is only the third line of defense (ADR 0034).
	Tenant     shared.TenantID
	Tables     []string
	SkipTables []string
	ActorKind  *audit.ActorKind
	Actor      *shared.UserID
	From, To   *time.Time
}

// RowPage is one page of whole transactions, newest first by Position. Each
// transaction's rows are in row order. More says whether older transactions
// match the filter.
type RowPage struct {
	Rows []audit.Row
	More bool
}

// Rows reads and purges the audit log. adapter/postgres implements it, in
// the caller's transaction.
type Rows interface {
	// Page returns at most limit whole transactions that match f and come
	// after position (the first page when after is nil), ordered by
	// (latest row time, Xact, first row id) descending, each computed over
	// the rows Page returns (see RowFilter).
	Page(ctx context.Context, f RowFilter, after *Position, limit int) (RowPage, error)
	// Purge deletes the rows of tenant older than before and returns how
	// many. It never touches another store's rows.
	Purge(ctx context.Context, tenant shared.TenantID, before time.Time) (int64, error)
}

// Names gives the names of staff members. adapter/inproc implements it
// over tenancy's members and the global users table, so a member who has
// left keeps their name.
type Names interface {
	// Members returns the name of each id it knows; an unknown id is left
	// out of the map.
	Members(ctx context.Context, ids []shared.UserID) (map[shared.UserID]string, error)
}

// Labels names the subjects whose rows carry no label, such as an order's
// number. adapter/inproc implements it through each context's own read use
// case, in the reader's own staff transaction and with that use case's
// normal permission. It never reads in a system scope.
type Labels interface {
	// Labels returns the label of each subject it could read, keyed by the
	// subject as given (Kind and ID, no Label). A subject the reader may
	// not read, or that is gone, is left out of the map.
	Labels(ctx context.Context, subjects []audit.Subject) (map[audit.Subject]string, error)
}

// StoreZone gives the store's time zone, which the from and to dates of a
// filter count in (ADR 0030). adapter/inproc implements it over the tenancy
// settings, as it does for schedule.
type StoreZone interface {
	Location(ctx context.Context) (*time.Location, error)
}
