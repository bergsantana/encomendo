package adsports

import (
	"sync"
	"testing"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/app/ads/fake"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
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
			SendLead: func(_ *testing.T, page string) string {
				yes := true
				c.PutLead(page, "880000001", appads.MetaLead{FormID: "611", OptIn: &yes, Fields: []appads.LeadField{
					{Name: "full_name", Values: []string{"Maria Souza"}}, {Name: "phone_number", Values: []string{"+55 92 99123-4567"}},
				}})
				return "880000001"
			},
			Revoke: func(*testing.T) { c.RefuseTokens(true) },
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
			Order: func(_ *testing.T, s Store, ad shared.ID, o OrderOfAd) {
				m, _ := shared.NewMoney(o.TotalCents, "BRL")
				repo.AddOrder(s.Tenant, ad, fake.OrderOfAd{PlacedAt: o.PlacedAt, Total: m, Cancelled: o.Cancelled})
			},
		}
	})
}

func TestFakeConversionQueue_Contract(t *testing.T) {
	t.Parallel()
	RunConversionQueue(t, func(*testing.T) QueueHarness {
		clock := sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC))
		ids := sharedfake.NewIDs(clock)
		q := fake.NewConversionQueue()
		return QueueHarness{
			Queue: q, Tx: sharedfake.NewTxManager(), Now: clock.Now, Email: "ana@example.com",
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
			Seed: func(t *testing.T, s Store, spec SeedSpec) (shared.OrderID, shared.ID) {
				return fakeSeed(t, q, s, spec, ids.NewID)
			},
		}
	})
}

// fakeSeed is SeedSpec on the in-memory queue.
func fakeSeed(t *testing.T, q *fake.ConversionQueue, s Store, spec SeedSpec, newID func() shared.ID) (shared.OrderID, shared.ID) {
	t.Helper()
	value, err := shared.NewMoney(100_000, "BRL")
	if err != nil {
		t.Fatal(err)
	}
	ord, id := shared.OrderID(newID()), newID()
	expires := spec.MatchExpires
	if expires.IsZero() {
		expires = spec.At.Add(order.MeasurementWindow)
	}
	p := appads.PendingConversion{
		Conversion: order.Conversion{
			ID: id, Order: ord, Kind: order.ConversionPurchase, At: spec.At, Value: value,
			SourceURL: "https://loja.encomendo.test/", UserAgent: "Mozilla/5.0", IP: "203.0.113.7",
		},
		Email: "ana@example.com", Phone: "92999990000", FBC: "fb.1.1.IwAR0AbC",
	}
	if spec.Stopped {
		p.FBC, p.Phone = "", ""
	}
	row := q.Add(s.Tenant, p)
	row.ClickExpires, row.Cancelled, row.Stopped = expires, spec.Cancelled, spec.Stopped
	if spec.PaymentSent {
		pay := q.Add(s.Tenant, appads.PendingConversion{
			Conversion: order.Conversion{ID: newID(), Order: ord, Kind: order.ConversionPayment, At: spec.At, Value: value},
			Email:      p.Email, Phone: p.Phone, FBC: p.FBC,
		})
		pay.SentAt, pay.ClickExpires = spec.At, expires
	}
	return ord, id
}

func TestFakeSettings_Contract(t *testing.T) {
	t.Parallel()
	RunSettings(t, func(*testing.T) SettingsHarness {
		ids := sharedfake.NewIDs(sharedfake.NewClock(time.Date(2026, 12, 4, 15, 0, 0, 0, time.UTC)))
		return SettingsHarness{
			Settings: fake.NewSettings(), Tx: sharedfake.NewTxManager(),
			NewStore: func(*testing.T) Store {
				return Store{Tenant: shared.TenantID(ids.NewID()), User: shared.UserID(ids.NewID())}
			},
		}
	})
}
