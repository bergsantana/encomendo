package meta_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta/metafake"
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
