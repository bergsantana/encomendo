package billingports

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/billing/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

// The in-memory Store the use case tests rely on passes the same suite as
// Postgres (test/integration/postgres/billing_contract_test.go).
func TestFakeStore_Contract(t *testing.T) {
	RunContract(t, func(t *testing.T) Harness {
		clock := sharedfake.NewClock(time.Date(2027, 3, 10, 13, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		store := fake.NewStore(testkit.BillingCatalogue(t))
		return Harness{
			Repo: store, Inbox: store, Tx: sharedfake.NewTxManager(), NewID: ids.NewID,
			NewStore: func(*testing.T) Store {
				s := Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID()), CreatedAt: clock.Now()}
				store.AddStore(s.Tenant, s.CreatedAt)
				return s
			},
			Deliver: func(_ *testing.T, s Store, asaasID, body string) bool {
				return store.Deliver(s.Tenant, ids.NewID(), asaasID, "PAYMENT_RECEIVED", []byte(body), time.Now())
			},
			NextAction: func(_ *testing.T, s Store) time.Time {
				_, next, _ := store.SubscriptionOf(s.Tenant)
				return next
			},
		}
	})
}
