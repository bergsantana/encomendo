package handler_test

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func me(t *testing.T, uc *clientUseCases) *handler.Me {
	t.Helper()
	h, err := handler.NewMe(handler.MeDeps{UseCases: uc, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return h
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
