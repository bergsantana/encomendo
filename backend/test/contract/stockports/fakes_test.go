package stockports

import (
	"context"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/testkit"
)

func TestFakeStockReserver(t *testing.T) {
	Run(t, func(t *testing.T) Harness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)))
		r := fake.NewStockReserver()
		return Harness{
			Reserver: r,
			Tx:       sharedfake.NewTxManager(),
			Context: func(t *testing.T) context.Context {
				return authz.WithPrincipal(context.Background(), testkit.Staff(t, shared.TenantID(ids.NewID()), shared.RoleStaff))
			},
			NewItem: func(*testing.T, context.Context) shared.ItemID { return shared.ItemID(ids.NewID()) },
			Stock: func(_ *testing.T, _ context.Context, item shared.ItemID, choices []shared.ChoiceID, units int) {
				r.Stock(item, choices, units)
			},
			NewOrderItem: func(_ *testing.T, _ context.Context, n int) (shared.OrderID, []shared.OrderItemID) {
				items := make([]shared.OrderItemID, n)
				for i := range items {
					items[i] = shared.OrderItemID(ids.NewID())
				}
				return shared.OrderID(ids.NewID()), items
			},
			NewChoice: func() shared.ChoiceID { return shared.ChoiceID(ids.NewID()) },
		}
	})
}
