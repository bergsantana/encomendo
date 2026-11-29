package handler

import (
	"fmt"
	"net/http"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
)

// The two names the client refresh cookie may have (ADR 0033).
const (
	// SecureClientCookie is the name over https. Its __Secure- prefix makes
	// browsers refuse it unless it is set Secure from an https page. It is
	// set on the base domain, so one sign-in holds on every store host and
	// on conta.
	SecureClientCookie = "__Secure-encomendo_client"
	// PlainClientCookie is for a local stack over plain HTTP: host-only and
	// without Secure, so a sign-in there holds for one store host.
	PlainClientCookie = "encomendo_client"
)

// clientCookiePath scopes the cookie to the client sign-in routes: it never
// travels with a store page, tracking or admin request.
const clientCookiePath = "/auth/client"

// ClientCookie writes and reads the client refresh token's cookie (ADR
// 0033): HttpOnly, SameSite=Strict, Path=/auth/client; over https it is
// __Secure-encomendo_client, Secure, on Domain={base}; on a local stack
// encomendo_client, host-only. Only the configured name is read, so a
// cookie of the other name is ignored. The configuration, never the
// request's scheme, decides: TLS ends at Caddy.
type ClientCookie struct {
	name   string
	domain string // "" for host-only
}

// NewClientCookie returns the client cookie for the store hosts under
// baseDomain, the Secure one on that domain when https is set. It returns
// an error for a base domain the store hosts would refuse too
// (middleware.CheckBaseDomain).
//
// Every name under the base domain receives the cookie on /auth/client, so
// every such name must be served by our own proxy: no third-party CNAME may
// sit under it (ADR 0033, Session, amended in 7.12).
func NewClientCookie(baseDomain string, https bool) (ClientCookie, error) {
	if err := middleware.CheckBaseDomain(baseDomain); err != nil {
		return ClientCookie{}, fmt.Errorf("handler: the client cookie: %w", err)
	}
	if !https {
		return ClientCookie{name: PlainClientCookie}, nil
	}
	return ClientCookie{name: SecureClientCookie, domain: baseDomain}, nil
}

// IsZero reports whether c is the zero ClientCookie, which names no cookie.
func (c ClientCookie) IsZero() bool { return c.name == "" }

// values returns the token of every cookie of the configured name, in the
// order the request sent them.
func (c ClientCookie) values(r *http.Request) []string {
	var out []string
	for _, k := range r.Cookies() {
		if k.Name == c.name {
			out = append(out, k.Value)
		}
	}
	return out
}

// one returns the single cookie a refresh presents: "" for none, and
// errSeveralCookies for more than one, refused rather than guessed, since a
// planted cookie would cause it (as ADR 0010 does for staff).
func (c ClientCookie) one(r *http.Request) (string, error) {
	values := c.values(r)
	switch len(values) {
	case 0:
		return "", nil
	case 1:
		return values[0], nil
	default:
		return "", errSeveralCookies
	}
}

// set writes the cookie with token until expires.
func (c ClientCookie) set(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, c.cookie(token, expires.UTC(), 0))
}

// clear tells the browser to drop the cookie.
func (c ClientCookie) clear(w http.ResponseWriter) {
	http.SetCookie(w, c.cookie("", time.Unix(0, 0).UTC(), -1))
}

func (c ClientCookie) cookie(value string, expires time.Time, maxAge int) *http.Cookie {
	// Secure is off only on the plain name, which only a local stack over
	// plain HTTP uses: the configuration refuses http store hosts elsewhere.
	return &http.Cookie{ //nolint:gosec // G124: Secure is deliberate per name, see above
		Name: c.name, Value: value, Domain: c.domain, Path: clientCookiePath, Expires: expires, MaxAge: maxAge,
		HttpOnly: true, Secure: c.name == SecureClientCookie, SameSite: http.SameSiteStrictMode,
	}
}
