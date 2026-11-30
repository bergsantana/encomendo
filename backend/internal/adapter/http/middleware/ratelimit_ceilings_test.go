package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/middleware"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/app/shared/authz"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// verdict is what a fake authn decides for a request: its X-Verdict header.
type verdict string

const (
	verdictPass    verdict = "pass"
	verdictRefuse  verdict = "refuse"  // 401, as for a missing or bad token
	verdictOutage  verdict = "outage"  // 503, as when the denylist cannot be read
	verdictSilence verdict = "silence" // no answer at all
)

func staffPrincipal() shared.Principal {
	p, err := shared.NewBackofficePrincipal(shared.UserID(shared.ID{1}), shared.TenantID(shared.ID{2}), shared.RoleOwner)
	if err != nil {
		panic(err)
	}
	return p
}

// fakeAuthn passes a request as a signed-in staff user, or refuses it with
// 401 or 503, as its X-Verdict header says.
func fakeAuthn(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch verdict(r.Header.Get("X-Verdict")) {
		case verdictPass:
			next.ServeHTTP(w, r.WithContext(authz.WithPrincipal(r.Context(), staffPrincipal())))
		case verdictRefuse:
			w.Header().Set("WWW-Authenticate", "Bearer")
			respond.Write(w, respond.Problem{Status: http.StatusUnauthorized, Code: respond.CodeUnauthenticated, Title: "no"})
		case verdictOutage:
			respond.Write(w, respond.Problem{Status: http.StatusServiceUnavailable, Code: respond.CodeNotReady, Title: "down"})
		case verdictSilence:
		}
	})
}

func onRefusal(t *testing.T, l *limiter, reached *int) http.Handler {
	t.Helper()
	limits := middleware.NewRateLimits(l, ratelimit.NewClientIP(config.DefaultTrustedProxies()), pseudonyms(t), discard())
	return limits.ByIPOnRefusal(ratelimit.APIByIP, fakeAuthn)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		*reached++
		w.WriteHeader(http.StatusTeapot)
	}))
}

func sendVerdict(h http.Handler, v verdict) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/admin/today", nil)
	r.RemoteAddr = "203.0.113.7:51000"
	r.Header.Set("X-Verdict", string(v))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// Only a refusal counts: a signed-in burst never spends the address's
// budget, so a shop behind a shared NAT is never locked out by it.
func TestRateLimits_ByIPOnRefusal_SignedInRequestsAreNeverCounted(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 0, seen: map[string]int{}}
	reached := 0
	h := onRefusal(t, l, &reached)
	for range 50 {
		if rec := sendVerdict(h, verdictPass); rec.Code != http.StatusTeapot {
			t.Fatalf("a signed-in request answered %d, want the handler's", rec.Code)
		}
	}
	if len(l.seen) != 0 || reached != 50 {
		t.Errorf("counted %v, reached %d times; want no count and 50 passes", l.seen, reached)
	}
}

// A refusal counts against the address, answers authn's own 401 within the
// budget, and 429 with Retry-After past it.
func TestRateLimits_ByIPOnRefusal_RefusalsCountAndThenAre429(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 2, wait: 3 * time.Second, seen: map[string]int{}}
	reached := 0
	h := onRefusal(t, l, &reached)
	for i := range 2 {
		rec := sendVerdict(h, verdictRefuse)
		if rec.Code != http.StatusUnauthorized || problem(t, rec).Code != respond.CodeUnauthenticated || rec.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Fatalf("refusal %d answered %d %s (WWW-Authenticate %q), want authn's own 401", i, rec.Code, rec.Body.String(), rec.Header().Get("WWW-Authenticate"))
		}
	}
	rec := sendVerdict(h, verdictRefuse)
	if rec.Code != http.StatusTooManyRequests || problem(t, rec).Code != respond.CodeRateLimited || rec.Header().Get(respond.HeaderRetryAfter) != "3" {
		t.Errorf("third refusal answered %d %s Retry-After=%q, want 429 rate_limited with 3",
			rec.Code, rec.Body.String(), rec.Header().Get(respond.HeaderRetryAfter))
	}
	if rec.Header().Get("WWW-Authenticate") != "" {
		t.Error("the 429 kept authn's WWW-Authenticate header")
	}
	if reached != 0 {
		t.Errorf("the handler ran %d times behind refusals", reached)
	}
	if got := l.seen["g:rl:api-ip:ip:"+pseudonyms(t).IP("203.0.113.7")]; got != 3 {
		t.Errorf("counted %v, want three on the pseudonym of the address", l.seen)
	}
}

// A valid token still passes when the address's budget is spent, because
// authn runs first and a pass is never counted.
func TestRateLimits_ByIPOnRefusal_ValidTokenPassesPastTheBudget(t *testing.T) {
	t.Parallel()

	h := onRefusal(t, &limiter{n: 0, seen: map[string]int{}}, new(int))
	if rec := sendVerdict(h, verdictRefuse); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("a refusal past the budget answered %d, want 429", rec.Code)
	}
	if rec := sendVerdict(h, verdictPass); rec.Code != http.StatusTeapot {
		t.Errorf("a signed-in request past the address's budget answered %d, want the handler's", rec.Code)
	}
}

// Only a 401 is a refused token. Authn failing for the server's own reason
// is answered as it made it, and never spends the address's budget.
func TestRateLimits_ByIPOnRefusal_OtherAnswersAreNotCounted(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 0, seen: map[string]int{}}
	rec := sendVerdict(onRefusal(t, l, new(int)), verdictOutage)
	if rec.Code != http.StatusServiceUnavailable || problem(t, rec).Code != respond.CodeNotReady || len(l.seen) != 0 {
		t.Errorf("answered %d %s and counted %v, want authn's 503 and no count", rec.Code, rec.Body.String(), l.seen)
	}
	rec = sendVerdict(onRefusal(t, l, new(int)), verdictSilence)
	if rec.Code != http.StatusOK || len(l.seen) != 0 {
		t.Errorf("an authn that answered nothing gave %d and counted %v", rec.Code, l.seen)
	}
}

func staffRequest(method string) *http.Request {
	r := httptest.NewRequest(method, "/api/v1/admin/today", nil)
	return r.WithContext(authz.WithPrincipal(r.Context(), staffPrincipal()))
}

func nothing(http.ResponseWriter, *http.Request) {}

func TestRateLimits_ByPrincipal_CountsReadsAndWritesApart(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 100, seen: map[string]int{}}
	h := middleware.NewRateLimits(l, ratelimit.NewClientIP(nil), pseudonyms(t), discard()).
		ByPrincipal(ratelimit.AdminReadByUser, ratelimit.AdminWriteByUser)(http.HandlerFunc(nothing))
	for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
		h.ServeHTTP(httptest.NewRecorder(), staffRequest(m))
	}
	user := shared.UserID(shared.ID{1}).String()
	want := map[string]int{
		"g:rl:admin-read:user:" + user:  2,
		"g:rl:admin-write:user:" + user: 4,
	}
	if len(l.seen) != len(want) {
		t.Fatalf("counted %v, want %v", l.seen, want)
	}
	for k, n := range want {
		if l.seen[k] != n {
			t.Errorf("%s counted %d, want %d (all: %v)", k, l.seen[k], n, l.seen)
		}
	}
}

func TestRateLimits_ByPrincipal_RefusesPastTheLimit(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 1, wait: time.Second, seen: map[string]int{}}
	reached := 0
	h := middleware.NewRateLimits(l, ratelimit.NewClientIP(nil), pseudonyms(t), discard()).
		ByPrincipal(ratelimit.AdminReadByUser, ratelimit.AdminWriteByUser)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	h.ServeHTTP(httptest.NewRecorder(), staffRequest(http.MethodGet))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, staffRequest(http.MethodGet))
	if reached != 1 || rec.Code != http.StatusTooManyRequests || rec.Header().Get(respond.HeaderRetryAfter) != "1" {
		t.Errorf("reached %d, answered %d Retry-After=%q; want one pass then 429", reached, rec.Code, rec.Header().Get(respond.HeaderRetryAfter))
	}
}

func clientPrincipal() (shared.Principal, shared.ClientAccountID) {
	account := shared.ClientAccountID(shared.ID{4})
	p, err := shared.NewClientPrincipal(account)
	if err != nil {
		panic(err)
	}
	return p, account
}

// A client account is keyed by its pseudonym and under its own kind, never
// as a staff user.
func TestRateLimits_ByPrincipal_KeysAClientAccountByItsPseudonym(t *testing.T) {
	t.Parallel()

	l := &limiter{n: 100, seen: map[string]int{}}
	p := pseudonyms(t)
	h := middleware.NewRateLimits(l, ratelimit.NewClientIP(nil), p, discard()).
		ByPrincipal(ratelimit.MeReadByClient, ratelimit.MeWriteByClient)(http.HandlerFunc(nothing))
	cp, account := clientPrincipal()
	r := httptest.NewRequest(http.MethodDelete, "/api/v1/me", nil)
	h.ServeHTTP(httptest.NewRecorder(), r.WithContext(authz.WithPrincipal(r.Context(), cp)))

	if l.seen["g:rl:me-write:client:"+p.Client(account)] != 1 || len(l.seen) != 1 {
		t.Errorf("counted %v, want one me-write on the account's pseudonym", l.seen)
	}
}

// Wiring bugs answer 500 and never count: no principal, a staff user on a
// client rule, a client account on a staff rule, a rule that is no ceiling.
func TestRateLimits_ByPrincipal_WiringBugsAre500(t *testing.T) {
	t.Parallel()

	cp, _ := clientPrincipal()
	client := httptest.NewRequest(http.MethodGet, "/", nil)
	client = client.WithContext(authz.WithPrincipal(client.Context(), cp))
	tests := map[string]struct {
		req         *http.Request
		read, write ratelimit.Rule
	}{
		"no principal":             {httptest.NewRequest(http.MethodGet, "/", nil), ratelimit.AdminReadByUser, ratelimit.AdminWriteByUser},
		"staff on a client rule":   {staffRequest(http.MethodGet), ratelimit.MeReadByClient, ratelimit.MeWriteByClient},
		"client on a staff rule":   {client, ratelimit.AdminReadByUser, ratelimit.AdminWriteByUser},
		"an ip rule is no ceiling": {staffRequest(http.MethodGet), ratelimit.APIByIP, ratelimit.APIByIP},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			l := &limiter{n: 100, seen: map[string]int{}}
			reached := false
			h := middleware.NewRateLimits(l, ratelimit.NewClientIP(nil), pseudonyms(t), discard()).
				ByPrincipal(tt.read, tt.write)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, tt.req)
			if rec.Code != http.StatusInternalServerError || reached || len(l.seen) != 0 {
				t.Errorf("answered %d, reached %v, counted %v; want 500, no pass and no count", rec.Code, reached, l.seen)
			}
		})
	}
}
