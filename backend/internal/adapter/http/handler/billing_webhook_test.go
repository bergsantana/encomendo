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

	"github.com/bergsantana/encomendo/backend/internal/adapter/asaas"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/handler"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// billingInbox is a fake handler.BillingInbox with asaas_billing_event's
// rules: one known customer, each event stored once.
type billingInbox struct {
	mu     sync.Mutex
	events []appbilling.WebhookDelivery
	calls  int
	fail   error
}

const knownCustomer = "cus_000005219700"

func (b *billingInbox) Store(_ context.Context, d appbilling.WebhookDelivery) (appbilling.WebhookOutcome, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.calls++
	if b.fail != nil {
		return "", b.fail
	}
	if d.CustomerID != knownCustomer {
		return appbilling.WebhookUnknown, nil
	}
	for _, e := range b.events {
		if e.EventID == d.EventID {
			return appbilling.WebhookDuplicate, nil
		}
	}
	b.events = append(b.events, d)
	return appbilling.WebhookStored, nil
}

const billingToken = "parent-webhook-token-0123456789abcdefghij"

type billingWebhookFixture struct {
	inbox   *billingInbox
	limiter *limiter
	logs    *bytes.Buffer
	mux     *http.ServeMux
}

func newBillingWebhookFixture(t *testing.T) *billingWebhookFixture {
	t.Helper()
	p, err := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	if err != nil {
		t.Fatal(err)
	}
	f := &billingWebhookFixture{inbox: &billingInbox{}, limiter: &limiter{refuse: map[string]bool{}}, logs: &bytes.Buffer{}, mux: http.NewServeMux()}
	h, err := handler.NewBillingWebhook(handler.BillingWebhookDeps{
		Inbox: f.inbox, Token: billingToken, Parse: asaas.ParseBillingDelivery, Limiter: f.limiter,
		ClientIP: ratelimit.NewClientIP(config.DefaultTrustedProxies()), Pseudonyms: p, Log: slog.New(slog.NewTextHandler(f.logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	f.mux.Handle("POST /api/v1/webhooks/asaas-billing", h)
	return f
}

func billingEvent(id, customer string) string {
	return `{"id":"` + id + `","event":"PAYMENT_RECEIVED","payment":{"id":"pay_secret_amount","value":110.00,"customer":"` + customer + `"}}`
}

func (f *billingWebhookFixture) post(t *testing.T, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/asaas-billing", strings.NewReader(body))
	r.RemoteAddr = "203.0.113.9:4000"
	if token != "" {
		r.Header.Set(handler.HeaderAsaasToken, token)
	}
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, r)
	checkContract(t, r, rec)
	if strings.Contains(f.logs.String(), token) && token != "" || strings.Contains(f.logs.String(), "pay_secret_amount") {
		t.Errorf("the token or the body reached the logs: %s", f.logs.String())
	}
	if rec.Code != http.StatusTooManyRequests && rec.Body.Len() != 0 {
		t.Errorf("answered a body: %q", rec.Body.String())
	}
	return rec
}

// An event with the parent's token is stored once; a replay and an event
// of a customer no store has are 200 too, so Asaas never retries them and
// the caller learns no store.
func TestBillingWebhook_StoresOnceAndAnswers200(t *testing.T) {
	t.Parallel()
	f := newBillingWebhookFixture(t)
	for i, c := range []struct{ body string }{
		{billingEvent("evt_1&1", knownCustomer)},
		{billingEvent("evt_1&1", knownCustomer)},
		{billingEvent("evt_2&1", "cus_nobody")},
		{`{"id":"evt_3&1","event":"TRANSFER_DONE"}`},
	} {
		if rec := f.post(t, billingToken, c.body); rec.Code != http.StatusOK {
			t.Errorf("event %d: %d", i, rec.Code)
		}
	}
	if len(f.inbox.events) != 1 || f.inbox.events[0].EventID != "evt_1&1" || f.inbox.events[0].CustomerID != knownCustomer ||
		!strings.Contains(string(f.inbox.events[0].Body), "PAYMENT_RECEIVED") {
		t.Errorf("stored = %+v", f.inbox.events)
	}
}

// A missing or wrong token is 401 before the body is read or the inbox is
// asked: the comparison reads no database.
func TestBillingWebhook_RefusesAWrongToken(t *testing.T) {
	t.Parallel()
	f := newBillingWebhookFixture(t)
	for name, token := range map[string]string{
		"none": "", "wrong": strings.Repeat("x", len(billingToken)), "a prefix": billingToken[:20], "longer": billingToken + "x",
	} {
		if rec := f.post(t, token, billingEvent("evt_1&1", knownCustomer)); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s token: %d, want 401", name, rec.Code)
		}
	}
	if f.inbox.calls != 0 {
		t.Errorf("the inbox was asked %d times for refused tokens", f.inbox.calls)
	}
}

// A body that is no event is 400, one over 64 KB 413, and a body the
// inbox refuses 400; a failing inbox 500, so Asaas retries.
func TestBillingWebhook_Bodies(t *testing.T) {
	t.Parallel()
	f := newBillingWebhookFixture(t)
	big := `{"id":"evt_big","event":"PAYMENT_RECEIVED","pad":"` + strings.Repeat("a", handler.MaxWebhookBody) + `"}`
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"not json":       {`nope`, http.StatusBadRequest},
		"no event":       {`{"id":"evt_1"}`, http.StatusBadRequest},
		"a long type":    {`{"id":"e","event":"` + strings.Repeat("E", appbilling.MaxWebhookEventType+1) + `"}`, http.StatusBadRequest},
		"over the limit": {big, http.StatusRequestEntityTooLarge},
	} {
		if rec := f.post(t, billingToken, c.body); rec.Code != c.want {
			t.Errorf("%s: %d, want %d", name, rec.Code, c.want)
		}
	}
	f.inbox.fail = errors.Join(errors.New("bad body"), shared.ErrInvalid)
	if rec := f.post(t, billingToken, billingEvent("evt_9&1", knownCustomer)); rec.Code != http.StatusBadRequest {
		t.Errorf("a body the inbox refuses: %d", rec.Code)
	}
	f.inbox.fail = errors.New("postgres down")
	if rec := f.post(t, billingToken, billingEvent("evt_9&1", knownCustomer)); rec.Code != http.StatusInternalServerError {
		t.Errorf("a failing inbox: %d", rec.Code)
	}
}

// The per-IP limit counts every request before the token is read: past it,
// even the right token is 429 with Retry-After.
func TestBillingWebhook_RateLimitedPerIP(t *testing.T) {
	t.Parallel()
	f := newBillingWebhookFixture(t)
	f.limiter.refuse[ratelimit.BillingWebhookByIP.Name] = true
	rec := f.post(t, billingToken, billingEvent("evt_1&1", knownCustomer))
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" || f.inbox.calls != 0 {
		t.Errorf("past the limit: %d (Retry-After %q), %d inbox calls", rec.Code, rec.Header().Get("Retry-After"), f.inbox.calls)
	}
	if len(f.limiter.keys) != 1 || !strings.HasPrefix(f.limiter.keys[0], "g:rl:billing-webhook:ip:") || strings.Contains(f.limiter.keys[0], "203.0.113.9") {
		t.Errorf("keys = %v, want one pseudonymised per-IP key", f.limiter.keys)
	}
}

func TestNewBillingWebhook_RefusesMissingDependenciesAndShortTokens(t *testing.T) {
	t.Parallel()
	p, _ := ratelimit.NewPseudonyms([]byte(strings.Repeat("k", ratelimit.MinKeyLength)))
	full := handler.BillingWebhookDeps{
		Inbox: &billingInbox{}, Token: billingToken, Parse: asaas.ParseBillingDelivery, Limiter: &limiter{}, Pseudonyms: p, Log: slog.New(slog.DiscardHandler),
	}
	if _, err := handler.NewBillingWebhook(full); err != nil {
		t.Fatalf("full deps: %v", err)
	}
	for name, mut := range map[string]func(*handler.BillingWebhookDeps){
		"inbox":       func(d *handler.BillingWebhookDeps) { d.Inbox = nil },
		"parser":      func(d *handler.BillingWebhookDeps) { d.Parse = nil },
		"limiter":     func(d *handler.BillingWebhookDeps) { d.Limiter = nil },
		"pseudonyms":  func(d *handler.BillingWebhookDeps) { d.Pseudonyms = ratelimit.Pseudonyms{} },
		"log":         func(d *handler.BillingWebhookDeps) { d.Log = nil },
		"short token": func(d *handler.BillingWebhookDeps) { d.Token = strings.Repeat("t", handler.MinBillingWebhookToken-1) },
	} {
		d := full
		mut(&d)
		if _, err := handler.NewBillingWebhook(d); err == nil {
			t.Errorf("without %s: accepted", name)
		}
	}
}
