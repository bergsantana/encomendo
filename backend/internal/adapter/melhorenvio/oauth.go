package melhorenvio

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
)

// AuthorizeURL returns the address the owner is sent to, which carries the
// state that binds the answer to the browser that began it. It makes no call.
func (cl *Client) AuthorizeURL(state string) string {
	u := *cl.authorize
	u.Path = strings.TrimRight(u.Path, "/") + "/oauth/authorize"
	u.RawQuery = "client_id=" + url.QueryEscape(cl.opts.ClientID) +
		"&redirect_uri=" + url.QueryEscape(cl.opts.RedirectURL) +
		"&response_type=code" +
		"&state=" + url.QueryEscape(state) +
		"&scope=" + url.QueryEscape(oauthScopes)
	return u.String()
}

// Exchange trades the OAuth code for the first tokens. A code Melhor Envio
// refuses is a *RefusedError; a token endpoint that refuses the app itself
// (401) is ErrProviderUnauthorized.
func (cl *Client) Exchange(ctx context.Context, code string) (appshipping.Tokens, error) {
	return cl.token(ctx, tokenRequest{
		GrantType: "authorization_code", RedirectURI: cl.opts.RedirectURL, Code: code,
	})
}

// Refresh trades a refresh token for new tokens. Melhor Envio issues a new
// refresh token each time; the old one stops working. A refused token comes
// back as ErrProviderUnauthorized or a *RefusedError, and either means the
// owner must connect again.
func (cl *Client) Refresh(ctx context.Context, refresh appshipping.Secret) (appshipping.Tokens, error) {
	return cl.token(ctx, tokenRequest{GrantType: "refresh_token", RefreshToken: refresh.Reveal()})
}

func (cl *Client) token(ctx context.Context, req tokenRequest) (appshipping.Tokens, error) {
	req.ClientID = cl.opts.ClientID
	req.ClientSecret = secretText(cl.opts.ClientSecret)
	var out tokenResponse
	err := cl.do(ctx, call{method: http.MethodPost, path: "/oauth/token", body: req, out: &out})
	if err != nil {
		return appshipping.Tokens{}, err
	}
	if out.AccessToken == "" || out.RefreshToken == "" {
		return appshipping.Tokens{}, fmt.Errorf("melhorenvio POST /oauth/token: %w: the answer has no tokens", appshipping.ErrProviderUnavailable)
	}
	life := time.Duration(out.ExpiresIn) * time.Second
	if life <= 0 {
		life = defaultAccessLife
	}
	return appshipping.Tokens{
		Access: appshipping.NewSecret(out.AccessToken), Refresh: appshipping.NewSecret(out.RefreshToken),
		AccessExpiresIn: life,
	}, nil
}

// Account reads GET /api/v2/me: the account's name and email.
func (cl *Client) Account(ctx context.Context, access appshipping.Secret) (appshipping.Account, error) {
	var out accountResponse
	if err := cl.do(ctx, call{method: http.MethodGet, path: "/api/v2/me", token: access, out: &out, read: true}); err != nil {
		return appshipping.Account{}, err
	}
	return appshipping.Account{Name: strings.TrimSpace(out.FirstName + " " + out.LastName), Email: out.Email}, nil
}

// secretText reads a SecretValue that may be nil.
func secretText(s SecretValue) string {
	if s == nil {
		return ""
	}
	return s.Value()
}
