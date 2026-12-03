package shippingports

import (
	"testing"
	"time"

	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shipping/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The in-memory repositories the use case tests rely on pass the same suite
// as Postgres (test/integration/postgres/shipping_contract_test.go, step 11.8).
func TestFakeRepositories_Contract(t *testing.T) {
	t.Parallel()
	Run(t, func(*testing.T) Harness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		store := fake.NewStore(clock, ids)
		return Harness{
			Settings: store.Settings(), Connections: store.Connections(), Shipments: store.Shipments(), Events: store.Events(),
			StoreSource: store.StoreSource(), StoreRules: store.StoreRules(), ClientReads: store.ClientReads(), Inbox: store.Inbox(),
			Tx: sharedfake.NewTxManager(), NewID: ids.NewID, Now: clock.Now,
			Expire: func(*testing.T, Store) { clock.Advance(2 * time.Hour) },
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			NewOrder: func(*testing.T, shared.TenantID) shared.OrderID { return shared.OrderID(ids.NewID()) },
			LinkClient: func(_ *testing.T, _ shared.TenantID, order shared.OrderID) shared.ClientAccountID {
				account := shared.ClientAccountID(ids.NewID())
				store.LinkClientOrder(order, account)
				return account
			},
		}
	})
}
