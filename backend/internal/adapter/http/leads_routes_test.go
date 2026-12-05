package http

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/meta"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// aLeadID is a lead id for the routes that name one.
const aLeadID = "0192f3a4-b5c6-7d8e-9fab-cdef01234568"

// adminLeadOperations are the admin routes of Interessados (ADR 0043, phase
// 3), with a body each use case would accept.
var adminLeadOperations = []struct{ method, path, body string }{
	{"GET", "/api/v1/admin/leads", ""},
	{"POST", "/api/v1/admin/leads", `{"name":"Ana","phone":"92991234567"}`},
	{"GET", "/api/v1/admin/leads/today", ""},
	{"GET", "/api/v1/admin/leads/" + aLeadID, ""},
	{"PUT", "/api/v1/admin/leads/" + aLeadID, `{"name":"Ana","email":null,"version":1}`},
	{"POST", "/api/v1/admin/leads/" + aLeadID + "/status", `{"status":"talking","version":1}`},
	{"POST", "/api/v1/admin/leads/" + aLeadID + "/notes", `{"text":"Ligou"}`},
	{"POST", "/api/v1/admin/leads/" + aLeadID + "/anonymize", `{"version":1}`},
}

func leadRequest(method, path, body, token string) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	return r
}

// leadsReached is an appleads.UseCases that counts each call and refuses it.
type leadsReached struct{ n *int }

func (u leadsReached) hit() error { *u.n++; return shared.ErrForbidden }

func (u leadsReached) List(context.Context, appleads.ListQuery, shared.PageRequest) (shared.Page[appleads.Summary], error) {
	return shared.Page[appleads.Summary]{}, u.hit()
}
func (u leadsReached) Get(context.Context, shared.ID) (appleads.View, error) {
	return appleads.View{}, u.hit()
}
func (u leadsReached) Create(context.Context, appleads.NewInput) (appleads.View, error) {
	return appleads.View{}, u.hit()
}
func (u leadsReached) Correct(context.Context, appleads.CorrectInput) (appleads.View, error) {
	return appleads.View{}, u.hit()
}
func (u leadsReached) Move(context.Context, appleads.MoveInput) (appleads.View, error) {
	return appleads.View{}, u.hit()
}
func (u leadsReached) AddNote(context.Context, appleads.NoteInput) (appleads.View, error) {
	return appleads.View{}, u.hit()
}
func (u leadsReached) Anonymize(context.Context, appleads.VersionInput) (appleads.View, error) {
	return appleads.View{}, u.hit()
}
func (u leadsReached) Today(context.Context) (appleads.TodayView, error) {
	return appleads.TodayView{}, u.hit()
}
func (u leadsReached) Privacy(context.Context) (appleads.PrivacyView, error) {
	return appleads.PrivacyView{}, u.hit()
}

// With META_ENABLED off every Interessados route answers 404 after authn and
// the suspended-store check, but Hoje's count, which answers no entry.
func TestRouter_LeadsRoutesOffStillAuthenticate(t *testing.T) {
	t.Parallel()
	for _, op := range adminLeadOperations {
		t.Run(op.method+" "+op.path, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			adminRouter(t, &tenancyReached{}).ServeHTTP(rec, leadRequest(op.method, op.path, op.body, ""))
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("without a token: %d, want 401", rec.Code)
			}
			rec = httptest.NewRecorder()
			adminRouterWith(t, &tenancyReached{}, activeStores{}).ServeHTTP(rec, leadRequest(op.method, op.path, op.body, "staff"))
			today := strings.HasSuffix(op.path, "/today")
			switch {
			case today && (rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"newCount":0}`):
				t.Errorf("Hoje's count with Meta off: %d %s", rec.Code, rec.Body.String())
			case !today && rec.Code != http.StatusNotFound:
				t.Errorf("active store: %d, want 404", rec.Code)
			}
		})
	}
	for _, path := range []string{"/api/v1/webhooks/meta"} {
		rec := httptest.NewRecorder()
		adminRouter(t, &tenancyReached{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s with Meta off = %d, want 404", path, rec.Code)
		}
	}
}

// With META_ENABLED on every Interessados route reaches its use case behind
// authn; none is a store page route (rule 7).
func TestRouter_LeadsRoutesOnReachTheirUseCases(t *testing.T) {
	t.Parallel()
	log := slog.New(slog.DiscardHandler)
	calls := 0
	l, err := handler.NewLeads(leadsReached{n: &calls}, log)
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), Leads: l},
		RouterOptions{Authn: middleware.NewAuthn(tokens{}, openDenylist{}, log), Stores: activeStores{}, RateLimits: routerLimits(&countingLimiter{}), Plans: everyPlan{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range adminLeadOperations {
		before := calls
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, leadRequest(op.method, op.path, op.body, "staff"))
		if rec.Code != http.StatusForbidden || calls != before+1 {
			t.Errorf("%s %s: %d after %d calls, want the use case's 403", op.method, op.path, rec.Code, calls-before)
		}
	}
	for pattern := range leadsRoutes(&handler.Leads{}) {
		if !strings.Contains(pattern, " /api/v1/admin/leads") {
			t.Errorf("a leads route outside the admin: %s", pattern)
		}
	}
}

// noLeadInbox stores nothing: no Page is a store's.
type noLeadInbox struct{}

func (noLeadInbox) Store(context.Context, appleads.Change) (appleads.WebhookOutcome, error) {
	return appleads.WebhookUnknown, nil
}

// recordingInbox records the changes it is offered and answers err.
type recordingInbox struct {
	got []appleads.Change
	err error
}

func (r *recordingInbox) Store(_ context.Context, c appleads.Change) (appleads.WebhookOutcome, error) {
	r.got = append(r.got, c)
	return appleads.WebhookStored, r.err
}

const metaSecret = "meta-app-secret"

func metaWebhookRouter(t *testing.T, inbox appleads.WebhookInbox, lim *countingLimiter) http.Handler {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	h, err := handler.NewMetaWebhook(handler.MetaWebhookDeps{
		Inbox: inbox, Verify: func(b []byte, s string) bool { return meta.VerifySignature(b, s, metaSecret) },
		Parse: meta.ParseWebhook, VerifyToken: "the-verify-token", Limiter: lim,
		ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: log,
	})
	if err != nil {
		t.Fatal(err)
	}
	router, err := NewRouter(log, Handlers{Health: handler.NewHealth(log, 0), MetaWebhook: h}, RouterOptions{RateLimits: routerLimits(lim)})
	if err != nil {
		t.Fatal(err)
	}
	return router
}

func TestRouter_MetaWebhookVerify(t *testing.T) {
	t.Parallel()
	router := metaWebhookRouter(t, noLeadInbox{}, &countingLimiter{})
	for query, want := range map[string]int{
		"hub.mode=subscribe&hub.verify_token=the-verify-token&hub.challenge=1158201444": http.StatusOK,
		"hub.mode=subscribe&hub.verify_token=wrong&hub.challenge=1158201444":            http.StatusForbidden,
		"hub.mode=unsubscribe&hub.verify_token=the-verify-token&hub.challenge=1":        http.StatusForbidden,
		"hub.mode=subscribe&hub.verify_token=the-verify-token":                          http.StatusForbidden,
	} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/webhooks/meta?"+query, nil))
		if rec.Code != want {
			t.Errorf("%s: %d, want %d", query, rec.Code, want)
		}
		if want == http.StatusOK && (rec.Body.String() != "1158201444" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain")) {
			t.Errorf("the challenge came back as %q (%s)", rec.Body.String(), rec.Header().Get("Content-Type"))
		}
	}
}

func TestRouter_MetaWebhookReceive(t *testing.T) {
	t.Parallel()
	body := `{"object":"page","entry":[{"id":"777","time":1764849600,"changes":[{"field":"leadgen","value":` +
		`{"leadgen_id":"444","page_id":"777","form_id":"55","ad_id":"66","created_time":1764849600}},` +
		`{"field":"feed","value":{"item":"post"}}]}]}`
	post := func(router http.Handler, body, signature string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/meta", strings.NewReader(body))
		if signature != "" {
			r.Header.Set("X-Hub-Signature-256", signature)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, r)
		return rec
	}
	inbox := &recordingInbox{}
	router := metaWebhookRouter(t, inbox, &countingLimiter{})
	if rec := post(router, body, meta.Sign([]byte(body), metaSecret)); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("a signed delivery: %d %q", rec.Code, rec.Body.String())
	}
	if len(inbox.got) != 1 || inbox.got[0].LeadgenID != "444" || inbox.got[0].PageID != "777" {
		t.Errorf("stored %+v, want the leadgen change only", inbox.got)
	}
	for name, c := range map[string]struct {
		body, signature string
		want            int
	}{
		"no signature":    {body, "", http.StatusUnauthorized},
		"another secret":  {body, meta.Sign([]byte(body), "other"), http.StatusUnauthorized},
		"a tampered body": {body + " ", meta.Sign([]byte(body), metaSecret), http.StatusUnauthorized},
		"no notification": {`[1]`, meta.Sign([]byte(`[1]`), metaSecret), http.StatusBadRequest},
		"over a megabyte": {strings.Repeat("x", handler.MaxMetaWebhookBody+1), "sha256=00", http.StatusRequestEntityTooLarge},
		"another object":  {`{"object":"user","entry":[]}`, meta.Sign([]byte(`{"object":"user","entry":[]}`), metaSecret), http.StatusOK},
	} {
		if rec := post(router, c.body, c.signature); rec.Code != c.want || rec.Body.Len() != 0 {
			t.Errorf("%s: %d %q, want %d and no body", name, rec.Code, rec.Body.String(), c.want)
		}
	}
	failing := metaWebhookRouter(t, &recordingInbox{err: errors.New("database down")}, &countingLimiter{})
	if rec := post(failing, body, meta.Sign([]byte(body), metaSecret)); rec.Code != http.StatusInternalServerError {
		t.Errorf("an inbox that failed: %d, want 500 so Meta retries", rec.Code)
	}
	refused := metaWebhookRouter(t, &recordingInbox{err: shared.ErrInvalid}, &countingLimiter{})
	if rec := post(refused, body, meta.Sign([]byte(body), metaSecret)); rec.Code != http.StatusOK {
		t.Errorf("a change the inbox refused: %d, want 200 (dropped)", rec.Code)
	}
	limited := metaWebhookRouter(t, noLeadInbox{}, &countingLimiter{refuseRule: map[string]bool{"meta-webhook": true}})
	if rec := post(limited, body, ""); rec.Code != http.StatusTooManyRequests {
		t.Errorf("past the limit: %d, want 429 before the body is read", rec.Code)
	}
}
