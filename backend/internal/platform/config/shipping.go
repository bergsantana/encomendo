package config

import (
	"net/mail"
	"strings"
)

// DevShippingTokenKey is the fixed key of the local and CI stacks, which
// seals the stores' Melhor Envio tokens there. It is in the repository, so
// Load refuses it outside development and test. It differs from
// DevPaymentAccountKey: the two rings never share a key.
const DevShippingTokenKey = "dev:ZGV2LW9ubHktc2hpcHBpbmctdG9rZW4ta2V5LTMyYnk=" //nolint:gosec // G101: a public development key on purpose, refused outside development by Load

// MelhorEnvioCallbackPath is where Melhor Envio sends the owner back after
// authorizing. It is served on the admin's origin, so the cookie that binds
// the browser to the started connection is sent with it (ADR 0038, A6).
const MelhorEnvioCallbackPath = "/api/v1/shipping/melhor-envio/callback"

// Shipping configures the Melhor Envio integration (ADR 0038). With Enabled
// false, which is the default, nothing else is read or required: the connect
// routes and the webhook answer 404, while the Tabela de frete and typed
// tracking codes keep working.
type Shipping struct {
	Enabled bool
	// BaseURL is Melhor Envio's root: https://melhorenvio.com.br, the sandbox
	// https://sandbox.melhorenvio.com.br, or the dev fake.
	BaseURL string
	// AuthorizeBaseURL is the root the owner's browser is sent to for the
	// OAuth authorization. It defaults to BaseURL; in development the API
	// reaches the fake by a container name the browser cannot resolve.
	AuthorizeBaseURL string
	ClientID         string
	// ClientSecret is the app's secret, and also the HMAC key of the webhook.
	ClientSecret Secret
	// RedirectURL is ADMIN_ORIGIN plus MelhorEnvioCallbackPath, as registered
	// in the Melhor Envio developer area.
	RedirectURL string
	// Contact is a technical email, sent in the User-Agent of every call.
	Contact string
	// TokenKeys seal the stores' Melhor Envio tokens at rest
	// (adapter/secretbox), a ring apart from the payment keys.
	TokenKeys KeyRing
}

// shipping reads the Melhor Envio settings (ADR 0038). With
// MELHOR_ENVIO_ENABLED off nothing else is read, so a deployment that does
// not use it needs no setting at all. adminOrigin is ADMIN_ORIGIN, which the
// redirect URL must extend.
func (r *reader) shipping(env Environment, adminOrigin string) Shipping {
	s := Shipping{Enabled: r.boolean("MELHOR_ENVIO_ENABLED", false)}
	if !s.Enabled {
		return Shipping{}
	}
	s.BaseURL = strings.TrimRight(r.required("MELHOR_ENVIO_BASE_URL"), "/")
	s.ClientID = r.required("MELHOR_ENVIO_CLIENT_ID")
	s.ClientSecret = Secret{value: r.required("MELHOR_ENVIO_CLIENT_SECRET")}
	s.RedirectURL = r.required("MELHOR_ENVIO_REDIRECT_URL")
	s.Contact = r.required("MELHOR_ENVIO_CONTACT")
	s.AuthorizeBaseURL = strings.TrimRight(r.str("MELHOR_ENVIO_AUTHORIZE_BASE_URL", s.BaseURL), "/")
	r.checkURL("MELHOR_ENVIO_BASE_URL", s.BaseURL, env)
	r.checkURL("MELHOR_ENVIO_AUTHORIZE_BASE_URL", s.AuthorizeBaseURL, env)
	r.checkURL("MELHOR_ENVIO_REDIRECT_URL", s.RedirectURL, env)
	if want := strings.TrimRight(adminOrigin, "/") + MelhorEnvioCallbackPath; adminOrigin != "" && s.RedirectURL != "" {
		r.check(s.RedirectURL == want, "MELHOR_ENVIO_REDIRECT_URL must be ADMIN_ORIGIN plus %s (%s), got %q",
			MelhorEnvioCallbackPath, want, s.RedirectURL)
	}
	r.check(s.Contact == "" || plainEmail(s.Contact), "MELHOR_ENVIO_CONTACT must be an email address such as contato@encomendo.com.br, got %q", s.Contact)
	s.TokenKeys = r.keyRing(env, shippingKeyVars)
	return s
}

// plainEmail reports whether s is one bare address: no display name, no
// spaces and no control character, since it travels in a header.
func plainEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && !strings.ContainsAny(s, " <>,;\r\n\t")
}
