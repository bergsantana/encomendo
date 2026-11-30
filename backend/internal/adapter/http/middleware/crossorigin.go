package middleware

import (
	"fmt"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errCrossOrigin is a browser call from another origin.
var errCrossOrigin = fmt.Errorf("cross-origin call to /auth: %w", shared.ErrForbidden)

// CrossOrigin returns the middleware that guards every /auth/* call against
// cross-site requests (ADR 0010). The API sends no CORS headers, so the
// browser itself only stops other origins from reading answers; this stops
// them from sending requests, which covers the refresh cookie and login
// CSRF:
//   - an Origin header other than adminOrigin is 403 forbidden, and so is
//     more than one;
//   - a Sec-Fetch-Site header other than same-origin or none is 403
//     forbidden: same-site matters most, because store pages share the
//     registrable domain and SameSite cookies alone would not stop them;
//   - a request with neither header passes, because native clients send
//     neither (ADR 0013);
//   - then the one Content-Type must be application/json, parsed as a media
//     type, so parameters such as charset=utf-8 pass. Anything else is 400
//     invalid, naming the header.
//
// It returns an error when adminOrigin is not an origin as browsers write
// it: http or https, a lower-case host, an optional port, and nothing else.
func CrossOrigin(adminOrigin string, log *slog.Logger) (Middleware, error) {
	if err := checkOrigin(adminOrigin); err != nil {
		return nil, err
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if reason := crossOriginReason(r.Header, adminOrigin); reason != "" {
				log.DebugContext(r.Context(), "cross-origin call refused", "reason", reason)
				respond.Error(w, r, log, errCrossOrigin)
				return
			}
			if !jsonBody(r.Header) {
				respond.Error(w, r, log, shared.NewValidationError(shared.FieldError{
					Field: "Content-Type", Message: "Envie o corpo em JSON (application/json).",
				}))
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// crossOriginReason returns why a request looks like a browser call from
// elsewhere, or "" when it does not.
func crossOriginReason(h http.Header, adminOrigin string) string {
	origins := h.Values("Origin")
	switch {
	case len(origins) > 1:
		return "more than one Origin header"
	case len(origins) == 1 && origins[0] != adminOrigin:
		return "another origin"
	}
	sites := h.Values("Sec-Fetch-Site")
	switch {
	case len(sites) > 1:
		return "more than one Sec-Fetch-Site header"
	case len(sites) == 1 && (sites[0] == "same-site" || sites[0] == "cross-site"):
		return "Sec-Fetch-Site " + sites[0]
	case len(sites) == 1 && sites[0] != "same-origin" && sites[0] != "none":
		// Refused too, to fail closed. The value is a stranger's text, so it
		// stays out of the log.
		return "an unknown Sec-Fetch-Site value"
	}
	return ""
}

// errNotSelf is a client route called from anywhere but the page's own
// origin.
var errNotSelf = fmt.Errorf("client route called from another origin: %w", shared.ErrForbidden)

// CrossOriginSelf returns the middleware of /auth/client/* and of the
// client writes (PUT /api/v1/me, and the claim of step 7.13): clients are
// web only, so a call must come from the page it is made on (ADR 0033):
//   - exactly one Origin header, equal to the request's own origin, whose
//     host is a store host or conta.{base}; a call with no Origin is
//     refused, and so is one from the admin app, another store or anywhere
//     else, since SameSite cookies do not tell store hosts apart: they are
//     all one site;
//   - Sec-Fetch-Site same-origin, when sent;
//   - then exactly one Content-Type, application/json, as CrossOrigin
//     checks it, except on a DELETE (Excluir minha conta), which has no
//     body and which browsers always preflight.
//
// Each refusal is 403 forbidden, or 400 invalid for the Content-Type, as a
// closed StoreProblem. The reason goes to the debug log, never the header
// values: they are a stranger's text.
func CrossOriginSelf(hosts StoreHosts, log *slog.Logger) Middleware {
	return selfOrigin(hosts, false, log)
}

// CrossOriginConta is CrossOriginSelf for the Google routes, which only
// conta.{base} serves: Google Identity Services takes no wildcard origin,
// so the button renders there alone (ADR 0033). A store host is refused
// as another origin would be.
func CrossOriginConta(hosts StoreHosts, log *slog.Logger) Middleware {
	return selfOrigin(hosts, true, log)
}

func selfOrigin(hosts StoreHosts, contaOnly bool, log *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if reason := selfOriginReason(r, hosts, contaOnly); reason != "" {
				log.DebugContext(r.Context(), "client call refused", "reason", reason)
				respond.StoreError(w, r, log, errNotSelf)
				return
			}
			if !bodylessDelete(r) && !jsonBody(r.Header) {
				respond.StoreError(w, r, log, shared.NewValidationError(shared.FieldError{
					Field: "Content-Type", Message: "Envie o corpo em JSON (application/json).",
				}))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// selfOriginReason returns why r is not a call from its own page, or "".
func selfOriginReason(r *http.Request, hosts StoreHosts, contaOnly bool) string {
	conta := hosts.IsConta(r.Host)
	_, store := hosts.Slug(r.Host)
	switch {
	case contaOnly && !conta:
		return "not the client account host"
	case !conta && !store:
		return "a Host that is neither a store nor the client account host"
	}
	origins := r.Header.Values("Origin")
	switch {
	case len(origins) == 0:
		return "no Origin header"
	case len(origins) > 1:
		return "more than one Origin header"
	case !hosts.isOwnOrigin(origins[0], r.Host):
		return "another origin"
	}
	sites := r.Header.Values("Sec-Fetch-Site")
	switch {
	case len(sites) > 1:
		return "more than one Sec-Fetch-Site header"
	case len(sites) == 1 && sites[0] != "same-origin":
		// "none" too: a client route is never typed into the address bar.
		return "Sec-Fetch-Site is not same-origin"
	}
	return ""
}

// jsonBody reports whether h has exactly one Content-Type, and it is
// application/json.
// bodylessDelete reports whether r is a DELETE with no body and no
// Content-Type, which the Content-Type rule lets through: the web client
// sends no Content-Type without a body, and browsers preflight a DELETE
// anyway, which is all the rule forces on a POST (ADR 0034). A DELETE that
// carries a body, or names its type, is checked like any write.
func bodylessDelete(r *http.Request) bool {
	return r.Method == http.MethodDelete && r.ContentLength == 0 && len(r.Header.Values("Content-Type")) == 0
}

func jsonBody(h http.Header) bool {
	types := h.Values("Content-Type")
	if len(types) != 1 {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(types[0])
	return err == nil && mediaType == "application/json"
}

// checkOrigin returns an error unless origin is serialized the way a
// browser sends it in the Origin header, so an exact comparison works.
func checkOrigin(origin string) error {
	if !browserOrigin(origin) {
		return fmt.Errorf("middleware: admin origin %q is not a browser origin such as https://admin.example.com", origin)
	}
	return nil
}

// browserOrigin reports whether origin is scheme://host[:port] as browsers
// write it (RFC 6454): http or https, lower case, no path, query or user,
// and no port when it is the scheme's default.
func browserOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	if strings.HasSuffix(u.Host, ":") || (u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		return false
	}
	// Rebuilding it catches a path, query, fragment, user or upper case.
	return u.Scheme+"://"+strings.ToLower(u.Host) == origin
}
