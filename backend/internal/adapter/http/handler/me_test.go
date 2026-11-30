package handler_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func me(t *testing.T, uc *clientUseCases) *handler.Me {
	t.Helper()
	cookie, err := handler.NewClientCookie("encomendo.com.br", true)
	if err != nil {
		t.Fatal(err)
	}
	h, err := handler.NewMe(handler.MeDeps{UseCases: uc, Cookie: cookie, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Excluir minha conta takes the jti from the verified token's context, ends
// with 204 and clears the cookie as logout does (ADR 0034).
func TestMe_DeleteAccount(t *testing.T) {
	t.Parallel()

	jti := mustID("01936d1e-8b5a-7c2e-9f3a-0000000000a1")
	uc := &clientUseCases{}
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/me", strings.NewReader(`{"jti":"01936d1e-8b5a-7c2e-9f3a-0000000000ff"}`))
	r = r.WithContext(middleware.WithAccessJTI(r.Context(), jti))
	rec := httptest.NewRecorder()
	me(t, uc).DeleteAccount(rec, r)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if got, _ := uc.got.([]any); rec.Code != http.StatusNoContent || len(got) != 1 || got[0] != jti {
		t.Errorf("%d, deleted with %v, want the token's jti and not the body's", rec.Code, uc.got)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("body = %q, want none", rec.Body.String())
	}
	if c := sessionCookie(t, rec); c.MaxAge >= 0 || c.Value != "" || c.Domain != "encomendo.com.br" || c.Path != "/auth/client" ||
		!c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Name != handler.SecureClientCookie {
		t.Errorf("cleared cookie = %+v", c)
	}
}

func TestMe_DeleteAccount_RefusalsKeepTheCookie(t *testing.T) {
	t.Parallel()

	jti := mustID("01936d1e-8b5a-7c2e-9f3a-0000000000a1")
	for name, c := range map[string]struct {
		ctx  func(*http.Request) *http.Request
		err  error
		want int
	}{
		"no verified token":    {func(r *http.Request) *http.Request { return r }, nil, http.StatusUnauthorized},
		"the account is gone":  {func(r *http.Request) *http.Request { return r.WithContext(middleware.WithAccessJTI(r.Context(), jti)) }, shared.ErrUnauthenticated, http.StatusUnauthorized},
		"a store failure":      {func(r *http.Request) *http.Request { return r.WithContext(middleware.WithAccessJTI(r.Context(), jti)) }, shared.ErrUnavailable, http.StatusServiceUnavailable},
		"not a client account": {func(r *http.Request) *http.Request { return r.WithContext(middleware.WithAccessJTI(r.Context(), jti)) }, shared.ErrForbidden, http.StatusForbidden},
	} {
		r := c.ctx(httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil))
		rec := httptest.NewRecorder()
		me(t, &clientUseCases{err: c.err}).DeleteAccount(rec, r)
		checkContract(t, r, rec)
		if rec.Code != c.want || rec.Header().Values("Set-Cookie") != nil {
			t.Errorf("%s: %d, cookie %v, want %d and the cookie kept", name, rec.Code, rec.Header().Values("Set-Cookie"), c.want)
		}
	}
}

func profileView() appidentity.ClientProfileView {
	return appidentity.ClientProfileView{ID: clientID, Name: "Bia", Emails: []string{"bia@example.com"}, Version: 3}
}

func TestMe_Profile(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	rec := httptest.NewRecorder()
	me(t, &clientUseCases{profile: profileView()}).Profile(rec, r)
	checkContract(t, r, rec)
	wantNoStore(t, rec)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"emails":["bia@example.com"]`) {
		t.Errorf("%d %s", rec.Code, rec.Body.String())
	}

	// An account with no name and no email still has the list, empty.
	r = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	rec = httptest.NewRecorder()
	me(t, &clientUseCases{profile: appidentity.ClientProfileView{ID: clientID, Google: true, Version: 1}}).Profile(rec, r)
	checkContract(t, r, rec)
	if strings.Contains(rec.Body.String(), `"name"`) || !strings.Contains(rec.Body.String(), `"emails":[]`) {
		t.Errorf("body = %s", rec.Body.String())
	}

	r = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	rec = httptest.NewRecorder()
	me(t, &clientUseCases{err: shared.ErrUnauthenticated}).Profile(rec, r)
	checkContract(t, r, rec)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("a gone account = %d", rec.Code)
	}
}

func TestMe_Rename(t *testing.T) {
	t.Parallel()

	rename := func(uc *clientUseCases, body string) (*http.Request, *httptest.ResponseRecorder) {
		r := httptest.NewRequest(http.MethodPut, "/api/v1/me", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		me(t, uc).Rename(rec, r)
		return r, rec
	}
	uc := &clientUseCases{profile: profileView()}
	r, rec := rename(uc, `{"name":"Bia Souza","version":3}`)
	checkContract(t, r, rec)
	if got, _ := uc.got.([]any); rec.Code != http.StatusOK || len(got) != 2 || got[0] != "Bia Souza" || got[1] != 3 {
		t.Errorf("%d, renamed %v", rec.Code, uc.got)
	}

	for name, c := range map[string]struct {
		uc   *clientUseCases
		body string
		want int
		code string
	}{
		"no version":    {&clientUseCases{}, `{"name":"Bia"}`, http.StatusBadRequest, "invalid"},
		"a bad name":    {&clientUseCases{err: shared.NewValidationError(shared.FieldError{Field: "name", Message: "x"})}, `{"name":"x","version":1}`, http.StatusBadRequest, "invalid"},
		"saved before":  {&clientUseCases{err: shared.ErrVersionConflict}, `{"name":"Bia","version":1}`, http.StatusConflict, "version_conflict"},
		"unknown field": {&clientUseCases{}, `{"name":"Bia","version":1,"email":"x@y.z"}`, http.StatusBadRequest, "invalid"},
	} {
		r, rec := rename(c.uc, c.body)
		checkContract(t, r, rec)
		if p := clientProblem(t, rec); rec.Code != c.want || p["code"] != c.code {
			t.Errorf("%s: %d %v, want %d %s", name, rec.Code, p, c.want, c.code)
		}
	}
}
