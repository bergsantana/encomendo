package handler_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// completer is a fake handler.ConnectionCompleter.
type completer struct {
	outcome appshipping.CallbackOutcome
	err     error
	calls   int
	got     appshipping.CallbackInput
}

func (c *completer) CompleteConnect(_ context.Context, in appshipping.CallbackInput) (appshipping.CallbackOutcome, error) {
	c.calls++
	c.got = in
	return c.outcome, c.err
}

const adminOriginForTests = "https://admin.encomendo.com.br"

func newCallback(t *testing.T, c *completer, plain bool, logs *bytes.Buffer) *handler.MelhorEnvioCallback {
	t.Helper()
	origin := adminOriginForTests
	if plain {
		origin = "http://localhost:5173"
	}
	h, err := handler.NewMelhorEnvioCallback(handler.MelhorEnvioCallbackDeps{
		UseCases: c, Cookie: handler.NewOAuthCookie(plain), AdminOrigin: origin, Log: slog.New(slog.NewTextHandler(logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

var binding = shared.Secret{7}

func callbackRequest(query, cookieName, cookieValue string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/shipping/melhor-envio/callback?"+query, nil)
	if cookieName != "" {
		r.AddCookie(&http.Cookie{Name: cookieName, Value: cookieValue})
	}
	return r
}

// Every outcome is a 303 to Configurações › Envio with the word the admin
// reads, no body, the cookie cleared and no referrer or cache to carry the
// code on.
func TestMelhorEnvioCallback_EveryOutcomeRedirects(t *testing.T) {
	t.Parallel()

	for outcome, word := range map[appshipping.CallbackOutcome]string{
		appshipping.OutcomeConnected: "conectado", appshipping.OutcomeDenied: "recusado", appshipping.OutcomeExpired: "expirado",
		appshipping.OutcomeForbidden: "sem-permissao", appshipping.OutcomeFailed: "falhou",
	} {
		t.Run(word, func(t *testing.T) {
			t.Parallel()

			c := &completer{outcome: outcome}
			rec := httptest.NewRecorder()
			newCallback(t, c, false, &bytes.Buffer{}).ServeHTTP(rec, callbackRequest("state=s&code=secret-code", handler.HostOAuthCookie, binding.Reveal()))

			if rec.Code != http.StatusSeeOther || rec.Body.Len() != 0 {
				t.Fatalf("answered %d %q, want 303 with no body", rec.Code, rec.Body.String())
			}
			want := adminOriginForTests + "/configuracoes?melhorEnvio=" + word + "#envio"
			if got := rec.Header().Get("Location"); got != want {
				t.Errorf("Location = %q, want %q", got, want)
			}
			if rec.Header().Get("Referrer-Policy") != "no-referrer" || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("headers = %v", rec.Header())
			}
			cleared := false
			for _, k := range rec.Result().Cookies() {
				cleared = cleared || (k.Name == handler.HostOAuthCookie && k.MaxAge < 0 && k.Value == "")
			}
			if !cleared {
				t.Error("the binding cookie is not cleared")
			}
			if strings.Contains(rec.Header().Get("Location"), "secret-code") {
				t.Error("the redirect echoes the code")
			}
			if c.got.State != "s" || c.got.Code != "secret-code" || c.got.Binding != binding {
				t.Errorf("input = %+v", c.got)
			}
		})
	}
}

// Melhor Envio's own refusal travels to the use case, and an infrastructure
// failure is "falhou" and is logged without the query.
func TestMelhorEnvioCallback_ProviderErrorAndFailure(t *testing.T) {
	t.Parallel()

	c := &completer{outcome: appshipping.OutcomeDenied}
	rec := httptest.NewRecorder()
	newCallback(t, c, false, &bytes.Buffer{}).ServeHTTP(rec, callbackRequest("error=access_denied&state=s", handler.HostOAuthCookie, binding.Reveal()))
	if c.got.ProviderError != "access_denied" || !strings.Contains(rec.Header().Get("Location"), "recusado") {
		t.Errorf("input %+v, Location %q", c.got, rec.Header().Get("Location"))
	}

	logs := &bytes.Buffer{}
	c = &completer{err: errors.New("redis is down")}
	rec = httptest.NewRecorder()
	newCallback(t, c, false, logs).ServeHTTP(rec, callbackRequest("state=state-secret&code=code-secret", handler.HostOAuthCookie, binding.Reveal()))
	if rec.Code != http.StatusSeeOther || !strings.Contains(rec.Header().Get("Location"), "falhou") {
		t.Errorf("answered %d, Location %q, want 303 falhou", rec.Code, rec.Header().Get("Location"))
	}
	if !strings.Contains(logs.String(), "redis is down") || strings.Contains(logs.String(), "state-secret") || strings.Contains(logs.String(), "code-secret") {
		t.Errorf("log = %s, want the failure and none of the query", logs.String())
	}
}

// With Melhor Envio off the callback is a bare 404 and sets nothing.
func TestMelhorEnvioCallback_OffIsNotFound(t *testing.T) {
	t.Parallel()

	c := &completer{err: appshipping.ErrMelhorEnvioOff}
	rec := httptest.NewRecorder()
	newCallback(t, c, false, &bytes.Buffer{}).ServeHTTP(rec, callbackRequest("state=s&code=c", handler.HostOAuthCookie, binding.Reveal()))
	if rec.Code != http.StatusNotFound || rec.Body.Len() != 0 || rec.Header().Get("Location") != "" {
		t.Errorf("answered %d %q Location %q, want a bare 404", rec.Code, rec.Body.String(), rec.Header().Get("Location"))
	}
}

// Only the configured cookie name binds: in production the development name
// is ignored, and a development stack ignores the __Host- one (code design
// section 11, L3). Two cookies of the name bind nothing.
func TestMelhorEnvioCallback_OnlyItsOwnCookieBinds(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name          string
		plain         bool
		cookie        string
		value         string
		wantBound     bool
		additionalDup bool
	}{
		{"production, the __Host- name", false, handler.HostOAuthCookie, binding.Reveal(), true, false},
		{"production, the plain name", false, handler.PlainOAuthCookie, binding.Reveal(), false, false},
		{"development, the plain name", true, handler.PlainOAuthCookie, binding.Reveal(), true, false},
		{"development, the __Host- name", true, handler.HostOAuthCookie, binding.Reveal(), false, false},
		{"production, no cookie", false, "", "", false, false},
		{"production, a value that is no binding", false, handler.HostOAuthCookie, "nope", false, false},
		{"production, the cookie twice", false, handler.HostOAuthCookie, binding.Reveal(), false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			uc := &completer{outcome: appshipping.OutcomeExpired}
			r := callbackRequest("state=s&code=c", c.cookie, c.value)
			if c.additionalDup {
				r.AddCookie(&http.Cookie{Name: c.cookie, Value: shared.Secret{9}.Reveal()})
			}
			newCallback(t, uc, c.plain, &bytes.Buffer{}).ServeHTTP(httptest.NewRecorder(), r)
			if bound := uc.got.Binding == binding; bound != c.wantBound {
				t.Errorf("bound = %v, want %v", bound, c.wantBound)
			}
			if !c.wantBound && uc.got.Binding != (shared.Secret{}) {
				t.Errorf("binding = %v, want the zero Secret for the use case to refuse", uc.got.Binding)
			}
		})
	}
}

// A query past the contract's limits never reaches the use case.
func TestMelhorEnvioCallback_RefusesOversizedQuery(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ query, word string }{
		"state": {"state=" + strings.Repeat("s", 129) + "&code=c", "expirado"},
		"code":  {"state=s&code=" + strings.Repeat("c", 2049), "falhou"},
		"error": {"state=s&error=" + strings.Repeat("e", 101), "falhou"},
	} {
		uc := &completer{outcome: appshipping.OutcomeConnected}
		rec := httptest.NewRecorder()
		newCallback(t, uc, false, &bytes.Buffer{}).ServeHTTP(rec, callbackRequest(c.query, handler.HostOAuthCookie, binding.Reveal()))
		if uc.calls != 0 || !strings.Contains(rec.Header().Get("Location"), c.word) {
			t.Errorf("%s: %d calls, Location %q, want none and %s", name, uc.calls, rec.Header().Get("Location"), c.word)
		}
	}
}

// The development stack redirects to its own plain-HTTP admin.
func TestMelhorEnvioCallback_RedirectsToTheConfiguredAdmin(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	newCallback(t, &completer{outcome: appshipping.OutcomeConnected}, true, &bytes.Buffer{}).ServeHTTP(rec, callbackRequest("state=s&code=c", handler.PlainOAuthCookie, binding.Reveal()))
	if got := rec.Header().Get("Location"); got != "http://localhost:5173/configuracoes?melhorEnvio=conectado#envio" {
		t.Errorf("Location = %q", got)
	}
	for _, k := range rec.Result().Cookies() {
		if k.Name != handler.PlainOAuthCookie {
			t.Errorf("cleared %q, want the plain name", k.Name)
		}
	}
}
