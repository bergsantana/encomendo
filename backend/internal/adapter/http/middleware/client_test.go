package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// throughOptionalClient sends r through the store page middleware for
// altarpm, then OptionalClient, and records what the handler saw.
func throughOptionalClient(t *testing.T, k *tokens, d *denylist, authorization ...string) result {
	t.Helper()
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	sf, err := middleware.NewStorefront(&stores{}, storeHosts(t, true), log)
	if err != nil {
		t.Fatal(err)
	}
	var out result
	h := middleware.Chain(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		out.reached = true
		out.caller, _ = authz.PrincipalFrom(r.Context())
		out.scope = appshared.ScopeFrom(r.Context())
	}), sf.Open(), middleware.NewAuthn(k.at, d, log).OptionalClient())
	r := httptest.NewRequest(http.MethodGet, "/api/v1/store/page", nil)
	r.Host = "altarpm.encomendo.com.br"
	for _, v := range authorization {
		r.Header.Add("Authorization", v)
	}
	out.rec = httptest.NewRecorder()
	h.ServeHTTP(out.rec, r)
	out.logs = logs.String()
	return out
}

// A staff token on a store page route is 401, never read as a client and
// never dropped (the build plan's security box; ADR 0033).
func TestOptionalClient_StaffTokenIs401(t *testing.T) {
	t.Parallel()

	k := newTokens(t)
	raw, _ := k.issue(t, k.staff(t))
	for name, header := range map[string]string{
		"a staff token":   "Bearer " + raw,
		"a forged token":  "Bearer not.a.token",
		"another scheme":  "Basic " + raw,
		"an empty bearer": "Bearer ",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			out := throughOptionalClient(t, k, &denylist{}, header)
			if out.reached || out.rec.Code != http.StatusUnauthorized || problem(t, out.rec).Code != "unauthenticated" {
				t.Errorf("reached=%v %d %s, want 401 unauthenticated", out.reached, out.rec.Code, out.rec.Body.String())
			}
			noTokenIn(t, out.logs, header)
		})
	}
}

// No Authorization header is an anonymous visitor in the store page scope.
func TestOptionalClient_NoHeaderAnonymous(t *testing.T) {
	t.Parallel()

	out := throughOptionalClient(t, newTokens(t), &denylist{})
	if !out.reached || !out.caller.IsZero() || out.scope != (appshared.Scope{TenantID: storeA, Store: true}) {
		t.Errorf("reached=%v caller=%+v scope=%+v; %d %s", out.reached, out.caller, out.scope, out.rec.Code, out.rec.Body.String())
	}
}

// A client token attaches its account and leaves the store page scope as
// it is; RequireStore then sees both.
func TestOptionalClient_ClientTokenKeepsTheStoreScope(t *testing.T) {
	t.Parallel()

	k := newTokens(t)
	client := k.client(t)
	raw, _ := k.issue(t, client)
	out := throughOptionalClient(t, k, &denylist{}, "Bearer "+raw)
	if !out.reached || out.caller != client || out.scope != (appshared.Scope{TenantID: storeA, Store: true}) {
		t.Errorf("reached=%v caller=%+v scope=%+v; %d %s", out.reached, out.caller, out.scope, out.rec.Code, out.rec.Body.String())
	}
}

// A denylisted client token is 401; a denylist that cannot be read is 503,
// never a pass.
func TestOptionalClient_Denylist(t *testing.T) {
	t.Parallel()

	k := newTokens(t)
	raw, jti := k.issue(t, k.client(t))
	out := throughOptionalClient(t, k, &denylist{denied: map[shared.ID]bool{jti: true}}, "Bearer "+raw)
	if out.reached || out.rec.Code != http.StatusUnauthorized {
		t.Errorf("denylisted: reached=%v %d", out.reached, out.rec.Code)
	}
	out = throughOptionalClient(t, k, &denylist{err: shared.ErrUnavailable}, "Bearer "+raw)
	if out.reached || out.rec.Code != http.StatusServiceUnavailable {
		t.Errorf("denylist down: reached=%v %d", out.reached, out.rec.Code)
	}
}

// Without the store page middleware in front, a client principal would
// get its own scope on a store route: a wiring bug, refused.
func TestOptionalClient_NeedsTheStoreScope(t *testing.T) {
	t.Parallel()

	k := newTokens(t)
	reached := false
	h := middleware.NewAuthn(k.at, &denylist{}, discard()).OptionalClient()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/store/page", nil))
	if reached || rec.Code != http.StatusInternalServerError {
		t.Errorf("reached=%v %d, want 500", reached, rec.Code)
	}
}

// The client area takes client tokens only: a staff token on /me is 401,
// and the scope is the account's alone.
func TestRequireClient(t *testing.T) {
	t.Parallel()

	k := newTokens(t)
	staff, _ := k.issue(t, k.staff(t))
	client := k.client(t)
	good, _ := k.issue(t, client)
	serveMe := func(authorization ...string) result {
		var out result
		h := middleware.NewAuthn(k.at, &denylist{}, discard()).RequireClient()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			out.reached = true
			out.caller, _ = authz.PrincipalFrom(r.Context())
			out.scope = appshared.ScopeFrom(r.Context())
		}))
		out.rec = httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
		for _, v := range authorization {
			r.Header.Add("Authorization", v)
		}
		h.ServeHTTP(out.rec, r)
		return out
	}
	for name, out := range map[string]result{"a staff token": serveMe("Bearer " + staff), "no token": serveMe()} {
		if out.reached || out.rec.Code != http.StatusUnauthorized || out.rec.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s: reached=%v %d %v", name, out.reached, out.rec.Code, out.rec.Header())
		}
	}
	out := serveMe("Bearer " + good)
	if !out.reached || out.caller != client || out.scope != (appshared.Scope{ClientAccountID: client.ClientAccountID()}) {
		t.Errorf("client: reached=%v caller=%+v scope=%+v", out.reached, out.caller, out.scope)
	}
}

// selfCall is a client call on host from origin, with optional headers.
func selfCall(host, origin string, headers ...string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/auth/client/email-code", strings.NewReader(`{}`))
	r.Host = host
	r.Header.Set("Content-Type", "application/json")
	if origin != "" {
		r.Header.Set("Origin", origin)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	return r
}

func throughSelf(mw middleware.Middleware, r *http.Request) (*httptest.ResponseRecorder, bool) {
	reached := false
	rec := httptest.NewRecorder()
	mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(rec, r)
	return rec, reached
}

func wantRefused(t *testing.T, name string, rec *httptest.ResponseRecorder, reached bool) {
	t.Helper()
	if reached || rec.Code != http.StatusForbidden || problem(t, rec).Code != "forbidden" {
		t.Errorf("%s: reached=%v %d %s, want 403 forbidden", name, reached, rec.Code, rec.Body.String())
	}
}

func TestCrossOriginSelf_OwnOriginPasses(t *testing.T) {
	t.Parallel()

	prod := middleware.CrossOriginSelf(storeHosts(t, true), discard())
	dev := middleware.CrossOriginSelf(storeHosts(t, false), discard())
	for name, c := range map[string]struct {
		mw middleware.Middleware
		r  *http.Request
	}{
		"a store host":             {prod, selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br", "Sec-Fetch-Site", "same-origin")},
		"conta":                    {prod, selfCall("conta.encomendo.com.br", "https://conta.encomendo.com.br")},
		"a Host in another case":   {prod, selfCall("AltaRPM.encomendo.com.br", "https://altarpm.encomendo.com.br")},
		"a local stack's port":     {dev, selfCall("altarpm.localhost:5174", "http://altarpm.localhost:5174")},
		"a proxy dropped the port": {dev, selfCall("altarpm.localhost", "http://altarpm.localhost:8080")},
	} {
		if rec, reached := throughSelf(c.mw, c.r); !reached {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// Store hosts are all one site, so SameSite does not keep one store's page
// from calling another's client routes: the origin check does.
func TestCrossOriginSelf_OtherStoreOriginRefused(t *testing.T) {
	t.Parallel()

	mw := middleware.CrossOriginSelf(storeHosts(t, true), discard())
	for name, r := range map[string]*http.Request{
		"another store":           selfCall("altarpm.encomendo.com.br", "https://outra.encomendo.com.br"),
		"conta from a store page": selfCall("conta.encomendo.com.br", "https://altarpm.encomendo.com.br"),
		"plain http":              selfCall("altarpm.encomendo.com.br", "http://altarpm.encomendo.com.br"),
		"a port over https":       selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br:8443"),
		"two origins":             selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br", "Origin", "https://altarpm.encomendo.com.br"),
		"same-site fetch":         selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br", "Sec-Fetch-Site", "same-site"),
		"a typed address":         selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br", "Sec-Fetch-Site", "none"),
		"null":                    selfCall("altarpm.encomendo.com.br", "null"),
		"a reserved host":         selfCall("www.encomendo.com.br", "https://www.encomendo.com.br"),
		"another domain":          selfCall("altarpm.example.com", "https://altarpm.example.com"),
	} {
		rec, reached := throughSelf(mw, r)
		wantRefused(t, name, rec, reached)
	}
	dev := middleware.CrossOriginSelf(storeHosts(t, false), discard())
	rec, reached := throughSelf(dev, selfCall("altarpm.localhost:5174", "http://altarpm.localhost:5173"))
	wantRefused(t, "another port on a local stack", rec, reached)
}

// The admin app is another origin: its page cannot call client routes.
func TestCrossOriginSelf_AdminOriginRefused(t *testing.T) {
	t.Parallel()

	mw := middleware.CrossOriginSelf(storeHosts(t, true), discard())
	for name, r := range map[string]*http.Request{
		"from admin to a store": selfCall("altarpm.encomendo.com.br", adminOrigin),
		"on the admin host":     selfCall("admin.encomendo.com.br", adminOrigin),
		"on the API host":       selfCall("api.encomendo.com.br", "https://api.encomendo.com.br"),
	} {
		rec, reached := throughSelf(mw, r)
		wantRefused(t, name, rec, reached)
	}
}

// Clients are web only: a call without Origin is refused, unlike the
// staff routes, which native apps call without one.
func TestCrossOriginSelf_MissingOriginRefused(t *testing.T) {
	t.Parallel()

	rec, reached := throughSelf(middleware.CrossOriginSelf(storeHosts(t, true), discard()), selfCall("altarpm.encomendo.com.br", ""))
	wantRefused(t, "no Origin", rec, reached)
}

func TestCrossOriginSelf_NeedsJSON(t *testing.T) {
	t.Parallel()

	r := selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br")
	r.Header.Set("Content-Type", "text/plain")
	rec, reached := throughSelf(middleware.CrossOriginSelf(storeHosts(t, true), discard()), r)
	if reached || rec.Code != http.StatusBadRequest || problem(t, rec).Code != "invalid" {
		t.Errorf("reached=%v %d %s", reached, rec.Code, rec.Body.String())
	}
}

// A DELETE carries no body, so the web client sends no Content-Type: the
// browser preflights a DELETE whatever its headers, so the check that forces
// a preflight on a POST is not needed (Excluir minha conta, ADR 0034).
func TestCrossOriginSelf_ABodylessDeleteNeedsNoContentType(t *testing.T) {
	t.Parallel()

	mw := middleware.CrossOriginSelf(storeHosts(t, true), discard())
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil)
	r.Host = "conta.encomendo.com.br"
	r.Header.Set("Origin", "https://conta.encomendo.com.br")
	if rec, reached := throughSelf(mw, r); !reached {
		t.Errorf("a bodyless DELETE: %d %s", rec.Code, rec.Body.String())
	}
	r.Header.Set("Origin", "https://outra.encomendo.com.br")
	rec, reached := throughSelf(mw, r)
	wantRefused(t, "a DELETE from another origin", rec, reached)

	// The exemption is the bodyless DELETE's only: a body, a named type or
	// another method still needs JSON.
	for name, r := range map[string]*http.Request{
		"a DELETE with a text body": httptest.NewRequest(http.MethodDelete, "/api/v1/me", strings.NewReader("x")),
		"a POST with no type":       httptest.NewRequest(http.MethodPost, "/api/v1/me", nil),
		"a PUT with no type":        httptest.NewRequest(http.MethodPut, "/api/v1/me", nil),
	} {
		r.Host = "conta.encomendo.com.br"
		r.Header.Set("Origin", "https://conta.encomendo.com.br")
		if rec, reached := throughSelf(mw, r); reached || rec.Code != http.StatusBadRequest {
			t.Errorf("%s: reached=%v %d, want 400", name, reached, rec.Code)
		}
	}
	typed := httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil)
	typed.Host = "conta.encomendo.com.br"
	typed.Header.Set("Origin", "https://conta.encomendo.com.br")
	typed.Header.Set("Content-Type", "text/plain")
	if rec, reached := throughSelf(mw, typed); reached || rec.Code != http.StatusBadRequest {
		t.Errorf("a DELETE typed text/plain: reached=%v %d, want 400", reached, rec.Code)
	}
}

// The Google routes are conta's only, where the button renders.
func TestCrossOriginConta_StoreHostRefused(t *testing.T) {
	t.Parallel()

	mw := middleware.CrossOriginConta(storeHosts(t, true), discard())
	rec, reached := throughSelf(mw, selfCall("altarpm.encomendo.com.br", "https://altarpm.encomendo.com.br"))
	wantRefused(t, "a store host", rec, reached)
	if rec, reached := throughSelf(mw, selfCall("conta.encomendo.com.br", "https://conta.encomendo.com.br")); !reached {
		t.Errorf("conta: %d %s", rec.Code, rec.Body.String())
	}
	dev := middleware.CrossOriginConta(storeHosts(t, false), discard())
	if rec, reached := throughSelf(dev, selfCall("conta.localhost:5174", "http://conta.localhost:5174")); !reached {
		t.Errorf("conta on a local stack: %d %s", rec.Code, rec.Body.String())
	}
}
