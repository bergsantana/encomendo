package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// MelhorEnvioWebhookDeps is what the webhook needs, all required.
type MelhorEnvioWebhookDeps struct {
	Inbox appshipping.WebhookInbox
	// Verify reports whether signature is the HMAC of body under the app's
	// secret, in constant time (adapter/melhorenvio.VerifySignature).
	Verify func(body []byte, signature string) bool
	// Parse reads the event from the body, whose own time it keeps
	// (adapter/melhorenvio.ParseWebhook). Ignored reports the error that says
	// nobody acts on this event.
	Parse   func(body []byte) (shipping.WebhookEvent, error)
	Ignored func(err error) bool
	Limiter ratelimit.Limiter
	// ClientIP and Pseudonyms key the per-IP rule.
	ClientIP   ratelimit.ClientIP
	Pseudonyms ratelimit.Pseudonyms
	Log        *slog.Logger
}

// MelhorEnvioWebhook serves POST /api/v1/webhooks/melhor-envio (ADR 0038):
// public, with no session and on no store host, as Melhor Envio calls it. It
// stores each event once in the inbox of the store whose label the event
// names; the worker applies it later, after confirming it with Melhor Envio
// itself, so nothing in the body is trusted (code design section 11, M4).
//
// Answers, all without a body, so a caller learns nothing it did not send:
//   - 200 for an event stored, one the store already had, one nobody acts on,
//     and one for a label that is not ours (Melhor Envio retries only
//     failures);
//   - 401 for a missing or wrong signature, checked on the raw body before
//     anything is parsed;
//   - 400 for a body that is no Melhor Envio event, 413 over MaxWebhookBody,
//     429 past the per-IP limit, which counts every request before the body
//     is read;
//   - 500 when the event could not be stored, so Melhor Envio retries.
//
// The handler makes no call to Melhor Envio (its timeout is 6 s). Neither the
// signature nor the body is ever logged.
type MelhorEnvioWebhook struct{ d MelhorEnvioWebhookDeps }

// HeaderMelhorEnvioSignature is the header Melhor Envio signs the body in.
const HeaderMelhorEnvioSignature = "X-ME-Signature"

// NewMelhorEnvioWebhook returns the webhook handler, or an error when a
// dependency is missing: zero Pseudonyms would key every address alike.
func NewMelhorEnvioWebhook(d MelhorEnvioWebhookDeps) (*MelhorEnvioWebhook, error) {
	if d.Inbox == nil || d.Verify == nil || d.Parse == nil || d.Ignored == nil ||
		d.Limiter == nil || d.Log == nil || d.Pseudonyms.IsZero() {
		return nil, errors.New("handler: the Melhor Envio webhook needs an inbox, a verifier, a parser, a limiter, pseudonyms and a logger")
	}
	return &MelhorEnvioWebhook{d: d}, nil
}

// ServeHTTP implements http.Handler.
func (h *MelhorEnvioWebhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rule := ratelimit.ShippingWebhookByIP
	value := h.d.Pseudonyms.IP(h.d.ClientIP.Value(r))
	if ok, wait := h.d.Limiter.Allow(r.Context(), rule.Key(value), rule.Limit, rule.Window); !ok {
		respond.RateLimited(w, r, wait)
		return
	}
	body, status := readWebhookBody(w, r)
	if status != 0 {
		answerBare(w, status)
		return
	}
	if !h.d.Verify(body, r.Header.Get(HeaderMelhorEnvioSignature)) {
		answerBare(w, http.StatusUnauthorized)
		return
	}
	ev, err := h.d.Parse(body)
	switch {
	case err != nil && h.d.Ignored(err):
		answerBare(w, http.StatusOK)
		return
	case err != nil:
		answerBare(w, http.StatusBadRequest)
		return
	}
	h.store(w, r, ev)
}

// store hands the event to the inbox and answers by what became of it.
func (h *MelhorEnvioWebhook) store(w http.ResponseWriter, r *http.Request, ev shipping.WebhookEvent) {
	out, err := h.d.Inbox.Store(r.Context(), ev)
	switch {
	case errors.Is(err, shared.ErrInvalid):
		answerBare(w, http.StatusBadRequest)
	case err != nil:
		h.d.Log.ErrorContext(r.Context(), "melhor envio webhook: store the event", "err", err)
		answerBare(w, http.StatusInternalServerError)
	default:
		// An id that is no label of ours is logged and never retried.
		h.d.Log.InfoContext(r.Context(), "melhor envio webhook", "event_kind", string(ev.Event.Kind), "outcome", string(out))
		answerBare(w, http.StatusOK)
	}
}
