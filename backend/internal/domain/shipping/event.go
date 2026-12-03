package shipping

import (
	"fmt"
	"strings"
	"time"
)

// EventKind is what the carrier reports. The client sees the first four
// ("Postado", "Saiu para entrega", "Entregue", "Não entregue"); cancelled is
// staff only.
type EventKind string

// The kinds of tracking event.
const (
	EventPosted         EventKind = "posted"
	EventOutForDelivery EventKind = "out_for_delivery" // no Melhor Envio event maps to it until 11.14 finds one
	EventDelivered      EventKind = "delivered"
	EventUndelivered    EventKind = "undelivered"
	EventCancelled      EventKind = "cancelled"
)

// ForClient reports whether a client may see an event of this kind.
// Cancelling a label is the store's business (ADR 0038, rule 7).
func (k EventKind) ForClient() bool {
	switch k {
	case EventPosted, EventOutForDelivery, EventDelivered, EventUndelivered:
		return true
	}
	return false
}

// rank orders the kinds a shipment moves through; cancelled is outside it.
func (k EventKind) rank() int {
	switch k {
	case EventPosted:
		return 1
	case EventOutForDelivery:
		return 2
	case EventDelivered, EventUndelivered:
		return 3
	}
	return 0
}

// EventSource says how an event reached us.
type EventSource string

// The two ways a tracking event arrives.
const (
	SourceWebhook EventSource = "webhook"
	SourcePoll    EventSource = "poll"
)

// TrackingEvent is one thing a carrier reported about a shipment.
type TrackingEvent struct {
	Kind   EventKind
	At     time.Time
	Source EventSource
	Code   string // the tracking code the event carried, "" when it carried none
}

// NewTrackingEvent checks an event: a known kind and source and a time. The
// code is trimmed and upper-cased; one that is not 4 to 40 letters, digits and
// hyphens is dropped, never the event, because a strange code from the
// carrier must not lose "Entregue". It returns ErrInvalidShipment for the
// rest.
func NewTrackingEvent(kind EventKind, at time.Time, src EventSource, code string) (TrackingEvent, error) {
	switch kind {
	case EventPosted, EventOutForDelivery, EventDelivered, EventUndelivered, EventCancelled:
	default:
		return TrackingEvent{}, fmt.Errorf("unknown event kind %q: %w", kind, ErrInvalidShipment)
	}
	if src != SourceWebhook && src != SourcePoll {
		return TrackingEvent{}, fmt.Errorf("unknown event source %q: %w", src, ErrInvalidShipment)
	}
	if at.IsZero() {
		return TrackingEvent{}, fmt.Errorf("event without a time: %w", ErrInvalidShipment)
	}
	return TrackingEvent{Kind: kind, At: at, Source: src, Code: cleanCode(code)}, nil
}

// cleanCode returns the normalized code, "" when it is not a plausible one.
func cleanCode(code string) string {
	c := asciiUpper(strings.TrimSpace(code))
	if len(c) < minCodeLength || len(c) > maxCodeLength || !codeChars(c) {
		return ""
	}
	return c
}

// WebhookEvent is one verified webhook delivery, as adapter/melhorenvio
// parses it: the label's Melhor Envio order id and the event.
type WebhookEvent struct {
	ProviderOrderID string
	Event           TrackingEvent
}
