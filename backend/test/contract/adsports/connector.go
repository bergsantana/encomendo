// Package adsports holds the contract suites of app/ads's ports: the Meta
// Connector, run against the fake (app/ads/fake) in make test and against
// adapter/meta over metafake, and the Connections repository, run against
// the fake and against Postgres in make test-integration (backend/CLAUDE.md,
// Testing). A fake that fails them is a bug.
package adsports

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ConnectorHarness is a Connector under test, with the levers the suite
// pulls to play what only Meta does.
type ConnectorHarness struct {
	Connector appads.Connector
	// Code returns an authorization code ExchangeCode accepts once.
	Code func(t *testing.T) string
	// Revoke makes every token fail, as a Dono who removed the app does.
	Revoke func(t *testing.T)
	// Break makes Meta answer an outage (on) or heals it (off).
	Break func(t *testing.T, on bool)
}

type connectorCase struct {
	name string
	run  func(*testing.T, ConnectorHarness)
}

// ConnectorCases are the contract of appads.Connector.
var ConnectorCases = []connectorCase{
	{"AuthorizeURL carries the state", connectorAuthorizeURL},
	{"ExchangeCode gives a token and the business, once per code", connectorExchange},
	{"the lists name Pages, ad accounts with a currency and datasets", connectorLists},
	{"a Page's own token subscribes it to leadgen", connectorSubscribe},
	{"a Page the token does not reach gives no token", connectorUnknownPage},
	{"Revoke stops the token", connectorRevoke},
	{"a revoked token is ErrMetaUnauthorized", connectorRevoked},
	{"an outage is ErrMetaUnavailable and carries no token", connectorOutage},
}

// RunConnector runs every case; fresh makes a new harness for each.
func RunConnector(t *testing.T, fresh func(t *testing.T) ConnectorHarness) {
	t.Helper()
	for _, c := range ConnectorCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, fresh(t))
		})
	}
}

func login(t *testing.T, h ConnectorHarness) appads.Login {
	t.Helper()
	l, err := h.Connector.ExchangeCode(t.Context(), h.Code(t))
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	return l
}

func connectorAuthorizeURL(t *testing.T, h ConnectorHarness) {
	const state = "st/at+e=1"
	u, err := url.Parse(h.Connector.AuthorizeURL(state))
	if err != nil || u.Query().Get("state") != state {
		t.Errorf("AuthorizeURL = %v, %v; want the state %q in the query", u, err, state)
	}
}

func connectorExchange(t *testing.T, h ConnectorHarness) {
	code := h.Code(t)
	l, err := h.Connector.ExchangeCode(t.Context(), code)
	if err != nil || l.Access.IsZero() || l.BusinessID == "" || l.ExpiresIn < 0 {
		t.Fatalf("ExchangeCode = %+v, %v", l, err)
	}
	_, err = h.Connector.ExchangeCode(t.Context(), code)
	if err == nil || strings.Contains(err.Error(), l.Access.Reveal()) || strings.Contains(err.Error(), code) {
		t.Errorf("a used code = %v; want a refusal naming no token or code", err)
	}
	if _, err := h.Connector.ExchangeCode(t.Context(), "never-issued"); err == nil {
		t.Error("an unknown code gave a token")
	}
}

func connectorLists(t *testing.T, h ConnectorHarness) {
	l := login(t, h)
	pages, err := h.Connector.ListPages(t.Context(), l.Access)
	if err != nil || len(pages) == 0 || pages[0].ID == "" || pages[0].Name == "" {
		t.Fatalf("ListPages = %+v, %v", pages, err)
	}
	accounts, err := h.Connector.ListAdAccounts(t.Context(), l.Access)
	if err != nil || len(accounts) == 0 {
		t.Fatalf("ListAdAccounts = %+v, %v", accounts, err)
	}
	brl := false
	for _, a := range accounts {
		if !strings.HasPrefix(a.ID, "act_") || len(a.Currency) != 3 || a.Name == "" {
			t.Errorf("ad account %+v", a)
		}
		brl = brl || a.Currency == ads.Currency
	}
	if !brl {
		t.Fatal("no ad account in BRL")
	}
	found := false
	for _, a := range accounts {
		got, err := h.Connector.ListDatasets(t.Context(), l.Access, a.ID)
		if err != nil {
			t.Fatalf("ListDatasets(%s) = %v", a.ID, err)
		}
		found = found || len(got) > 0
	}
	if !found {
		t.Error("no dataset in any ad account")
	}
}

func connectorSubscribe(t *testing.T, h ConnectorHarness) {
	l := login(t, h)
	pages, _ := h.Connector.ListPages(t.Context(), l.Access)
	page, err := h.Connector.PageAccess(t.Context(), l.Access, pages[0].ID)
	if err != nil || page.IsZero() || page.Reveal() == l.Access.Reveal() {
		t.Fatalf("PageAccess = %v; want the Page's own token", err)
	}
	if err := h.Connector.SubscribePage(t.Context(), page, pages[0].ID); err != nil {
		t.Errorf("SubscribePage = %v", err)
	}
	if err := h.Connector.SubscribePage(t.Context(), page, pages[0].ID); err != nil {
		t.Errorf("subscribing twice = %v", err)
	}
	if err := h.Connector.SubscribePage(t.Context(), l.Access, pages[0].ID); err == nil {
		t.Error("the business token subscribed the Page; Meta asks for the Page's own")
	}
}

func connectorUnknownPage(t *testing.T, h ConnectorHarness) {
	l := login(t, h)
	if _, err := h.Connector.PageAccess(t.Context(), l.Access, "999999999999"); err == nil {
		t.Error("a Page the token does not reach gave a token")
	}
}

func connectorRevoke(t *testing.T, h ConnectorHarness) {
	l := login(t, h)
	if err := h.Connector.Revoke(t.Context(), l.Access); err != nil {
		t.Fatalf("Revoke = %v", err)
	}
	if _, err := h.Connector.ListPages(t.Context(), l.Access); !errors.Is(err, appads.ErrMetaUnauthorized) {
		t.Errorf("a revoked token lists Pages: %v", err)
	}
	other := login(t, h)
	if _, err := h.Connector.ListPages(t.Context(), other.Access); err != nil {
		t.Errorf("another store's token stopped too: %v", err)
	}
}

func connectorRevoked(t *testing.T, h ConnectorHarness) {
	l := login(t, h)
	h.Revoke(t)
	calls := map[string]func(context.Context) error{
		"ListPages":      func(ctx context.Context) error { _, err := h.Connector.ListPages(ctx, l.Access); return err },
		"ListAdAccounts": func(ctx context.Context) error { _, err := h.Connector.ListAdAccounts(ctx, l.Access); return err },
		"PageAccess":     func(ctx context.Context) error { _, err := h.Connector.PageAccess(ctx, l.Access, "1"); return err },
	}
	for name, call := range calls {
		err := call(t.Context())
		if !errors.Is(err, appads.ErrMetaUnauthorized) || errors.Is(err, shared.ErrUnauthenticated) {
			t.Errorf("%s = %v, want ErrMetaUnauthorized", name, err)
		}
		if err != nil && strings.Contains(err.Error(), l.Access.Reveal()) {
			t.Errorf("%s's error holds the token", name)
		}
	}
}

func connectorOutage(t *testing.T, h ConnectorHarness) {
	l := login(t, h)
	h.Break(t, true)
	_, err := h.Connector.ListPages(t.Context(), l.Access)
	if !errors.Is(err, appads.ErrMetaUnavailable) || !errors.Is(err, shared.ErrUnavailable) {
		t.Errorf("ListPages during an outage = %v", err)
	}
	if err != nil && strings.Contains(err.Error(), l.Access.Reveal()) {
		t.Error("the error holds the token")
	}
	h.Break(t, false)
	if _, err := h.Connector.ListPages(t.Context(), l.Access); err != nil {
		t.Errorf("after the outage = %v", err)
	}
}
