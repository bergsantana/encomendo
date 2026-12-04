package adsports

import (
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The fakes the use case tests rely on pass the same suites as the adapters.
func TestFakeConnector_Contract(t *testing.T) {
	t.Parallel()
	RunConnector(t, func(*testing.T) ConnectorHarness {
		c := fake.NewConnector()
		return ConnectorHarness{
			Connector: c,
			Code:      func(*testing.T) string { return c.IssueCode() },
			Revoke:    func(*testing.T) { c.RefuseTokens(true) },
			Break: func(_ *testing.T, on bool) {
				var err error
				if on {
					err = appads.ErrMetaUnavailable
				}
				c.Fail("ListPages", err)
			},
		}
	})
}

func TestFakeConnections_Contract(t *testing.T) {
	t.Parallel()
	RunConnections(t, func(*testing.T) ConnectionsHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		return ConnectionsHarness{
			Connections: fake.NewConnections(), Tx: sharedfake.NewTxManager(), Now: clock.Now,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
		}
	})
}
