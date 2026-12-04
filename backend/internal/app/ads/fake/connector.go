package fake

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"time"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	sharedfake "github.com/bergsantana/encomendo/backend/internal/app/shared/fake"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// The assets every new Connector reaches: one Page, an ad account in BRL
// with a dataset, and one in dollars with another.
var (
	DefaultPage      = ads.Asset{ID: "100200300", Name: "Alta RPM"}
	DefaultAdAccount = ads.AdAccount{ID: "act_555000", Name: "Alta RPM Anúncios", Currency: ads.Currency}
	DollarAdAccount  = ads.AdAccount{ID: "act_777000", Name: "Alta RPM USA", Currency: "USD"}
	DefaultDataset   = ads.Asset{ID: "900100", Name: "Conjunto Alta RPM"}
	DollarDataset    = ads.Asset{ID: "900200", Name: "Conjunto USA"}
	DefaultBusiness  = "4242000"
)

// Connector is an appads.Connector in memory. Codes come from IssueCode;
// each exchange makes a new business token. A Page token comes from
// PageAccess. RefuseTokens plays a token Meta revoked, and Fail any error
// on one method.
type Connector struct {
	mu         sync.Mutex
	seq        int
	codes      map[string]bool
	tokens     map[string]bool
	pageTokens map[string]string
	subscribed map[string]bool
	revoked    map[string]bool
	refuse     bool
	fail       map[string]error
	calls      map[string]int
	inTx       []string

	pages     []ads.Asset
	accounts  []ads.AdAccount
	datasets  map[string][]ads.Asset
	business  string
	expiresIn time.Duration

	pub publisherState
}

var _ appads.Connector = (*Connector)(nil)

// NewConnector returns a Connector that reaches the default assets.
func NewConnector() *Connector {
	return &Connector{
		codes: map[string]bool{}, tokens: map[string]bool{}, pageTokens: map[string]string{}, subscribed: map[string]bool{},
		revoked: map[string]bool{}, fail: map[string]error{}, calls: map[string]int{},
		pages: []ads.Asset{DefaultPage}, accounts: []ads.AdAccount{DefaultAdAccount, DollarAdAccount},
		datasets: map[string][]ads.Asset{DefaultAdAccount.ID: {DefaultDataset}, DollarAdAccount.ID: {DollarDataset, DefaultDataset}},
		business: DefaultBusiness, pub: newPublisherState(),
	}
}

// IssueCode makes an authorization code as if the Dono had approved.
func (c *Connector) IssueCode() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	code := fmt.Sprintf("code-%d", c.seq)
	c.codes[code] = true
	return code
}

// SetBusiness sets the business id the next exchanges answer; "" plays a
// login with no business.
func (c *Connector) SetBusiness(id string) { c.mu.Lock(); c.business = id; c.mu.Unlock() }

// SetExpiresIn sets the life of the next tokens; zero is a token that does
// not expire.
func (c *Connector) SetExpiresIn(d time.Duration) { c.mu.Lock(); c.expiresIn = d; c.mu.Unlock() }

// SetPages replaces the Pages the tokens reach.
func (c *Connector) SetPages(p ...ads.Asset) { c.mu.Lock(); c.pages = p; c.mu.Unlock() }

// RefuseTokens makes every token fail (on), as a Dono who removed the app
// in Meta does, or heals them (off).
func (c *Connector) RefuseTokens(on bool) { c.mu.Lock(); c.refuse = on; c.mu.Unlock() }

// Fail makes method return err from now on; nil heals it.
func (c *Connector) Fail(method string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err == nil {
		delete(c.fail, method)
		return
	}
	c.fail[method] = err
}

// Subscribed reports whether the Page was subscribed to leadgen.
func (c *Connector) Subscribed(pageID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.subscribed[pageID]
}

// Revoked reports whether token was revoked.
func (c *Connector) Revoked(token string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.revoked[token]
}

// Calls returns how many times method was called.
func (c *Connector) Calls(method string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls[method]
}

// begin counts the call, notes one made inside a database transaction, and
// returns its injected failure; the caller holds mu.
func (c *Connector) begin(ctx context.Context, method string) error {
	c.calls[method]++
	if sharedfake.InTx(ctx) {
		c.inTx = append(c.inTx, method)
	}
	return c.fail[method]
}

// CallsInTx returns the methods called with a database transaction open: no
// use case may call Meta inside one.
func (c *Connector) CallsInTx() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.inTx...)
}

// check refuses a token the fake did not issue, revoked or refused; the
// caller holds mu.
func (c *Connector) check(access appads.Secret) error {
	if c.refuse || !c.tokens[access.Reveal()] || c.revoked[access.Reveal()] {
		return fmt.Errorf("fake meta: %w", appads.ErrMetaUnauthorized)
	}
	return nil
}

// AuthorizeURL implements appads.Connector.
func (c *Connector) AuthorizeURL(state string) string {
	return "https://fake.meta.test/dialog/oauth?state=" + url.QueryEscape(state)
}

// ExchangeCode implements appads.Connector: a code serves once.
func (c *Connector) ExchangeCode(ctx context.Context, code string) (appads.Login, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "ExchangeCode"); err != nil {
		return appads.Login{}, err
	}
	if !c.codes[code] {
		return appads.Login{}, &appads.RefusedError{Code: 100, Message: "Invalid verification code format."}
	}
	delete(c.codes, code)
	c.seq++
	token := fmt.Sprintf("EAAfake-%d", c.seq)
	c.tokens[token] = true
	return appads.Login{Access: appads.NewSecret(token), BusinessID: c.business, ExpiresIn: c.expiresIn}, nil
}

// ListPages implements appads.Connector.
func (c *Connector) ListPages(ctx context.Context, access appads.Secret) ([]ads.Asset, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "ListPages"); err != nil {
		return nil, err
	}
	if err := c.check(access); err != nil {
		return nil, err
	}
	return append([]ads.Asset{}, c.pages...), nil
}

// ListAdAccounts implements appads.Connector.
func (c *Connector) ListAdAccounts(ctx context.Context, access appads.Secret) ([]ads.AdAccount, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "ListAdAccounts"); err != nil {
		return nil, err
	}
	if err := c.check(access); err != nil {
		return nil, err
	}
	return append([]ads.AdAccount{}, c.accounts...), nil
}

// ListDatasets implements appads.Connector.
func (c *Connector) ListDatasets(ctx context.Context, access appads.Secret, adAccountID string) ([]ads.Asset, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "ListDatasets"); err != nil {
		return nil, err
	}
	if err := c.check(access); err != nil {
		return nil, err
	}
	return append([]ads.Asset{}, c.datasets[adAccountID]...), nil
}

// PageAccess implements appads.Connector: a Page the token does not reach is
// a refusal.
func (c *Connector) PageAccess(ctx context.Context, access appads.Secret, pageID string) (appads.Secret, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "PageAccess"); err != nil {
		return appads.Secret{}, err
	}
	if err := c.check(access); err != nil {
		return appads.Secret{}, err
	}
	for _, p := range c.pages {
		if p.ID == pageID {
			c.seq++
			token := fmt.Sprintf("EAApage-%d", c.seq)
			c.pageTokens[token] = pageID
			return appads.NewSecret(token), nil
		}
	}
	return appads.Secret{}, &appads.RefusedError{Code: 100, Message: "Unsupported get request."}
}

// SubscribePage implements appads.Connector: only the Page's own token
// subscribes it.
func (c *Connector) SubscribePage(ctx context.Context, pageAccess appads.Secret, pageID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "SubscribePage"); err != nil {
		return err
	}
	if c.refuse || c.pageTokens[pageAccess.Reveal()] != pageID {
		return fmt.Errorf("fake meta: %w", appads.ErrMetaUnauthorized)
	}
	c.subscribed[pageID] = true
	return nil
}

// Revoke implements appads.Connector.
func (c *Connector) Revoke(ctx context.Context, access appads.Secret) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.begin(ctx, "Revoke"); err != nil {
		return err
	}
	if err := c.check(access); err != nil {
		return err
	}
	c.revoked[access.Reveal()] = true
	return nil
}
