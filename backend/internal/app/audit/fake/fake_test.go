package fake_test

import (
	"context"
	"errors"
	"testing"
	"time"

	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	"github.com/bergsantana/encomendo/backend/internal/app/audit/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func inTx(t *testing.T, fn func(ctx context.Context)) {
	t.Helper()
	err := sharedfake.NewTxManager().WithinTx(context.Background(), func(ctx context.Context) error {
		fn(ctx)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The place of a transaction and the From/To window count only the rows
// Page returns: those of the store that are not in SkipTables. The rows of
// another store and a skipped cost row, though later, must not move them
// (RowFilter doc; step 8.9 pins the same in Postgres).
func TestRows_PositionAndWindowIgnoreOtherStoresAndSkippedRows(t *testing.T) {
	t.Parallel()
	store, other := shared.TenantID(testkit.NextID()), shared.TenantID(testkit.NextID())
	base := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	row := func(tenant shared.TenantID, id int64, xact uint64, at time.Time, table string) audit.Row {
		return audit.Row{Tenant: tenant, ID: id, Xact: xact, At: at, Table: table, Action: audit.RowUpdate, ActorKind: audit.ActorSystem}
	}
	rows := fake.NewRows(
		row(other, 1, 10, base.Add(30*time.Minute), "items"),       // another store's row, the latest and the lowest id
		row(store, 2, 10, base.Add(-10*time.Minute), "item_costs"), // skipped, though first
		row(store, 3, 10, base.Add(-20*time.Minute), "items"),      // the only row Page returns for xact 10
		row(store, 4, 11, base.Add(-5*time.Minute), "items"),
	)
	f := appaudit.RowFilter{Tenant: store, SkipTables: []string{"item_costs"}}

	inTx(t, func(ctx context.Context) {
		got, err := rows.Page(ctx, f, nil, 10)
		if err != nil {
			t.Fatal(err)
		}
		// Ordered by the returned rows alone: 11 (-5 min) before 10 (-20 min).
		if len(got.Rows) != 2 || got.Rows[0].Xact != 11 || got.Rows[1].ID != 3 || got.More {
			t.Fatalf("rows = %+v", got.Rows)
		}

		// A page of one ends at 11; the next starts after its position and
		// finds 10 whole, with no foreign or skipped row.
		first, err := rows.Page(ctx, f, nil, 1)
		if err != nil || len(first.Rows) != 1 || !first.More {
			t.Fatalf("first = %+v, %v", first, err)
		}
		pos := appaudit.Position{At: first.Rows[0].At, Xact: first.Rows[0].Xact, FirstRow: first.Rows[0].ID}
		next, err := rows.Page(ctx, f, &pos, 1)
		if err != nil || len(next.Rows) != 1 || next.Rows[0].ID != 3 || next.More {
			t.Fatalf("next = %+v, %v", next.Rows, err)
		}

		// The window: from -15 min keeps 11 only, as xact 10's own rows are
		// older; counting the other store's +30 min row would let it in.
		from := base.Add(-15 * time.Minute)
		windowed, err := rows.Page(ctx, appaudit.RowFilter{Tenant: store, SkipTables: f.SkipTables, From: &from}, nil, 10)
		if err != nil || len(windowed.Rows) != 1 || windowed.Rows[0].Xact != 11 {
			t.Errorf("From window = %+v, %v", windowed.Rows, err)
		}
		// To (excluded) at -12 min keeps 10 only; the skipped row at -10 min
		// would have kept 10 out of it if counted.
		to := base.Add(-12 * time.Minute)
		windowed, err = rows.Page(ctx, appaudit.RowFilter{Tenant: store, SkipTables: f.SkipTables, To: &to}, nil, 10)
		if err != nil || len(windowed.Rows) != 1 || windowed.Rows[0].Xact != 10 {
			t.Errorf("To window = %+v, %v", windowed.Rows, err)
		}
	})
}

func TestRows_RefuseToReadOutsideATransaction(t *testing.T) {
	t.Parallel()
	rows := fake.NewRows()
	ctx := context.Background()
	if _, err := rows.Page(ctx, appaudit.RowFilter{}, nil, 1); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Page: %v", err)
	}
	if _, err := rows.Purge(ctx, shared.TenantID{}, time.Now()); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Purge: %v", err)
	}
	if _, err := fake.NewNames(nil).Members(ctx, nil); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Members: %v", err)
	}
	if _, err := fake.NewLabels(nil).Labels(ctx, nil); !errors.Is(err, appshared.ErrNoTransaction) {
		t.Errorf("Labels: %v", err)
	}
}
