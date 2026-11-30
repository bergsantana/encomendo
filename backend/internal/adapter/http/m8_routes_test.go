package http

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	appaudit "github.com/bergsantana/encomendo/backend/internal/app/audit"
	apptenancy "github.com/bergsantana/encomendo/backend/internal/app/tenancy"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// clientCookie is the https client cookie the route tests share.
func clientCookie(t *testing.T) handler.ClientCookie {
	t.Helper()
	c, err := handler.NewClientCookie("encomendo.com.br", true)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// m8Reached records the Atividade and Minha conta calls that got through.
type m8Reached struct{ calls int }

func (u *m8Reached) List(context.Context, appaudit.Filter, shared.PageRequest) (shared.Page[appaudit.EntryView], error) {
	u.calls++
	return shared.Page[appaudit.EntryView]{}, nil
}

func (u *m8Reached) Mine(context.Context) (apptenancy.MyMembershipView, error) {
	u.calls++
	return apptenancy.MyMembershipView{Store: shared.TenantID{1}, StoreName: "Loja", Role: shared.RoleOwner, Version: 1}, nil
}

func (u *m8Reached) SetNotifications(context.Context, apptenancy.SetNotificationsInput) (apptenancy.MyMembershipView, error) {
	return u.Mine(context.Background())
}

// m8Router mounts Atividade and Minha conta with the real authn over fakes.
func m8Router(t *testing.T, uc *m8Reached) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	audit, err := handler.NewAudit(handler.AuditDeps{UseCases: uc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	membership, err := handler.NewMembership(handler.MembershipDeps{UseCases: uc, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 1), Audit: audit, Membership: membership}, RouterOptions{
		RateLimits: routerLimits(&countingLimiter{}),
		Authn:      middleware.NewAuthn(tokens{}, openDenylist{}, log),
		Stores:     activeStores{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func m8Request(method, path, token, body string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// Atividade and Minha conta are admin routes: a client token, a forged one
// and none are 401 and reach nothing; a staff token gets through.
func TestRouter_M8AdminRoutesTakeStaffTokensOnly(t *testing.T) {
	t.Parallel()

	routes := []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/admin/audit", ""},
		{http.MethodGet, "/api/v1/admin/membership", ""},
		{http.MethodPut, "/api/v1/admin/membership/notifications", `{"storeOrders":true,"version":1}`},
	}
	for _, rt := range routes {
		for _, token := range []string{"client", "forged", ""} {
			uc := &m8Reached{}
			rec := httptest.NewRecorder()
			m8Router(t, uc).ServeHTTP(rec, m8Request(rt.method, rt.path, token, rt.body))
			if rec.Code != http.StatusUnauthorized || uc.calls != 0 {
				t.Errorf("%s %s with token %q = %d, %d calls; want 401 and no call", rt.method, rt.path, token, rec.Code, uc.calls)
			}
		}
		uc := &m8Reached{}
		rec := httptest.NewRecorder()
		m8Router(t, uc).ServeHTTP(rec, m8Request(rt.method, rt.path, "staff", rt.body))
		if rec.Code != http.StatusOK || uc.calls != 1 {
			t.Errorf("%s %s with a staff token = %d %s, %d calls", rt.method, rt.path, rec.Code, rec.Body.String(), uc.calls)
		}
	}
}

// bodylessDelete is DELETE /api/v1/me as the web client sends it: no body
// and no Content-Type.
func bodylessDelete(origin, token string) *http.Request {
	r := clientRequest(http.MethodDelete, "/api/v1/me", storeHost, origin, token)
	r.Body, r.ContentLength = http.NoBody, 0
	r.Header.Del("Content-Type")
	return r
}

// DELETE /api/v1/me goes through the /me write rules: the client origin
// first, then a client token, and it stops the verified token's own jti.
// Each request is sent as the web client sends it, with no body.
func TestRouter_MeDelete(t *testing.T) {
	t.Parallel()

	for _, token := range []string{"staff", "forged", ""} {
		uc := &clientReached{}
		rec := httptest.NewRecorder()
		clientRouter(t, uc, &countingLimiter{}, false).ServeHTTP(rec, bodylessDelete(storeSelf, token))
		if rec.Code != http.StatusUnauthorized || uc.calls != 0 || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("DELETE with token %q = %d, %d calls, cookie %q; want 401 and nothing", token, rec.Code, uc.calls, rec.Header().Get("Set-Cookie"))
		}
	}
	for name, origin := range map[string]string{"another store": otherStore, "the admin app": adminOrigin, "none": ""} {
		uc := &clientReached{}
		rec := httptest.NewRecorder()
		clientRouter(t, uc, &countingLimiter{}, false).ServeHTTP(rec, bodylessDelete(origin, "client"))
		if rec.Code != http.StatusForbidden || uc.calls != 0 {
			t.Errorf("DELETE from %s = %d, %d calls; want 403 and nothing", name, rec.Code, uc.calls)
		}
	}

	uc := &clientReached{}
	rec := httptest.NewRecorder()
	clientRouter(t, uc, &countingLimiter{}, false).ServeHTTP(rec, bodylessDelete(storeSelf, "client"))
	if rec.Code != http.StatusNoContent || uc.deleted != (shared.ID{5}) {
		t.Errorf("DELETE with a client token = %d, stopped jti %v, want 204 and the token's own", rec.Code, uc.deleted)
	}
	if c := rec.Header().Get("Set-Cookie"); !strings.Contains(c, "__Secure-encomendo_client=") || !strings.Contains(c, "Max-Age=0") || !strings.Contains(c, "Path=/auth/client") {
		t.Errorf("Set-Cookie = %q, want the client cookie expired", c)
	}
}
