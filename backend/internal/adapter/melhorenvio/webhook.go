package melhorenvio

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shipping"
)

// Sign returns the X-ME-Signature value for body under the app's client
// secret, in the encoding VerifySignature accepts (assumptions.go, check 1).
// The dev fake uses it to sign the webhooks it posts.
func Sign(secret SecretValue, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secretText(secret)))
	mac.Write(body) // hash.Hash.Write never returns an error
	return encodeSignature(mac.Sum(nil))
}

func encodeSignature(sum []byte) string {
	if signatureEncoding == encodingHex {
		return hex.EncodeToString(sum)
	}
	return base64.StdEncoding.EncodeToString(sum)
}

// VerifySignature reports whether header is the HMAC-SHA256 of the raw body
// under the app's client secret, in the encoding assumptions.go chooses. The
// comparison takes the same time whatever the header holds. A missing header,
// one that does not decode, one in the other encoding, an empty secret, a
// tampered body or another secret are all false. Call it on the raw bytes
// before ParseWebhook reads anything.
func VerifySignature(secret SecretValue, body []byte, header string) bool {
	key := secretText(secret)
	header = strings.TrimSpace(header)
	if key == "" || header == "" {
		return false
	}
	got, err := decodeSignature(header)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(body) // hash.Hash.Write never returns an error
	return hmac.Equal(got, mac.Sum(nil))
}

func decodeSignature(header string) ([]byte, error) {
	if signatureEncoding == encodingHex {
		return hex.DecodeString(header)
	}
	return base64.StdEncoding.DecodeString(header)
}

// webhookBody is the part of Melhor Envio's event that Encomendo reads. The
// handler never trusts the status or the tracking code in it: the worker reads
// the label back from Melhor Envio before it acts (design M4).
type webhookBody struct {
	Event string `json:"event"`
	Data  struct {
		ID          json.RawMessage `json:"id"`
		Tracking    string          `json:"tracking"`
		PostedAt    stamp           `json:"posted_at"`
		DeliveredAt stamp           `json:"delivered_at"`
		CanceledAt  stamp           `json:"canceled_at"`
		UpdatedAt   stamp           `json:"updated_at"`
	} `json:"data"`
}

// ParseWebhook reads a verified webhook body into the event of the label it
// names. order.posted, order.delivered, order.undelivered and
// order.cancelled (or canceled) map to the tracking event kinds; any other
// event is ErrIgnoredEvent, which the handler answers with 200 and stores
// nowhere. The event's time is the matching time of the body, else
// data.updated_at, and always comes from the body: a retry of the same
// delivery then carries the same time and the inbox keeps it once. A body
// with no time at all is also ErrIgnoredEvent: stamping it with the time it
// arrived would make every retry a new event, so Melhor Envio is answered 200
// and the poll supplies the event (assumptions.go, check 7). A body that is
// no event, names no label or has a time in no known layout is ErrBadWebhook.
func ParseWebhook(body []byte) (shipping.WebhookEvent, error) {
	var in webhookBody
	if err := json.Unmarshal(body, &in); err != nil || in.Event == "" {
		return shipping.WebhookEvent{}, ErrBadWebhook
	}
	kind, own, ok := kindOfEvent(in.Event, in)
	if !ok {
		return shipping.WebhookEvent{}, ErrIgnoredEvent
	}
	id, ok := idText(in.Data.ID)
	if !ok {
		return shipping.WebhookEvent{}, ErrBadWebhook
	}
	at := own
	if at.IsZero() {
		at = in.Data.UpdatedAt.Time()
	}
	if at.IsZero() {
		return shipping.WebhookEvent{}, ErrIgnoredEvent
	}
	e, err := shipping.NewTrackingEvent(kind, at, shipping.SourceWebhook, in.Data.Tracking)
	if err != nil {
		return shipping.WebhookEvent{}, ErrBadWebhook
	}
	return shipping.WebhookEvent{ProviderOrderID: id, Event: e}, nil
}

// kindOfEvent maps an event name to its kind and the body's own time for it
// (zero when it has none). ok is false for an event we do not act on.
func kindOfEvent(name string, in webhookBody) (shipping.EventKind, time.Time, bool) {
	switch name {
	case "order.posted":
		return shipping.EventPosted, in.Data.PostedAt.Time(), true
	case "order.delivered":
		return shipping.EventDelivered, in.Data.DeliveredAt.Time(), true
	case "order.undelivered":
		return shipping.EventUndelivered, time.Time{}, true
	case "order.cancelled", "order.canceled":
		return shipping.EventCancelled, in.Data.CanceledAt.Time(), true
	}
	return "", time.Time{}, false
}
