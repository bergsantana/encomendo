package handler

import (
	"crypto/subtle"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/ratelimit"
	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appleads "github.com/bergsantana/encomendo/backend/internal/app/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MaxMetaWebhookBody is the largest Meta webhook body read: Meta batches up
// to 1000 changes in one delivery (ADR 0043, phase 3).
const MaxMetaWebhookBody = 1 << 20

// maxChallenge is the longest hub.challenge echoed (verifyMetaWebhook).
const maxChallenge = 200

// HeaderMetaSignature is the header Meta signs the raw body in.
const HeaderMetaSignature = "X-Hub-Signature-256"

// MetaWebhookDeps is what the webhook needs, all required but the two
// WhatsApp fields, which are both set or both nil.
type MetaWebhookDeps struct {
	Inbox appleads.WebhookInbox
	// Verify reports whether signature is the X-Hub-Signature-256 of body
	// under the app secret, in constant time (adapter/meta.VerifySignature).
	Verify func(body []byte, signature string) bool
	// Parse reads the leadgen changes from the body (adapter/meta.ParseWebhook);
	// a body that is no Meta notification matches shared.ErrInvalid.
	Parse func(body []byte) ([]appleads.Change, error)
	// WhatsAppInbox stores the stores' WhatsApp changes, and ParseWhatsApp
	// reads them from the body (adapter/meta.ParseWhatsAppWebhook), while
	// WhatsApp campaigns are served (ADR 0043, phase 5). Both nil
	// otherwise: then a WhatsApp change is answered 200 and dropped.
	WhatsAppInbox appcampaigns.WebhookInbox
	ParseWhatsApp func(body []byte) ([]appcampaigns.Change, error)
	// VerifyToken is META_WEBHOOK_VERIFY_TOKEN, typed in the Meta app.
	VerifyToken string
	Limiter     ratelimit.Limiter
	ClientIP    ratelimit.ClientIP
	Pseudonyms  ratelimit.Pseudonyms
	Log         *slog.Logger
}

// MetaWebhook serves /api/v1/webhooks/meta (ADR 0043): public, with no
// session and on no store host, as Meta calls it. GET answers Meta's check
// of the address; POST stores each leadgen change in the inbox of the store
// whose connected Page it names, ids only, and answers before any call to
// Meta: the worker reads the lead back with the store's own token. While
// WhatsApp campaigns are served it also stores each WhatsApp change for the
// store whose account it names (phase 5): statuses and template reviews by
// Meta's ids, and a stop with its sender's number; any other incoming
// message is never read.
//
// Answers carry no body, so a caller learns nothing it did not send: 200
// for a change stored, a repeat, one nobody acts on, or a Page of no store;
// 401 for a missing or wrong signature, checked on the raw body before
// anything is parsed; 400 for a body that is no Meta notification; 413 over
// MaxMetaWebhookBody; 429 past the per-IP limit, counted before the body is
// read; 500 when a change could not be stored, so Meta delivers it again.
// Neither the signature nor the body is ever logged.
type MetaWebhook struct{ d MetaWebhookDeps }

// NewMetaWebhook returns the handler, or an error when a dependency is
// missing.
func NewMetaWebhook(d MetaWebhookDeps) (*MetaWebhook, error) {
	if d.Inbox == nil || d.Verify == nil || d.Parse == nil || d.VerifyToken == "" || d.Limiter == nil || d.Log == nil ||
		d.Pseudonyms.IsZero() {
		return nil, errors.New("handler: the Meta webhook needs an inbox, a verifier, a parser, a verify token, a limiter, pseudonyms and a logger")
	}
	if (d.WhatsAppInbox == nil) != (d.ParseWhatsApp == nil) {
		return nil, errors.New("handler: the Meta webhook's WhatsApp inbox and parser are both set or both nil")
	}
	return &MetaWebhook{d: d}, nil
}

// allow counts the request against the per-IP rule, answering 429 when it
// is past it.
func (h *MetaWebhook) allow(w http.ResponseWriter, r *http.Request) bool {
	rule := ratelimit.MetaWebhookByIP
	value := h.d.Pseudonyms.IP(h.d.ClientIP.Value(r))
	if ok, wait := h.d.Limiter.Allow(r.Context(), rule.Key(value), rule.Limit, rule.Window); !ok {
		respond.RateLimited(w, r, wait)
		return false
	}
	return true
}

// Verify is GET /api/v1/webhooks/meta: with hub.mode=subscribe and the
// verify token, the challenge as plain text; 403 otherwise.
func (h *MetaWebhook) Verify(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	q := r.URL.Query()
	token, challenge := q.Get("hub.verify_token"), q.Get("hub.challenge")
	same := subtle.ConstantTimeCompare([]byte(token), []byte(h.d.VerifyToken)) == 1
	if q.Get("hub.mode") != "subscribe" || !same || !plainChallenge(challenge) {
		answerBare(w, http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	// Echoed as text/plain with nosniff, after the verify token matched, and
	// only letters, digits, "-" and "_" (plainChallenge): nothing a browser
	// would run.
	_, _ = io.WriteString(w, challenge) //nolint:gosec // G705: see above; the client may have gone, nothing to do then
}

// plainChallenge reports whether c is a challenge Meta sends: 1 to
// maxChallenge letters, digits, "-" or "_" (Meta's is a number).
func plainChallenge(c string) bool {
	if c == "" || len(c) > maxChallenge {
		return false
	}
	for _, r := range c {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

// Receive is POST /api/v1/webhooks/meta.
func (h *MetaWebhook) Receive(w http.ResponseWriter, r *http.Request) {
	if !h.allow(w, r) {
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxMetaWebhookBody))
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		answerBare(w, http.StatusRequestEntityTooLarge)
		return
	case err != nil:
		answerBare(w, http.StatusBadRequest)
		return
	}
	if !h.d.Verify(body, r.Header.Get(HeaderMetaSignature)) {
		answerBare(w, http.StatusUnauthorized)
		return
	}
	changes, err := h.d.Parse(body)
	if err != nil {
		answerBare(w, http.StatusBadRequest)
		return
	}
	status := h.store(r, changes)
	if status == http.StatusOK && h.d.WhatsAppInbox != nil {
		status = h.storeWhatsApp(r, body)
	}
	answerBare(w, status)
}

// storeWhatsApp offers each WhatsApp change of body to its inbox, as store
// does the leadgen ones: one per store found by the WhatsApp account, a
// refused one dropped, any other failure 500 so Meta delivers again. The log
// holds counts only, never a number.
func (h *MetaWebhook) storeWhatsApp(r *http.Request, body []byte) int {
	changes, err := h.d.ParseWhatsApp(body)
	if err != nil {
		return http.StatusBadRequest
	}
	if len(changes) == 0 {
		return http.StatusOK
	}
	counts := map[appcampaigns.WebhookOutcome]int{}
	for _, c := range changes {
		out, err := h.d.WhatsAppInbox.Store(r.Context(), c)
		switch {
		case errors.Is(err, shared.ErrInvalid):
			counts["refused"]++
		case err != nil:
			h.d.Log.ErrorContext(r.Context(), "meta webhook: store the WhatsApp change", "err", err)
			return http.StatusInternalServerError
		default:
			counts[out]++
		}
	}
	h.d.Log.InfoContext(r.Context(), "meta webhook whatsapp", "changes", len(changes),
		"stored", counts[appcampaigns.WebhookStored], "duplicate", counts[appcampaigns.WebhookDuplicate],
		"unknown_account", counts[appcampaigns.WebhookUnknown], "refused", counts["refused"])
	return http.StatusOK
}

// store offers each change to the inbox: a change the function refuses is
// dropped (Meta would only send it again), any other failure answers 500 so
// Meta delivers the whole body again, which the inbox takes once.
func (h *MetaWebhook) store(r *http.Request, changes []appleads.Change) int {
	counts := map[appleads.WebhookOutcome]int{}
	for _, c := range changes {
		out, err := h.d.Inbox.Store(r.Context(), c)
		switch {
		case errors.Is(err, shared.ErrInvalid):
			counts["refused"]++
		case err != nil:
			h.d.Log.ErrorContext(r.Context(), "meta webhook: store the change", "err", err)
			return http.StatusInternalServerError
		default:
			counts[out]++
		}
	}
	h.d.Log.InfoContext(r.Context(), "meta webhook", "changes", len(changes), "stored", counts[appleads.WebhookStored],
		"duplicate", counts[appleads.WebhookDuplicate], "unknown_page", counts[appleads.WebhookUnknown], "refused", counts["refused"])
	return http.StatusOK
}
