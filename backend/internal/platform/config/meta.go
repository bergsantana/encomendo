package config

import (
	"regexp"
	"strings"
)

// DevMetaTokenKey is the fixed key of the local and CI stacks, which seals
// the stores' Meta tokens there. It is in the repository, so Load refuses it
// outside development and test. It differs from every other development
// key: the rings never share one.
const DevMetaTokenKey = "dev:ZGV2LW9ubHktbWV0YS1hZHMtdG9rZW4ta2V5LTMyYnk=" //nolint:gosec // G101: a public development key on purpose, refused outside development by Load

// MetaCallbackPath is where Meta sends the Dono back after Facebook Login
// for Business. It is served on the admin's origin, so the cookie that binds
// the browser to the started connection is sent with it (ADR 0043).
const MetaCallbackPath = "/api/v1/ads/meta/callback"

// The defaults of the Meta settings: the Graph API version pinned today
// (docs/plans/meta-ads-research.md) and Meta's own hosts.
const (
	DefaultMetaAPIVersion    = "v27.0"
	DefaultMetaGraphBaseURL  = "https://graph.facebook.com"
	DefaultMetaDialogBaseURL = "https://www.facebook.com"
)

// metaAPIVersion is the shape of a Graph API version: v27.0.
var metaAPIVersion = regexp.MustCompile(`^v[0-9]{1,3}\.[0-9]{1,2}$`)

// metaID is the shape of Meta's app and configuration ids: digits only.
var metaID = regexp.MustCompile(`^[0-9]{1,30}$`)

// Meta configures Anúncios na Meta (ADR 0043). With Enabled false, which is
// the default, nothing else is read or required and every ads route answers
// 404.
type Meta struct {
	Enabled bool
	// AppID and AppSecret are Encomendo's Meta app. The secret also signs
	// the server's Graph calls (appsecret_proof) and checks the webhooks'
	// X-Hub-Signature-256.
	AppID     string
	AppSecret Secret
	// LoginConfigID is the Facebook Login for Business configuration that
	// asks for the ads, Pages and leads permissions (config_id).
	LoginConfigID string
	// APIVersion is the pinned Graph API version, such as v27.0, bumped
	// yearly.
	APIVersion string
	// GraphBaseURL is the Graph API's root (https://graph.facebook.com, or
	// the dev fake), and DialogBaseURL the root the Dono's browser is sent
	// to for the login dialog (https://www.facebook.com, or the fake at an
	// address the browser reaches).
	GraphBaseURL  string
	DialogBaseURL string
	// RedirectURL is ADMIN_ORIGIN plus MetaCallbackPath, as registered in
	// the app's Facebook Login settings.
	RedirectURL string
	// TokenKeys seal the stores' Meta tokens at rest (adapter/secretbox), a
	// ring apart from every other.
	TokenKeys KeyRing
	// WebhookVerifyToken is META_WEBHOOK_VERIFY_TOKEN, the secret typed in
	// the Meta app's webhook settings and echoed back by Meta's check of the
	// address (verifyMetaWebhook). Required, at least 16 characters, outside
	// development and tests, where DevMetaWebhookVerifyToken stands in.
	WebhookVerifyToken Secret
	// TestEventCode is META_TEST_EVENT_CODE: sent with every Conversions API
	// event so they show in Meta's test tool and stay out of reports (ADR
	// 0043, phase 4). Development only; refused elsewhere.
	TestEventCode string
	// WhatsAppConfigID is META_WHATSAPP_CONFIG_ID, the Facebook Login for
	// Business configuration of Embedded Signup. Campanhas de WhatsApp are
	// served only when it is set (ADR 0043, phase 5): ads and Interessados
	// can go live before Meta grants the Tech Provider status.
	WhatsAppConfigID string
	// WhatsAppCoexistence is META_WHATSAPP_COEXISTENCE: Embedded Signup
	// offers to keep the WhatsApp Business app on the number.
	WhatsAppCoexistence bool
	// WhatsAppRateCents is WHATSAPP_MARKETING_RATE_CENTS, the estimate of
	// what Meta charges per delivered marketing message in Brazil, in
	// centavos (32 by default); refused when not positive.
	WhatsAppRateCents int64
}

// DefaultWhatsAppRateCents is Meta's Brazil marketing rate the research
// found (about R$ 0,32, docs/plans/meta-ads-research.md), checked in phase 6.
const DefaultWhatsAppRateCents = 32

// CampaignsServed reports whether Campanhas de WhatsApp are served:
// META_ENABLED and META_WHATSAPP_CONFIG_ID.
func (m Meta) CampaignsServed() bool { return m.Enabled && m.WhatsAppConfigID != "" }

// DevMetaWebhookVerifyToken is the webhook's verify token on a local stack
// and in tests, when META_WEBHOOK_VERIFY_TOKEN is unset. It is public, so it
// is refused elsewhere.
const DevMetaWebhookVerifyToken = "encomendo-dev-meta-webhook" //nolint:gosec // G101: a public development value on purpose, refused outside development by meta

// minWebhookVerifyToken is the shortest verify token taken outside
// development: anyone who knows it can make the address answer Meta's check.
const minWebhookVerifyToken = 16

var metaKeyVars = keyVars{keys: "META_TOKEN_KEYS", currentID: "META_TOKEN_KEY_ID"}

// meta reads the Meta settings (ADR 0043). With META_ENABLED off nothing else
// is read, so a deployment that does not advertise needs no setting at all.
// adminOrigin is ADMIN_ORIGIN, which the redirect URL must extend.
func (r *reader) meta(env Environment, adminOrigin string) Meta {
	m := Meta{Enabled: r.boolean("META_ENABLED", false)}
	if !m.Enabled {
		return Meta{}
	}
	m.AppID = r.required("META_APP_ID")
	m.AppSecret = Secret{value: r.required("META_APP_SECRET")}
	m.LoginConfigID = r.required("META_LOGIN_CONFIG_ID")
	m.RedirectURL = r.required("META_REDIRECT_URL")
	m.APIVersion = r.str("META_API_VERSION", DefaultMetaAPIVersion)
	m.GraphBaseURL = strings.TrimRight(r.str("META_GRAPH_BASE_URL", DefaultMetaGraphBaseURL), "/")
	m.DialogBaseURL = strings.TrimRight(r.str("META_DIALOG_BASE_URL", DefaultMetaDialogBaseURL), "/")
	r.check(m.AppID == "" || metaID.MatchString(m.AppID), "META_APP_ID must be Meta's numeric app id, got %q", m.AppID)
	r.check(m.LoginConfigID == "" || metaID.MatchString(m.LoginConfigID),
		"META_LOGIN_CONFIG_ID must be the numeric id of the Facebook Login for Business configuration, got %q", m.LoginConfigID)
	r.check(metaAPIVersion.MatchString(m.APIVersion), "META_API_VERSION must look like v27.0, got %q", m.APIVersion)
	r.checkURL("META_GRAPH_BASE_URL", m.GraphBaseURL, env)
	r.checkURL("META_DIALOG_BASE_URL", m.DialogBaseURL, env)
	r.checkURL("META_REDIRECT_URL", m.RedirectURL, env)
	if want := strings.TrimRight(adminOrigin, "/") + MetaCallbackPath; adminOrigin != "" && m.RedirectURL != "" {
		r.check(m.RedirectURL == want, "META_REDIRECT_URL must be ADMIN_ORIGIN plus %s (%s), got %q",
			MetaCallbackPath, want, m.RedirectURL)
	}
	m.TokenKeys = r.keyRing(env, metaKeyVars)
	m.WhatsAppConfigID = r.str("META_WHATSAPP_CONFIG_ID", "")
	r.check(m.WhatsAppConfigID == "" || metaID.MatchString(m.WhatsAppConfigID),
		"META_WHATSAPP_CONFIG_ID must be the numeric id of the Embedded Signup configuration, got %q", m.WhatsAppConfigID)
	m.WhatsAppCoexistence = r.boolean("META_WHATSAPP_COEXISTENCE", false)
	m.WhatsAppRateCents = int64(r.positiveInt("WHATSAPP_MARKETING_RATE_CENTS", DefaultWhatsAppRateCents))
	m.TestEventCode = r.str("META_TEST_EVENT_CODE", "")
	r.check(m.TestEventCode == "" || env == EnvDevelopment, "META_TEST_EVENT_CODE is for development only")
	r.check(m.TestEventCode == "" || metaTestCode.MatchString(m.TestEventCode),
		"META_TEST_EVENT_CODE must be letters and digits, got %q", m.TestEventCode)
	return m
}

// metaTestCode is the shape of a code from Meta's Test Events tool.
var metaTestCode = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)

// webhookVerifyToken reads META_WEBHOOK_VERIFY_TOKEN for the API, which
// serves the webhook; the worker never reads it: the development value
// when unset on a local stack, required and long enough elsewhere, and never
// the development value outside it.
func (r *reader) webhookVerifyToken(env Environment) Secret {
	token := r.str("META_WEBHOOK_VERIFY_TOKEN", "")
	if token == "" && env.IsLocal() {
		return Secret{value: DevMetaWebhookVerifyToken}
	}
	r.check(len(token) >= minWebhookVerifyToken, "META_WEBHOOK_VERIFY_TOKEN must be set, with at least %d characters", minWebhookVerifyToken)
	r.check(env.IsLocal() || token != DevMetaWebhookVerifyToken, "META_WEBHOOK_VERIFY_TOKEN must not be the development value outside development")
	return Secret{value: token}
}
