package middleware_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/tenancy"
)

type checker struct{ err error }

func (c checker) CheckStore(context.Context) error { return c.err }

func TestActiveStore(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		err        error
		wantPass   bool
		wantStatus int
		wantCode   string
	}{
		{name: "active store", wantPass: true, wantStatus: http.StatusOK},
		{name: "suspended store", err: tenancy.ErrTenantSuspended, wantStatus: http.StatusForbidden, wantCode: respond.CodeTenantSuspended},
		// A status that cannot be read fails the request, never passes it.
		{name: "status unreadable", err: fmt.Errorf("read store status: %w: %w", shared.ErrUnavailable, errors.New("postgres down")), wantStatus: http.StatusServiceUnavailable, wantCode: respond.CodeNotReady},
		{name: "a bug behind the check", err: errors.New("store row missing"), wantStatus: http.StatusInternalServerError, wantCode: respond.CodeInternal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reached := false
			h := middleware.ActiveStore(checker{err: tt.err}, discard())(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil))

			if reached != tt.wantPass || rec.Code != tt.wantStatus {
				t.Fatalf("reached %v, answer %d; want %v and %d", reached, rec.Code, tt.wantPass, tt.wantStatus)
			}
			if tt.wantCode != "" && problem(t, rec).Code != tt.wantCode {
				t.Errorf("code = %s, want %s", problem(t, rec).Code, tt.wantCode)
			}
		})
	}
}

// An unpaid store (ADR 0049 section 8): ActiveStore refuses everyone in it,
// its Dono included, with 403 tenant_unpaid; ActiveStoreWhileUnpaid, on the
// routes that work while unpaid, lets the Dono through and refuses the
// rest as ActiveStore does.
func TestActiveStore_Unpaid(t *testing.T) {
	t.Parallel()

	unreadable := fmt.Errorf("read store status: %w: %w", shared.ErrUnavailable, errors.New("postgres down"))
	tests := []struct {
		name        string
		whileUnpaid bool
		err         error
		wantPass    bool
		wantStatus  int
		wantCode    string
	}{
		{name: "the Dono, elsewhere", err: tenancy.ErrUnpaidOwner, wantStatus: http.StatusForbidden, wantCode: respond.CodeTenantUnpaid},
		{name: "staff, elsewhere", err: tenancy.ErrTenantUnpaid, wantStatus: http.StatusForbidden, wantCode: respond.CodeTenantUnpaid},
		{name: "the Dono, on a route that works while unpaid", whileUnpaid: true, err: tenancy.ErrUnpaidOwner, wantPass: true, wantStatus: http.StatusOK},
		{name: "staff, on a route that works while unpaid", whileUnpaid: true, err: tenancy.ErrTenantUnpaid, wantStatus: http.StatusForbidden, wantCode: respond.CodeTenantUnpaid},
		{name: "a suspended store, on a route that works while unpaid", whileUnpaid: true, err: tenancy.ErrTenantSuspended, wantStatus: http.StatusForbidden, wantCode: respond.CodeTenantSuspended},
		{name: "an active store, on a route that works while unpaid", whileUnpaid: true, wantPass: true, wantStatus: http.StatusOK},
		{name: "status unreadable, on a route that works while unpaid", whileUnpaid: true, err: unreadable, wantStatus: http.StatusServiceUnavailable, wantCode: respond.CodeNotReady},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			mw := middleware.ActiveStore(checker{err: tt.err}, discard())
			if tt.whileUnpaid {
				mw = middleware.ActiveStoreWhileUnpaid(checker{err: tt.err}, discard())
			}
			reached := false
			h := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/admin/membership", nil))

			if reached != tt.wantPass || rec.Code != tt.wantStatus {
				t.Fatalf("reached %v, answer %d; want %v and %d", reached, rec.Code, tt.wantPass, tt.wantStatus)
			}
			if tt.wantCode != "" && problem(t, rec).Code != tt.wantCode {
				t.Errorf("code = %s, want %s", problem(t, rec).Code, tt.wantCode)
			}
		})
	}
}
