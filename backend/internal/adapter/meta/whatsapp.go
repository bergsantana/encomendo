package meta

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	appads "github.com/bergsantana/encomendo/backend/internal/app/ads"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
)

// WhatsApp implements appcampaigns.WhatsApp, the Campanhas de WhatsApp's
// Meta calls (ADR 0043, phase 5), over the Client's Graph machinery: the
// token in the Authorization header with appsecret_proof, no redirects,
// reads retried once, writes sent once, and one log line per call with the
// path only. Its errors are app/campaigns' (whatsappError), never app/ads'.
type WhatsApp struct{ cl *Client }

var _ appcampaigns.WhatsApp = (*WhatsApp)(nil)

// NewWhatsApp returns the WhatsApp calls over cl.
func NewWhatsApp(cl *Client) *WhatsApp { return &WhatsApp{cl: cl} }

// tokenOf carries a campaigns token into the Client's calls.
func tokenOf(s appcampaigns.Secret) appads.Secret { return appads.NewSecret(s.Reveal()) }

// do sends c and maps the outcome to app/campaigns' errors; send marks a
// marketing message, whose refusals have kinds of their own.
func (w *WhatsApp) do(ctx context.Context, c call, send bool) error {
	return whatsappError(w.cl.do(ctx, c), send)
}

// idPath returns "/{id}" plus rest for one of Meta's numeric ids, or an
// error matching shared.ErrInvalid.
func idPath(id, rest string) (string, error) {
	if !metaIDPattern.MatchString(id) {
		return "", missing("a Meta id of digits")
	}
	return "/" + url.PathEscape(id) + rest, nil
}

// ExchangeCode implements appcampaigns.Connector: POST /oauth/access_token
// with the app secret in the body. Embedded Signup's code comes from the
// JavaScript SDK, so no redirect_uri goes with it (check 27). Never
// retried: a code serves once.
func (w *WhatsApp) ExchangeCode(ctx context.Context, code string) (appcampaigns.Secret, error) {
	var tok tokenResponse
	err := w.do(ctx, call{method: http.MethodPost, path: "/oauth/access_token", out: &tok, form: url.Values{
		"client_id": {w.cl.opts.AppID}, "client_secret": {secretText(w.cl.opts.AppSecret)}, "code": {code},
	}}, false)
	if err != nil {
		return appcampaigns.Secret{}, err
	}
	if tok.AccessToken == "" {
		return appcampaigns.Secret{}, fmt.Errorf("meta POST /oauth/access_token: %w: the answer has no token", appcampaigns.ErrWhatsAppUnavailable)
	}
	return appcampaigns.NewSecret(tok.AccessToken), nil
}

type debugTokenResponse struct {
	Data struct {
		AppID          string `json:"app_id"`
		IsValid        bool   `json:"is_valid"`
		GranularScopes []struct {
			Scope     string   `json:"scope"`
			TargetIDs []string `json:"target_ids"`
		} `json:"granular_scopes"`
	} `json:"data"`
}

// GrantedAccounts implements appcampaigns.Connector: GET /debug_token, read
// with the app's own token (app id|app secret, in the header), answers the
// WhatsApp Business accounts the store's token may manage
// (whatsapp_business_management's target_ids, check 28). A token that is not
// valid, or is another app's, is ErrWhatsAppUnauthorized.
func (w *WhatsApp) GrantedAccounts(ctx context.Context, access appcampaigns.Secret) ([]string, error) {
	app := appads.NewSecret(w.cl.opts.AppID + "|" + secretText(w.cl.opts.AppSecret))
	var out debugTokenResponse
	err := w.do(ctx, call{method: http.MethodGet, path: "/debug_token", query: url.Values{"input_token": {access.Reveal()}},
		token: app, out: &out, read: true}, false)
	if err != nil {
		return nil, err
	}
	if !out.Data.IsValid || out.Data.AppID != w.cl.opts.AppID {
		return nil, fmt.Errorf("meta GET /debug_token: %w", appcampaigns.ErrWhatsAppUnauthorized)
	}
	var ids []string
	for _, g := range out.Data.GranularScopes {
		if g.Scope != scopeWhatsAppManagement {
			continue
		}
		for _, id := range g.TargetIDs {
			if metaIDPattern.MatchString(id) && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

// Numbers implements appcampaigns.Connector: GET /{waba}/phone_numbers.
func (w *WhatsApp) Numbers(ctx context.Context, access appcampaigns.Secret, wabaID string) ([]string, error) {
	path, err := idPath(wabaID, "/phone_numbers")
	if err != nil {
		return nil, err
	}
	items, err := w.cl.list(ctx, tokenOf(access), path, "id")
	if err != nil {
		return nil, whatsappError(err, false)
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		if metaIDPattern.MatchString(it.ID) {
			ids = append(ids, it.ID)
		}
	}
	return ids, nil
}

type numberResponse struct {
	DisplayPhoneNumber string `json:"display_phone_number"`
	VerifiedName       string `json:"verified_name"`
	NameStatus         string `json:"name_status"`
	QualityRating      string `json:"quality_rating"`
	MessagingLimit     string `json:"whatsapp_business_manager_messaging_limit"`
	PlatformType       string `json:"platform_type"`
	IsOnBizApp         bool   `json:"is_on_biz_app"`
}

type wabaResponse struct {
	// PrimaryFundingID is absent when Meta does not say, "" when the
	// account has no payment method (check 29).
	PrimaryFundingID *string `json:"primary_funding_id"`
}

// ReadAccount implements appcampaigns.Connector: GET /{phone_number_id} for
// the number, and GET /{waba} for the payment method (check 29).
func (w *WhatsApp) ReadAccount(ctx context.Context, access appcampaigns.Secret, wabaID, phoneNumberID string) (appcampaigns.AccountFacts, error) {
	numberPath, err := idPath(phoneNumberID, "")
	if err != nil {
		return appcampaigns.AccountFacts{}, err
	}
	wabaPath, err := idPath(wabaID, "")
	if err != nil {
		return appcampaigns.AccountFacts{}, err
	}
	var n numberResponse
	err = w.do(ctx, call{method: http.MethodGet, path: numberPath, query: url.Values{"fields": {numberFields}},
		token: tokenOf(access), out: &n, read: true}, false)
	if err != nil {
		return appcampaigns.AccountFacts{}, err
	}
	var waba wabaResponse
	err = w.do(ctx, call{method: http.MethodGet, path: wabaPath, query: url.Values{"fields": {"id,primary_funding_id"}},
		token: tokenOf(access), out: &waba, read: true}, false)
	if err != nil {
		return appcampaigns.AccountFacts{}, err
	}
	return factsOf(n, waba), nil
}

// factsOf reads Meta's answers into the facts the domain keeps.
func factsOf(n numberResponse, waba wabaResponse) appcampaigns.AccountFacts {
	f := appcampaigns.AccountFacts{
		Info: campaigns.NumberInfo{
			Phone: digitsOf(n.DisplayPhoneNumber), DisplayName: n.VerifiedName, NameStatus: nameStatuses[n.NameStatus],
			Quality: qualities[n.QualityRating], MessagingLimit: messagingLimit(n.MessagingLimit),
		},
		Coexistence: n.IsOnBizApp,
	}
	if f.Info.Quality == "" {
		f.Info.Quality = campaigns.QualityUnknown
	}
	if f.Info.NameStatus == "" {
		f.Info.NameStatus = campaigns.NamePending
	}
	f.NeedsRegister = !f.Coexistence && n.PlatformType != platformCloudAPI
	if waba.PrimaryFundingID != nil {
		ready := *waba.PrimaryFundingID != ""
		f.Info.BillingReady = &ready
	}
	return f
}

// messagingLimit is the people per 24 hours of Meta's tier: 0 for no limit,
// and the lowest tier for one this build does not know, so an unknown answer
// never sends more than Meta allows (check 30).
func messagingLimit(tier string) int {
	if n, ok := limitTiers[tier]; ok {
		return n
	}
	return limitTiers["TIER_250"]
}

// digitsOf keeps the digits of s.
func digitsOf(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}

// Register implements appcampaigns.Connector: POST /{phone_number_id}/register.
func (w *WhatsApp) Register(ctx context.Context, access appcampaigns.Secret, phoneNumberID, pin string) error {
	path, err := idPath(phoneNumberID, "/register")
	if err != nil {
		return err
	}
	body := map[string]string{"messaging_product": "whatsapp", "pin": pin}
	return w.do(ctx, call{method: http.MethodPost, path: path, body: body, token: tokenOf(access), repeatable: true}, false)
}

// Subscribe implements appcampaigns.Connector: POST /{waba}/subscribed_apps.
func (w *WhatsApp) Subscribe(ctx context.Context, access appcampaigns.Secret, wabaID string) error {
	path, err := idPath(wabaID, "/subscribed_apps")
	if err != nil {
		return err
	}
	return w.do(ctx, call{method: http.MethodPost, path: path, token: tokenOf(access), repeatable: true}, false)
}

// Unsubscribe implements appcampaigns.Connector: DELETE
// /{waba}/subscribed_apps; an account Meta no longer knows is no error.
func (w *WhatsApp) Unsubscribe(ctx context.Context, access appcampaigns.Secret, wabaID string) error {
	path, err := idPath(wabaID, "/subscribed_apps")
	if err != nil {
		return err
	}
	err = w.do(ctx, call{method: http.MethodDelete, path: path, token: tokenOf(access), repeatable: true}, false)
	if waGone(err) {
		return nil
	}
	return err
}

// waGone reports whether err is Meta saying the object does not exist
// (code 100, subcode 33, check 13).
func waGone(err error) bool {
	var r *appcampaigns.Refusal
	return errors.As(err, &r) && r.Code == codeInvalidParameter && r.Subcode == subcodeNoObject
}

// whatsappError maps an error of the Client's calls to app/campaigns'
// errors, keeping its text (method, path, status and Meta's code, never a
// token) but none of app/ads' sentinels. send marks a marketing message.
func whatsappError(err error, send bool) error {
	if err == nil {
		return nil
	}
	var refused *appads.RefusedError
	switch {
	case errors.As(err, &refused):
		return refusalOf(err, refused, send)
	case errors.Is(err, appads.ErrMetaBusy):
		return fmt.Errorf("%s: %w", err.Error(), appcampaigns.ErrWhatsAppBusy)
	case errors.Is(err, appads.ErrMetaUnauthorized):
		return fmt.Errorf("%s: %w", err.Error(), appcampaigns.ErrWhatsAppUnauthorized)
	case errors.Is(err, appads.ErrMetaUnavailable):
		return fmt.Errorf("%s: %w", err.Error(), appcampaigns.ErrWhatsAppUnavailable)
	case errors.Is(err, appads.ErrBudgetLimitAtMeta):
		return fmt.Errorf("%s: %w", err.Error(), &appcampaigns.Refusal{Message: "unexpected budget limit"})
	}
	return err
}

// refusalOf maps Meta's refusal: its throughput codes are busy, a send's
// known codes are a *SendRefusal (check 31), and any other is a *Refusal.
func refusalOf(err error, r *appads.RefusedError, send bool) error {
	where, _, _ := strings.Cut(err.Error(), ": meta: refused")
	if slices.Contains(whatsappBusyCodes, r.Code) {
		return fmt.Errorf("%s: code %d: %w", where, r.Code, appcampaigns.ErrWhatsAppBusy)
	}
	if kind, ok := sendRefusals[r.Code]; ok && send {
		return fmt.Errorf("%s: %w", where, &appcampaigns.SendRefusal{Kind: kind, Code: r.Code})
	}
	return fmt.Errorf("%s: %w", where, &appcampaigns.Refusal{Code: r.Code, Subcode: r.Subcode, Message: r.Message})
}
