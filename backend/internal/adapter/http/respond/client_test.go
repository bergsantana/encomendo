package respond

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	appcatalog "github.com/bergsantana/encomendo/backend/internal/app/catalog"
	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The refusals of client sign-in, each before the sentinel it matches
// (docs/plans/m7-code-design.md section 5.3).
func TestProblemFor_ClientSignIn(t *testing.T) {
	t.Parallel()

	email, err := identity.ParseClientEmail("ana@empresa.com.br")
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"wrong code", fmt.Errorf("verify: %w", identity.WrongCodeError{Left: 2}), 400, CodeInvalidCode},
		{"expired code", identity.ErrCodeExpired, 400, CodeCodeExpired},
		{"too many tries", identity.ErrCodeAttempts, 400, CodeCodeAttempts},
		{"bad Google token", identity.ErrGoogleTokenInvalid, 400, CodeGoogleInvalid},
		{"unverified Google email", identity.ErrGoogleEmailUnverified, 400, CodeGoogleEmailUnverified},
		{"needs a code", appidentity.GoogleNeedsEmailCodeError{Email: email, Link: shared.Secret{7}}, 409, CodeGoogleNeedsEmailCode},
		{"send limit", fmt.Errorf("send: %w", appidentity.CodeSendLimitedError{Wait: time.Minute}), 429, CodeRateLimited},
		// The staff reset code keeps its own answer.
		{"reset code", identity.ErrInvalidCode, 400, CodeInvalidCode},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if p := problemFor(tt.err); p.Status != tt.status || p.Code != tt.code {
				t.Errorf("problemFor = %d %s, want %d %s", p.Status, p.Code, tt.status, tt.code)
			}
		})
	}
}

func clientBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("body = %q", rec.Body.String())
	}
	return p
}

func TestStoreError_ClientFields(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	StoreError(rec, httptest.NewRequest(http.MethodPost, "/auth/client/email-code/verify", nil), discardLogger(), identity.WrongCodeError{Left: 0})
	if p := clientBody(t, rec); p["attemptsLeft"] != float64(0) || p["code"] != CodeInvalidCode {
		t.Errorf("a last wrong try = %v, want attemptsLeft 0 written", p)
	}

	rec = httptest.NewRecorder()
	StoreError(rec, httptest.NewRequest(http.MethodPost, "/auth/client/email-code", nil), discardLogger(),
		appidentity.CodeSendLimitedError{Wait: 1500 * time.Millisecond})
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get(HeaderRetryAfter) != "2" {
		t.Errorf("%d Retry-After %q, want 429 and 2", rec.Code, rec.Header().Get(HeaderRetryAfter))
	}
}

// The googleLink is a working secret: it goes in the body and nowhere else,
// never to the logs.
func TestStoreError_GoogleLinkNeverLogged(t *testing.T) {
	t.Parallel()

	email, err := identity.ParseClientEmail("ana@empresa.com.br")
	if err != nil {
		t.Fatal(err)
	}
	link := shared.Secret{1, 2, 3, 4, 5, 6, 7, 8}
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	rec := httptest.NewRecorder()
	StoreError(rec, httptest.NewRequest(http.MethodPost, "/auth/client/google", nil), log, appidentity.GoogleNeedsEmailCodeError{Email: email, Link: link})
	p := clientBody(t, rec)
	if p["googleLink"] != link.Reveal() || p["email"] != email.String() {
		t.Errorf("body = %v", p)
	}
	if strings.Contains(logs.String(), link.Reveal()) || strings.Contains(logs.String(), "ana@") {
		t.Errorf("logs = %s", logs.String())
	}
}

// A client answer never carries references or guard, whatever error comes
// back: StoreProblem is closed.
func TestStoreError_IsClosed(t *testing.T) {
	t.Parallel()

	for _, err := range []error{
		&appcatalog.RefusalError{Err: catalog.ErrItemInKit, References: []appcatalog.Reference{{ID: shared.ID{1}, Name: "Kit"}}},
		&order.GuardError{Guard: order.GuardDepositUnpaid},
	} {
		rec := httptest.NewRecorder()
		StoreError(rec, httptest.NewRequest(http.MethodGet, "/api/v1/me", nil), discardLogger(), err)
		p := clientBody(t, rec)
		if _, ok := p["references"]; ok {
			t.Errorf("%v: references in %v", err, p)
		}
		if _, ok := p["guard"]; ok {
			t.Errorf("%v: guard in %v", err, p)
		}
	}
}

func TestStoreNotFound(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	StoreNotFound(rec, httptest.NewRequest(http.MethodGet, "/api/v1/store/page", nil))
	if p := clientBody(t, rec); rec.Code != http.StatusNotFound || p["code"] != CodeStoreNotFound || p["title"] != "Loja não encontrada." {
		t.Errorf("%d %v", rec.Code, p)
	}
}
