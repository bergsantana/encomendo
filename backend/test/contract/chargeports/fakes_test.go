package chargeports

import (
	"crypto/sha256"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/charge/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	domcustomer "github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The in-memory repositories the use case tests rely on pass the same suite
// as Postgres (test/integration/postgres/charge_contract_test.go).
func TestFakeRepositories_Contract(t *testing.T) {
	RunReposContract(t, func(*testing.T) ReposHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 2, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		ledger := fake.NewLedger().WithClock(clock)
		return ReposHarness{
			Accounts: ledger.Accounts(), Charges: ledger.Charges(), StoreCharges: ledger.StoreCharges(), Inbox: ledger.Inbox(), Reports: ledger.Reports(),
			Tx: sharedfake.NewTxManager(), NewID: ids.NewID,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			NewOrder: func(*testing.T, shared.TenantID) shared.OrderID { return shared.OrderID(ids.NewID()) },
			NewStoreOrder: func(_ *testing.T, tenant shared.TenantID) StoreOrder {
				id := ids.NewID()
				o := StoreOrder{ID: shared.OrderID(id), Token: shared.Secret(sha256.Sum256(id[:])), Owed: 100000}
				ledger.AddOrder(tenant, o.ID, o.Token, o.Owed)
				// A store page order owing all of it has a saldo (ADR 0048).
				ledger.SetStoreBalance(tenant, o.ID, 1, true)
				return o
			},
			Deliver: func(t *testing.T, s Store, providerEventID, body string) bool {
				return ledger.Deliver(s.Tenant, ids.NewID(), providerEventID, "PAYMENT_RECEIVED", []byte(body), clock.Now())
			},
		}
	})
}

// The fake OrderDocuments passes the suite Postgres runs over
// store_order_document (ADR 0042).
func TestFakeOrderDocuments_Contract(t *testing.T) {
	RunOrderDocumentsContract(t, func(*testing.T) DocumentsHarness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)))
		docs := fake.NewOrderDocuments()
		return DocumentsHarness{
			Documents: docs, Tx: sharedfake.NewTxManager(),
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			NewStoreOrder: func(_ *testing.T, tenant shared.TenantID, doc domcustomer.Document) shared.Secret {
				id := ids.NewID()
				token := shared.Secret(sha256.Sum256(id[:]))
				docs.Add(tenant, token, doc)
				return token
			},
		}
	})
}
