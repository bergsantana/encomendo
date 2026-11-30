package auditports

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/audit/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestFakeRows_Contract(t *testing.T) {
	RunRowsContract(t, func(*testing.T) Harness {
		start := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
		ids := sharedfake.NewIDs(sharedfake.NewClock(start))
		rows := fake.NewRows()
		var next int64
		return Harness{
			Rows:      rows,
			Tx:        sharedfake.NewTxManager(),
			NewTenant: func(*testing.T) shared.TenantID { return shared.TenantID(ids.NewID()) },
			NewUser:   func(*testing.T) shared.UserID { return shared.UserID(ids.NewID()) },
			Seed: func(_ *testing.T, in ...audit.Row) []audit.Row {
				out := make([]audit.Row, len(in))
				for i, r := range in {
					next++
					r.ID = next
					out[i] = r
				}
				rows.Add(out...)
				return out
			},
			Now: start,
		}
	})
}
