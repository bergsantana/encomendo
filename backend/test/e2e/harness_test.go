//go:build e2e

// Package e2e_test checks milestone 2's "Done when" items against the built
// stack (make stack-up, or the CI e2e job): a Go client calling the API as
// a native client does, with Mailpit for email and a database superuser for
// the one thing only the platform does, suspending a store.
package e2e_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver for the owner connection
	goredis "github.com/redis/go-redis/v9"
)

// env returns the variable or its default: the CI stack's addresses.
func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

var (
	apiURL     = env("E2E_API_URL", "http://localhost:8081")
	mailpitURL = env("E2E_MAILPIT_URL", "http://localhost:8025")
	// The superuser of the local stack: tenants is under FORCE ROW LEVEL
	// SECURITY, so even its owner changes nothing without a tenant set.
	platformDBURL = env("E2E_PLATFORM_DATABASE_URL", "postgres://postgres:postgres@localhost:5432/encomendo?sslmode=disable")
	redisURL      = env("E2E_REDIS_URL", "redis://localhost:6379/0")
	// The stack's issuer: the config default in development.
	issuer = env("E2E_ISSUER", "encomendo-development")
)

func TestMain(m *testing.M) {
	if err := clearRateLimits(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: clear rate limits:", err)
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// clearRateLimits drops every rate-limit count, so the per-IP limits of a
// local stack do not refuse a second run: every call here comes from one
// address (ADR 0021). E2E_REDIS_URL must only ever point at a throwaway
// stack's Redis, never a shared one.
func clearRateLimits() error {
	opts, err := goredis.ParseURL(redisURL)
	if err != nil {
		return err
	}
	rdb := goredis.NewClient(opts)
	defer rdb.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	iter := rdb.Scan(ctx, 0, "g:rl:*", 500).Iterator()
	for key := range iter.Vals(ctx) {
		if err := rdb.Del(ctx, key).Err(); err != nil {
			return err
		}
	}
	return iter.Err()
}

var run = fmt.Sprintf("%d", time.Now().UnixNano())

// client bounds every call, so a hung stack fails a test instead of
// waiting for the go test timeout.
var client = &http.Client{Timeout: 15 * time.Second}

var seq atomic.Int64

// signUps keeps one sign-up at a time (see signUp).
var signUps sync.Mutex

// unique returns a name no earlier run used.
func unique(prefix string) string {
	return fmt.Sprintf("%s-%s-%d", prefix, run, seq.Add(1))
}

// answer is one API answer.
type answer struct {
	Status int
	Body   map[string]any
	Header http.Header
}

func (a answer) str(key string) string {
	s, _ := a.Body[key].(string)
	return s
}

// call sends method path with body (nil for none) and token (empty for
// none), as a native client: no Origin, no Sec-Fetch-Site.
func call(t *testing.T, method, path string, body any, token string) answer {
	t.Helper()
	return callWith(t, method, path, body, token, nil)
}

// callWith is call with more request headers, such as an Idempotency-Key.
func callWith(t *testing.T, method, path string, body any, token string, headers map[string]string) answer {
	t.Helper()
	var buf io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		buf = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, apiURL+path, buf)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	out := answer{Status: res.StatusCode, Header: res.Header}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out.Body) // a non-JSON body leaves Body nil
	}
	return out
}

// must fails t unless a has status.
func must(t *testing.T, a answer, status int, what string) answer {
	t.Helper()
	if a.Status != status {
		t.Fatalf("%s: answer %d %v, want %d", what, a.Status, a.Body, status)
	}
	return a
}

// session is a signed-in staff member, with the body transport.
type session struct {
	email, password string
	access, refresh string
	userID          string
	store           string
}

// signUp creates an account and returns its session, without a store.
func signUp(t *testing.T, name string) *session {
	t.Helper()
	// Every e2e call comes from one address, and the suite makes more stores
	// than the per-IP sign-up limit allows in an hour (ADR 0021): clear the
	// counts first, one sign-up at a time so parallel tests cannot pile up
	// between the clear and the call. No e2e case checks a rate limit; the
	// unit tests do.
	signUps.Lock()
	if err := clearRateLimits(); err != nil {
		signUps.Unlock()
		t.Fatalf("clear rate limits: %v", err)
	}
	s := &session{email: unique("e2e") + "@teste.encomendo.local", password: "segredo-forte-1"}
	signed := call(t, "POST", "/auth/signup", map[string]any{
		"name": name, "email": s.email, "password": s.password, "refreshTransport": "body",
	}, "")
	signUps.Unlock()
	a := must(t, signed, 201, "sign-up")
	s.take(a)
	user, _ := a.Body["user"].(map[string]any)
	s.userID, _ = user["id"].(string)
	return s
}

func (s *session) take(a answer) {
	s.access, s.refresh = a.str("accessToken"), a.str("refreshToken")
}

// newStore creates a store and switches the session into it.
func (s *session) newStore(t *testing.T, name string) string {
	t.Helper()
	a := must(t, call(t, "POST", "/api/v1/admin/tenants", map[string]any{"name": name, "slug": unique("loja")}, s.access), 201, "create store")
	id := a.str("id")
	s.switchTo(t, id)
	return id
}

func (s *session) switchTo(t *testing.T, store string) {
	t.Helper()
	s.take(must(t, call(t, "POST", "/auth/switch-tenant", map[string]any{"tenantId": store, "refreshToken": s.refresh}, ""), 200, "switch"))
	s.store = store
}

var linkToken = regexp.MustCompile(`/convite#token=([A-Za-z0-9_-]+)`)

// invitationLink waits for the invitation email to to reach Mailpit and
// returns the token in its link.
func invitationLink(t *testing.T, to string) string {
	t.Helper()
	return waitForMatch(t, to, linkToken, "invitation email")
}

// waitForMatch polls Mailpit for up to 15 seconds until an email to the
// address holds a match of re, and returns the match's first group. It is
// the one way the suite reads codes and links out of mail. A match listed
// in skip is an earlier code the caller already used.
func waitForMatch(t *testing.T, to string, re *regexp.Regexp, what string, skip ...string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range mailsTo(t, to) {
			if match := re.FindStringSubmatch(m.Text); match != nil && !slices.Contains(skip, match[1]) {
				return match[1]
			}
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
	t.Fatalf("no %s for %s in Mailpit", what, to)
	return ""
}

func getJSON(t *testing.T, url string, dst any) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer res.Body.Close()
	if err := json.NewDecoder(res.Body).Decode(dst); err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
}

// suspend suspends a store as the platform does, by SQL outside the API
// (ADR 0022). It fails unless exactly that store changed.
func suspend(t *testing.T, store string) {
	t.Helper()
	db, err := sql.Open("pgx", platformDBURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	res, err := db.ExecContext(t.Context(), `UPDATE tenants SET status = 'suspended' WHERE id = $1`, store)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("suspending %s changed %d rows (%v), want 1", store, n, err)
	}
}

// mailMessage is one email in Mailpit.
type mailMessage struct {
	ID, Subject, Text string
}

// mailsTo returns every email Mailpit holds for the address to, newest first.
func mailsTo(t *testing.T, to string) []mailMessage {
	t.Helper()
	var list struct {
		Messages []mailMessage `json:"messages"`
	}
	getJSON(t, mailpitURL+"/api/v1/search?query="+url.QueryEscape("to:"+to), &list)
	out := make([]mailMessage, 0, len(list.Messages))
	for _, m := range list.Messages {
		var full mailMessage
		getJSON(t, mailpitURL+"/api/v1/message/"+m.ID, &full)
		full.ID = m.ID
		out = append(out, full)
	}
	return out
}

// waitForMail polls Mailpit until an email to the address has exactly this
// subject, for at most 30 seconds: the staff notice goes out by the
// worker's outbox relay, which polls every few seconds (ADR 0034).
func waitForMail(t *testing.T, to, subject string) mailMessage {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		for _, m := range mailsTo(t, to) {
			if m.Subject == subject {
				return m
			}
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
	t.Fatalf("no email %q to %s in Mailpit after 30s: is the worker running?", subject, to)
	return mailMessage{}
}

// waitOutboxRelayed polls until the store has no outbox event left for the
// relay, so an email that has not arrived by then never will: the proof
// behind "this member got no email". It reads as the database superuser
// because outbox_events is under row level security that only the relay's
// system scope passes, and the API gives no way to read it.
func waitOutboxRelayed(t *testing.T, store string) {
	t.Helper()
	db, err := sql.Open("pgx", platformDBURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		var pending int
		err := db.QueryRowContext(t.Context(),
			`SELECT count(*) FROM outbox_events WHERE tenant_id = $1 AND published_at IS NULL AND failed_at IS NULL`, store).Scan(&pending)
		if err != nil {
			t.Fatal(err)
		}
		if pending == 0 {
			return
		}
		select {
		case <-t.Context().Done():
			t.Fatal(t.Context().Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
	t.Fatalf("store %s still has outbox events for the relay after 30s: is the worker running?", store)
}

// internalWords are the words no key of a store page, tracking or client
// area answer may contain, in any case: suppliers, costs, margins and
// "Pode atrasar" (CLAUDE.md rule 7), and the staff-only dates and notes
// next to them. Every schema those routes use was checked against them: no
// client key holds one (the keys are in internal/adapter/http/handler/dto,
// store_responses.go and client.go, and the schemas in openapi.yaml).
var internalWords = []string{
	"cost", "supplier", "margin", "alert", "risk", "arrival", "forecast", "customer", "tenant",
	"lead", "expected", "stage", "checknote",
}

// internalValues are alert kinds, banned as whole string values: a
// substring test would trip over "template" and the like.
var internalValues = []string{"at_risk", "late"}

// internalPhrases are what the client never reads, anywhere in the text.
var internalPhrases = []string{"Pode atrasar", "Atrasada"}

// assertNoInternal decodes the raw answer of what and fails t when any key
// at any depth holds an internal word, when a string value is an alert
// kind, when a phrase of "Pode atrasar" appears, or when the raw answer
// holds one of the extra words (an id or a name only staff know).
func assertNoInternal(t *testing.T, what string, raw []byte, extra ...string) {
	t.Helper()
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Errorf("%s is not JSON: %v: %s", what, err, raw)
		return
	}
	walkInternal(t, what, "$", doc)
	for _, secret := range append(append([]string{}, internalPhrases...), extra...) {
		if strings.Contains(string(raw), secret) {
			t.Errorf("%s holds %q: %s", what, secret, raw)
		}
	}
}

func walkInternal(t *testing.T, what, path string, node any) {
	t.Helper()
	switch n := node.(type) {
	case map[string]any:
		for key, child := range n {
			for _, word := range internalWords {
				if strings.Contains(strings.ToLower(key), word) {
					t.Errorf("%s has the key %s.%s, which holds %q", what, path, key, word)
				}
			}
			walkInternal(t, what, path+"."+key, child)
		}
	case []any:
		for i, child := range n {
			walkInternal(t, what, fmt.Sprintf("%s[%d]", path, i), child)
		}
	case string:
		for _, value := range internalValues {
			if n == value {
				t.Errorf("%s has the value %q at %s", what, n, path)
			}
		}
	}
}

// rawOf encodes an answer's body again, to check it as bytes.
func rawOf(t *testing.T, a answer) []byte {
	t.Helper()
	raw, err := json.Marshal(a.Body)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
