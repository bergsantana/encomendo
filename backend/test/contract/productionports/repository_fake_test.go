package productionports

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/production/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

var epoch = time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)

// The in-memory repository the use case tests rely on passes the same suite
// as Postgres (test/integration/postgres/production_contract_test.go, step
// 6.10).
func TestFakeRepository_Contract(t *testing.T) {
	RunRepositoryContract(t, func(t *testing.T) RepositoryHarness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(epoch))
		return RepositoryHarness{
			Repo:  fake.NewRepository(),
			Tx:    sharedfake.NewTxManager(),
			NewID: ids.NewID,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			NewOrder: func(*testing.T, shared.TenantID) shared.OrderID { return shared.OrderID(ids.NewID()) },
			NewItem: func(*testing.T, shared.TenantID, shared.OrderID) shared.OrderItemID {
				return shared.OrderItemID(ids.NewID())
			},
		}
	})
}
