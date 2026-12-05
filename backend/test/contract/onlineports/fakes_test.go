package onlineports_test

import (
	"testing"
	"time"

	orderfake "github.com/bergsantana/encomendo/backend/internal/app/order/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	tenancyfake "github.com/bergsantana/encomendo/backend/internal/app/tenancy/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/onlineports"
)

func TestFakes_Contract(t *testing.T) {
	t.Parallel()
	t.Run("order", func(t *testing.T) {
		onlineports.Run(t, func(t *testing.T) onlineports.Harness {
			f, ids := orderfake.NewOnline(), sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)))
			return onlineports.Harness{Online: f, Tx: sharedfake.NewTxManager(), NewStore: func(_ *testing.T, ok bool) (shared.TenantID, shared.UserID) {
				id := shared.TenantID(ids.NewID())
				f.Set(id, ok)
				return id, shared.UserID(ids.NewID())
			}}
		})
	})
	t.Run("tenancy", func(t *testing.T) {
		onlineports.Run(t, func(t *testing.T) onlineports.Harness {
			f, ids := tenancyfake.NewOnline(), sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC)))
			return onlineports.Harness{Online: f, Tx: sharedfake.NewTxManager(), NewStore: func(_ *testing.T, ok bool) (shared.TenantID, shared.UserID) {
				id := shared.TenantID(ids.NewID())
				f.Set(id, ok)
				return id, shared.UserID(ids.NewID())
			}}
		})
	})
}
