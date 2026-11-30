package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RequireClient hands the handler the jti of the token it verified, so
// Excluir minha conta stops that token and never one named in a body.
func TestRequireClient_PutsTheVerifiedTokensJTIInTheContext(t *testing.T) {
	t.Parallel()

	k := newTokens(t)
	raw, jti := k.issue(t, k.client(t))
	var got shared.ID
	var ok bool
	h := middleware.NewAuthn(k.at, &denylist{}, discard()).RequireClient()(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, ok = middleware.AccessJTI(r.Context())
	}))
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil)
	r.Header.Set("Authorization", "Bearer "+raw)
	h.ServeHTTP(httptest.NewRecorder(), r)
	if !ok || got != jti {
		t.Errorf("jti = %v (%v), want the token's %v", got, ok, jti)
	}
}

func TestAccessJTI_AbsentWithoutAuthn(t *testing.T) {
	t.Parallel()

	r := httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil)
	if jti, ok := middleware.AccessJTI(r.Context()); ok || !jti.IsZero() {
		t.Errorf("jti = %v (%v), want none", jti, ok)
	}
	if _, ok := middleware.AccessJTI(middleware.WithAccessJTI(r.Context(), shared.ID{})); ok {
		t.Error("a zero jti counts as none")
	}
}
