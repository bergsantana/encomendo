package adsports

import (
	"sync"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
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

func TestFakePublisher_Contract(t *testing.T) {
	t.Parallel()
	RunPublisher(t, func(*testing.T) PublisherHarness {
		c := fake.NewConnector()
		var mu sync.Mutex
		days := map[string][]ads.Results{}
		return PublisherHarness{
			Graph:   c,
			Code:    func(*testing.T) string { return c.IssueCode() },
			Approve: func(_ *testing.T, id string) { c.SetAdState(id, appads.AdState{Review: appads.ReviewApproved}) },
			Reject: func(_ *testing.T, id, reason string) {
				c.SetAdState(id, appads.AdState{Review: appads.ReviewRejected, Reason: reason})
			},
			Billing: func(_ *testing.T, _, id string) {
				c.SetAdState(id, appads.AdState{Review: appads.ReviewApproved, Issue: ads.IssueBilling})
			},
			AddDay: func(t *testing.T, id string, day ads.Results) {
				mu.Lock()
				defer mu.Unlock()
				days[id] = append(days[id], day)
				life, err := ads.SumDays(days[id])
				if err != nil {
					t.Fatal(err)
				}
				life.Reach, life.HasReach = day.Reach, true
				c.SetResults(id, days[id], life)
			},
			UseBudgetChanges: func(*testing.T, appads.Secret, string) { c.LimitBudgets(true) },
			Revoke:           func(*testing.T) { c.RefuseTokens(true) },
			Break: func(_ *testing.T, on bool) {
				var err error
				if on {
					err = appads.ErrMetaUnavailable
				}
				c.Fail("MinimumBudget", err)
			},
		}
	})
}

func TestFakeAds_Contract(t *testing.T) {
	t.Parallel()
	RunAds(t, func(*testing.T) AdsHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		repo := fake.NewAds()
		return AdsHarness{
			Ads: repo, Tx: sharedfake.NewTxManager(), Now: clock.Now, NewID: ids.NewID,
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			Item: func(_ *testing.T, s Store) shared.ID {
				id := ids.NewID()
				repo.AllowTarget(s.Tenant, id)
				return id
			},
		}
	})
}
