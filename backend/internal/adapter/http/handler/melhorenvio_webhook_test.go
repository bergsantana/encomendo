package handler_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

const meSecret = "me-client-secret-for-the-tests"

// meInbox is a fake appshipping.WebhookInbox: a label is ours when its id is
// in known, and an event is stored once per label and kind.
type meInbox struct {
	mu     sync.Mutex
	known  map[string]bool
	stored []shipping.WebhookEvent
	fail   error
}

func (b *meInbox) Store(_ context.Context, e shipping.WebhookEvent) (appshipping.WebhookOutcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fail != nil {
		return "", b.fail
	}
	if !b.known[e.ProviderOrderID] {
		return appshipping.WebhookUnknown, nil
	}
	for _, s := range b.stored {
		if s.ProviderOrderID == e.ProviderOrderID && s.Event.Kind == e.Event.Kind {
			return appshipping.WebhookDuplicate, nil
		}
	}
	b.stored = append(b.stored, e)
	return appshipping.WebhookStored, nil
}

type meWebhookFixture struct {
	inbox   *meInbox
	limiter *limiter
	logs    *bytes.Buffer
	h       *handler.MelhorEnvioWebhook
}

func newMEWebhook(t *testing.T) *meWebhookFixture {
	t.Helper()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	f := &meWebhookFixture{inbox: &meInbox{known: map[string]bool{"label-1": true}}, limiter: &limiter{refuse: map[string]bool{}}, logs: &bytes.Buffer{}}
	f.h, err = handler.NewMelhorEnvioWebhook(handler.MelhorEnvioWebhookDeps{
		Inbox: f.inbox,
		Verify: func(body []byte, sig string) bool {
			return melhorenvio.VerifySignature(melhorenvio.StaticSecret(meSecret), body, sig)
		},
		Parse:   melhorenvio.ParseWebhook,
		Ignored: func(err error) bool { return errors.Is(err, melhorenvio.ErrIgnoredEvent) },
		Limiter: f.limiter, ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p,
		Log: slog.New(slog.NewTextHandler(f.logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func meEvent(event, id string) string {
	return `{"event":"` + event + `","data":{"id":"` + id + `","tracking":"AA123456789BR","posted_at":"2026-12-04 15:30:00"}}`
}

func (f *meWebhookFixture) post(body, signature string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/melhor-envio", strings.NewReader(body))
	r.RemoteAddr = "203.0.113.9:4000"
	if signature != "" {
		r.Header.Set(handler.HeaderMelhorEnvioSignature, signature)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, r)
	return rec
}

func signed(body string) string {
	return melhorenvio.Sign(melhorenvio.StaticSecret(meSecret), []byte(body))
}

// A signed event for a label of ours is stored and answered 200 with no body;
// the same event again is 200 and stored once.
func TestMelhorEnvioWebhook_StoresOnce(t *testing.T) {
	t.Parallel()

	f := newMEWebhook(t)
	body := meEvent("order.posted", "label-1")
	for range 2 {
		rec := f.post(body, signed(body))
		if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
			t.Fatalf("answered %d %q, want a bare 200", rec.Code, rec.Body.String())
		}
	}
	if len(f.inbox.stored) != 1 || f.inbox.stored[0].Event.Kind != shipping.EventPosted {
		t.Errorf("stored %+v, want one posted event", f.inbox.stored)
	}
}

// The signature is checked on the raw body before anything is parsed: a
// missing, wrong or another body's signature is a bare 401 and nothing is
// stored, even for a body that would be refused as malformed.
func TestMelhorEnvioWebhook_RefusesABadSignature(t *testing.T) {
	t.Parallel()

	body := meEvent("order.posted", "label-1")
	for name, c := range map[string]struct{ body, sig string }{
		"none":             {body, ""},
		"wrong":            {body, melhorenvio.Sign(melhorenvio.StaticSecret("another"), []byte(body))},
		"of another body":  {body, signed(meEvent("order.posted", "label-2"))},
		"junk":             {body, "not a signature"},
		"a malformed body": {"{oops", ""},
		"an ignored event": {meEvent("order.created", "label-1"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newMEWebhook(t)
			rec := f.post(c.body, c.sig)
			if rec.Code != http.StatusUnauthorized || rec.Body.Len() != 0 || len(f.inbox.stored) != 0 {
				t.Errorf("answered %d %q, stored %d; want a bare 401 and none", rec.Code, rec.Body.String(), len(f.inbox.stored))
			}
		})
	}
}

// An event nobody acts on, and one for a label that is not ours, are 200: a
// retry would change nothing. A malformed signed body is 400.
func TestMelhorEnvioWebhook_AnswersWhatNobodyActsOn(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body string
		want int
	}{
		"an ignored event": {meEvent("order.created", "label-1"), http.StatusOK},
		"an unknown label": {meEvent("order.posted", "someone-elses"), http.StatusOK},
		// With no time of its own the event cannot be told from its retry, so
		// it is not stored; the poll supplies it and Melhor Envio stops retrying.
		"an undelivered event with no time": {`{"event":"order.undelivered","data":{"id":"label-1","status":"undelivered"}}`, http.StatusOK},
		"not an event":                      {`{"hello":"world"}`, http.StatusBadRequest},
		"not JSON":                          {`oops`, http.StatusBadRequest},
		"an event with no id":               {`{"event":"order.posted","data":{}}`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := newMEWebhook(t)
			rec := f.post(c.body, signed(c.body))
			if rec.Code != c.want || rec.Body.Len() != 0 || len(f.inbox.stored) != 0 {
				t.Errorf("answered %d %q, stored %d; want a bare %d and none", rec.Code, rec.Body.String(), len(f.inbox.stored), c.want)
			}
		})
	}
}

// A body over 64 KB is 413 before the signature is checked; a failed store is
// 500, so Melhor Envio retries, and an event the inbox refuses is 400.
func TestMelhorEnvioWebhook_LimitsAndFailures(t *testing.T) {
	t.Parallel()

	f := newMEWebhook(t)
	big := `{"event":"order.posted","data":{"id":"label-1","pad":"` + strings.Repeat("x", handler.MaxWebhookBody) + `"}}`
	if rec := f.post(big, signed(big)); rec.Code != http.StatusRequestEntityTooLarge || rec.Body.Len() != 0 {
		t.Errorf("a body over the cap answered %d %q, want a bare 413", rec.Code, rec.Body.String())
	}

	f = newMEWebhook(t)
	f.inbox.fail = errors.New("database is down")
	body := meEvent("order.posted", "label-1")
	rec := f.post(body, signed(body))
	if rec.Code != http.StatusInternalServerError || rec.Body.Len() != 0 {
		t.Errorf("a failed store answered %d %q, want a bare 500", rec.Code, rec.Body.String())
	}
	if !strings.Contains(f.logs.String(), "database is down") {
		t.Errorf("the failure is not logged: %s", f.logs.String())
	}

	f = newMEWebhook(t)
	f.inbox.fail = errors.Join(errors.New("the function refused"), shared.ErrInvalid)
	if rec := f.post(body, signed(body)); rec.Code != http.StatusBadRequest {
		t.Errorf("an event the inbox refuses answered %d, want 400", rec.Code)
	}
}

// The per-IP limit is counted before the body is read, and past it the
// answer is 429 with Retry-After; neither the body, the signature nor the
// label's id is ever logged.
func TestMelhorEnvioWebhook_LimitAndLogs(t *testing.T) {
	t.Parallel()

	f := newMEWebhook(t)
	f.limiter.refuse["shipping-webhook"] = true
	body := meEvent("order.posted", "label-1")
	rec := f.post(body, signed(body))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || len(f.inbox.stored) != 0 {
		t.Errorf("answered %d (Retry-After %q), stored %d; want 429 before anything", rec.Code, rec.Header().Get("Retry-After"), len(f.inbox.stored))
	}

	f = newMEWebhook(t)
	sig := signed(body)
	f.post(body, sig)
	f.post(body, "bad")
	for _, secret := range []string{sig, "label-1", "AA123456789BR", meSecret} {
		if strings.Contains(f.logs.String(), secret) {
			t.Errorf("the log carries %q: %s", secret, f.logs.String())
		}
	}
	if len(f.limiter.keys) == 0 || !strings.HasPrefix(f.limiter.keys[0], "g:rl:shipping-webhook:ip:") {
		t.Errorf("counted %v, want the shipping-webhook rule by IP", f.limiter.keys)
	}
}
