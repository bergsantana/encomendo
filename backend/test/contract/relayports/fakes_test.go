package relayports

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/relay"
	"github.com/bergsantana/encomendo/backend/internal/app/relay/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var start = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func TestFakeStore_Contract(t *testing.T) {
	t.Parallel()
	RunContract(t, func(*testing.T) Harness {
		store := fake.NewStore()
		ids := sharedfake.NewIDs(sharedfake.NewClock(start))
		var next int64
		return Harness{
			Store: store, Tx: sharedfake.NewTxManager(), Now: start,
			A: shared.TenantID(ids.NewID()), B: shared.TenantID(ids.NewID()),
			Seed: func(_ *testing.T, tenant shared.TenantID, e Seeded) int64 {
				next++
				r := fake.Row{Tenant: tenant, Event: relay.Event{ID: next, Name: e.Name, Payload: []byte(`{}`)}}
				if e.PublishedAt != nil {
					r.PublishedAt = *e.PublishedAt
				}
				if e.NextAttempt != nil {
					r.NextAt = *e.NextAttempt
				}
				if e.FailedAt != nil {
					r.FailedAt = *e.FailedAt
				}
				store.Put(r)
				return next
			},
		}
	})
}
