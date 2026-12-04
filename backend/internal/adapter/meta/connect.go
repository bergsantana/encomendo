package meta

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	"github.com/bergsantana/encomendo/backend/internal/domain/ads"
)

// AuthorizeURL returns the Facebook Login for Business dialog with the app's
// configuration (config_id, not scope) and the auth-code grant, carrying the
// state that binds the answer to the browser that began it. It makes no
// call.
func (cl *Client) AuthorizeURL(state string) string {
	u := *cl.dialog
	u.Path = strings.TrimRight(u.Path, "/") + "/" + cl.opts.APIVersion + "/dialog/oauth"
	u.RawQuery = url.Values{
		"client_id": {cl.opts.AppID}, "redirect_uri": {cl.opts.RedirectURL}, "state": {state},
		"config_id": {cl.opts.LoginConfigID}, "response_type": {"code"}, "override_default_response_type": {"true"},
	}.Encode()
	return u.String()
}

type tokenResponse struct {
	AccessToken string `json:"access_token"`
	ExpiresIn   int64  `json:"expires_in"`
}

type meResponse struct {
	ClientBusinessID string `json:"client_business_id"`
}

// ExchangeCode trades the login's code for the store's Business Integration
// System User token (POST /oauth/access_token, the app secret in the body,
// never in the address) and reads the business it belongs to
// (GET /me?fields=client_business_id). A code Meta refuses is a
// *RefusedError. Neither call is retried: a code serves once.
func (cl *Client) ExchangeCode(ctx context.Context, code string) (appads.Login, error) {
	var tok tokenResponse
	err := cl.do(ctx, call{method: http.MethodPost, path: "/oauth/access_token", out: &tok, form: url.Values{
		"client_id": {cl.opts.AppID}, "client_secret": {secretText(cl.opts.AppSecret)},
		"redirect_uri": {cl.opts.RedirectURL}, "code": {code},
	}})
	if err != nil {
		return appads.Login{}, err
	}
	if tok.AccessToken == "" {
		return appads.Login{}, fmt.Errorf("meta POST /oauth/access_token: %w: the answer has no token", appads.ErrMetaUnavailable)
	}
	access := appads.NewSecret(tok.AccessToken)
	var me meResponse
	err = cl.do(ctx, call{method: http.MethodGet, path: "/me", query: url.Values{"fields": {"client_business_id"}},
		token: access, out: &me, read: true})
	if err != nil {
		return appads.Login{}, err
	}
	login := appads.Login{Access: access, BusinessID: me.ClientBusinessID}
	if tok.ExpiresIn > 0 {
		login.ExpiresIn = time.Duration(tok.ExpiresIn) * time.Second
	}
	return login, nil
}

// maxListPages bounds how many pages of a list are read: 10 of 100 is far
// more Pages or ad accounts than a small store has.
const maxListPages = 10

type listItem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
}

type listPage struct {
	Data   []listItem `json:"data"`
	Paging struct {
		Cursors struct {
			After string `json:"after"`
		} `json:"cursors"`
		Next string `json:"next"`
	} `json:"paging"`
}

// list reads every page of a Graph list, following the "after" cursor (never
// the "next" address), up to maxListPages.
func (cl *Client) list(ctx context.Context, access appads.Secret, path, fields string) ([]listItem, error) {
	var out []listItem
	q := url.Values{"fields": {fields}, "limit": {"100"}}
	for range maxListPages {
		var page listPage
		if err := cl.do(ctx, call{method: http.MethodGet, path: path, query: q, token: access, out: &page, read: true}); err != nil {
			return nil, err
		}
		out = append(out, page.Data...)
		if page.Paging.Next == "" || page.Paging.Cursors.After == "" {
			break
		}
		q.Set("after", page.Paging.Cursors.After)
	}
	return out, nil
}

// assetName is the name to keep: Meta's, cut to ads.MaxAssetName
// characters, or the id when Meta gave none.
func assetName(it listItem) string {
	name := strings.TrimSpace(it.Name)
	if name == "" || !utf8.ValidString(name) {
		return it.ID
	}
	if utf8.RuneCountInString(name) > ads.MaxAssetName {
		return string([]rune(name)[:ads.MaxAssetName])
	}
	return name
}

// ListPages reads GET /me/accounts: the Pages the token manages.
func (cl *Client) ListPages(ctx context.Context, access appads.Secret) ([]ads.Asset, error) {
	items, err := cl.list(ctx, access, "/me/accounts", "id,name")
	if err != nil {
		return nil, err
	}
	out := make([]ads.Asset, 0, len(items))
	for _, it := range items {
		out = append(out, ads.Asset{ID: it.ID, Name: assetName(it)})
	}
	return out, nil
}

// ListAdAccounts reads GET /me/adaccounts with each account's currency.
func (cl *Client) ListAdAccounts(ctx context.Context, access appads.Secret) ([]ads.AdAccount, error) {
	items, err := cl.list(ctx, access, "/me/adaccounts", "id,name,currency")
	if err != nil {
		return nil, err
	}
	out := make([]ads.AdAccount, 0, len(items))
	for _, it := range items {
		out = append(out, ads.AdAccount{ID: it.ID, Name: assetName(it), Currency: strings.ToUpper(it.Currency)})
	}
	return out, nil
}

// ListDatasets reads GET /{act_id}/adspixels: the datasets (formerly Pixels)
// of one ad account.
func (cl *Client) ListDatasets(ctx context.Context, access appads.Secret, adAccountID string) ([]ads.Asset, error) {
	items, err := cl.list(ctx, access, "/"+url.PathEscape(adAccountID)+"/adspixels", "id,name")
	if err != nil {
		return nil, err
	}
	out := make([]ads.Asset, 0, len(items))
	for _, it := range items {
		out = append(out, ads.Asset{ID: it.ID, Name: assetName(it)})
	}
	return out, nil
}

type pageTokenResponse struct {
	AccessToken string `json:"access_token"`
}

// PageAccess reads GET /{page}?fields=access_token with the business token.
// A Page that gives no token means the login lacks the Page permissions:
// ErrMetaUnauthorized, so the Dono connects again.
func (cl *Client) PageAccess(ctx context.Context, access appads.Secret, pageID string) (appads.Secret, error) {
	var out pageTokenResponse
	path := "/" + url.PathEscape(pageID)
	err := cl.do(ctx, call{method: http.MethodGet, path: path, query: url.Values{"fields": {"access_token"}},
		token: access, out: &out, read: true})
	if err != nil {
		return appads.Secret{}, err
	}
	if out.AccessToken == "" {
		return appads.Secret{}, fmt.Errorf("meta GET %s: the Page gave no token: %w", path, appads.ErrMetaUnauthorized)
	}
	return appads.NewSecret(out.AccessToken), nil
}

type successResponse struct {
	Success bool `json:"success"`
}

// SubscribePage sends POST /{page}/subscribed_apps?subscribed_fields=leadgen
// with the Page's token. Meta answers success for a Page already
// subscribed.
func (cl *Client) SubscribePage(ctx context.Context, pageAccess appads.Secret, pageID string) error {
	var out successResponse
	path := "/" + url.PathEscape(pageID) + "/subscribed_apps"
	err := cl.do(ctx, call{method: http.MethodPost, path: path, form: url.Values{"subscribed_fields": {"leadgen"}},
		token: pageAccess, out: &out})
	if err != nil {
		return err
	}
	if !out.Success {
		return fmt.Errorf("meta POST %s: %w", path, &appads.RefusedError{Message: "a Meta não confirmou a inscrição da página"})
	}
	return nil
}

// Revoke sends DELETE /me/permissions with the token, which drops every
// permission the login gave the app.
func (cl *Client) Revoke(ctx context.Context, access appads.Secret) error {
	var out successResponse
	if err := cl.do(ctx, call{method: http.MethodDelete, path: "/me/permissions", token: access, out: &out}); err != nil {
		return err
	}
	if !out.Success {
		return fmt.Errorf("meta DELETE /me/permissions: %w", &appads.RefusedError{Message: "a Meta não confirmou"})
	}
	return nil
}
