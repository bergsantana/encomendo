//go:build e2e

package e2e_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The local stack's client account host: its base domain is localhost
// (ADR 0033). Client routes are web only, so every call names this host and
// sends its own Origin, as the store app on conta would. The Host carries no
// port, as nginx's $host would pass it.
const (
	contaHost   = "conta.localhost"
	contaOrigin = "http://conta.localhost"
)

// clientCall is a client call made from the conta page: Host and Origin
// set, the client cookie when given, and the bearer when given.
func clientCall(t *testing.T, method, path string, body any, token string, cookies ...*http.Cookie) (answer, []*http.Cookie) {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, apiURL+path, buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = contaHost
	req.Header.Set("Origin", contaOrigin)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	out := answer{Status: res.StatusCode, Header: res.Header}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out.Body) // a non-JSON body leaves Body nil
	}
	return out, res.Cookies()
}

// loginCode is the six digits of the "Seu código Encomendo" email.
var loginCode = regexp.MustCompile(`Use o código (\d{6}) para entrar`)

func waitForLoginCode(t *testing.T, to string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		var list struct {
			Messages []struct{ ID string } `json:"messages"`
		}
		getJSON(t, mailpitURL+"/api/v1/search?query="+strings.ReplaceAll("to:"+to, "@", "%40"), &list)
		for _, m := range list.Messages {
			var msg struct{ Text string }
			getJSON(t, mailpitURL+"/api/v1/message/"+m.ID, &msg)
			if match := loginCode.FindStringSubmatch(msg.Text); match != nil {
				return match[1]
			}
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	t.Fatalf("no sign-in code for %s in Mailpit", to)
	return ""
}

// Entrar with an emailed code: the account is made on the first sign-in,
// "Seu nome" saves, the cookie renews the session, and Sair ends it
// (ADR 0033).
func TestClientSignIn_EmailCode(t *testing.T) {
	t.Parallel()

	email := unique("cliente") + "@teste.encomendo.local"
	if a, _ := clientCall(t, "POST", "/auth/client/email-code", map[string]any{"email": email}, ""); a.Status != 202 {
		t.Fatalf("Receber código = %d %v", a.Status, a.Body)
	}
	code := waitForLoginCode(t, email)
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if a, _ := clientCall(t, "POST", "/auth/client/email-code/verify", map[string]any{"email": email, "code": wrong}, ""); a.Status != 400 || a.str("code") != "invalid_code" {
		t.Errorf("a wrong code = %d %v, want 400 invalid_code", a.Status, a.Body)
	}
	signedIn, cookies := clientCall(t, "POST", "/auth/client/email-code/verify", map[string]any{"email": email, "code": code}, "")
	must(t, signedIn, 200, "Entrar")
	if signedIn.Header.Get("Cache-Control") != "no-store" || len(cookies) != 1 || cookies[0].Name != "encomendo_client" || cookies[0].Path != "/auth/client" {
		t.Errorf("session answer: Cache-Control %q, cookies %v", signedIn.Header.Get("Cache-Control"), cookies)
	}
	access := signedIn.str("accessToken")

	me, _ := clientCall(t, "GET", "/api/v1/me", nil, access)
	must(t, me, 200, "GET /me")
	if emails, _ := me.Body["emails"].([]any); len(emails) != 1 || emails[0] != email {
		t.Errorf("/me = %v", me.Body)
	}
	renamed, _ := clientCall(t, "PUT", "/api/v1/me", map[string]any{"name": "Bia Souza", "version": me.Body["version"]}, access)
	if must(t, renamed, 200, "Seu nome").str("name") != "Bia Souza" {
		t.Errorf("renamed = %v", renamed.Body)
	}
	// A client token is no staff token.
	must(t, call(t, "GET", "/api/v1/admin/settings", nil, access), 401, "an admin route with a client token")

	renewed, next := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", cookies...)
	must(t, renewed, 200, "refresh")
	if len(next) != 1 || next[0].Value == cookies[0].Value {
		t.Fatalf("refresh did not rotate the cookie: %v", next)
	}
	// Once its successor is used, the first token is reuse: the whole
	// family ends, the newest token with it (ADR 0013; a retry before the
	// successor is used would rotate again instead).
	again, newest := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", next...)
	must(t, again, 200, "refresh with the successor")
	if a, _ := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", cookies...); a.Status != 401 {
		t.Errorf("a reused cookie = %d, want 401", a.Status)
	}
	if a, _ := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", newest...); a.Status != 401 {
		t.Errorf("the newest cookie after a reuse = %d, want 401: the family must be revoked", a.Status)
	}
	if a, _ := clientCall(t, "POST", "/auth/client/logout", map[string]any{}, "", newest...); a.Status != 204 {
		t.Errorf("Sair = %d", a.Status)
	}
}

// Sair ends the session: the cookie no longer refreshes.
func TestClientSignIn_LogoutEndsTheSession(t *testing.T) {
	t.Parallel()

	email := unique("sair") + "@teste.encomendo.local"
	if a, _ := clientCall(t, "POST", "/auth/client/email-code", map[string]any{"email": email}, ""); a.Status != 202 {
		t.Fatalf("Receber código = %d %v", a.Status, a.Body)
	}
	signedIn, cookies := clientCall(t, "POST", "/auth/client/email-code/verify", map[string]any{"email": email, "code": waitForLoginCode(t, email)}, "")
	must(t, signedIn, 200, "Entrar")
	out, cleared := clientCall(t, "POST", "/auth/client/logout", map[string]any{}, "", cookies...)
	if out.Status != 204 || len(cleared) != 1 || cleared[0].MaxAge >= 0 {
		t.Errorf("Sair = %d, cookies %v; want 204 and the cookie cleared", out.Status, cleared)
	}
	if a, _ := clientCall(t, "POST", "/auth/client/refresh", map[string]any{}, "", cookies...); a.Status != 401 {
		t.Errorf("refresh after Sair = %d, want 401", a.Status)
	}
}

// Client routes are web only: a native-style call with no Origin is
// refused, and so is a call from the admin app.
func TestClientSignIn_RefusesCallsFromElsewhere(t *testing.T) {
	t.Parallel()

	body := map[string]any{"email": unique("x") + "@teste.encomendo.local"}
	if a := call(t, "POST", "/auth/client/email-code", body, ""); a.Status != 403 {
		t.Errorf("no Origin = %d %v, want 403", a.Status, a.Body)
	}
	if a := callWith(t, "POST", "/auth/client/email-code", body, "", map[string]string{"Origin": "http://admin.localhost:8080"}); a.Status != 403 {
		t.Errorf("the admin origin = %d %v, want 403", a.Status, a.Body)
	}
	// Google sign-in is off on a local stack: not served.
	if a, _ := clientCall(t, "POST", "/auth/client/google/nonce", map[string]any{}, ""); a.Status != 404 {
		t.Errorf("Google nonce = %d, want 404 with Google off", a.Status)
	}
}

// Every operation of the contract that needs a client token refuses a bad
// one, a staff token included, with 401; an operation still marked
// x-unserved answers 404. The list comes from openapi.yaml.
func TestTokens_EveryClientRouteRefusesABadToken(t *testing.T) {
	t.Parallel()

	keys := devKeys(t)
	sign := tokenSigner(t)
	now := time.Now()
	client, err := shared.NewClientPrincipal(shared.ClientAccountID(shared.ID{3}))
	if err != nil {
		t.Fatal(err)
	}
	staff, err := shared.NewBackofficePrincipal(shared.UserID(shared.ID{1}), shared.TenantID(shared.ID{2}), shared.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		"expired":     sign(keys, client, now.Add(-time.Hour)),
		"staff":       sign(keys, staff, now),
		"forged":      "not.a.token",
		"unknown kid": badTokens(t)["unknown kid"],
	}
	// The store page's routes are called on a store's host, with its own
	// Origin: the claim needs a store that exists.
	slug := unique("loja")
	owner := signUp(t, "Dona Isolamento")
	must(t, call(t, "POST", "/api/v1/admin/tenants", map[string]any{"name": "Loja Isolamento", "slug": slug}, owner.access), 201, "create store")
	send := func(op operation, token string) answer {
		if strings.HasPrefix(op.path, "/api/v1/store/") {
			got, _ := siteCall(t, op.method, slug, op.url, op.body, token, "http://"+slug+".localhost", nil)
			return got
		}
		got, _ := clientCall(t, op.method, op.url, op.body, token)
		return got
	}
	served := 0
	for _, op := range clientBearerOperations(t) {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			if op.unserved != "" {
				// 404, or 405 when the path is served for another method (DELETE /api/v1/me).
				if got := send(op, bad["expired"]); got.Status != 404 && got.Status != 405 {
					t.Errorf("marked x-unserved (%s) but answered %d %v: serve it fully and remove the mark", op.unserved, got.Status, got.Body)
				}
				return
			}
			served++
			for name, token := range bad {
				if got := send(op, token); got.Status != 401 || got.str("code") != "unauthenticated" {
					t.Errorf("with a %s token = %d %v, want 401 unauthenticated", name, got.Status, got.Body)
				}
			}
		})
	}
	// GET and PUT /api/v1/me, Minhas encomendas' two reads and the claim.
	if served < 5 {
		t.Errorf("%d served client operations, want at least the five of /me, /me/orders and the claim", served)
	}
}

// clientBearerOperations returns every operation of openapi.yaml that
// requires a client token, as protectedOperations does for staff ones.
func clientBearerOperations(t *testing.T) []operation {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../docs/api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	id := "01936d1e-8b5a-7c2e-9f3a-00000000abcd"
	var out []operation
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			if !requires(op, "clientBearer") {
				continue
			}
			o := operation{method: method, path: path, url: pathParam.ReplaceAllString(path, id)}
			if mark, ok := op.Extensions["x-unserved"].(string); ok {
				o.unserved = mark
			}
			if op.RequestBody != nil {
				o.body = map[string]any{}
			}
			out = append(out, o)
		}
	}
	return out
}

// requires reports whether op needs scheme, with no empty requirement that
// would make it optional.
func requires(op *openapi3.Operation, scheme string) bool {
	if op.Security == nil {
		return false
	}
	found := false
	for _, req := range *op.Security {
		if len(req) == 0 {
			return false
		}
		if _, ok := req[scheme]; ok {
			found = true
		}
	}
	return found
}
