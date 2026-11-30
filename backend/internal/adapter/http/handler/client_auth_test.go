package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

var clientID = shared.ClientAccountID(mustID("01936d1e-8b5a-7c2e-9f3a-00000000c11e"))

// clientRefresh is the refresh secret the fake sessions carry.
var clientRefresh = shared.Secret{1, 2, 3, 4}

func clientSession() appidentity.ClientSession {
	return appidentity.ClientSession{
		AccessToken: "client.access.token", AccessExpiresAt: expires,
		Refresh: clientRefresh, RefreshExpiresAt: expires.Add(30 * 24 * time.Hour),
		Account: appidentity.ClientProfileView{ID: clientID, Name: "Bia", Emails: []string{"bia@example.com"}, Google: true, Version: 2},
	}
}

// clientUseCases is a fake appidentity.ClientUseCases: every call records
// its input and answers session, nonce, profile and err.
type clientUseCases struct {
	session appidentity.ClientSession
	profile appidentity.ClientProfileView
	err     error
	got     any
	logouts []string
}

func (u *clientUseCases) RequestEmailCode(_ context.Context, in appidentity.EmailCodeInput) error {
	u.got = in
	return u.err
}

func (u *clientUseCases) VerifyEmailCode(_ context.Context, in appidentity.VerifyCodeInput) (appidentity.ClientSession, error) {
	u.got = in
	return u.session, u.err
}

func (u *clientUseCases) GoogleNonce(context.Context) (string, error) { return "the-nonce", u.err }

func (u *clientUseCases) LoginWithGoogle(_ context.Context, in appidentity.GoogleInput) (appidentity.ClientSession, error) {
	u.got = in
	return u.session, u.err
}

func (u *clientUseCases) RefreshClient(_ context.Context, in appidentity.RefreshInput) (appidentity.ClientSession, error) {
	u.got = in
	return u.session, u.err
}

func (u *clientUseCases) LogoutClient(_ context.Context, refresh string) error {
	u.logouts = append(u.logouts, refresh)
	return u.err
}

func (u *clientUseCases) ClientProfile(context.Context) (appidentity.ClientProfileView, error) {
	return u.profile, u.err
}

func (u *clientUseCases) RenameClient(_ context.Context, name string, version int) (appidentity.ClientProfileView, error) {
	u.got = []any{name, version}
	return u.profile, u.err
}

func (u *clientUseCases) DeleteClientAccount(_ context.Context, accessJTI shared.ID) error {
	u.got = []any{accessJTI}
	return u.err
}

func pseudonyms(t *testing.T) ratelimit.Pseudonyms {
	t.Helper()
	p, err := ratelimit.NewPseudonyms(bytes.Repeat([]byte{7}, ratelimit.MinKeyLength))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func clientAuth(t *testing.T, uc *clientUseCases, l *limiter, https bool) *handler.ClientAuth {
	t.Helper()
	cookie, err := handler.NewClientCookie(map[bool]string{true: "encomendo.com.br", false: "localhost"}[https], https)
	if err != nil {
		t.Fatal(err)
	}
	h, err := handler.NewClientAuth(handler.ClientAuthDeps{
		UseCases: uc, Limiter: l, Pseudonyms: pseudonyms(t), ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()),
		Cookie: cookie, Google: true, Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func clientCall(path, body string, cookies ...string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.RemoteAddr = "203.0.113.7:4000"
	for _, c := range cookies {
		r.Header.Add("Cookie", c)
	}
	return r
}

// clientProblem decodes a closed StoreProblem, refusing any field it does
// not list.
func clientProblem(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body is not JSON: %q", rec.Body.String())
	}
	for _, internal := range []string{"references", "guard"} {
		if _, ok := p[internal]; ok {
			t.Errorf("a client problem carries %q: %v", internal, p)
		}
	}
	return p
}

func wantNoStore(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
}

// sessionCookie returns the one Set-Cookie of rec.
func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	cookies := (&http.Response{Header: rec.Header()}).Cookies()
	if len(cookies) != 1 {
		t.Fatalf("Set-Cookie = %v, want one", rec.Header().Values("Set-Cookie"))
	}
	return cookies[0]
}

// The client cookie in production: __Secure-, on the base domain so every
// store host and conta share one sign-in, scoped to /auth/client, and out
// of reach of scripts and other sites (ADR 0033).
func TestClientAuth_SessionSetsTheSecureCookie(t *testing.T) {
	t.Parallel()

	uc := &clientUseCases{session: clientSession()}
	r := clientCall("/auth/client/email-code/verify", `{"email":"bia@example.com","code":"123456"}`)
	rec := httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, true).VerifyEmailCode(rec, r)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	c := sessionCookie(t, rec)
	if c.Name != handler.SecureClientCookie || c.Value != clientRefresh.Reveal() || c.Domain != "encomendo.com.br" ||
		c.Path != "/auth/client" || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie = %+v", c)
	}
	if strings.Contains(rec.Body.String(), clientRefresh.Reveal()) || strings.Contains(rec.Body.String(), "refresh") {
		t.Errorf("the body carries the refresh token: %s", rec.Body.String())
	}
}

// On a local stack over plain HTTP the cookie is host-only and not Secure:
// a sign-in holds for one store host.
func TestClientAuth_SessionSetsThePlainCookieOnALocalStack(t *testing.T) {
	t.Parallel()

	uc := &clientUseCases{session: clientSession()}
	rec := httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, false).Refresh(rec, clientCall("/auth/client/refresh", `{}`, handler.PlainClientCookie+"=old"))

	c := sessionCookie(t, rec)
	if rec.Code != http.StatusOK || c.Name != handler.PlainClientCookie || c.Domain != "" || c.Secure ||
		c.Path != "/auth/client" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("%d, cookie = %+v", rec.Code, c)
	}
	if got, _ := uc.got.(appidentity.RefreshInput); got.RefreshToken != "old" {
		t.Errorf("refresh got %+v", uc.got)
	}
}

// RequestEmailCode answers 202 with no body, and a send limit is 429 with
// Retry-After and nothing about the email.
func TestClientAuth_RequestEmailCode(t *testing.T) {
	t.Parallel()

	uc := &clientUseCases{}
	r := clientCall("/auth/client/email-code", `{"email":"bia@example.com"}`)
	rec := httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, true).RequestEmailCode(rec, r)
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 || uc.got != (appidentity.EmailCodeInput{Email: "bia@example.com"}) {
		t.Errorf("%d %q, got %+v", rec.Code, rec.Body.String(), uc.got)
	}
	checkContract(t, r, rec)
	wantNoStore(t, rec)

	uc.err = errors.Join(errors.New("send a sign-in code"), appidentity.CodeSendLimitedError{Wait: 90 * time.Second})
	r = clientCall("/auth/client/email-code", `{"email":"bia@example.com"}`)
	rec = httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, true).RequestEmailCode(rec, r)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "90" || strings.Contains(rec.Body.String(), "bia") {
		t.Errorf("%d Retry-After=%q %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	checkContract(t, r, rec)
	clientProblem(t, rec)

	r = clientCall("/auth/client/email-code", `{"email":"bia@example.com","extra":1}`)
	rec = httptest.NewRecorder()
	clientAuth(t, &clientUseCases{}, &limiter{}, true).RequestEmailCode(rec, r)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown field = %d", rec.Code)
	}
	checkContract(t, r, rec)
}

// The code check passes the caller's IP pseudonym, 64 hex digits, never the
// address, and counts the email's per-email budget here; the send limit is
// the use case's alone.
func TestClientAuth_VerifyEmailCode_PassesTheIPPseudonym(t *testing.T) {
	t.Parallel()

	uc := &clientUseCases{session: clientSession()}
	l := &limiter{}
	r := clientCall("/auth/client/email-code/verify", `{"email":"Bia@Example.com","code":"123456","googleLink":"link"}`)
	clientAuth(t, uc, l, true).VerifyEmailCode(httptest.NewRecorder(), r)

	in, _ := uc.got.(appidentity.VerifyCodeInput)
	if want := pseudonyms(t).IP("203.0.113.7"); in.ClientIP != want || len(in.ClientIP) != 64 || strings.Contains(in.ClientIP, "203") {
		t.Errorf("ClientIP = %q, want %q", in.ClientIP, want)
	}
	if in.Email != "Bia@Example.com" || in.Code != "123456" || in.GoogleLink != "link" {
		t.Errorf("input = %+v", in)
	}
	if len(l.keys) != 1 || !strings.HasPrefix(l.keys[0], "g:rl:client-email-code-verify:email:") {
		t.Errorf("limits counted = %v, want the per-email verify rule only", l.keys)
	}

	l = &limiter{refuse: map[string]bool{"client-email-code-verify": true}}
	uc = &clientUseCases{session: clientSession()}
	r = clientCall("/auth/client/email-code/verify", `{"email":"bia@example.com","code":"123456"}`)
	rec := httptest.NewRecorder()
	clientAuth(t, uc, l, true).VerifyEmailCode(rec, r)
	if rec.Code != http.StatusTooManyRequests || uc.got != nil {
		t.Errorf("past the email's budget: %d, reached=%v", rec.Code, uc.got != nil)
	}
	checkContract(t, r, rec)
}

// The code refusals of the contract, with attemptsLeft on a wrong code.
func TestClientAuth_VerifyEmailCode_Refusals(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		code string
		left float64
	}{
		"wrong":    {identity.WrongCodeError{Left: 3}, "invalid_code", 3},
		"last":     {identity.WrongCodeError{Left: 0}, "invalid_code", 0},
		"expired":  {identity.ErrCodeExpired, "code_expired", -1},
		"attempts": {identity.ErrCodeAttempts, "code_attempts", -1},
		"link":     {identity.ErrGoogleTokenInvalid, "google_invalid", -1},
		"field":    {shared.NewValidationError(shared.FieldError{Field: "code", Message: "x"}), "invalid", -1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := clientCall("/auth/client/email-code/verify", `{"email":"bia@example.com","code":"123456"}`)
			rec := httptest.NewRecorder()
			clientAuth(t, &clientUseCases{err: c.err}, &limiter{}, true).VerifyEmailCode(rec, r)
			checkContract(t, r, rec)
			p := clientProblem(t, rec)
			if rec.Code != http.StatusBadRequest || p["code"] != c.code {
				t.Errorf("%d %v, want 400 %s", rec.Code, p, c.code)
			}
			left, ok := p["attemptsLeft"].(float64)
			if (c.left >= 0) != ok || (ok && left != c.left) {
				t.Errorf("attemptsLeft = %v (%v), want %v", p["attemptsLeft"], ok, c.left)
			}
			if rec.Header().Values("Set-Cookie") != nil {
				t.Error("a refusal set a cookie")
			}
		})
	}
}

// An email Google does not vouch for is 409 with where the code went and
// the opaque googleLink.
func TestClientAuth_LoginWithGoogle(t *testing.T) {
	t.Parallel()

	email, err := identity.ParseEmail("ana@empresa.com.br")
	if err != nil {
		t.Fatal(err)
	}
	link := shared.Secret{9, 9, 9}
	uc := &clientUseCases{err: appidentity.GoogleNeedsEmailCodeError{Email: email, Link: link}}
	r := clientCall("/auth/client/google", `{"idToken":"id.token.x","nonce":"n"}`)
	rec := httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, true).LoginWithGoogle(rec, r)
	checkContract(t, r, rec)
	p := clientProblem(t, rec)
	if rec.Code != http.StatusConflict || p["code"] != "google_needs_email_code" || p["email"] != email.String() || p["googleLink"] != link.Reveal() {
		t.Errorf("%d %v", rec.Code, p)
	}
	if got, _ := uc.got.(appidentity.GoogleInput); got.IDToken != "id.token.x" || got.Nonce != "n" {
		t.Errorf("input = %+v", uc.got)
	}

	for err, code := range map[error]string{identity.ErrGoogleTokenInvalid: "google_invalid", identity.ErrGoogleEmailUnverified: "google_email_unverified"} {
		r := clientCall("/auth/client/google", `{"idToken":"id.token.x","nonce":"n"}`)
		rec := httptest.NewRecorder()
		clientAuth(t, &clientUseCases{err: err}, &limiter{}, true).LoginWithGoogle(rec, r)
		checkContract(t, r, rec)
		if p := clientProblem(t, rec); rec.Code != http.StatusBadRequest || p["code"] != code {
			t.Errorf("%v = %d %v", err, rec.Code, p)
		}
	}

	r = clientCall("/auth/client/google", `{"idToken":"id.token.x","nonce":"n"}`)
	rec = httptest.NewRecorder()
	clientAuth(t, &clientUseCases{session: clientSession()}, &limiter{}, true).LoginWithGoogle(rec, r)
	checkContract(t, r, rec)
	if rec.Code != http.StatusOK || sessionCookie(t, rec).Name != handler.SecureClientCookie {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
}

func TestClientAuth_GoogleNonce(t *testing.T) {
	t.Parallel()

	r := clientCall("/auth/client/google/nonce", `{}`)
	rec := httptest.NewRecorder()
	clientAuth(t, &clientUseCases{}, &limiter{}, true).GoogleNonce(rec, r)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"nonce":"the-nonce"`) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}
	// A body that is not {} is 400 on each call that takes none.
	a := clientAuth(t, &clientUseCases{}, &limiter{}, true)
	for path, serve := range map[string]http.HandlerFunc{
		"/auth/client/google/nonce": a.GoogleNonce,
		"/auth/client/refresh":      a.Refresh,
		"/auth/client/logout":       a.LogOut,
	} {
		r := clientCall(path, `{"x":1}`)
		rec := httptest.NewRecorder()
		serve(rec, r)
		checkContract(t, r, rec)
		if p := clientProblem(t, rec); rec.Code != http.StatusBadRequest || p["code"] != "invalid" {
			t.Errorf("%s with a body that is not {} = %d %v", path, rec.Code, p)
		}
	}
}

// Refresh reads only the configured cookie: none, or a refused token, is
// 401; two are refused rather than guessed.
func TestClientAuth_Refresh(t *testing.T) {
	t.Parallel()

	r := clientCall("/auth/client/refresh", `{}`)
	rec := httptest.NewRecorder()
	uc := &clientUseCases{err: shared.ErrUnauthenticated}
	clientAuth(t, uc, &limiter{}, true).Refresh(rec, r)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if rec.Code != http.StatusUnauthorized || uc.got != (appidentity.RefreshInput{}) {
		t.Errorf("no cookie = %d, got %+v", rec.Code, uc.got)
	}

	uc = &clientUseCases{session: clientSession()}
	rec = httptest.NewRecorder()
	r = clientCall("/auth/client/refresh", `{}`, handler.SecureClientCookie+"=a", handler.SecureClientCookie+"=b")
	clientAuth(t, uc, &limiter{}, true).Refresh(rec, r)
	checkContract(t, r, rec)
	if rec.Code != http.StatusUnauthorized || uc.got != nil {
		t.Errorf("two cookies = %d, reached=%v", rec.Code, uc.got != nil)
	}

	uc = &clientUseCases{session: clientSession()}
	rec = httptest.NewRecorder()
	r = clientCall("/auth/client/refresh", `{}`, handler.SecureClientCookie+"=good", handler.HostRefreshCookie+"=staff", handler.PlainClientCookie+"=planted")
	clientAuth(t, uc, &limiter{}, true).Refresh(rec, r)
	checkContract(t, r, rec)
	if got, _ := uc.got.(appidentity.RefreshInput); rec.Code != http.StatusOK || got.RefreshToken != "good" {
		t.Errorf("%d, refreshed %+v, want only the configured cookie read", rec.Code, uc.got)
	}
}

// Logout revokes every client cookie presented, clears it once all are
// revoked, and answers 204 for any or none.
func TestClientAuth_LogOut(t *testing.T) {
	t.Parallel()

	a, b := shared.Secret{1}.Reveal(), shared.Secret{2}.Reveal()
	uc := &clientUseCases{}
	r := clientCall("/auth/client/logout", `{}`, handler.SecureClientCookie+"="+a, handler.SecureClientCookie+"="+b, handler.SecureClientCookie+"=not-a-token")
	rec := httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, true).LogOut(rec, r)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if rec.Code != http.StatusNoContent || len(uc.logouts) != 2 || uc.logouts[0] != a || uc.logouts[1] != b {
		t.Errorf("%d, revoked %v", rec.Code, uc.logouts)
	}
	if c := sessionCookie(t, rec); c.MaxAge >= 0 || c.Value != "" || c.Domain != "encomendo.com.br" || c.Path != "/auth/client" {
		t.Errorf("cleared cookie = %+v", c)
	}

	uc = &clientUseCases{}
	rec = httptest.NewRecorder()
	clientAuth(t, uc, &limiter{}, true).LogOut(rec, clientCall("/auth/client/logout", `{}`))
	if rec.Code != http.StatusNoContent || len(uc.logouts) != 0 {
		t.Errorf("no cookie = %d, %v", rec.Code, uc.logouts)
	}

	uc = &clientUseCases{err: shared.ErrUnavailable}
	rec = httptest.NewRecorder()
	r = clientCall("/auth/client/logout", `{}`, handler.SecureClientCookie+"="+a)
	clientAuth(t, uc, &limiter{}, true).LogOut(rec, r)
	checkContract(t, r, rec)
	if rec.Code != http.StatusServiceUnavailable || rec.Header().Values("Set-Cookie") != nil {
		t.Errorf("a store failure = %d, cookie %v: the client must keep its token to retry", rec.Code, rec.Header().Values("Set-Cookie"))
	}
}

func TestNewClientAuth_NeedsItsParts(t *testing.T) {
	t.Parallel()

	if _, err := handler.NewClientAuth(handler.ClientAuthDeps{UseCases: &clientUseCases{}, Limiter: &limiter{}, Log: slog.New(slog.DiscardHandler)}); err == nil {
		t.Error("no pseudonyms and no cookie accepted")
	}
	for _, base := range []string{"", "encomendo.com.br:443", "a b"} {
		if _, err := handler.NewClientCookie(base, true); err == nil {
			t.Errorf("base domain %q accepted", base)
		}
	}
}
