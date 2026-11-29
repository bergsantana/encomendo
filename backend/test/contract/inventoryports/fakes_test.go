package inventoryports

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/inventory/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The in-memory repository the use case tests rely on passes the same suite
// as Postgres (test/integration/postgres/inventory_contract_test.go, step 6.10).
func TestFakeRepository_Contract(t *testing.T) {
	RunRepositoryContract(t, func(t *testing.T) RepositoryHarness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)))
		repo := fake.NewRepository()
		return RepositoryHarness{
			Repo:  repo,
			Tx:    sharedfake.NewTxManager(),
			NewID: ids.NewID,
			NewStore: func(*testing.T) Store {
				s := Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
				repo.NameUser(s.Tenant, s.User, "Ana Souza")
				return s
			},
			NewCatalogItem: func(*testing.T, shared.TenantID) shared.ItemID { return shared.ItemID(ids.NewID()) },
			NewOrder:       func(*testing.T, shared.TenantID) shared.OrderID { return shared.OrderID(ids.NewID()) },
			OnStore:        func(*testing.T, shared.TenantID, shared.ItemID) {},
			OffStore:       func(_ *testing.T, _ shared.TenantID, item shared.ItemID) { repo.HideFromStore(item) },
		}
	})
}
