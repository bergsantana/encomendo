package handler_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// webhookInbox is a fake handler.WebhookInbox with the webhook functions'
// rules: a reference names one store, an event is stored when the token's
// hash is that store's, once per event id and store.
type webhookInbox struct {
	mu      sync.Mutex
	stores  map[string][32]byte // ref → token hash
	events  map[string][]string // ref → event ids
	lookups int
	fail    error
}

func newWebhookInbox() *webhookInbox {
	return &webhookInbox{stores: map[string][32]byte{}, events: map[string][]string{}}
}

func (b *webhookInbox) add(ref, token string) { b.stores[ref] = sha256.Sum256([]byte(token)) }

func (b *webhookInbox) TokenHash(_ context.Context, ref string) ([32]byte, bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lookups++
	h, ok := b.stores[ref]
	return h, ok, nil
}

func (b *webhookInbox) Store(_ context.Context, d appcharge.WebhookDelivery) (appcharge.WebhookOutcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail != nil {
		return "", b.fail
	}
	h, ok := b.stores[d.Ref]
	if !ok || h != sha256.Sum256([]byte(d.Token.Reveal())) {
		return appcharge.WebhookRefused, nil
	}
	for _, id := range b.events[d.Ref] {
		if id == d.Event.ID {
			return appcharge.WebhookDuplicate, nil
		}
	}
	b.events[d.Ref] = append(b.events[d.Ref], d.Event.ID)
	return appcharge.WebhookStored, nil
}

func (b *webhookInbox) stored(ref string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.events[ref]...)
}

const (
	refA   = "c3RvcmUtYS1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA"
	refB   = "c3RvcmUtYi1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA"
	tokenA = "token-of-store-a-0123456789abcdefghijklmnop"
	tokenB = "token-of-store-b-0123456789abcdefghijklmnop"
)

type webhookFixture struct {
	inbox   *webhookInbox
	limiter *limiter
	logs    *bytes.Buffer
	mux     *http.ServeMux
}

func newWebhookFixture(t *testing.T) *webhookFixture {
	t.Helper()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	f := &webhookFixture{inbox: newWebhookInbox(), limiter: &limiter{refuse: map[string]bool{}}, logs: &bytes.Buffer{}, mux: http.NewServeMux()}
	f.inbox.add(refA, tokenA)
	f.inbox.add(refB, tokenB)
	h, err := handler.NewAsaasWebhook(handler.AsaasWebhookDeps{
		Inbox: f.inbox, Parse: asaas.ParseWebhook, Limiter: f.limiter, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()),
		Pseudonyms: p, Log: slog.New(slog.NewTextHandler(f.logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.mux.Handle("POST /api/v1/webhooks/asaas/{accountRef}", h)
	return f
}

// event is an Asaas payment event body with id.
func event(id string) string {
	return `{"id":"` + id + `","event":"PAYMENT_RECEIVED","dateCreated":"2026-12-02 12:00:00",` +
		`"account":{"id":"acc_a"},"payment":{"id":"pay_secret_amount","value":300.00,"customer":"cus_maria"}}`
}

func (f *webhookFixture) post(ref, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/asaas/"+ref, strings.NewReader(body))
	r.RemoteAddr = "203.0.113.9:4000"
	if token != "" {
		r.Header.Set(handler.HeaderAsaasToken, token)
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, r)
	return rec
}

// noLeak fails when the logs or the answer carry the token or the body.
func (f *webhookFixture) noLeak(t *testing.T, rec *httptest.ResponseRecorder, secrets ...string) {
	t.Helper()
	for _, s := range append(secrets, "pay_secret_amount", "cus_maria") {
		if strings.Contains(f.logs.String(), s) || strings.Contains(rec.Body.String(), s) {
			t.Errorf("%q reached the logs or the answer", s)
		}
	}
}

func TestNewAsaasWebhook_RefusesMissingDependencies(t *testing.T) {
	t.Parallel()
	p, _ := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	full := handler.AsaasWebhookDeps{
		Inbox: newWebhookInbox(), Parse: asaas.ParseWebhook, Limiter: &limiter{}, Pseudonyms: p, Log: slog.New(slog.DiscardHandler),
	}
	if _, err := handler.NewAsaasWebhook(full); err != nil {
		t.Fatalf("full dependencies: %v", err)
	}
	for name, change := range map[string]func(*handler.AsaasWebhookDeps){
		"inbox":      func(d *handler.AsaasWebhookDeps) { d.Inbox = nil },
		"parser":     func(d *handler.AsaasWebhookDeps) { d.Parse = nil },
		"limiter":    func(d *handler.AsaasWebhookDeps) { d.Limiter = nil },
		"pseudonyms": func(d *handler.AsaasWebhookDeps) { d.Pseudonyms = ratelimit.Pseudonyms{} },
		"logger":     func(d *handler.AsaasWebhookDeps) { d.Log = nil },
	} {
		d := full
		change(&d)
		if _, err := handler.NewAsaasWebhook(d); err == nil {
			t.Errorf("without the %s: accepted", name)
		}
	}
}

func TestAsaasWebhook_StoresAnEventOnceAndAnswers200(t *testing.T) {
	t.Parallel()
	f := newWebhookFixture(t)
	rec := f.post(refA, tokenA, event("evt_1&9"))
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("first delivery: %d %q", rec.Code, rec.Body.String())
	}
	// Asaas redelivers: the replay is answered 200 and stored nowhere new.
	if rec := f.post(refA, tokenA, event("evt_1&9")); rec.Code != http.StatusOK {
		t.Errorf("replay: %d", rec.Code)
	}
	if got := f.inbox.stored(refA); len(got) != 1 || got[0] != "evt_1&9" {
		t.Errorf("stored = %v", got)
	}
	// An event type nobody handles is stored too, and ignored by the worker.
	if rec := f.post(refA, tokenA, `{"id":"evt_2","event":"TRANSFER_DONE"}`); rec.Code != http.StatusOK {
		t.Errorf("an unhandled type: %d", rec.Code)
	}
	f.noLeak(t, rec, tokenA)
}

func TestAsaasWebhook_RefusesWith401AndNoDetail(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		ref, token string
		lookups    int
	}{
		"a wrong token":                     {refA, "not-the-token", 1},
		"no token":                          {refA, "", 1},
		"an unknown reference":              {"dW5rbm93bi1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA", tokenA, 1},
		"store A's token on store B's ref":  {refB, tokenA, 1},
		"a reference of the wrong shape":    {"short", tokenA, 0},
		"a reference with forbidden chars":  {"c3RvcmUtYS1yZWZlcmVuY2UtMDAwMDAw.MDAwMDAwMDA", tokenA, 0},
		"a token longer than any it stores": {refA, strings.Repeat("t", appcharge.MaxWebhookToken+1), 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newWebhookFixture(t)
			rec := f.post(c.ref, c.token, event("evt_1&9"))
			if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 {
				t.Errorf("answer = %d %q, want 401 with no body", rec.Code, rec.Body.String())
			}
			if len(f.inbox.stored(refA))+len(f.inbox.stored(refB)) != 0 {
				t.Error("a refused event was stored")
			}
			// An unknown reference costs the lookup a wrong token does.
			if f.inbox.lookups != c.lookups {
				t.Errorf("lookups = %d, want %d", f.inbox.lookups, c.lookups)
			}
			f.noLeak(t, rec, tokenA, tokenB)
		})
	}
}

func TestAsaasWebhook_BodiesThatAreNoEvent(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"malformed JSON":   {`{"id":"evt_1",`, http.StatusBadRequest},
		"no event id":      {`{"event":"PAYMENT_RECEIVED"}`, http.StatusBadRequest},
		"an array":         {`[1,2]`, http.StatusBadRequest},
		"a long event id":  {`{"id":"` + strings.Repeat("e", appcharge.MaxWebhookEventID+1) + `","event":"PAYMENT_RECEIVED"}`, http.StatusBadRequest},
		"a long type":      {`{"id":"evt_1","event":"` + strings.Repeat("E", appcharge.MaxWebhookEventType+1) + `"}`, http.StatusBadRequest},
		"over the cap":     {`{"id":"evt_1","event":"PAYMENT_RECEIVED","pad":"` + strings.Repeat("x", handler.MaxWebhookBody) + `"}`, http.StatusRequestEntityTooLarge},
		"exactly at limit": {event("evt_1") + strings.Repeat(" ", handler.MaxWebhookBody-len(event("evt_1"))), http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newWebhookFixture(t)
			rec := f.post(refA, tokenA, c.body)
			if rec.Code != c.want || (c.want != http.StatusOK && rec.Body.Len() != 0) {
				t.Errorf("answer = %d %q, want %d", rec.Code, rec.Body.String(), c.want)
			}
			if stored := len(f.inbox.stored(refA)); (c.want == http.StatusOK) != (stored == 1) {
				t.Errorf("stored %d events", stored)
			}
		})
	}
	// An oversized body is refused before the token is even looked up.
	f := newWebhookFixture(t)
	f.post(refA, "wrong", `{"pad":"`+strings.Repeat("x", 2*handler.MaxWebhookBody)+`"}`)
	if f.inbox.lookups != 0 {
		t.Errorf("an oversized body cost %d lookups", f.inbox.lookups)
	}
}

func TestAsaasWebhook_TheInboxAnswers(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"a body the inbox refuses": {fmt.Errorf("store: %w", shared.ErrInvalid), http.StatusBadRequest},
		"the database is down":     {errors.New("connection refused"), http.StatusInternalServerError},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newWebhookFixture(t)
			f.inbox.fail = c.err
			rec := f.post(refA, tokenA, event("evt_1&9"))
			if rec.Code != c.want || rec.Body.Len() != 0 {
				t.Errorf("answer = %d %q, want %d", rec.Code, rec.Body.String(), c.want)
			}
			f.noLeak(t, rec, tokenA)
		})
	}
}

func TestAsaasWebhook_RateLimitPerIP(t *testing.T) {
	t.Parallel()
	f := newWebhookFixture(t)
	f.limiter.refuse["asaas-webhook:ip"] = true
	rec := f.post(refA, tokenA, event("evt_1&9"))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("answer = %d (Retry-After %q), want 429", rec.Code, rec.Header().Get("Retry-After"))
	}
	if f.inbox.lookups != 0 || len(f.inbox.stored(refA)) != 0 {
		t.Errorf("a limited request reached the inbox: %d lookups", f.inbox.lookups)
	}
	if strings.Contains(rec.Body.String(), refA) {
		t.Error("the 429 repeats the reference")
	}
}

// The per-reference limit counts refusals only: once a reference has
// collected its refusals, a wrong token is 429, and the store's own token
// is still stored and answered 200, so nobody who learns a reference can
// make Asaas's genuine deliveries fail and pause the store's queue.
func TestAsaasWebhook_RateLimitPerReferenceCountsRefusalsOnly(t *testing.T) {
	t.Parallel()
	f := newWebhookFixture(t)
	f.limiter.refuse["asaas-webhook-ref"] = true
	rec := f.post(refA, "not-the-token", event("evt_1&9"))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || strings.Contains(rec.Body.String(), refA) {
		t.Errorf("a wrong token past the limit: %d (Retry-After %q) %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body.String())
	}
	if rec := f.post("dW5rbm93bi1yZWZlcmVuY2UtMDAwMDAwMDAwMDAwMDA", tokenA, event("evt_1&9")); rec.Code != http.StatusTooManyRequests {
		t.Errorf("an unknown reference past the limit: %d", rec.Code)
	}
	f.limiter.keys = nil
	if rec := f.post(refA, tokenA, event("evt_1&9")); rec.Code != http.StatusOK {
		t.Errorf("the store's own token: %d, want 200 whatever the refusals", rec.Code)
	}
	if got := f.inbox.stored(refA); len(got) != 1 {
		t.Errorf("stored = %v", got)
	}
	// A genuine delivery counts its address only, keyed on a pseudonym.
	if len(f.limiter.keys) != 1 || !strings.HasPrefix(f.limiter.keys[0], "g:rl:asaas-webhook:ip:") ||
		strings.Contains(f.limiter.keys[0], "203.0.113.9") {
		t.Errorf("a genuine delivery counted %v, want its address's pseudonym only", f.limiter.keys)
	}
	// A refusal's reference is counted on a pseudonym, never in clear.
	f.limiter.keys = nil
	f.post(refA, "not-the-token", event("evt_2"))
	for _, k := range f.limiter.keys {
		if strings.Contains(k, refA) {
			t.Errorf("key %q holds the reference in clear", k)
		}
	}
}
