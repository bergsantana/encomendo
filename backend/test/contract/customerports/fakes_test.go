package customerports

import (
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/customer/fake"
	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	orderfake "github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestFakeRepository_Contract(t *testing.T) {
	RunRepositoryContract(t, func(*testing.T) Harness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)))
		store := fake.NewStore()
		return Harness{
			Customers: store,
			Tx:        sharedfake.NewTxManager(),
			NewID:     ids.NewID,
			NewTenant: func(*testing.T) shared.TenantID { return shared.TenantID(ids.NewID()) },
			AddOrder: func(_ *testing.T, _ shared.TenantID, id shared.CustomerID, at time.Time) {
				store.AddOrder(id, at)
			},
		}
	})
}

// The store page's customer port is apporder.Customers' (the order fake's
// Customers); Postgres runs the same suite over store_customer.
func TestFakeStoreCustomers_Contract(t *testing.T) {
	RunStoreCustomerContract(t, func(*testing.T) StoreHarness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)))
		customers := orderfake.NewCustomers(ids.NewID)
		return StoreHarness{
			Customers: customers,
			Tx:        sharedfake.NewTxManager(),
			NewTenant: func(*testing.T) shared.TenantID { return shared.TenantID(ids.NewID()) },
			NameOf: func(_ *testing.T, tenant shared.TenantID, id shared.CustomerID) (string, bool) {
				return customers.NameIn(tenant, id)
			},
			NewUser: func(*testing.T, shared.TenantID) shared.UserID { return shared.UserID(ids.NewID()) },
			AddStaffCustomer: func(_ *testing.T, tenant shared.TenantID, phone, name string, doc customer.Document) shared.CustomerID {
				id := shared.CustomerID(ids.NewID())
				customers.AddIn(tenant, apporder.CustomerFacts{ID: id, Name: name, Phone: phone, Document: doc})
				return id
			},
			DocumentOf: func(_ *testing.T, _ shared.TenantID, id shared.CustomerID) customer.Document {
				return customers.DocumentOf(id)
			},
		}
	})
}
