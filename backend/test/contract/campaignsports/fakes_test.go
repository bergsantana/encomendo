package campaignsports

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/campaigns/fake"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The fakes the use case tests rely on pass the same suites as the
// adapters.
func TestFakes_Contract(t *testing.T) {
	t.Parallel()
	Run(t, func(*testing.T) Harness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		accounts, consents, camps := fake.NewAccounts(), fake.NewConsents(), fake.NewCampaigns()
		recipients := fake.NewRecipients(ids, camps)
		audience := fake.NewAudience(consents, recipients)
		events := fake.NewEvents(accounts, ids, clock)
		var meta atomic.Int64
		next := func() string { return strconv.FormatInt(1000+meta.Add(1), 10) }
		tx := sharedfake.NewTxManager()
		return Harness{
			Accounts: accounts, Asking: accounts, Consents: consents, Templates: fake.NewTemplates(camps), Campaigns: camps,
			Recipients: recipients, Audience: audience, Inbox: events, Events: events, Tx: tx,
			NewID: ids.NewID, NewMetaID: next,
			Now: func() time.Time { clock.Advance(time.Millisecond); return clock.Now() },
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			Customer: func(_ *testing.T, s Store, phone, name string, orders ...Order) {
				c := fake.Customer{Phone: phone, Name: name}
				for _, o := range orders {
					c.Orders = append(c.Orders, fake.Order{PlacedAt: o.PlacedAt, Cancelled: o.Cancelled})
				}
				audience.AddCustomer(s.Tenant, c)
			},
			Lead: func(_ *testing.T, s Store, phone, name string, status leads.Status, erased bool) shared.ID {
				audience.AddLead(s.Tenant, fake.Lead{Phone: phone, Name: name, Status: status, Erased: erased})
				return ids.NewID()
			},
			Place: func(_ *testing.T, s Store, fn func(ctx context.Context, order shared.OrderID, number int) error) error {
				return tx.WithinTx(appshared.WithScope(context.Background(), s.page()), func(ctx context.Context) error {
					return fn(ctx, shared.OrderID(ids.NewID()), 7)
				})
			},
		}
	})
}
