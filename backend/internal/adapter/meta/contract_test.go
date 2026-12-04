package meta_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/test/contract/adsports"
)

const (
	fakeAppID     = "100200300"
	fakeAppSecret = "fake-app-secret"
	fakeConfigID  = "400500600"
)

// newClient returns a Client against a fresh metafake that checks the app
// and every call's appsecret_proof.
func newClient(t *testing.T) (*meta.Client, *metafake.Server) {
	t.Helper()
	fake := metafake.New(metafake.Options{AppID: fakeAppID, AppSecret: fakeAppSecret, LoginConfigID: fakeConfigID})
	srv := httptest.NewServer(fake.Handler())
	t.Cleanup(srv.Close)
	c, err := meta.New(meta.Options{
		GraphBaseURL: srv.URL, DialogBaseURL: srv.URL, APIVersion: "v27.0", AppID: fakeAppID,
		AppSecret: meta.StaticSecret(fakeAppSecret), LoginConfigID: fakeConfigID,
		RedirectURL: "http://admin.localhost/api/v1/ads/meta/callback", RetryDelay: func() time.Duration { return 0 },
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, fake
}

// The adapter over the fake Meta passes the Connector's contract.
func TestClient_Contract(t *testing.T) {
	t.Parallel()
	adsports.RunConnector(t, func(t *testing.T) adsports.ConnectorHarness {
		c, fake := newClient(t)
		return adsports.ConnectorHarness{
			Connector: c,
			Code:      func(*testing.T) string { return fake.IssueCode() },
			Revoke:    func(*testing.T) { fake.RevokeAll() },
			Break:     func(_ *testing.T, on bool) { fake.Break(on) },
		}
	})
}

// The adapter over the fake Meta passes the Publisher's, Reporter's and
// Locator's contract.
func TestClient_PublisherContract(t *testing.T) {
	t.Parallel()
	adsports.RunPublisher(t, func(t *testing.T) adsports.PublisherHarness {
		c, fake := newClient(t)
		must := func(t *testing.T, err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		return adsports.PublisherHarness{
			Graph:   c,
			Code:    func(*testing.T) string { return fake.IssueCode() },
			Approve: func(t *testing.T, id string) { must(t, fake.ApproveAd(id)) },
			Reject:  func(t *testing.T, id, reason string) { must(t, fake.RejectAd(id, reason)) },
			Billing: func(_ *testing.T, account, _ string) { fake.SetAccountStatus(account, 3) },
			AddDay: func(t *testing.T, id string, d ads.Results) {
				must(t, fake.AddResults(id, metafake.DayResult{Day: d.Day.String(), SpendCents: d.Spend.Cents(), Reach: d.Reach,
					Impressions: d.Impressions, Clicks: d.Clicks, Convos: d.Conversations, Leads: d.Leads}))
			},
			// The case changed the budget once; three more use up the hour.
			UseBudgetChanges: func(t *testing.T, access appads.Secret, adSetID string) {
				for i := range 3 {
					b, err := ads.NewBudget(mustMoney(t, int64(5000+i)), mustMoney(t, 600))
					must(t, err)
					must(t, c.SetDailyBudget(t.Context(), access, adSetID, b))
				}
			},
			Revoke: func(*testing.T) { fake.RevokeAll() },
			Break:  func(_ *testing.T, on bool) { fake.Break(on) },
			SendLead: func(t *testing.T, page string) string {
				yes := true
				id, err := fake.SubmitLead(metafake.LeadInput{PageID: page, FormID: "611", Name: "Maria Souza",
					Phone: "+55 92 99123-4567", OptIn: &yes})
				must(t, err)
				return id
			},
		}
	})
}
