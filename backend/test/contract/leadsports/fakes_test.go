package leadsports

import (
	"fmt"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/leads/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The fake the use case tests rely on passes the same suite as the adapter.
func TestFakeLeads_Contract(t *testing.T) {
	t.Parallel()
	RunRepository(t, func(*testing.T) RepositoryHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		return RepositoryHarness{
			Leads: fake.NewLeads(), Tx: sharedfake.NewTxManager(), NewID: ids.NewID, Now: clock.Now,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			Ad: func(*testing.T, Store) shared.ID { return ids.NewID() },
		}
	})
}

func TestFakeEvents_Contract(t *testing.T) {
	t.Parallel()
	RunEvents(t, func(*testing.T) EventsHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		events := fake.NewEvents(ids, clock)
		n := 1000
		next := func() string { n++; return fmt.Sprint(n) }
		return EventsHarness{
			Inbox: events, Events: events, Tx: sharedfake.NewTxManager(), Now: clock.Now, NewMetaID: next,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			Connect: func(_ *testing.T, s Store) string { p := next(); events.ConnectPage(p, s.Tenant); return p },
		}
	})
}
