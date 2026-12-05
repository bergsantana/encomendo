package handler

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appbilling "github.com/bergsantana/encomendo/backend/internal/app/billing"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MinBillingWebhookToken is the shortest parent webhook token accepted
// (ADR 0049 section 15).
const MinBillingWebhookToken = 32

// BillingInbox is the parent account's webhook inbox, through
// asaas_billing_event (0046) in an empty scope
// (adapter/postgres.BillingWebhooks): the function finds the store, so the
// handler reads nothing itself.
type BillingInbox interface {
	// Store stores the delivery once in the inbox of the store whose Asaas
	// customer it names. A body the inbox refuses is an error matching
	// shared.ErrInvalid.
	Store(ctx context.Context, d appbilling.WebhookDelivery) (appbilling.WebhookOutcome, error)
}

// BillingWebhookDeps is what the parent account's webhook needs, all
// required.
type BillingWebhookDeps struct {
	Inbox BillingInbox
	// Token is ASAAS_BILLING_WEBHOOK_TOKEN, the authToken EnsureWebhook
	// registered: at least MinBillingWebhookToken characters.
	Token string
	// Parse reads the event's id, type and customer from the body
	// (adapter/asaas.ParseBillingEnvelope), leaving Body unset; it fails
	// for a body that is no event.
	Parse      func(body []byte) (appbilling.WebhookDelivery, error)
	Limiter    ratelimit.Limiter
	ClientIP   ratelimit.ClientIP
	Pseudonyms ratelimit.Pseudonyms
	Log        *slog.Logger
}

// BillingWebhook serves POST /api/v1/webhooks/asaas-billing (ADR 0049
// section 10): public, with no session and on no store host, as Asaas
// calls it for Encomendo's own (parent) account. The asaas-access-token
// header is compared in constant time with the configured token, with no
// database read, so a forged call costs nothing but the comparison. Then
// only the event's id, type and customer are read, and the event is
// stored once in the inbox of the store whose Asaas customer it names; the
// worker reads the payment back from Asaas and never trusts the body.
//
// Answers, all without a body:
//   - 200 for an event stored, one the store already had, and one whose
//     customer no store has (it is dropped: the caller learns no store);
//   - 401 for a missing or wrong token;
//   - 400 for a body that is no Asaas event, 413 for one over
//     MaxWebhookBody, 429 past the per-IP limit (with Retry-After),
//     counted on every request before anything is read.
//
// Neither the token nor the body is ever logged.
type BillingWebhook struct {
	d     BillingWebhookDeps
	token [32]byte
}

// NewBillingWebhook returns the webhook handler, or an error when a
// dependency is missing or the token is too short.
func NewBillingWebhook(d BillingWebhookDeps) (*BillingWebhook, error) {
	if d.Inbox == nil || d.Parse == nil || d.Limiter == nil || d.Log == nil || d.Pseudonyms.IsZero() {
		return nil, errors.New("handler: the billing webhook needs an inbox, a parser, a limiter, pseudonyms and a logger")
	}
	if len(d.Token) < MinBillingWebhookToken {
		return nil, errors.New("handler: the billing webhook token needs at least 32 characters")
	}
	return &BillingWebhook{d: d, token: sha256.Sum256([]byte(d.Token))}, nil
}

// ServeHTTP implements http.Handler.
func (h *BillingWebhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	if !h.genuine(r.Header.Get(HeaderAsaasToken)) {
		answerBare(w, http.StatusUnauthorized)
		return
	}
	body, status := readWebhookBody(w, r)
	if status != 0 {
		answerBare(w, status)
		return
	}
	d, err := h.d.Parse(body)
	if err != nil || d.EventID == "" || utf8.RuneCountInString(d.EventID) > appbilling.MaxWebhookEventID ||
		d.EventType == "" || utf8.RuneCountInString(d.EventType) > appbilling.MaxWebhookEventType {
		answerBare(w, http.StatusBadRequest)
		return
	}
	d.Body = body
	h.store(w, r, d)
}

// allow counts the request under the per-IP rule and answers 429 when it is
// used up.
func (h *BillingWebhook) allow(w http.ResponseWriter, r *http.Request) bool {
	rule := ratelimit.BillingWebhookByIP
	ok, wait := h.d.Limiter.Allow(r.Context(), rule.Key(h.d.Pseudonyms.IP(h.d.ClientIP.Value(r))), rule.Limit, rule.Window)
	if !ok {
		respond.RateLimited(w, r, wait)
	}
	return ok
}

// genuine compares the SHA-256 of token with the configured token's, in
// constant time: hashing first keeps the comparison's length fixed, so its
// time tells nothing of the token's length either.
func (h *BillingWebhook) genuine(token string) bool {
	got := sha256.Sum256([]byte(token))
	return token != "" && subtle.ConstantTimeCompare(got[:], h.token[:]) == 1
}

// store hands the delivery to the inbox and answers by what became of it.
func (h *BillingWebhook) store(w http.ResponseWriter, r *http.Request, d appbilling.WebhookDelivery) {
	out, err := h.d.Inbox.Store(r.Context(), d)
	switch {
	case errors.Is(err, shared.ErrInvalid):
		answerBare(w, http.StatusBadRequest)
	case err != nil:
		// 500, so Asaas retries; never the token or the body in the log.
		h.d.Log.ErrorContext(r.Context(), "asaas billing webhook: store the event", "err", err)
		answerBare(w, http.StatusInternalServerError)
	default:
		h.d.Log.InfoContext(r.Context(), "asaas billing webhook", "event_type", d.EventType, "outcome", string(out))
		answerBare(w, http.StatusOK)
	}
}
