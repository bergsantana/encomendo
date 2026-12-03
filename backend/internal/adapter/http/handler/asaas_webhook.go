package handler

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"unicode/utf8"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcharge "github.com/bergsantana/encomendo/backend/internal/app/charge"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MaxWebhookBody is the largest Asaas webhook body read. Asaas's payment
// events are a few kilobytes; the inbox itself takes up to 256 KB.
const MaxWebhookBody = 64 << 10

// HeaderAsaasToken is the header Asaas sends the webhook's token in: the
// token Encomendo chose for the store when it registered the webhook.
const HeaderAsaasToken = "asaas-access-token"

// WebhookInbox is the Asaas webhook's way into the stores' inboxes, through
// the webhook functions of migration 0029, which run only in an empty
// scope (adapter/postgres.AsaasWebhooks). The webhook never holds a
// store's scope (ADR 0039, decided during the build).
type WebhookInbox interface {
	// TokenHash returns the SHA-256 of the webhook token of the store whose
	// URL carries ref, and false when no store's does.
	TokenHash(ctx context.Context, ref string) (hash [32]byte, found bool, err error)
	// Store stores the event in that store's inbox when the token is the
	// store's, and says what became of it. A body the inbox refuses (too
	// large, not an object, not text Postgres takes) is an error matching
	// shared.ErrInvalid.
	Store(ctx context.Context, d appcharge.WebhookDelivery) (appcharge.WebhookOutcome, error)
}

// AsaasWebhookDeps is what the webhook needs, all required.
type AsaasWebhookDeps struct {
	Inbox WebhookInbox
	// Parse reads the event's id and type from the body
	// (adapter/asaas.ParseWebhook); it fails for a body that is no event.
	Parse      func(body []byte) (appcharge.WebhookEvent, error)
	Limiter    ratelimit.Limiter
	ClientIP   ratelimit.ClientIP
	Pseudonyms ratelimit.Pseudonyms
	Log        *slog.Logger
}

// AsaasWebhook serves POST /api/v1/webhooks/asaas/{accountRef} (ADR 0039
// section 5): public, with no session, as Asaas calls it. It stores the
// event once in the inbox of the store the reference names, when the
// asaas-access-token header is that store's token, and the worker
// processes it later, reading the payment back from Asaas; nothing in the
// body is trusted for money.
//
// Answers, all without a body, so a caller learns nothing it did not send:
//   - 200 for an event stored, or one the store already had (Asaas
//     redelivers; ADR 0039 section 14);
//   - 401 for a reference no store has, a missing or wrong token, or store
//     A's token on store B's reference;
//   - 400 for a body that is no Asaas event, 413 for one over
//     MaxWebhookBody, 429 past a limit (with Retry-After): the per-IP one,
//     counted on every request, or the per-reference one, counted only on
//     refusals, so the store's own token never meets it.
//
// A refusal costs the same work whether the reference exists or not: one
// lookup and a constant-time comparison against the stored hash or a
// stand-in. Neither the token nor the body is ever logged.
type AsaasWebhook struct{ d AsaasWebhookDeps }

// NewAsaasWebhook returns the webhook handler, or an error when a
// dependency is missing: zero Pseudonyms would key every reference alike.
func NewAsaasWebhook(d AsaasWebhookDeps) (*AsaasWebhook, error) {
	if d.Inbox == nil || d.Parse == nil || d.Limiter == nil || d.Log == nil || d.Pseudonyms.IsZero() {
		return nil, errors.New("handler: the Asaas webhook needs an inbox, a parser, a limiter, pseudonyms and a logger")
	}
	return &AsaasWebhook{d: d}, nil
}

// answerBare answers status with no body.
func answerBare(w http.ResponseWriter, status int) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
}

// ServeHTTP implements http.Handler.
func (h *AsaasWebhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r, ratelimit.WebhookByIP, h.d.Pseudonyms.IP(h.d.ClientIP.Value(r))) {
		return
	}
	ref := r.PathValue("accountRef")
	if !appcharge.ValidWebhookRef(ref) {
		answerBare(w, http.StatusUnauthorized)
		return
	}
	body, status := readWebhookBody(w, r)
	if status != 0 {
		answerBare(w, status)
		return
	}
	token := r.Header.Get(HeaderAsaasToken)
	ok, err := h.genuine(r.Context(), ref, token)
	switch {
	case err != nil:
		h.failed(w, r, "check the webhook token", err)
		return
	case !ok:
		h.refuse(w, r, ref)
		return
	}
	ev, err := h.d.Parse(body)
	if err != nil || ev.ID == "" || utf8.RuneCountInString(ev.ID) > appcharge.MaxWebhookEventID ||
		ev.Type == "" || utf8.RuneCountInString(ev.Type) > appcharge.MaxWebhookEventType {
		answerBare(w, http.StatusBadRequest)
		return
	}
	h.store(w, r, appcharge.WebhookDelivery{Ref: ref, Token: appcharge.NewSecret(token), Event: ev, Body: body})
}

// refuse answers a refused token or reference: 401, or 429 once the
// reference has collected WebhookByRef refusals. Only refusals count: a
// delivery with the store's own token never meets the per-reference limit,
// so whoever knows a reference cannot make Asaas's genuine deliveries fail
// and pause the store's queue (security review of step 10.6, M1).
func (h *AsaasWebhook) refuse(w http.ResponseWriter, r *http.Request, ref string) {
	if !h.allow(w, r, ratelimit.WebhookByRef, h.d.Pseudonyms.WebhookRef(ref)) {
		return
	}
	answerBare(w, http.StatusUnauthorized)
}

// allow counts the request under rule for value and answers 429 when the
// rule is used up. An unreadable client address counts under the empty
// value's pseudonym, which only the misused handler of a test reaches.
func (h *AsaasWebhook) allow(w http.ResponseWriter, r *http.Request, rule ratelimit.Rule, value string) bool {
	ok, wait := h.d.Limiter.Allow(r.Context(), rule.Key(value), rule.Limit, rule.Window)
	if !ok {
		respond.RateLimited(w, r, wait)
	}
	return ok
}

// readWebhookBody reads the body up to MaxWebhookBody, and returns the status to
// answer instead when it cannot: 413 over the cap, 400 for a broken read.
func readWebhookBody(w http.ResponseWriter, r *http.Request) ([]byte, int) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxWebhookBody))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return nil, http.StatusRequestEntityTooLarge
	case err != nil:
		return nil, http.StatusBadRequest
	}
	return body, 0
}

// standIn is the hash compared against when the reference names no store,
// so an unknown reference costs what a wrong token does.
var standIn = sha256.Sum256([]byte("encomendo: no store has this webhook reference"))

// genuine reports whether token is the webhook token of the store whose
// URL carries ref: one lookup, then a constant-time comparison of the
// token's SHA-256 with the stored one (or a stand-in). A token missing or
// longer than the function compares is never genuine, after the same work.
func (h *AsaasWebhook) genuine(ctx context.Context, ref, token string) (bool, error) {
	stored, found, err := h.d.Inbox.TokenHash(ctx, ref)
	if err != nil {
		return false, err
	}
	if !found {
		stored = standIn
	}
	got := sha256.Sum256([]byte(token))
	same := subtle.ConstantTimeCompare(got[:], stored[:]) == 1
	return same && found && token != "" && len(token) <= appcharge.MaxWebhookToken, nil
}

// store hands the delivery to the inbox and answers by what became of it.
func (h *AsaasWebhook) store(w http.ResponseWriter, r *http.Request, d appcharge.WebhookDelivery) {
	out, err := h.d.Inbox.Store(r.Context(), d)
	switch {
	case errors.Is(err, shared.ErrInvalid):
		answerBare(w, http.StatusBadRequest)
	case err != nil:
		h.failed(w, r, "store the webhook event", err)
	case out == appcharge.WebhookStored || out == appcharge.WebhookDuplicate:
		h.d.Log.InfoContext(r.Context(), "asaas webhook", "event_type", d.Event.Type, "outcome", string(out))
		answerBare(w, http.StatusOK)
	default:
		// Refused here though the token matched a moment ago: the account
		// changed in between. Asaas retries.
		answerBare(w, http.StatusUnauthorized)
	}
}

// failed answers 500, so Asaas retries, and logs what failed: never the
// token, the reference or the body.
func (h *AsaasWebhook) failed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	h.d.Log.ErrorContext(r.Context(), "asaas webhook: "+doing, "err", err)
	answerBare(w, http.StatusInternalServerError)
}
